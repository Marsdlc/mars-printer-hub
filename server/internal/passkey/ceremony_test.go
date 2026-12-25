package passkey

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cloudflare/circl/sign/ed448"
	"github.com/go-webauthn/webauthn/protocol/webauthncbor"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/auth"
	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
	"github.com/Marsdlc/mars-printer-hub/server/internal/settings"
	"github.com/Marsdlc/mars-printer-hub/server/internal/testdb"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
	"github.com/Marsdlc/mars-printer-hub/server/internal/user"
)

const origin = "http://localhost:5173"

type authenticator struct {
	id   []byte
	cose []byte
	sign func([]byte) []byte
}

func encode(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func cbor(t *testing.T, v any) []byte {
	t.Helper()
	data, err := webauthncbor.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func softwareKey(t *testing.T, alg int, id string) authenticator {
	t.Helper()
	key := authenticator{id: []byte(id)}
	switch alg {
	case -7:
		priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		pub, err := priv.PublicKey.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		key.cose = cbor(t, map[int]any{1: 2, 3: -7, -1: 1, -2: pub[1:33], -3: pub[33:]})
		key.sign = func(data []byte) []byte {
			hash := sha256.Sum256(data)
			sig, err := ecdsa.SignASN1(rand.Reader, priv, hash[:])
			if err != nil {
				t.Fatal(err)
			}
			return sig
		}
	case -8:
		priv := ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize))
		key.cose = cbor(t, map[int]any{1: 1, 3: -8, -1: 6, -2: []byte(priv.Public().(ed25519.PublicKey))})
		key.sign = func(data []byte) []byte { return ed25519.Sign(priv, data) }
	case -53:
		pub, priv, err := ed448.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		key.cose = cbor(t, map[int]any{1: 1, 3: -53, -1: 7, -2: []byte(pub)})
		key.sign = func(data []byte) []byte { return ed448.Sign(priv, data, "") }
	default:
		t.Fatal("未知算法")
	}
	return key
}

