// Package user 提供登录、注册、个人资料和用户管理。
package user

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/jmoiron/sqlx"
	"golang.org/x/crypto/bcrypt"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/auth"
	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

// RegistrationPolicy 决定是否允许自由注册。
type RegistrationPolicy interface {
	OpenRegistration(ctx context.Context) (bool, error)
}

// Service 是用户相关的业务。
type Service struct {
	db       *database.DB
	sessions *auth.Sessions
	policy   RegistrationPolicy
	intranet bool
	// setup 防止两个请求同时创建管理员
	setup sync.Mutex

	// OnRegionChanged 在用户切换拓竹云区域后调用，可以为空。
	OnRegionChanged func(ctx context.Context, userID types.ID, region Region)
}

func NewService(db *database.DB, sessions *auth.Sessions, policy RegistrationPolicy, intranet bool) *Service {
	return &Service{db: db, sessions: sessions, policy: policy, intranet: intranet}
}

// Find 按 ID 查询，不存在时返回 nil。
func (s *Service) Find(ctx context.Context, id types.ID) (*User, error) {
	return s.findOne(ctx, "id = ?", id)
}

func (s *Service) findOne(ctx context.Context, condition string, args ...any) (*User, error) {
	var user User
	err := s.db.GetContext(ctx, &user, "SELECT "+columns+" FROM user WHERE is_delete = 0 AND "+condition, args...)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &user, nil
}

// WithBambu 返回 30 天内登录过、并且拓竹令牌仍有效的用户，后台任务只为这些用户连接打印机。
func (s *Service) WithBambu(ctx context.Context) ([]*User, error) {
	var users []*User
	now := types.Now()
	err := s.db.SelectContext(ctx, &users, "SELECT "+columns+` FROM user WHERE is_delete = 0 AND bambu_token IS NOT NULL AND bambu_token <> ''
		AND bambu_username IS NOT NULL AND bambu_username <> '' AND last_login_time >= ? AND bambu_token_expire_time >= ? ORDER BY id`,
		types.Time{Time: now.AddDate(0, 0, -30)}, now)
	return users, err
}

