package storage

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
	"github.com/Marsdlc/mars-printer-hub/server/internal/secret"
	"github.com/Marsdlc/mars-printer-hub/server/internal/settings"
	"github.com/Marsdlc/mars-printer-hub/server/internal/testdb"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

type stubAdmin struct{}

func (stubAdmin) RequireAdminIntranet(context.Context) error { return nil }

type stubAuth struct{}

func (stubAuth) Authenticate(*http.Request) (types.ID, error) { return 1, nil }

func strPtr(s string) *string { return &s }
func boolPtr(b bool) *bool    { return &b }

func openBox(t *testing.T) *secret.Box {
	t.Helper()
	box, err := secret.Open(testdb.JavaFixtureKey, "")
	if err != nil {
		t.Fatal(err)
	}
	return box
}

func TestConfigValidationEncryptionAndRestart(t *testing.T) {
	testdb.EachMigrated(t, func(t *testing.T, db *database.DB) {
		store := settings.NewStore(db)
		box := openBox(t)
		svc := NewStore(t.Context(), store, box)

		if svc.Available(t.Context()) {
			t.Fatal("初始不应可用")
		}

		// 保存 COS 配置
		view, err := svc.save(t.Context(), saveRequest{
			Enabled:   boolPtr(true),
			Provider:  strPtr("COS"),
			Bucket:    strPtr("images-1250000000"),
			Region:    strPtr("ap-shanghai"),
			PublicURL: strPtr("https://cdn.example.org/"),
			AccessKey: strPtr("sample-id"),
			SecretKey: strPtr("sample-secret"),
		})
		if err != nil {
			t.Fatal(err)
		}
		if !view.Enabled || !view.CredentialsConfigured || view.PublicURL != "https://cdn.example.org" {
			t.Fatalf("保存结果不符：%+v", view)
		}

		// 数据库里必须是 v1: 密文且不含明文密钥
		raw, err := store.Get(t.Context(), configKey)
		if err != nil || !strings.HasPrefix(raw, "v1:") || strings.Contains(raw, "sample-secret") {
			t.Fatalf("配置未按预期加密：%q err=%v", raw, err)
		}

		// 同端点修改 publicUrl 时允许复用已有凭据
		view, err = svc.save(t.Context(), saveRequest{
			Enabled:   boolPtr(true),
			Provider:  strPtr("COS"),
			Bucket:    strPtr("images-1250000000"),
			Region:    strPtr("ap-shanghai"),
			PublicURL: strPtr("https://cdn2.example.org"),
		})
		if err != nil || view.PublicURL != "https://cdn2.example.org" {
			t.Fatalf("同端点复用凭据失败：view=%+v err=%v", view, err)
		}

		// 切换到另一个桶/服务商时不允许复用旧凭据
		if _, err := svc.save(t.Context(), saveRequest{
			Enabled:   boolPtr(true),
			Provider:  strPtr("R2"),
			Bucket:    strPtr("images"),
			AccountID: strPtr("acct1"),
		}); err == nil {
			t.Fatal("跨服务商复用凭据应被拒绝")
		}

		// 非法 URL 被拒绝
		for _, badURL := range []string{"file:///etc/passwd", "http://user:pass@example.com", "https://example.com?a=1", "https://example.com#frag", "http://example.com:0"} {
			if _, err := svc.save(t.Context(), saveRequest{
				Enabled:   boolPtr(true),
				Provider:  strPtr("RUSTFS"),
				Bucket:    strPtr("images"),
				Endpoint:  strPtr(badURL),
				AccessKey: strPtr("id"),
				SecretKey: strPtr("sec"),
			}); err == nil {
				t.Fatalf("非法地址 %q 应被拒绝", badURL)
			}
		}

		// 停用后保留原配置，重启后保持停用但凭据仍在
		view, err = svc.save(t.Context(), saveRequest{Enabled: boolPtr(false)})
		if err != nil || view.Enabled || !view.CredentialsConfigured || svc.Available(t.Context()) {
			t.Fatalf("停用结果不符：%+v", view)
		}
		restarted := NewStore(t.Context(), store, box)
		if restarted.Available(t.Context()) || !restarted.getInfo().CredentialsConfigured {
			t.Fatalf("重启后状态不符：%+v", restarted.getInfo())
		}
	})
}

func TestLoadFailedDoesNotOverwriteDB(t *testing.T) {
	testdb.EachMigrated(t, func(t *testing.T, db *database.DB) {
		store := settings.NewStore(db)
		if err := store.Set(t.Context(), configKey, "v1:corrupted"); err != nil {
			t.Fatal(err)
		}
		svc := NewStore(t.Context(), store, openBox(t))
		info := svc.getInfo()
		if !info.LoadFailed || svc.Available(t.Context()) {
			t.Fatalf("损坏密文应标记 loadFailed：%+v", info)
		}
		raw, _ := store.Get(t.Context(), configKey)
		if raw != "v1:corrupted" {
			t.Fatalf("不应覆盖原密文：%q", raw)
		}
	})
}

