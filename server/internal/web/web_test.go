package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPagesAndFiles(t *testing.T) {
	parent := t.TempDir()
	directory := filepath.Join(parent, "web")
	for name, content := range map[string]string{"web/index.html": "INDEX", "web/assets/app.js": "SCRIPT", "secret.txt": "SECRET"} {
		file := filepath.Join(parent, name)
		os.MkdirAll(filepath.Dir(file), 0o755)
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	handler := Handler(directory)
	for target, want := range map[string]string{
		"/": "INDEX", "/index.html": "INDEX", "/setup": "INDEX", "/setup/": "INDEX", "/user/login": "INDEX", "/record/manage": "INDEX",
		"/spool/detail/12": "INDEX", "/order/detail/3/": "INDEX", "/spool/summary": "INDEX", "/system/config": "INDEX",
		"/assets/app.js": "SCRIPT",
		"/assets":        "", "/assets/": "", "/assets/missing.js": "", "/user/other": "", "/spool/detail/a.png": "",
		"/../secret.txt": "", "/%2e%2e/secret.txt": "", "/..%2fsecret.txt": "",
	} {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, target, nil))
		body := recorder.Body.String()
		if want == "" && (recorder.Code != http.StatusNotFound || strings.Contains(body, "SECRET")) {
			t.Errorf("%s 应为 404，实际 %d %q", target, recorder.Code, body)
		}
		if want != "" && (recorder.Code != http.StatusOK || body != want) {
			t.Errorf("%s 应为 %s，实际 %d %q", target, want, recorder.Code, body)
		}
	}
}