// SaveBambu 保存拓竹账号，uid 为空表示没有查到。
func (s *Service) SaveBambu(ctx context.Context, id types.ID, account, uid, token string, expires time.Time) (*User, error) {
	var bambuID *string
	if uid != "" {
		bambuID = &uid
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE user SET bambu_username = ?, bambu_user_id = ?, bambu_token = ?, bambu_token_expire_time = ? WHERE id = ?`,
		account, bambuID, token, types.Time{Time: expires}, id); err != nil {
		return nil, err
	}
	return s.Find(ctx, id)
}

// ClearBambu 清除拓竹账号。
func (s *Service) ClearBambu(ctx context.Context, id types.ID) error {
	_, err := s.db.ExecContext(ctx, `UPDATE user SET bambu_username = NULL, bambu_user_id = NULL, bambu_token = NULL, bambu_token_expire_time = NULL
		WHERE id = ?`, id)
	return err
}

// Current 返回当前登录用户。
func (s *Service) Current(ctx context.Context) (*User, error) {
	id := api.UserID(ctx)
	user, err := s.Find(ctx, id)
	switch {
	case err != nil:
		return nil, err
	case user == nil:
		return nil, api.Fail(api.CodeNotLogin, "用户不存在")
	case user.Banned():
		if err := s.sessions.Kickout(ctx, s.db, id); err != nil {
			return nil, err
		}
		return nil, api.Fail(api.CodeForbidden, "账号已被封禁")
	}
	return user, nil
}

// RequireAdmin 要求当前用户是管理员。
func (s *Service) RequireAdmin(ctx context.Context) error {
	user, err := s.Current(ctx)
	if err == nil && !user.Admin() {
		return api.Fail(api.CodeNoAuth, "仅管理员可操作")
	}
	return err
}

// RequireAdminIntranet 要求是自部署模式下的管理员。
func (s *Service) RequireAdminIntranet(ctx context.Context) error {
	if !s.intranet {
		return api.Fail(api.CodeForbidden, "该功能仅内网部署可用")
	}
	return s.RequireAdmin(ctx)
}

func (s *Service) count(ctx context.Context) (count int, err error) {
	err = s.db.GetContext(ctx, &count, "SELECT COUNT(*) FROM user WHERE is_delete = 0")
	return count, err
}

func (s *Service) initialized(ctx context.Context) (bool, error) {
	if !s.intranet {
		return true, nil
	}
	count, err := s.count(ctx)
	return count > 0, err
}

func hashPassword(password string) (string, error) {
	hashed, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(hashed), err
}

func passwordMatches(user *User, password string) bool {
	return bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(password)) == nil
}

func (s *Service) create(ctx context.Context, d registerRequest, role string) (*User, error) {
	password, err := hashPassword(*d.Password)
	if err != nil {
		return nil, err
	}
	nickname := d.Nickname
	if nickname == nil {
		nickname = d.Username
	}
	result, err := s.db.ExecContext(ctx, "INSERT INTO user (username, password, nickname, role, bambu_region) VALUES (?, ?, ?, ?, ?)",
		*d.Username, password, nickname, role, d.BambuRegion)
	if database.IsDuplicate(err) {
		return nil, api.Fail(api.CodeParams, "用户名已存在")
	}
	if err != nil {
		return nil, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return nil, err
	}
	return s.Find(ctx, types.ID(id))
}

func (s *Service) register(ctx context.Context, d registerRequest) (*User, error) {
	open, err := s.policy.OpenRegistration(ctx)
	if err != nil {
		return nil, err
	}
	if !open {
		return nil, api.Fail(api.CodeForbidden, "当前未开放注册，请联系管理员")
	}
	return s.create(ctx, d, "user")
}

func (s *Service) setupAdmin(ctx context.Context, w http.ResponseWriter, d registerRequest) (string, error) {
	if !s.intranet {
		return "", api.Fail(api.CodeForbidden, "当前部署模式不支持此操作")
	}
	s.setup.Lock()
	defer s.setup.Unlock()
	count, err := s.count(ctx)
	if err != nil {
		return "", err
	}
	if count > 0 {
		return "", api.Fail(api.CodeForbidden, "系统已初始化，无法重复创建管理员")
	}
	user, err := s.create(ctx, d, "admin")
	if err != nil {
		return "", err
	}
	return s.Login(ctx, w, user)
}

func (s *Service) loginByPassword(ctx context.Context, w http.ResponseWriter, d loginRequest) (string, error) {
	user, err := s.findOne(ctx, "username = ?", *d.Username)
	switch {
	case err != nil:
		return "", err
	case user == nil:
		return "", api.Fail(api.CodeParams, "用户不存在")
	case !passwordMatches(user, *d.Password):
		return "", api.Fail(api.CodeParams, "密码错误")
	}
	return s.Login(ctx, w, user)
}

// Login 为已验证身份的用户创建会话，Passkey 登录也使用它。
func (s *Service) Login(ctx context.Context, w http.ResponseWriter, user *User) (string, error) {
	if user.Banned() {
		return "", api.Fail(api.CodeForbidden, "账号已被封禁，无法登录")
	}
	token, err := s.sessions.Create(ctx, w, user.ID)
	if err != nil {
		return "", err
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE user SET last_login_time = ? WHERE id = ?", types.Now(), user.ID); err != nil {
		slog.Warn("更新最后登录时间失败", "userId", user.ID, "error", err)
	}
	return token, nil
}

func (s *Service) update(ctx context.Context, d updateRequest) (*User, error) {
	optional := func(value *string) *string {
		if api.Blank(value) {
			return nil
		}
		return value
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE user SET nickname = ?, avatar = ?, email = ?, phone = ? WHERE id = ? AND is_delete = 0",
		optional(d.Nickname), optional(d.Avatar), optional(d.Email), optional(d.Phone), api.UserID(ctx)); err != nil {
		return nil, err
	}
	return s.Current(ctx)
}

func (s *Service) updateRegion(ctx context.Context, region Region) error {
	user, err := s.Current(ctx)
	if err != nil || user.BambuRegion == region {
		return err
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE user SET bambu_region = ? WHERE id = ?", region, user.ID); err != nil {
		return err
	}
	if s.OnRegionChanged != nil {
		s.OnRegionChanged(ctx, user.ID, region)
	}
	return nil
}

func (s *Service) changePassword(ctx context.Context, d changePasswordRequest) error {
	user, err := s.Current(ctx)
	if err != nil {
		return err
	}
	if !passwordMatches(user, *d.OldPassword) {
		return api.Fail(api.CodeParams, "旧密码错误")
	}
	password, err := hashPassword(*d.NewPassword)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, "UPDATE user SET password = ? WHERE id = ?", password, user.ID)
	return err
}

func (s *Service) list(ctx context.Context) ([]listItem, error) {
	var users []User
	if err := s.db.SelectContext(ctx, &users, "SELECT "+columns+" FROM user WHERE is_delete = 0 ORDER BY id"); err != nil {
		return nil, err
	}
	items := make([]listItem, len(users))
	for i, u := range users {
		items[i] = listItem{u.ID, u.Username, u.Nickname, u.CreateTime, u.LastLoginTime, u.Banned(), u.BanTime, u.BanReason}
	}
	return items, nil
}

// target 查询管理操作的目标用户。
func (s *Service) target(ctx context.Context, id types.ID) (*User, error) {
	user, err := s.Find(ctx, id)
	if err == nil && user == nil {
		return nil, api.Fail(api.CodeParams, "用户不存在")
	}
	return user, err
}

func (s *Service) resetPassword(ctx context.Context, d resetPasswordRequest) error {
	user, err := s.target(ctx, *d.UserID)
	if err != nil {
		return err
	}
	password, err := hashPassword(*d.NewPassword)
	if err != nil {
		return err
	}
	return s.updateAndKickout(ctx, user.ID, "UPDATE user SET password = ? WHERE id = ?", password, user.ID)
}

func (s *Service) ban(ctx context.Context, d banRequest) error {
	user, err := s.target(ctx, *d.UserID)
	switch {
	case err != nil:
		return err
	case user.Admin():
		return api.Fail(api.CodeForbidden, "管理员账号不允许封禁")
	case user.ID == api.UserID(ctx):
		return api.Fail(api.CodeForbidden, "不能封禁自己")
	}
	return s.updateAndKickout(ctx, user.ID, "UPDATE user SET is_banned = 1, ban_reason = ?, ban_time = ? WHERE id = ?",
		d.Reason, types.Now(), user.ID)
}

// updateAndKickout 修改用户并强制下线，两步一起成功或失败。
func (s *Service) updateAndKickout(ctx context.Context, id types.ID, query string, args ...any) error {
	return s.db.InTx(ctx, func(tx *sqlx.Tx) error {
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			return err
		}
		return s.sessions.Kickout(ctx, tx, id)
	})
}

func (s *Service) unban(ctx context.Context, id types.ID) error {
	user, err := s.target(ctx, id)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, "UPDATE user SET is_banned = 0, ban_reason = NULL, ban_time = NULL WHERE id = ?", user.ID)
	return err
}

func (s *Service) view(u *User) view {
	return view{u.ID, u.Username, u.Nickname, u.Avatar, u.Email, u.Phone, u.Role, u.CreateTime, u.BambuUsername, u.BambuRegion,
		u.BambuTokenExpireTime, u.LastLoginTime, u.Banned(), u.BanReason, u.BanTime, s.intranet}
}
