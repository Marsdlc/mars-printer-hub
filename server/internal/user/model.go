package user

import (
	"database/sql/driver"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

// Region 是拓竹云区域。接口使用 CHINA / OTHER，数据库存 China / Other。
type Region string

const (
	China Region = "CHINA"
	Other Region = "OTHER"
)

func (r *Region) UnmarshalText(text []byte) error {
	switch value := Region(text); value {
	case China, Other:
		*r = value
		return nil
	}
	return errors.New("未知的拓竹云区域")
}

func (r Region) Value() (driver.Value, error) {
	if r == Other {
		return "Other", nil
	}
	return "China", nil
}

// Scan 把无法识别的值当作中国大陆，与 Java 版一致。
func (r *Region) Scan(source any) error {
	*r = China
	if data, ok := source.([]byte); ok {
		source = string(data)
	}
	if text, ok := source.(string); ok && strings.EqualFold(text, "Other") {
		*r = Other
	}
	return nil
}

// User 是用户表的一行。
type User struct {
	ID                   types.ID    `db:"id"`
	Username             string      `db:"username"`
	Password             string      `db:"password"`
	Nickname             *string     `db:"nickname"`
	Avatar               *string     `db:"avatar"`
	Email                *string     `db:"email"`
	Phone                *string     `db:"phone"`
	Role                 *string     `db:"role"`
	BambuUsername        *string     `db:"bambu_username"`
	BambuUserID          *string     `db:"bambu_user_id"`
	BambuToken           *string     `db:"bambu_token"`
	BambuTokenExpireTime *types.Time `db:"bambu_token_expire_time"`
	BambuRegion          Region      `db:"bambu_region"`
	CreateTime           types.Time  `db:"create_time"`
	LastLoginTime        *types.Time `db:"last_login_time"`
	IsBanned             *int        `db:"is_banned"`
	BanReason            *string     `db:"ban_reason"`
	BanTime              *types.Time `db:"ban_time"`
}

const columns = `id, username, password, nickname, avatar, email, phone, role, bambu_username, bambu_user_id, bambu_token,
	bambu_token_expire_time, bambu_region, create_time, last_login_time, is_banned, ban_reason, ban_time`

// Admin 判断是否为管理员。
func (u *User) Admin() bool { return u.Role != nil && *u.Role == "admin" }

// Banned 判断是否被封禁。
func (u *User) Banned() bool { return u.IsBanned != nil && *u.IsBanned == 1 }

// String 避免密码和拓竹令牌随日志输出。
func (u User) String() string { return fmt.Sprintf("User(%d)", u.ID) }

// GoString 与 String 相同，覆盖 %#v。
func (u User) GoString() string { return u.String() }

type view struct {
	ID                   types.ID    `json:"id"`
	Username             string      `json:"username"`
	Nickname             *string     `json:"nickname"`
	Avatar               *string     `json:"avatar"`
	Email                *string     `json:"email"`
	Phone                *string     `json:"phone"`
	Role                 *string     `json:"role"`
	CreateTime           types.Time  `json:"createTime"`
	BambuUsername        *string     `json:"bambuUsername"`
	BambuRegion          Region      `json:"bambuRegion"`
	BambuTokenExpireTime *types.Time `json:"bambuTokenExpireTime"`
	LastLoginTime        *types.Time `json:"lastLoginTime"`
	IsBanned             bool        `json:"isBanned"`
	BanReason            *string     `json:"banReason"`
	BanTime              *types.Time `json:"banTime"`
	IsIntranet           bool        `json:"isIntranet"`
}

type listItem struct {
	ID            types.ID    `json:"id"`
	Username      string      `json:"username"`
	Nickname      *string     `json:"nickname"`
	CreateTime    types.Time  `json:"createTime"`
	LastLoginTime *types.Time `json:"lastLoginTime"`
	IsBanned      bool        `json:"isBanned"`
	BanTime       *types.Time `json:"banTime"`
	BanReason     *string     `json:"banReason"`
}

type registerRequest struct {
	Username    *string `json:"username"`
	Password    *string `json:"password"`
	Nickname    *string `json:"nickname"`
	BambuRegion Region  `json:"bambuRegion"`
}

func (d *registerRequest) Validate() error {
	return api.Check(
		api.NotBlank(d.Username, "用户名不能为空"),
		api.Length(d.Username, 4, 16, "用户名长度必须在4-16位之间"),
		api.NotBlank(d.Password, "密码不能为空"),
		api.Length(d.Password, 8, 16, "密码长度必须在8-16位之间"),
	)
}

type loginRequest struct {
	Username *string `json:"username"`
	Password *string `json:"password"`
}

func (d *loginRequest) Validate() error {
	return api.Check(api.NotBlank(d.Username, "用户名不能为空"), api.NotBlank(d.Password, "密码不能为空"))
}

type regionRequest struct {
	BambuRegion *Region `json:"bambuRegion"`
}

func (d *regionRequest) Validate() error {
	return api.NotNil(d.BambuRegion, "拓竹区域不能为空")
}

type updateRequest struct {
	Nickname *string `json:"nickname"`
	Email    *string `json:"email"`
	Phone    *string `json:"phone"`
	Avatar   *string `json:"avatar"`
}

var phonePattern = regexp.MustCompile(`^$|^1[3-9]\d{9}$`)

func (d *updateRequest) Validate() error {
	return api.Check(api.Email(d.Email, "邮箱格式不正确"), api.Match(d.Phone, phonePattern, "手机号格式不正确"))
}

func checkNewPassword(password, confirm *string) error {
	err := api.Check(
		api.NotBlank(password, "新密码不能为空"),
		api.Length(password, 8, 16, "新密码长度必须在8-16位之间"),
		api.NotBlank(confirm, "确认密码不能为空"),
	)
	if err == nil && *password != *confirm {
		return api.Fail(api.CodeParams, "两次输入的密码不一致")
	}
	return err
}

type changePasswordRequest struct {
	OldPassword     *string `json:"oldPassword"`
	NewPassword     *string `json:"newPassword"`
	ConfirmPassword *string `json:"confirmPassword"`
}

func (d *changePasswordRequest) Validate() error {
	return api.Check(api.NotBlank(d.OldPassword, "旧密码不能为空"), checkNewPassword(d.NewPassword, d.ConfirmPassword))
}

type resetPasswordRequest struct {
	UserID          *types.ID `json:"userId"`
	NewPassword     *string   `json:"newPassword"`
	ConfirmPassword *string   `json:"confirmPassword"`
}

func (d *resetPasswordRequest) Validate() error {
	return api.Check(api.NotNil(d.UserID, "用户ID不能为空"), checkNewPassword(d.NewPassword, d.ConfirmPassword))
}

type banRequest struct {
	UserID *types.ID `json:"userId"`
	Reason *string   `json:"reason"`
}

func (d *banRequest) Validate() error {
	return api.Check(api.NotNil(d.UserID, "用户ID不能为空"), api.Length(d.Reason, 0, 255, "封禁原因长度不能超过255"))
}