// 模拟浏览器的 JSON 和认证器的原始二进制响应，包含可同步凭据的备份标志。
func (k authenticator) response(t *testing.T, register bool, challenge, site, userHandle string, count uint32) string {
	t.Helper()
	kind := "webauthn.get"
	flags := byte(0x1d)
	if register {
		kind = "webauthn.create"
		flags |= 0x40
	}
	client, _ := json.Marshal(map[string]string{"type": kind, "origin": site, "challenge": challenge})
	rp := sha256.Sum256([]byte("localhost"))
	data := binary.BigEndian.AppendUint32(append(rp[:], flags), count)
	response := map[string]any{"clientDataJSON": encode(client)}
	if register {
		data = append(data, []byte("0123456789abcdef")...)
		data = binary.BigEndian.AppendUint16(data, uint16(len(k.id)))
		data = append(data, k.id...)
		data = append(data, k.cose...)
		response["attestationObject"] = encode(cbor(t, map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": data}))
		response["transports"] = []string{"usb", "internal"}
	} else {
		hash := sha256.Sum256(client)
		response["authenticatorData"] = encode(data)
		response["signature"] = encode(k.sign(append(data, hash[:]...)))
		if userHandle != "" {
			response["userHandle"] = encode([]byte(userHandle))
		}
	}
	result, _ := json.Marshal(map[string]any{"id": encode(k.id), "rawId": encode(k.id), "type": "public-key", "authenticatorAttachment": "platform", "clientExtensionResults": map[string]any{}, "response": response})
	return string(result)
}

type browser struct {
	t      *testing.T
	base   string
	cookie *http.Cookie
}

func (b browser) post(path string, body any, code int) json.RawMessage {
	b.t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		b.t.Fatal(err)
	}
	req, err := http.NewRequest("POST", b.base+"/api/user/"+path, bytes.NewReader(data))
	if err != nil {
		b.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if b.cookie != nil {
		req.AddCookie(b.cookie)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	defer res.Body.Close()
	var envelope struct {
		Code    int
		Message string
		Data    json.RawMessage
	}
	if err = json.NewDecoder(res.Body).Decode(&envelope); err != nil {
		b.t.Fatal(err)
	}
	if envelope.Code != code {
		b.t.Fatalf("%s 返回 %d %s，应为 %d", path, envelope.Code, envelope.Message, code)
	}
	if code == 0 && req.URL.Path == "/api/user/passkey/login/verify" {
		var token string
		if json.Unmarshal(envelope.Data, &token) != nil || token == "" || len(res.Cookies()) != 1 || res.Cookies()[0].Value != token {
			b.t.Fatal("登录成功后缺少会话")
		}
	}
	if code != 0 && len(res.Cookies()) != 0 {
		b.t.Fatal("校验失败却创建了会话")
	}
	return envelope.Data
}

func (b browser) start(kind, username string) (string, string) {
	b.t.Helper()
	var out struct {
		RequestID string
		Options   struct{ PublicKey struct{ Challenge string } }
	}
	data := b.post("passkey/"+kind+"/options", map[string]string{"username": username, "nickname": "测试密钥"}, 0)
	if err := json.Unmarshal(data, &out); err != nil || out.RequestID == "" || out.Options.PublicKey.Challenge == "" {
		b.t.Fatal("缺少挑战值", err)
	}
	return "passkey/" + kind + "/verify?requestId=" + out.RequestID, out.Options.PublicKey.Challenge
}

func (b browser) login(k authenticator, name, handle string, count uint32, code int) {
	b.t.Helper()
	path, ch := b.start("login", name)
	b.post(path, finishRequest{Credential: k.response(b.t, false, ch, origin, handle, count)}, code)
}

func setup(t *testing.T, db *database.DB) (browser, browser) {
	sessions := auth.NewSessions(db)
	store := settings.NewStore(db)
	users := user.NewService(db, sessions, store, true)
	router := api.NewRouter(sessions, nil, http.NotFoundHandler())
	NewService(db, users, store).Register(router)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	makeBrowser := func(id int64) browser {
		w := httptest.NewRecorder()
		if _, err := sessions.Create(t.Context(), w, types.ID(id)); err != nil {
			t.Fatal(err)
		}
		return browser{t, server.URL, w.Result().Cookies()[0]}
	}
	return makeBrowser(42), makeBrowser(43)
}

// Java 版用下面的固定 Ed25519 软件密钥实际注册后，原样复制数据库中的凭据字段。
func TestJavaCredential(t *testing.T) {
	testdb.EachMigrated(t, func(t *testing.T, db *database.DB) {
		db.MustExec("INSERT INTO user (id, username, password) VALUES (42,'tester','unused'), (43,'other','unused')")
		db.MustExec(`INSERT INTO user_passkey_credential
   (user_id, credential_id, public_key_cose, user_handle, signature_count, aaguid, transports, attachment, nickname)
   VALUES (42,'amF2YS1lZDI1NTE5','pAEBAycgBiFYIDtqJ7zOtqQtYqOo0CpvDXNlMhV3HeJDpjrASKGLWdop',
    'NDI',7,'30313233343536373839616263646566','internal,usb','PLATFORM','测试密钥')`)
		owner, _ := setup(t, db)
		anon := browser{t, owner.base, nil}
		k := softwareKey(t, -8, "java-ed25519")
		anon.login(k, "", "42", 8, 0)
		anon.login(k, "tester", "", 9, 0)
		db.MustExec("UPDATE user_passkey_credential SET signature_count=0 WHERE user_id=42")
		anon.login(k, "", "42", 0, 0)
		anon.login(k, "", "42", 0, 0)
		db.MustExec("UPDATE user_passkey_credential SET is_delete=1 WHERE user_id=42")
		anon.login(k, "", "42", 10, api.CodeParams)
	})
}

func TestRegistrationFormat(t *testing.T) {
	testdb.EachMigrated(t, func(t *testing.T, db *database.DB) {
		db.MustExec("INSERT INTO user (id, username, password) VALUES (42,'tester','unused'),(43,'other','unused')")
		owner, other := setup(t, db)
		anon := browser{t, owner.base, nil}
		for _, alg := range []int{-7, -8, -53} {
			k := softwareKey(t, alg, string([]byte{0xff, byte(-alg), 0x80, 1, 2, 3, 4, 5, 6, 7}))
			path, ch := owner.start("register", "")
			body := finishRequest{Credential: k.response(t, true, ch, origin, "", 7)}
			other.post(path, body, api.CodeNoAuth)
			owner.post(path, body, 0)
			owner.post(path, body, api.CodeNotFound)
			var id, pub, handle, aaguid, transports, attachment, nickname string
			var count int
			err := db.QueryRow(`SELECT credential_id, public_key_cose, user_handle, signature_count, aaguid, transports, attachment, nickname
   FROM user_passkey_credential WHERE user_id = 42 AND credential_id = ?`, encode(k.id)).Scan(&id, &pub, &handle, &count, &aaguid, &transports, &attachment, &nickname)
			if err != nil || id != encode(k.id) || pub != encode(k.cose) || handle != "NDI" || count != 7 || aaguid != "30313233343536373839616263646566" || transports != "internal,usb" || attachment != "PLATFORM" || nickname != "测试密钥" {
				t.Fatalf("算法 %d 的存储格式不符合 Java 约定：%v", alg, err)
			}
			bad := k
			bad.sign = func(data []byte) []byte { sig := k.sign(data); sig[len(sig)-1] ^= 1; return sig }
			anon.login(bad, "", "42", 8, api.CodeParams)
			anon.login(k, "", "42", 8, 0)
			anon.login(k, "tester", "", 9, 0)
			anon.login(k, "tester", "42", 9, api.CodeParams)
			anon.login(k, "other", "42", 10, api.CodeParams)
			anon.login(k, "tester", "43", 10, api.CodeParams)
			anon.login(k, "", "", 10, api.CodeParams)
			path, ch = anon.start("login", "")
			anon.post(path, finishRequest{Credential: k.response(t, false, ch, "https://example.org", "42", 10)}, api.CodeParams)
			anon.post(path, finishRequest{Credential: k.response(t, false, ch, origin, "42", 10)}, api.CodeNotFound)
			path, ch = anon.start("login", "")
			anon.post(path, finishRequest{Credential: k.response(t, false, ch, origin, "42", 10)}, 0)
			anon.post(path, finishRequest{Credential: k.response(t, false, ch, origin, "42", 10)}, api.CodeNotFound)
			db.MustExec("UPDATE user SET is_banned=1 WHERE id=42")
			anon.login(k, "", "42", 11, api.CodeForbidden)
			db.MustExec("UPDATE user SET is_banned=0 WHERE id=42")
			if err = db.Get(&count, "SELECT signature_count FROM user_passkey_credential WHERE credential_id = ? AND last_used_time IS NOT NULL", id); err != nil || count != 10 {
				t.Fatal("签名计数器更新错误", err, count)
			}
		}
	})
}

func TestChallenges(t *testing.T) {
	now := time.Now()
	var c challenges
	p := pending{session: &webauthn.SessionData{}}
	id, err := c.put(p, now)
	if err != nil {
		t.Fatal(err)
	}
	var successes atomic.Int32
	var wg sync.WaitGroup
	for range 32 {
		wg.Go(func() {
			if _, err := c.take(id, now, 0, false); err == nil {
				successes.Add(1)
			}
		})
	}
	wg.Wait()
	if successes.Load() != 1 {
		t.Fatal("并发重复消费")
	}
	for range maxPending {
		id, err = c.put(p, now)
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err = c.put(p, now); err != api.ErrTooMany {
		t.Fatal("未限制挑战数量")
	}
	if _, err = c.take(id, now.Add(challengeTTL), 0, false); err == nil {
		t.Fatal("过期仍可使用")
	}
	if _, err = c.put(p, now.Add(challengeTTL)); err != nil || len(c.entries) != 1 {
		t.Fatal("未清理过期挑战")
	}
	p.session = &webauthn.SessionData{AllowedCredentialIDs: [][]byte{make([]byte, maxCredentialBytes)}}
	if _, err = c.put(p, now.Add(challengeTTL)); err != api.ErrTooMany {
		t.Fatal("未限制允许凭据列表占用的空间")
	}
}
