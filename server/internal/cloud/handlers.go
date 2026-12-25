package cloud

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/ratelimit"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
	"github.com/Marsdlc/mars-printer-hub/server/internal/user"
)

// Service 提供拓竹账号相关的接口。
type Service struct {
	*Client
	users *user.Service
	// removePrinters 断开并删除用户的所有打印机，解绑拓竹账号时使用。
	removePrinters func(ctx context.Context, userID types.ID) error

	logins, codes *ratelimit.Limiter[types.ID]
}

func NewService(client *Client, users *user.Service, removePrinters func(ctx context.Context, userID types.ID) error) *Service {
	return &Service{client, users, removePrinters,
		ratelimit.New[types.ID](ratelimit.Rule{Limit: 5, Period: 10 * time.Minute}),
		ratelimit.New[types.ID](ratelimit.Rule{Limit: 1, Period: time.Minute}, ratelimit.Rule{Limit: 5, Period: time.Hour})}
}

const defaultTokenLifetime = 30 * 24 * time.Hour

// Register 注册接口。
func (s *Service) Register(router *api.Router) {
	router.Handle("POST /api/bambu/login", s.limited(s.logins, s.passwordLogin))
	router.Handle("POST /api/bambu/login-with-code", s.limited(s.logins, s.codeLogin))
	router.Handle("POST /api/bambu/send-sms-code", s.limited(s.codes, s.requestCode))
	router.Handle("GET /api/bambu/auth/status", s.withUser(func(_ *http.Request, u *user.User) (any, error) {
		return map[string]any{"loggedIn": Authenticated(u), "username": text(u.BambuUsername), "userId": text(u.BambuUserID)}, nil
	}))
	router.Handle("GET /api/bambu/uid", s.withUser(func(r *http.Request, u *user.User) (any, error) {
		uid := ""
		if hasToken(u) {
			var err error
			if uid, err = s.uid(r.Context(), u.BambuRegion, *u.BambuToken); err != nil {
				logFailure("查询拓竹用户 ID", err)
			}
		}
		return map[string]string{"uid": uid}, nil
	}))
	router.Handle("POST /api/bambu/unbind", s.withUser(func(r *http.Request, u *user.User) (any, error) {
		if err := s.Unbind(r.Context(), u.ID); err != nil {
			return nil, err
		}
		return map[string]any{"success": true, "message": "解绑成功"}, nil
	}))

	router.Handle("GET /api/bambu/devices/list", s.listing(func(*Device) bool { return true }))
	router.Handle("GET /api/bambu/devices/online", s.listing(func(d *Device) bool { return d.Online.V }))
	router.Handle("GET /api/bambu/devices/printing", s.listing(func(d *Device) bool {
		return strings.EqualFold(d.PrintStatus.V, "RUNNING") || d.PrintStatus.V == "正在打印"
	}))
	router.Handle("GET /api/bambu/devices/{deviceId}", s.withUser(func(r *http.Request, u *user.User) (any, error) {
		device, err := s.device(r.Context(), u, r.PathValue("deviceId"))
		if err == nil && device == nil {
			err = api.Fail(api.CodeSystem, "设备不存在")
		}
		return device, err
	}))
	router.Handle("GET /api/bambu/devices/{deviceId}/access-code", s.withUser(func(r *http.Request, u *user.User) (any, error) {
		device, err := s.device(r.Context(), u, r.PathValue("deviceId"))
		switch {
		case err != nil:
			return nil, errCloud
		case device == nil || !device.AccessCode.OK:
			return nil, api.Fail(api.CodeSystem, "设备不存在或访问码为空")
		}
		return map[string]string{"deviceId": device.ID.V, "accessCode": device.AccessCode.V, "message": "获取访问码成功"}, nil
	}))

	router.Handle("GET /api/bambu/tasks", s.withUser(s.listTasks))
	router.Handle("GET /api/bambu/tasks/latest/{deviceId}", s.withUser(func(r *http.Request, u *user.User) (any, error) {
		task, err := s.LatestTask(r.Context(), u, r.PathValue("deviceId"), time.Time{})
		if err != nil {
			logFailure("查询最新任务", err)
			return nil, errCloud
		}
		return task, nil
	}))
}

