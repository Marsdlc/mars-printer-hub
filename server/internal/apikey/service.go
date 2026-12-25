// Package apikey 管理用户 API Key，并校验开放接口的调用身份。
package apikey

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/bambu"
	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
	"github.com/Marsdlc/mars-printer-hub/server/internal/printer"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

type Service struct {
	db       *database.DB
	printers *printer.Store
	status   func(deviceID string) *bambu.Status
	cover    CoverFunc
	limit    limiter
}

// CoverFunc 返回任务封面，printing 表示正在打印。
type CoverFunc func(ctx context.Context, deviceID string, printing bool) (*string, error)

func NewService(db *database.DB, status func(deviceID string) *bambu.Status, cover CoverFunc) *Service {
	return &Service{db: db, printers: printer.NewStore(db), status: status, cover: cover}
}

type view struct {
	ID           types.ID    `db:"id" json:"id"`
	Name         string      `db:"name" json:"name"`
	Prefix       string      `db:"key_prefix" json:"keyPrefix"`
	Status       int         `db:"status" json:"status"`
	LastUsedTime *types.Time `db:"last_used_time" json:"lastUsedTime"`
	LastUsedIP   *string     `db:"last_used_ip" json:"lastUsedIp"`
	CreateTime   types.Time  `db:"create_time" json:"createTime"`
	UpdateTime   types.Time  `db:"update_time" json:"updateTime"`
}

type issued struct {
	*view
	Key string `json:"apiKey"`
}

// 明文只用于 JSON 响应，格式化整个返回值时不能泄漏密钥。
func (issued) String() string   { return "API Key" }
func (issued) GoString() string { return "API Key" }

type nameRequest struct {
	Name *string `json:"name"`
}

func (d *nameRequest) Validate() error { return api.NotBlank(d.Name, "名称不能为空") }

func digest(key string) string {
	hash := sha256.Sum256([]byte(key))
	return hex.EncodeToString(hash[:])
}

func current(ctx context.Context, q database.Querier) (*view, error) {
	var v view
	err := q.GetContext(ctx, &v, `SELECT id, name, key_prefix, status, last_used_time, last_used_ip, create_time, update_time
 FROM user_api_key WHERE user_id = ?`, api.UserID(ctx))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &v, err
}

// 写入和读回在同一个事务内，避免并发重置时返回其他请求的前缀。
func (s *Service) issue(ctx context.Context, name string, reset bool) (any, error) {
	key := "mph_" + strings.ReplaceAll(uuid.NewString()+uuid.NewString(), "-", "")
	id := api.UserID(ctx)
	var v *view
	err := s.db.InTx(ctx, func(tx *sqlx.Tx) error {
		var err error
		if reset {
			_, err = tx.ExecContext(ctx, "UPDATE user_api_key SET key_prefix = ?, secret_hash = ?, status = 1, update_time = ? WHERE user_id = ?", key[:12], digest(key), types.Now(), id)
		} else {
			_, err = tx.ExecContext(ctx, "INSERT INTO user_api_key (user_id, name, key_prefix, secret_hash, create_user_id) VALUES (?, ?, ?, ?, ?)", id, name, key[:12], digest(key), id)
			if database.IsDuplicate(err) {
				return api.Fail(api.CodeOperation, "当前用户已存在可管理的 API Key")
			}
		}
		if err != nil {
			return err
		}
		v, err = current(ctx, tx)
		if err == nil && v == nil {
			return api.Fail(api.CodeNotFound, "当前用户不存在可重置的 API Key")
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return issued{v, key}, nil
}

func (s *Service) update(ctx context.Context, column string, value any) error {
	result, err := s.db.ExecContext(ctx, "UPDATE user_api_key SET "+column+" = ?, update_time = ? WHERE user_id = ?", value, types.Now(), api.UserID(ctx))
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil || n != 0 {
		return err
	}
	// MySQL 重复启用或禁用时可能没有实际修改。
	v, err := current(ctx, s.db)
	if err == nil && v == nil {
		return api.Fail(api.CodeNotFound, "当前用户不存在可管理的 API Key")
	}
	return err
}

func (s *Service) Register(router *api.Router) {
	const path = "/api/user/api-key/current"
	router.Handle("GET "+path, func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return current(r.Context(), s.db)
	})
	for _, method := range []string{"POST", "PUT"} {
		router.Handle(method+" "+path, func(w http.ResponseWriter, r *http.Request) (any, error) {
			body, err := api.BindRequired[nameRequest](w, r)
			if err != nil {
				return nil, err
			}
			name := strings.TrimSpace(*body.Name)
			if method == "POST" {
				return s.issue(r.Context(), name, false)
			}
			return true, s.update(r.Context(), "name", name)
		})
	}
	for status, action := range []string{"disable", "enable"} {
		router.Handle("PUT "+path+"/"+action, func(_ http.ResponseWriter, r *http.Request) (any, error) {
			return true, s.update(r.Context(), "status", status)
		})
	}
	router.Handle("PUT "+path+"/reset", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return s.issue(r.Context(), "", true)
	})
	s.registerOpen(router)
}
