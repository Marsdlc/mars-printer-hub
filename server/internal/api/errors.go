// Package api 处理 HTTP 路由、登录校验、参数校验和统一的响应格式。
package api

import "net/http"

// Error 是返回给前端的业务错误。默认 HTTP 状态是 200，由 code 区分结果，与 Java 版一致。
type Error struct {
	Code    int
	Message string
	// Status 为 0 时使用 200。
	Status int
}

func (e *Error) Error() string { return e.Message }

// 错误码与 Java 版 ErrorCode 相同。
const (
	CodeParams         = 40000
	CodeNotLogin       = 40100
	CodeNoAuth         = 40101
	CodeForbidden      = 40300
	CodeNotFound       = 40400
	CodeTooMany        = 42900
	CodeSystem         = 50000
	CodeOperation      = 50001
	CodeDeviceProtocol = 50100
)

// Fail 创建业务错误。
func Fail(code int, message string) error { return &Error{Code: code, Message: message} }

var (
	// ErrNotLogin 由登录校验返回，HTTP 状态是 401。
	ErrNotLogin = &Error{Code: CodeNotLogin, Message: "未登录", Status: http.StatusUnauthorized}
	// ErrTooMany 用于限流，HTTP 状态是 429。
	ErrTooMany = &Error{Code: CodeTooMany, Message: "操作过于频繁，请稍后再试", Status: http.StatusTooManyRequests}
	// errSystem 隐藏内部错误的细节，真实原因只写日志。
	errSystem = &Error{Code: CodeSystem, Message: "系统错误"}
)

// StatusError 直接以 HTTP 状态返回，正文与 Spring Boot 的默认错误格式相同。
type StatusError int

func (e StatusError) Error() string { return http.StatusText(int(e)) }
