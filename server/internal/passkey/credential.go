package passkey

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

type listItem struct {
	ID           types.ID    `db:"id" json:"id"`
	CredentialID string      `db:"credential_id" json:"credentialId"`
	Nickname     *string     `db:"nickname" json:"nickname"`
	Attachment   *string     `db:"attachment" json:"attachment"`
	Transports   *string     `db:"transports" json:"transports"`
	LastUsedTime *types.Time `db:"last_used_time" json:"lastUsedTime"`
	CreateTime   types.Time  `db:"create_time" json:"createTime"`
}

func (s *Service) list(_ http.ResponseWriter, r *http.Request) (any, error) {
	items := []listItem{}
	err := s.db.SelectContext(r.Context(), &items, `SELECT id, credential_id, nickname, attachment, transports, last_used_time, create_time
 FROM user_passkey_credential WHERE user_id = ? AND is_delete = 0 ORDER BY create_time DESC, id DESC`, api.UserID(r.Context()))
	for i, item := range items {
		if id := item.CredentialID; len(id) > 12 {
			items[i].CredentialID = id[:6] + "..." + id[len(id)-6:]
		}
	}
	return items, err
}

func (s *Service) remove(_ http.ResponseWriter, r *http.Request) (any, error) {
	id, err := api.PathID(r, "credentialId")
	if err != nil {
		return nil, api.Fail(api.CodeSystem, "系统错误")
	}
	ctx := r.Context()
	var owner types.ID
	err = s.db.GetContext(ctx, &owner, "SELECT user_id FROM user_passkey_credential WHERE id = ? AND is_delete = 0", id)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil, api.Fail(api.CodeNotFound, "Passkey 不存在")
	case err != nil:
		return nil, err
	case owner != api.UserID(ctx):
		return nil, api.Fail(api.CodeNoAuth, "无权删除该 Passkey")
	}
	result, err := s.db.ExecContext(ctx, "UPDATE user_passkey_credential SET is_delete = 1, update_time = ? WHERE id = ? AND user_id = ? AND is_delete = 0", types.Now(), id, owner)
	if err != nil {
		return nil, err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return nil, api.Fail(api.CodeOperation, "删除 Passkey 失败")
	}
	return true, nil
}

func metadata(c *webauthn.Credential) (transports, attachment *string) {
	if len(c.Transport) > 0 {
		names := make([]string, len(c.Transport))
		for i, t := range c.Transport {
			names[i] = string(t)
		}
		slices.Sort(names)
		transports = new(strings.Join(slices.Compact(names), ","))
	}
	if a := c.Authenticator.Attachment; a != "" {
		attachment = new(strings.ToUpper(strings.ReplaceAll(string(a), "-", "_")))
	}
	return
}

func (s *Service) finishRegistration(ctx context.Context, p pending, body finishRequest) (any, error) {
	parsed, err := protocol.ParseCredentialCreationResponseBytes([]byte(body.Credential))
	if err != nil {
		return nil, api.Fail(api.CodeParams, "Passkey 注册响应格式错误")
	}
	rp, err := s.relyingParty(ctx)
	if err != nil {
		return nil, err
	}
	c, err := rp.CreateCredential(account{id: p.userID}, *p.session, parsed)
	if err != nil || rp.Config.RPID != p.session.RelyingPartyID {
		const prefix = "Passkey 注册校验失败: java.lang.IllegalArgumentException: "
		client := parsed.Response.CollectedClientData
		switch {
		case client.Challenge != p.session.Challenge:
			return nil, api.Fail(api.CodeParams, prefix+"Incorrect challenge.")
		case !protocol.IsOriginInHaystack(client.Origin, rp.Config.RPOrigins):
			return nil, api.Fail(api.CodeParams, prefix+"Incorrect origin, please see the RelyingParty.origins setting.")
		default:
			return nil, api.Fail(api.CodeParams, prefix+"Invalid registration")
		}
	}
	nickname := body.Nickname
	if api.Blank(&nickname) {
		nickname = p.nickname
	}
	transports, attachment := metadata(c)
	result, err := s.db.ExecContext(ctx, `INSERT INTO user_passkey_credential
 (user_id, credential_id, public_key_cose, user_handle, signature_count, aaguid, transports, attachment, nickname)
 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, p.userID, b64.EncodeToString(c.ID), b64.EncodeToString(c.PublicKey),
		b64.EncodeToString(handle(p.userID)), c.Authenticator.SignCount, hex.EncodeToString(c.Authenticator.AAGUID), transports, attachment, nickname)
	if database.IsDuplicate(err) {
		return nil, api.Fail(api.CodeOperation, "该 Passkey 已绑定")
	}
	if err != nil {
		return nil, err
	}
	id, err := result.LastInsertId()
	return struct {
		ID       types.ID `json:"credentialId"`
		Nickname string   `json:"nickname"`
	}{types.ID(id), nickname}, err
}