var errCloud = api.Fail(api.CodeSystem, "系统内部异常")

func text(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func logFailure(action string, err error) {
	slog.Error(action+"失败", "error", Reason(err))
}

// Reason 去掉错误中的请求地址，其中可能包含账号或临时签名。
func Reason(err error) error {
	var failure *url.Error
	if errors.As(err, &failure) {
		return failure.Err
	}
	return err
}

func (s *Service) withUser(handler func(r *http.Request, u *user.User) (any, error)) api.Handler {
	return func(_ http.ResponseWriter, r *http.Request) (any, error) {
		u, err := s.users.Current(r.Context())
		if err != nil {
			return nil, err
		}
		return handler(r, u)
	}
}

func (s *Service) limited(limiter *ratelimit.Limiter[types.ID], handler api.Handler) api.Handler {
	return func(w http.ResponseWriter, r *http.Request) (any, error) {
		if !limiter.Allow(api.UserID(r.Context())) {
			return nil, api.ErrTooMany
		}
		return handler(w, r)
	}
}

// Authenticated 判断用户的拓竹令牌是否有效。
func Authenticated(u *user.User) bool {
	return u != nil && hasToken(u) && u.BambuTokenExpireTime != nil && u.BambuTokenExpireTime.After(time.Now())
}

type passwordRequest struct {
	Email    *string `json:"email"`
	Password *string `json:"password"`
}

func (d *passwordRequest) Validate() error {
	return api.Check(api.NotBlank(d.Email, "邮箱和密码不能为空"), api.NotBlank(d.Password, "邮箱和密码不能为空"))
}

func (s *Service) passwordLogin(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := api.Bind[passwordRequest](w, r)
	if err != nil {
		return nil, err
	}
	u, err := s.login(r.Context(), *body.Email, map[string]string{"account": *body.Email, "password": *body.Password}, "登录失败", func(message string) string {
		switch {
		case strings.Contains(message, "verification"), strings.Contains(message, "code"):
			return "需要验证码登录"
		case strings.Contains(message, "2fa"), strings.Contains(message, "two-factor"):
			return "需要2FA登录"
		}
		return message
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"success": true, "message": "登录成功", "username": text(u.BambuUsername), "userId": text(u.BambuUserID)}, nil
}

type codeRequest struct {
	Account *string `json:"account"`
	Code    *string `json:"code"`
}

func (d *codeRequest) Validate() error {
	return api.Check(api.NotBlank(d.Account, "账号不能为空"), api.NotBlank(d.Code, "验证码不能为空"))
}

func (s *Service) codeLogin(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := api.Bind[codeRequest](w, r)
	if err != nil {
		return nil, err
	}
	u, err := s.login(r.Context(), *body.Account, map[string]string{"account": *body.Account, "code": *body.Code}, "验证码登录失败", func(message string) string {
		switch {
		case strings.Contains(message, "expired"):
			return "验证码已过期"
		case strings.Contains(message, "incorrect"), strings.Contains(message, "invalid"):
			return "验证码错误"
		}
		return message
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"success": true, "message": "登录成功", "username": text(u.BambuUsername)}, nil
}

// login 登录拓竹云并保存令牌。explain 把拓竹云返回的错误转换成提示。
func (s *Service) login(ctx context.Context, account string, body map[string]string, failed string, explain func(string) string) (*user.User, error) {
	u, err := s.users.Current(ctx)
	if err != nil {
		return nil, err
	}
	response, err := s.Client.login(ctx, u.BambuRegion, body)
	if err != nil {
		logFailure("登录拓竹云", err)
		return nil, api.Fail(api.CodeDeviceProtocol, "认证失败")
	}
	switch token := strings.TrimSpace(response.AccessToken.V); {
	case response.LoginType.Is("verifyCode") && body["password"] != "":
		return nil, api.Fail(api.CodeSystem, "需要验证码登录")
	case strings.TrimSpace(response.Error.V) != "":
		return nil, api.Fail(api.CodeSystem, explain(response.Error.V))
	case token == "":
		return nil, api.Fail(api.CodeSystem, failed)
	}
	uid, err := s.uid(ctx, u.BambuRegion, response.AccessToken.V)
	if err != nil {
		logFailure("查询拓竹用户 ID", err)
	}
	lifetime := time.Duration(response.ExpiresIn.V) * time.Second
	if lifetime <= 0 {
		lifetime = defaultTokenLifetime
	}
	return s.users.SaveBambu(ctx, u.ID, account, uid, response.AccessToken.V, time.Now().Add(lifetime))
}

func (s *Service) requestCode(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := api.Bind[codeRequestAccount](w, r)
	if err != nil {
		return nil, err
	}
	u, err := s.users.Current(r.Context())
	if err != nil {
		return nil, err
	}
	if err := s.sendCode(r.Context(), u.BambuRegion, *body.Account); err != nil {
		logFailure("发送拓竹验证码", err)
		return nil, api.Fail(api.CodeDeviceProtocol, "网络错误")
	}
	return map[string]any{"success": true, "message": "验证码发送成功"}, nil
}

type codeRequestAccount struct {
	Account *string `json:"account"`
}

func (d *codeRequestAccount) Validate() error { return api.NotBlank(d.Account, "账号不能为空") }

// Unbind 解绑拓竹账号，同时删除它的打印机。耗材和使用记录保留。
func (s *Service) Unbind(ctx context.Context, userID types.ID) error {
	if err := s.removePrinters(ctx, userID); err != nil {
		return err
	}
	return s.users.ClearBambu(ctx, userID)
}

// ListDevices 返回用户拓竹账号下的打印机，错误可以直接返回给页面。
func (c *Client) ListDevices(ctx context.Context, u *user.User) ([]*Device, error) {
	if !Authenticated(u) {
		return nil, api.Fail(api.CodeSystem, "用户未登录")
	}
	devices, message, err := c.devices(ctx, u)
	if err != nil {
		logFailure("查询拓竹设备", err)
		return nil, api.Fail(api.CodeDeviceProtocol, "网络错误")
	}
	if message != "" {
		return nil, api.Fail(api.CodeSystem, message)
	}
	found := []*Device{}
	for _, device := range devices {
		if device != nil {
			found = append(found, device)
		}
	}
	return found, nil
}

func (s *Service) device(ctx context.Context, u *user.User, id string) (*Device, error) {
	devices, err := s.ListDevices(ctx, u)
	for _, device := range devices {
		if device.ID.Is(id) {
			return device, nil
		}
	}
	return nil, err
}

func (s *Service) listing(match func(*Device) bool) api.Handler {
	return s.withUser(func(r *http.Request, u *user.User) (any, error) {
		devices, err := s.ListDevices(r.Context(), u)
		if err != nil {
			return nil, err
		}
		matched := []*Device{}
		for _, device := range devices {
			if match(device) {
				matched = append(matched, device)
			}
		}
		return matched, nil
	})
}

func (s *Service) listTasks(r *http.Request, u *user.User) (any, error) {
	received, query := r.URL.Query(), url.Values{}
	for name, fallback := range map[string]string{"offset": "0", "limit": "20", "startTime": "0", "endTime": "0"} {
		value := cmp.Or(received.Get(name), fallback)
		if _, err := strconv.ParseInt(value, 10, 64); err != nil {
			return nil, api.Fail(api.CodeParams, "参数格式不正确")
		}
		query.Set(name, value)
	}
	for _, name := range []string{"statusList", "query"} {
		if value := received.Get(name); strings.TrimSpace(value) != "" {
			query.Set(name, value)
		}
	}
	list, err := s.tasks(r.Context(), u, query)
	if err != nil {
		logFailure("查询拓竹任务", err)
		return nil, errCloud
	}
	return list, nil
}
