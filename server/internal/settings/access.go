package settings

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/jmoiron/sqlx"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
)

const (
	publicURLKey = "public_access_url"
	rpIDKey      = "passkey_rp_id"
	originsKey   = "passkey_origins"
)

type publicAccess struct {
	URL *string `json:"publicAccessUrl"`
}

// PublicAccessURL 返回管理员配置的公网访问地址。
func (s *Store) PublicAccessURL(ctx context.Context) (string, error) {
	value, err := s.Get(ctx, publicURLKey)
	if err == nil && api.Blank(&value) {
		return "", api.Fail(api.CodeNotFound, "公网访问 URL 未配置")
	}
	return value, err
}

type passkeyConfig struct {
	RPID    string   `json:"rpId"`
	Origins []string `json:"origins"`
}

func (c *passkeyConfig) Validate() error {
	if api.Blank(&c.RPID) {
		return api.Fail(api.CodeParams, "RP ID 不能为空")
	}
	if len(c.Origins) == 0 {
		return api.Fail(api.CodeParams, "Allowed Origins 不能为空")
	}
	return nil
}

func (c *passkeyConfig) normalize() error {
	c.RPID = strings.ToLower(strings.TrimSpace(c.RPID))
	switch {
	case strings.Contains(c.RPID, "://"):
		return api.Fail(api.CodeParams, "RP ID 不能包含协议")
	case strings.Contains(c.RPID, "/"):
		return api.Fail(api.CodeParams, "RP ID 不能包含路径")
	case strings.Contains(c.RPID, ":"):
		return api.Fail(api.CodeParams, "RP ID 不能包含端口")
	}
	origins := []string{}
	seen := map[string]bool{}
	for _, raw := range c.Origins {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil || strings.Contains(raw, " ") {
			return api.Fail(api.CodeParams, "Allowed Origins 中包含非法 URL")
		}
		host := strings.ToLower(u.Hostname())
		switch {
		case u.Scheme == "" || host == "":
			return api.Fail(api.CodeParams, "Allowed Origins 必须包含协议和主机")
		case u.Path != "" && u.Path != "/":
			return api.Fail(api.CodeParams, "Allowed Origins 不能包含路径")
		case strings.ContainsAny(raw, "?#"):
			return api.Fail(api.CodeParams, "Allowed Origins 不能包含查询参数或片段")
		case host != c.RPID && !strings.HasSuffix(host, "."+c.RPID):
			return api.Fail(api.CodeParams, "Allowed Origins 必须与 RP ID 匹配")
		}
		origin := u.Scheme + "://" + host
		if port := u.Port(); port != "" {
			n, err := strconv.ParseInt(port, 10, 32)
			if err != nil {
				return api.Fail(api.CodeParams, "Allowed Origins 必须包含协议和主机")
			}
			origin += ":" + strconv.FormatInt(n, 10)
		}
		if !seen[origin] {
			origins = append(origins, origin)
			seen[origin] = true
		}
	}
	c.Origins = origins
	return c.Validate()
}

// Passkey 在同一条查询中读取 RP ID 和来源，避免并发更新时混用两套配置。
func (s *Store) Passkey(ctx context.Context) (string, []string, error) {
	var entries []struct {
		Key   string  `db:"config_key"`
		Value *string `db:"config_value"`
	}
	if err := s.db.SelectContext(ctx, &entries, "SELECT config_key, config_value FROM sys_app_config WHERE config_key IN (?, ?)", rpIDKey, originsKey); err != nil {
		return "", nil, err
	}
	rpID, origins := cmp.Or(s.PasskeyRPID, "localhost"), s.PasskeyOrigins
	if len(origins) == 0 {
		origins = []string{"http://localhost:5173", "http://localhost:8123"}
	}
	for _, entry := range entries {
		if api.Blank(entry.Value) {
			continue
		}
		switch entry.Key {
		case rpIDKey:
			rpID = *entry.Value
		case originsKey:
			var saved []string
			if json.Unmarshal([]byte(*entry.Value), &saved) == nil && len(saved) > 0 {
				origins = saved
			}
		}
	}
	return rpID, origins, nil
}

func (s *Store) registerAccess(router *api.Router, admin AdminChecker) {
	router.Handle("GET /api/sys/config/public-access-url", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		if err := admin.RequireAdmin(r.Context()); err != nil {
			return nil, err
		}
		value, err := s.Get(r.Context(), publicURLKey)
		if api.Blank(&value) {
			return publicAccess{}, err
		}
		return publicAccess{&value}, err
	})
	router.Handle("PUT /api/sys/config/public-access-url", func(w http.ResponseWriter, r *http.Request) (any, error) {
		body, err := api.BindRequired[publicAccess](w, r)
		if err != nil {
			return nil, err
		}
		if err = admin.RequireAdmin(r.Context()); err != nil {
			return nil, err
		}
		var value string
		if body.URL != nil {
			value = strings.TrimRight(strings.TrimSpace(*body.URL), "/")
		}
		if value == "" {
			_, err = s.db.ExecContext(r.Context(), "DELETE FROM sys_app_config WHERE config_key = ?", publicURLKey)
			return true, err
		}
		return true, s.Set(r.Context(), publicURLKey, value)
	})
	router.Handle("GET /api/sys/config/passkey", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		if err := admin.RequireAdmin(r.Context()); err != nil {
			return nil, err
		}
		id, origins, err := s.Passkey(r.Context())
		return passkeyConfig{id, origins}, err
	})
	router.Handle("PUT /api/sys/config/passkey", func(w http.ResponseWriter, r *http.Request) (any, error) {
		c, err := api.BindRequired[passkeyConfig](w, r)
		if err != nil {
			return nil, err
		}
		ctx := r.Context()
		if err = admin.RequireAdmin(ctx); err != nil {
			return nil, err
		}
		if err = c.normalize(); err != nil {
			return nil, err
		}
		data, err := json.Marshal(c.Origins)
		if err != nil {
			return nil, err
		}
		return true, s.db.InTx(ctx, func(tx *sqlx.Tx) error {
			if err := s.set(ctx, tx, rpIDKey, c.RPID); err != nil {
				return err
			}
			return s.set(ctx, tx, originsKey, string(data))
		})
	})
}
