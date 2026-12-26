package app_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/Marsdlc/mars-printer-hub/server/internal/config"
	"github.com/Marsdlc/mars-printer-hub/server/internal/testdb"
)

// API Key 页面有指向接口文档的链接，不登录也能打开。
func TestOpenAPIDocument(t *testing.T) {
	testdb.Each(t, func(t *testing.T, c config.Config) {
		response, err := http.Get(start(t, c).URL + "/api/v3/api-docs/default")
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		var document struct{ Paths map[string]any }
		if err := json.NewDecoder(response.Body).Decode(&document); err != nil || document.Paths["/api/open/ping"] == nil {
			t.Fatalf("接口文档不对：%d %v", response.StatusCode, err)
		}
	})
}