func TestUploadS3AndCOSAndHTTPHandler(t *testing.T) {
	testdb.EachMigrated(t, func(t *testing.T, db *database.DB) {
		var gotMethod, gotPath, gotCT, gotAuth string
		var gotData []byte
		mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotMethod = r.Method
			gotPath = r.URL.Path
			gotCT = r.Header.Get("Content-Type")
			gotAuth = r.Header.Get("Authorization")
			gotData, _ = io.ReadAll(r.Body)
			w.Header().Set("ETag", `"etag"`)
			w.WriteHeader(http.StatusOK)
		}))
		defer mockServer.Close()

		store := settings.NewStore(db)
		svc := NewStore(t.Context(), store, openBox(t))
		svc.cosEndpoint = func(string, string) string { return mockServer.URL }

		// 1. RustFS (S3 SigV4, path-style, 无 publicUrl)
		if _, err := svc.save(t.Context(), saveRequest{
			Enabled:   boolPtr(true),
			Provider:  strPtr("RUSTFS"),
			Bucket:    strPtr("images"),
			Endpoint:  strPtr(mockServer.URL),
			AccessKey: strPtr("ak"),
			SecretKey: strPtr("sk"),
		}); err != nil {
			t.Fatal(err)
		}
		url, err := svc.Upload(t.Context(), "test.webp", bytes.NewReader([]byte("webp-data")), 9, "")
		if err != nil {
			t.Fatal(err)
		}
		if url != "/images/test.webp" || gotMethod != http.MethodPut || gotPath != "/images/test.webp" ||
			gotCT != "image/webp" || !strings.HasPrefix(gotAuth, "AWS4-HMAC-SHA256 ") || string(gotData) != "webp-data" {
			t.Fatalf("RustFS 上传不符：url=%s method=%s path=%s ct=%s auth=%s", url, gotMethod, gotPath, gotCT, gotAuth)
		}

		// 2. R2 (S3 SigV4, 带 publicUrl)
		if _, err := svc.save(t.Context(), saveRequest{
			Enabled:   boolPtr(true),
			Provider:  strPtr("R2"),
			Bucket:    strPtr("images"),
			Endpoint:  strPtr(mockServer.URL),
			PublicURL: strPtr("https://cdn.example.org"),
			AccessKey: strPtr("ak"),
			SecretKey: strPtr("sk"),
		}); err != nil {
			t.Fatal(err)
		}
		url, err = svc.Upload(t.Context(), "dir/测试 图片.png", strings.NewReader("png"), 3, "image/png")
		if err != nil {
			t.Fatal(err)
		}
		if url != "https://cdn.example.org/dir/%E6%B5%8B%E8%AF%95%20%E5%9B%BE%E7%89%87.png" ||
			!strings.Contains(gotAuth, "/auto/s3/aws4_request") {
			t.Fatalf("R2 上传不符：url=%s auth=%s", url, gotAuth)
		}

		// 3. COS (COS v5 签名)
		if _, err := svc.save(t.Context(), saveRequest{
			Enabled:   boolPtr(true),
			Provider:  strPtr("COS"),
			Bucket:    strPtr("images-125"),
			Region:    strPtr("ap-shanghai"),
			PublicURL: strPtr("https://cos.example.org"),
			AccessKey: strPtr("cos-ak"),
			SecretKey: strPtr("cos-sk"),
		}); err != nil {
			t.Fatal(err)
		}
		url, err = svc.Upload(t.Context(), "snap.jpg", bytes.NewReader([]byte("jpg")), 3, "")
		if err != nil {
			t.Fatal(err)
		}
		if url != "https://cos.example.org/snap.jpg" || gotPath != "/snap.jpg" || gotCT != "image/jpeg" ||
			!strings.HasPrefix(gotAuth, "q-sign-algorithm=sha1&q-ak=cos-ak&") {
			t.Fatalf("COS 上传不符：url=%s path=%s ct=%s auth=%s", url, gotPath, gotCT, gotAuth)
		}

		// 4. HTTP multipart 上传接口
		router := api.NewRouter(stubAuth{}, nil, http.NotFoundHandler())
		svc.Register(router, stubAdmin{})
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		part, _ := mw.CreateFormFile("file", "photo.png")
		part.Write([]byte("hello-png"))
		mw.Close()
		req := httptest.NewRequest(http.MethodPost, "/api/storage/upload", &buf)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		var resp struct {
			Code int    `json:"code"`
			Data string `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		if resp.Code != 0 || !strings.HasPrefix(resp.Data, "https://cos.example.org/photo_") || !strings.HasSuffix(resp.Data, ".png") {
			t.Fatalf("HTTP 上传接口返回不符：%+v", resp)
		}
	})
}
