package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"runtime/debug"
	"slices"
	"strings"

	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

// Handler 返回的数据会包装成 {"code":0,"data":...,"message":"ok"}。
// 返回 Raw 表示响应已自行写出，例如文件下载和 SSE。
type Handler func(w http.ResponseWriter, r *http.Request) (any, error)

// Raw 表示处理函数已经写完响应。
var Raw = new(struct{ _ byte })

// WithMessage 用于需要在页面上显示说明的成功响应。
type WithMessage struct {
	Data    any
	Message string
}

// Authenticator 从请求中识别登录用户。未登录时返回 ErrNotLogin。
type Authenticator interface {
	Authenticate(r *http.Request) (types.ID, error)
}

// Router 注册接口。所有接口默认要求登录，公开接口必须明确使用 Public。
type Router struct {
	mux         *http.ServeMux
	auth        Authenticator
	corsOrigins []string
}

// NewRouter 创建路由。pages 处理 /api 以外的页面和静态文件。
func NewRouter(auth Authenticator, corsOrigins []string, pages http.Handler) *Router {
	router := &Router{http.NewServeMux(), auth, corsOrigins}
	router.mux.HandleFunc("/api/", router.unknown)
	router.mux.Handle("/", pages)
	return router
}

type userIDKey struct{}

// UserID 返回当前登录用户，只能在需要登录的接口中使用。
func UserID(ctx context.Context) types.ID {
	id, ok := ctx.Value(userIDKey{}).(types.ID)
	if !ok {
		panic("公开接口中没有登录用户")
	}
	return id
}

// Handle 注册需要登录的接口，pattern 例如 "GET /api/user/current"。
func (router *Router) Handle(pattern string, handler Handler) {
	router.Public(pattern, func(w http.ResponseWriter, r *http.Request) (any, error) {
		id, err := router.auth.Authenticate(r)
		if err != nil {
			return nil, err
		}
		return handler(w, r.WithContext(context.WithValue(r.Context(), userIDKey{}, id)))
	})
}

// Public 注册不需要登录的接口。
func (router *Router) Public(pattern string, handler Handler) {
	if _, path, ok := strings.Cut(pattern, " "); !ok || !strings.HasPrefix(path, "/api/") {
		panic("接口必须写明方法，并以 /api/ 开头：" + pattern)
	}
	router.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		data, err := handler(w, r)
		switch {
		case err != nil:
			writeError(w, r, err)
		case data != Raw:
			if custom, ok := data.(WithMessage); ok {
				writeJSON(w, http.StatusOK, envelope{0, custom.Data, custom.Message})
				return
			}
			writeJSON(w, http.StatusOK, envelope{0, data, "ok"})
		}
	})
}

var methods = []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch}

// unknown 处理没有匹配到的 /api 路径：方法不对返回 405，未登录返回 401，其余返回 404。
func (router *Router) unknown(w http.ResponseWriter, r *http.Request) {
	for _, method := range methods {
		probe := *r
		probe.Method = method
		if _, pattern := router.mux.Handler(&probe); pattern != "/api/" {
			writeError(w, r, StatusError(http.StatusMethodNotAllowed))
			return
		}
	}
	if _, err := router.auth.Authenticate(r); err != nil {
		writeError(w, r, err)
		return
	}
	writeError(w, r, StatusError(http.StatusNotFound))
}

func (router *Router) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	defer func() {
		if cause := recover(); cause != nil {
			if cause == http.ErrAbortHandler {
				panic(cause)
			}
			slog.Error("处理请求时发生 panic", "method", r.Method, "path", r.URL.Path, "error", cause, "stack", string(debug.Stack()))
			writeError(w, r, errSystem)
		}
	}()
	if strings.HasPrefix(r.URL.Path, "/api/") && router.cors(w, r) {
		return
	}
	router.mux.ServeHTTP(w, r)
}

// cors 为明确配置的前端来源添加跨域响应头，返回 true 表示预检请求已处理。
func (router *Router) cors(w http.ResponseWriter, r *http.Request) bool {
	if len(router.corsOrigins) == 0 {
		return false
	}
	w.Header().Add("Vary", "Origin")
	origin := r.Header.Get("Origin")
	preflight := r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != ""
	if origin == "" || !slices.Contains(router.corsOrigins, origin) {
		return false
	}
	w.Header().Set("Access-Control-Allow-Origin", origin)
	w.Header().Set("Access-Control-Allow-Credentials", "true")
	if !preflight {
		return false
	}
	w.Header().Set("Access-Control-Allow-Methods", r.Header.Get("Access-Control-Request-Method"))
	if headers := r.Header.Get("Access-Control-Request-Headers"); headers != "" {
		w.Header().Set("Access-Control-Allow-Headers", headers)
	}
	w.Header().Set("Access-Control-Max-Age", "3600")
	w.WriteHeader(http.StatusOK)
	return true
}

type envelope struct {
	Code    int    `json:"code"`
	Data    any    `json:"data"`
	Message string `json:"message"`
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	data, err := json.Marshal(value)
	if err != nil {
		slog.Error("生成响应失败", "error", err)
		status, data = http.StatusOK, []byte(`{"code":50000,"data":null,"message":"系统错误"}`)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	w.Write(data)
}

func writeError(w http.ResponseWriter, r *http.Request, err error) {
	var status StatusError
	if errors.As(err, &status) {
		writeJSON(w, int(status), struct {
			Timestamp types.Time `json:"timestamp"`
			Status    int        `json:"status"`
			Error     string     `json:"error"`
			Path      string     `json:"path"`
		}{types.Now(), int(status), status.Error(), r.URL.Path})
		return
	}
	var business *Error
	if !errors.As(err, &business) {
		if r.Context().Err() != nil {
			return // 客户端已断开
		}
		slog.Error("请求处理失败", "method", r.Method, "path", r.URL.Path, "error", err)
		business = errSystem
	}
	code := business.Status
	if code == 0 {
		code = http.StatusOK
	}
	if code == http.StatusUnauthorized && strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
		w.WriteHeader(code) // EventSource 只看状态码
		return
	}
	writeJSON(w, code, envelope{business.Code, nil, business.Message})
}
