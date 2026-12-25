// Package auth 管理登录会话。会话存在数据库里，重启后仍然有效。
package auth

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

// CookieName 与 Java 版相同，请求头也可以用同名字段携带令牌。
const CookieName = "Authorization"

const lifetime = 30 * 24 * time.Hour

// Sessions 创建、校验和注销会话。
type Sessions struct{ db *database.DB }

func NewSessions(db *database.DB) *Sessions { return &Sessions{db} }

func hash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func tokenOf(r *http.Request) string {
	if token := r.Header.Get(CookieName); token != "" {
		return token
	}
	if cookie, err := r.Cookie(CookieName); err == nil {
		return cookie.Value
	}
	return ""
}

// Create 为用户创建会话并写入 Cookie，返回令牌。
func (s *Sessions) Create(ctx context.Context, w http.ResponseWriter, userID types.ID) (string, error) {
	random, err := uuid.NewRandom()
	if err != nil {
		return "", err
	}
	token, now := random.String(), types.Now()
	if _, err := s.db.ExecContext(ctx, "INSERT INTO user_session (token_hash, user_id, create_time, expire_time) VALUES (?, ?, ?, ?)",
		hash(token), userID, now, types.Time{Time: now.Add(lifetime)}); err != nil {
		return "", err
	}
	setCookie(w, token, int(lifetime.Seconds()))
	return token, nil
}

func setCookie(w http.ResponseWriter, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: CookieName, Value: token, Path: "/", MaxAge: maxAge,
		HttpOnly: true, SameSite: http.SameSiteLaxMode})
}

// Authenticate 实现 api.Authenticator。
func (s *Sessions) Authenticate(r *http.Request) (types.ID, error) {
	token := tokenOf(r)
	if token == "" {
		return 0, api.ErrNotLogin
	}
	var userID types.ID
	err := s.db.GetContext(r.Context(), &userID, "SELECT user_id FROM user_session WHERE token_hash = ? AND expire_time > ?", hash(token), types.Now())
	if errors.Is(err, sql.ErrNoRows) {
		return 0, api.ErrNotLogin
	}
	return userID, err
}

// Logout 注销当前会话。
func (s *Sessions) Logout(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.db.ExecContext(r.Context(), "DELETE FROM user_session WHERE token_hash = ?", hash(tokenOf(r))); err != nil {
		return err
	}
	setCookie(w, "", -1)
	return nil
}

// Kickout 注销用户的所有会话。
func (s *Sessions) Kickout(ctx context.Context, q database.Querier, userID types.ID) error {
	_, err := q.ExecContext(ctx, "DELETE FROM user_session WHERE user_id = ?", userID)
	return err
}

// RunCleanup 定期删除过期会话，直到 ctx 结束。
func (s *Sessions) RunCleanup(ctx context.Context) {
	ticker := time.NewTicker(6 * time.Hour)
	defer ticker.Stop()
	for {
		if _, err := s.db.ExecContext(ctx, "DELETE FROM user_session WHERE expire_time <= ?", types.Now()); err != nil && ctx.Err() == nil {
			slog.Warn("清理过期会话失败", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
