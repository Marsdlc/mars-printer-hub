package passkey

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"net/http"
	"slices"
	"strconv"

	"github.com/cloudflare/circl/sign/ed448"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/protocol/webauthncbor"
	"github.com/go-webauthn/webauthn/protocol/webauthncose"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

var (
	unknownCredential = api.Fail(api.CodeParams, "当前设备返回的 Passkey 未在本账号中绑定，请确认使用正确的设备或重新绑定")
	invalidSignature  = api.Fail(api.CodeParams, "Passkey 校验未通过，请重试")
	invalidAssertion  = api.Fail(api.CodeParams, "Passkey 登录校验失败，请重试")
)

type stored struct {
	id        types.ID
	publicKey string
	counter   uint32
}

// 指定用户名时只接受挑战发出时允许的凭据。无用户名时必须由认证器返回用户句柄。
func (s *Service) lookup(ctx context.Context, p pending, a *protocol.ParsedCredentialAssertionData) (types.ID, stored, error) {
	owner := p.userID
	supplied := a.Response.UserHandle
	if len(p.session.UserID) == 0 {
		n, err := strconv.ParseInt(string(supplied), 10, 64)
		if err != nil || n <= 0 {
			return 0, stored{}, invalidAssertion
		}
		owner = types.ID(n)
	} else if !slices.ContainsFunc(p.session.AllowedCredentialIDs, func(id []byte) bool { return bytes.Equal(id, a.RawID) }) {
		return 0, stored{}, invalidAssertion
	}
	if len(supplied) > 0 && !bytes.Equal(supplied, handle(owner)) {
		return 0, stored{}, invalidAssertion
	}
	var row stored
	var id, encodedHandle string
	err := s.db.QueryRowContext(ctx, `SELECT id, credential_id, user_handle, public_key_cose, signature_count
 FROM user_passkey_credential WHERE user_id = ? AND credential_id = ? AND is_delete = 0`, owner, b64.EncodeToString(a.RawID)).
		Scan(&row.id, &id, &encodedHandle, &row.publicKey, &row.counter)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, row, unknownCredential
	}
	if err != nil {
		return 0, row, err
	}
	// MySQL 默认排序规则忽略大小写，Base64URL 则区分大小写。
	if id != b64.EncodeToString(a.RawID) || encodedHandle != b64.EncodeToString(handle(owner)) {
		return 0, row, unknownCredential
	}
	return owner, row, nil
}

func (s *Service) finishLogin(ctx context.Context, w http.ResponseWriter, p pending, credential string) (any, error) {
	a, err := protocol.ParseCredentialRequestResponseBytes([]byte(credential))
	if err != nil {
		return nil, api.Fail(api.CodeParams, "Passkey 登录响应格式错误")
	}
	owner, row, err := s.lookup(ctx, p, a)
	if err != nil {
		return nil, err
	}
	rp, err := s.relyingParty(ctx)
	if err != nil {
		return nil, err
	}
	key, err := b64.DecodeString(row.publicKey)
	if err != nil || rp.Config.RPID != p.session.RelyingPartyID {
		return nil, invalidAssertion
	}
	if err = verifyAssertion(rp.Config, p.session, a, key); err != nil {
		return nil, err
	}
	counter := a.Response.AuthenticatorData.Counter
	if counter <= row.counter && (counter != 0 || row.counter != 0) {
		return nil, invalidAssertion
	}
	u, err := s.users.Find(ctx, owner)
	if err != nil {
		return nil, err
	}
	if u == nil {
		return nil, api.Fail(api.CodeNotFound, "用户不存在")
	}
	if u.Banned() {
		return s.users.Login(ctx, w, u)
	}
	// 验签期间可能有另一次登录或删除，旧计数器不能覆盖新值。
	now := types.Now()
	result, err := s.db.ExecContext(ctx, `UPDATE user_passkey_credential SET signature_count = ?, last_used_time = ?, update_time = ?
 WHERE id = ? AND user_id = ? AND is_delete = 0 AND signature_count = ?`, counter, now, now, row.id, owner, row.counter)
	if err != nil {
		return nil, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n == 0 {
		// 不支持计数器的凭据在 MySQL 同一秒内再次登录，更新时间也可能不变。
		var count int
		if counter != 0 {
			return nil, invalidAssertion
		}
		if err = s.db.GetContext(ctx, &count, "SELECT COUNT(*) FROM user_passkey_credential WHERE id = ? AND user_id = ? AND is_delete = 0 AND signature_count = 0", row.id, owner); err != nil {
			return nil, err
		}
		if count != 1 {
			return nil, invalidAssertion
		}
	}
	return s.users.Login(ctx, w, u)
}

// Java 表没有存备份标记。验证浏览器签名覆盖的标记，不假定旧凭据都不支持同步。
func verifyAssertion(c *webauthn.Config, session *webauthn.SessionData, a *protocol.ParsedCredentialAssertionData, key []byte) error {
	flags := a.Response.AuthenticatorData.Flags
	if !flags.HasBackupEligible() && flags.HasBackupState() {
		return invalidAssertion
	}
	if err := a.ClientExtensionResults.Verify(session.Extensions, protocol.AssertCeremony, c.ExtensionsUnsolicitedOutputPolicy); err != nil {
		return invalidAssertion
	}
	var info webauthncose.PublicKeyData
	if err := webauthncbor.Unmarshal(key, &info); err != nil {
		return invalidAssertion
	}
	if info.Algorithm == -53 {
		return verifyEd448(c, session, a, key)
	}
	err := a.Verify(session.Challenge, c.RPID, "", c.RPOrigins, c.RPOpaqueOrigins, c.RPTopOrigins, c.RPTopOriginVerificationMode, c.RPAllowCrossOrigin,
		session.UserVerification == protocol.VerificationRequired, true, key, c.Signature)
	if err != nil {
		var failure *protocol.Error
		if errors.As(err, &failure) && failure.Type == protocol.ErrAssertionSignature.Type {
			return invalidSignature
		}
		return invalidAssertion
	}
	return nil
}

// Yubico 还提供 Ed448（COSE -53）。go-webauthn 未实现该算法的验签，
// 沿用它对客户端和认证器数据的检查，仅用 CIRCL 验证 Ed448 签名。
func verifyEd448(c *webauthn.Config, session *webauthn.SessionData, a *protocol.ParsedCredentialAssertionData, key []byte) error {
	var k webauthncose.OKPPublicKeyData
	if webauthncbor.Unmarshal(key, &k) != nil || k.KeyType != 1 || k.Curve != 7 || len(k.XCoord) != ed448.PublicKeySize {
		return invalidAssertion
	}
	if err := a.Response.CollectedClientData.Verify(session.Challenge, protocol.AssertCeremony, c.RPOrigins, c.RPOpaqueOrigins, c.RPTopOrigins, c.RPTopOriginVerificationMode, c.RPAllowCrossOrigin); err != nil {
		return invalidAssertion
	}
	rpHash := sha256.Sum256([]byte(c.RPID))
	if err := a.Response.AuthenticatorData.Verify(rpHash[:], nil, session.UserVerification == protocol.VerificationRequired, true); err != nil {
		return invalidAssertion
	}
	raw := a.Raw.AssertionResponse
	hash := sha256.Sum256(raw.ClientDataJSON)
	if !ed448.Verify(k.XCoord, slices.Concat([]byte(raw.AuthenticatorData), hash[:]), a.Response.Signature, "") {
		return invalidSignature
	}
	return nil
}
