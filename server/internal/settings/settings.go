// Package settings 读写 sys_app_config 中的系统配置。
package settings

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/config"
	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
)

const openRegistrationKey = "open_registration"

// Store 读写系统配置。
type Store struct {
	db *database.DB
	// PasskeyRPID 和 PasskeyOrigins 来自环境变量，没有保存过 Passkey 设置时使用。
	PasskeyRPID    string
	PasskeyOrigins []string
}

func NewStore(db *database.DB) *Store { return &Store{db: db} }

// Get 返回配置值，没有配置时返回空文本。
func (s *Store) Get(ctx context.Context, key string) (string, error) {
	var value sql.NullString
	err := s.db.GetContext(ctx, &value, "SELECT config_value FROM sys_app_config WHERE config_key = ?", key)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return value.String, err
}

// Set 保存配置值。
func (s *Store) Set(ctx context.Context, key, value string) error {
	return s.set(ctx, s.db, key, value)
}

func (s *Store) set(ctx context.Context, q database.Querier, key, value string) error {
	query := "INSERT INTO sys_app_config (config_key, config_value) VALUES (?, ?) ON CONFLICT (config_key) DO UPDATE SET config_value = excluded.config_value"
	if s.db.Type == config.MySQL {
		query = "INSERT INTO sys_app_config (config_key, config_value) VALUES (?, ?) ON DUPLICATE KEY UPDATE config_value = VALUES(config_value)"
	}
	_, err := q.ExecContext(ctx, query, key, value)
	return err
}

// Delete 删除配置项。
func (s *Store) Delete(ctx context.Context, key string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM sys_app_config WHERE config_key = ?", key)
	return err
}

// OpenRegistration 返回是否允许自由注册，默认不允许。
func (s *Store) OpenRegistration(ctx context.Context) (bool, error) {
	value, err := s.Get(ctx, openRegistrationKey)
	return strings.EqualFold(strings.TrimSpace(value), "true"), err
}

// AdminChecker 要求当前用户是管理员。
type AdminChecker interface {
	RequireAdmin(ctx context.Context) error
}

type openRegistration struct {
	Enabled *bool `json:"enabled"`
}

func (d *openRegistration) Validate() error {
	return api.NotNil(d.Enabled, "开放自由注册配置不能为空")
}

// Register 注册系统配置接口。
func (s *Store) Register(router *api.Router, admin AdminChecker) {
	s.registerDevice(router, admin)
	s.registerUser(router)
	s.registerAccess(router, admin)
	router.Handle("GET /api/sys/config/open-registration", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		if err := admin.RequireAdmin(r.Context()); err != nil {
			return nil, err
		}
		enabled, err := s.OpenRegistration(r.Context())
		return openRegistration{&enabled}, err
	})
	router.Handle("PUT /api/sys/config/open-registration", func(w http.ResponseWriter, r *http.Request) (any, error) {
		body, err := api.Bind[openRegistration](w, r)
		if err != nil {
			return nil, err
		}
		if err := admin.RequireAdmin(r.Context()); err != nil {
			return nil, err
		}
		value := "false"
		if *body.Enabled {
			value = "true"
		}
		return true, s.Set(r.Context(), openRegistrationKey, value)
	})
}
