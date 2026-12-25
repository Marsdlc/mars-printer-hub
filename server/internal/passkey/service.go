// Package passkey 提供与 Java 版凭据兼容的 WebAuthn 注册和登录。
package passkey

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/protocol/webauthncose"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
	"github.com/Marsdlc/mars-printer-hub/server/internal/user"
)

type Settings interface {
	Passkey(context.Context) (string, []string, error)
}

type Service struct {
	db                    *database.DB
	users                 *user.Service
	settings              Settings
	registrations, logins challenges
}

func NewService(db *database.DB, users *user.Service, settings Settings) *Service {
	return &Service{db: db, users: users, settings: settings}
}

func (s *Service) relyingParty(ctx context.Context) (*webauthn.WebAuthn, error) {
	rpID, origins, err := s.settings.Passkey(ctx)
	if err != nil {
		return nil, err
	}
	timeout := webauthn.TimeoutConfig{Timeout: time.Minute}
	rp, err := webauthn.New(&webauthn.Config{
		RPID: rpID, RPDisplayName: "Mars Printer Hub", RPOrigins: origins,
		Timeouts:              webauthn.TimeoutsConfig{Login: timeout, Registration: timeout},
		AttestationPreference: protocol.PreferNoAttestation,
	})
	if err != nil {
		return nil, api.Fail(api.CodeSystem, "系统错误")
	}
	return rp, nil
}

// Java 用十进制用户编号的 UTF-8 字节作为句柄。只有存入数据库和传给浏览器时才做 Base64URL 编码。
func handle(id types.ID) []byte { return strconv.AppendInt(nil, int64(id), 10) }

var b64 = base64.RawURLEncoding

type account struct {
	id                types.ID
	name, displayName string
	credentials       webauthn.Credentials
}

func (a account) WebAuthnID() []byte                         { return handle(a.id) }
func (a account) WebAuthnName() string                       { return a.name }
func (a account) WebAuthnDisplayName() string                { return a.displayName }
func (a account) WebAuthnCredentials() []webauthn.Credential { return a.credentials }

func (s *Service) credentialIDs(ctx context.Context, id types.ID) (webauthn.Credentials, error) {
	var ids []string
	if err := s.db.SelectContext(ctx, &ids, "SELECT credential_id FROM user_passkey_credential WHERE user_id = ? AND is_delete = 0 ORDER BY id", id); err != nil {
		return nil, err
	}
	credentials := make(webauthn.Credentials, len(ids))
	for i, value := range ids {
		raw, err := b64.DecodeString(value)
		if err != nil {
			return nil, api.Fail(api.CodeSystem, "系统错误")
		}
		credentials[i] = webauthn.Credential{ID: raw}
	}
	return credentials, nil
}

type startRequest struct {
	Username string `json:"username"`
	Nickname string `json:"nickname"`
}
type finishRequest struct {
	Credential string `json:"credential"`
	Nickname   string `json:"nickname"`
}
type startResult struct {
	RequestID string         `json:"requestId"`
	Options   map[string]any `json:"options"`
}

// 选项中的空列表和空对象也要返回，顺序和算法编号与 Yubico 一致。
func (s *Service) startRegistration(ctx context.Context, body startRequest) (any, error) {
	u, err := s.users.Current(ctx)
	if err != nil {
		return nil, err
	}
	ids, err := s.credentialIDs(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	a := account{id: u.ID, name: u.Username, displayName: u.Username}
	if !api.Blank(u.Nickname) {
		a.displayName = *u.Nickname
	}
	rp, err := s.relyingParty(ctx)
	if err != nil {
		return nil, err
	}
	var params []protocol.CredentialParameter
	for _, alg := range []webauthncose.COSEAlgorithmIdentifier{-7, -8, -35, -36, -53, -257, -258, -259} {
		params = append(params, protocol.CredentialParameter{Type: protocol.PublicKeyCredentialType, Algorithm: alg})
	}
	options, session, err := rp.BeginRegistration(a, webauthn.WithCredentialParameters(params),
		webauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementPreferred),
		webauthn.WithExtensions(webauthn.WithExtensionCredProps()), webauthn.WithExclusions(ids.CredentialDescriptors()))
	if err != nil {
		return nil, api.Fail(api.CodeSystem, "生成 Passkey 注册参数失败")
	}
	now := time.Now()
	if api.Blank(&body.Nickname) {
		body.Nickname = "我的设备 " + now.Format("2006-01-02 15:04")
	}
	id, err := s.registrations.put(pending{session: session, userID: u.ID, nickname: body.Nickname}, now)
	o := options.Response
	key := struct {
		protocol.PublicKeyCredentialCreationOptions
		Exclude []protocol.CredentialDescriptor `json:"excludeCredentials"`
		Hints   []string                        `json:"hints"`
	}{o, o.CredentialExcludeList, []string{}}
	return startResult{id, map[string]any{"publicKey": key}}, err
}

