// Package web 提供前端页面和静态文件。
package web

import (
	"net/http"
	"os"
	"path"
	"regexp"
	"strings"
)

// 前端路由，新增页面时要同步修改。其他不存在的路径返回 404，不能返回首页，
// 否则缺失的脚本和图片会被当成 HTML 加载。
var pages = regexp.MustCompile(`^/(setup|user/(login|register|center|preferences)|(spool|record|order|device)/manage|` +
	`(spool|order)/detail/[^./]+|spool/summary|system/config)?/?$`)

// Handler 从 directory 提供文件。
func Handler(directory string) http.Handler {
	root := os.DirFS(directory)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if pages.MatchString(r.URL.Path) {
			name = "index.html"
		}
		// 不列目录
		if info, err := os.Stat(directory + "/" + name); err != nil || info.IsDir() {
			http.NotFound(w, r)
			return
		}
		http.ServeFileFS(w, withPath(r, "/"), root, name)
	})
}

// withPath 避免 ServeFileFS 把 /index.html 重定向到目录。
func withPath(r *http.Request, value string) *http.Request {
	clone := r.Clone(r.Context())
	clone.URL.Path = value
	return clone
}
