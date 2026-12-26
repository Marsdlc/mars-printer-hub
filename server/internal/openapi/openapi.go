// Package openapi 提供接口文档，供 API Key 页面查看和生成前端的 API 客户端。
package openapi

import (
	_ "embed"
	"net/http"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
)

//go:embed openapi.json
var document []byte

// Register 注册接口文档的地址，与 Java 版相同。
func Register(router *api.Router) {
	router.Public("GET /api/v3/api-docs/default", func(w http.ResponseWriter, _ *http.Request) (any, error) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(document)
		return api.Raw, nil
	})
}