func (s *Service) startLogin(ctx context.Context, body startRequest) (any, error) {
	var a account
	username := strings.TrimSpace(body.Username)
	if username != "" {
		err := s.db.GetContext(ctx, &a.id, "SELECT id FROM user WHERE username = ? AND is_delete = 0", username)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, api.Fail(api.CodeParams, "用户不存在")
		}
		if err != nil {
			return nil, err
		}
		a.credentials, err = s.credentialIDs(ctx, a.id)
		if err != nil {
			return nil, err
		}
	}
	rp, err := s.relyingParty(ctx)
	if err != nil {
		return nil, err
	}
	opt := webauthn.WithUserVerification(protocol.VerificationPreferred)
	var options *protocol.CredentialAssertion
	var session *webauthn.SessionData
	if len(a.credentials) > 0 {
		options, session, err = rp.BeginLogin(a, opt)
	} else {
		options, session, err = rp.BeginDiscoverableLogin(opt)
	}
	if err != nil {
		return nil, api.Fail(api.CodeSystem, "生成 Passkey 登录参数失败")
	}
	o := options.Response
	key := map[string]any{
		"challenge": o.Challenge, "rpId": o.RelyingPartyID, "timeout": o.Timeout,
		"userVerification": o.UserVerification, "extensions": struct{}{}, "hints": []string{},
	}
	if username != "" {
		// 没有可用凭据时 Java 也返回选项，但空列表不能用于其他账号登录。
		if len(a.credentials) == 0 {
			session.UserID = a.WebAuthnID()
		}
		key["allowCredentials"] = a.credentials.CredentialDescriptors()
	}
	id, err := s.logins.put(pending{session: session, userID: a.id}, time.Now())
	return startResult{id, map[string]any{"publicKey": key}}, err
}

func (s *Service) options(registration bool) api.Handler {
	return func(w http.ResponseWriter, r *http.Request) (any, error) {
		var body startRequest
		if r.ContentLength != 0 {
			var err error
			body, err = api.Bind[startRequest](w, r)
			if err != nil {
				return nil, err
			}
		}
		if registration {
			if err := api.Length(&body.Nickname, 0, 100, "Passkey 名称过长"); err != nil {
				return nil, err
			}
			return s.startRegistration(r.Context(), body)
		}
		if err := api.Length(&body.Username, 0, 50, "用户名长度不能超过 50"); err != nil {
			return nil, err
		}
		return s.startLogin(r.Context(), body)
	}
}

func (s *Service) verify(registration bool) api.Handler {
	return func(w http.ResponseWriter, r *http.Request) (any, error) {
		query := r.URL.Query()
		if !query.Has("requestId") {
			return nil, api.StatusError(http.StatusBadRequest)
		}
		body, err := api.BindRequired[finishRequest](w, r)
		if err != nil {
			return nil, err
		}
		if err = api.NotBlank(&body.Credential, "credential 不能为空"); err != nil {
			return nil, err
		}
		id := query.Get("requestId")
		ctx := r.Context()
		if registration {
			if err = api.Length(&body.Nickname, 0, 100, "Passkey 名称过长"); err != nil {
				return nil, err
			}
			p, err := s.registrations.take(id, time.Now(), api.UserID(ctx), true)
			if err != nil {
				return nil, err
			}
			return s.finishRegistration(ctx, p, *body)
		}
		p, err := s.logins.take(id, time.Now(), 0, false)
		if err != nil {
			return nil, err
		}
		return s.finishLogin(ctx, w, p, body.Credential)
	}
}

func (s *Service) Register(router *api.Router) {
	const path = "/api/user/passkey/"
	router.Public("POST "+path+"login/options", s.options(false))
	router.Public("POST "+path+"login/verify", s.verify(false))
	router.Handle("POST "+path+"register/options", s.options(true))
	router.Handle("POST "+path+"register/verify", s.verify(true))
	router.Handle("GET "+path+"list", s.list)
	router.Handle("DELETE "+path+"{credentialId}", s.remove)
}
