package homeassistant

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
	"github.com/Marsdlc/mars-printer-hub/server/internal/printer"
	"github.com/Marsdlc/mars-printer-hub/server/internal/secret"
	"github.com/Marsdlc/mars-printer-hub/server/internal/settings"
	"github.com/Marsdlc/mars-printer-hub/server/internal/testdb"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

type stubAdmin struct{}

func (stubAdmin) RequireAdmin(context.Context) error { return nil }

type stubAuth struct{ id types.ID }

func (a stubAuth) Authenticate(*http.Request) (types.ID, error) { return a.id, nil }

func openBox(t *testing.T) *secret.Box {
	t.Helper()
	box, err := secret.Open(testdb.JavaFixtureKey, "")
	if err != nil {
		t.Fatal(err)
	}
	return box
}

func TestEntityFetchNormalizationAndFreshReads(t *testing.T) {
	testdb.EachMigrated(t, func(t *testing.T, db *database.DB) {
		var calls atomic.Int32
		var gotAuth, gotPath string
		haServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n := calls.Add(1)
			gotAuth = r.Header.Get("Authorization")
			gotPath = r.URL.Path
			if n == 1 {
				w.Write([]byte(`{"entity_id":"sensor.power","state":"123.455","attributes":{"unit_of_measurement":"W"}}`))
				return
			}
			w.Write([]byte(`{"entity_id":"sensor.power","state":"unavailable","attributes":{}}`))
		}))
		defer haServer.Close()

		store := settings.NewStore(db)
		box := openBox(t)
		svc := NewService(store, box, printer.NewStore(db))
		base := haServer.URL + "///"
		key := "eyJhbGciOiJIUzI1NiJ9.secret"
		scale := " sensor.scale "
		if err := svc.saveConfig(t.Context(), configSaveRequest{BaseURL: &base, APIKey: &key, ScaleEntityID: &scale}); err != nil {
			t.Fatal(err)
		}

		// 检查配置脱敏与读取
		info, err := svc.configInfo(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if info.BaseURL == nil || *info.BaseURL != haServer.URL {
			t.Fatalf("baseUrl 规范化错误：%v", info.BaseURL)
		}
		if info.APIKey == nil || !strings.HasPrefix(*info.APIKey, "eyJh") || !strings.HasSuffix(*info.APIKey, "cret") {
			t.Fatalf("apiKey 脱敏结果不符：%v", info.APIKey)
		}
		if info.ScaleEntityID == nil || *info.ScaleEntityID != "sensor.scale" {
			t.Fatalf("scaleEntityId 裁剪结果不符：%v", info.ScaleEntityID)
		}

		// 第一次读取：数值按 HALF_UP 保留两位小数
		state, err := svc.Entity(t.Context(), "sensor.power")
		if err != nil {
			t.Fatal(err)
		}
		if gotAuth != "Bearer "+key || gotPath != "/api/states/sensor.power" {
			t.Fatalf("请求头或路径不符：auth=%q path=%q", gotAuth, gotPath)
		}
		if state.EntityID != "sensor.power" || state.State != "123.46" || state.Unit == nil || *state.Unit != "W" {
			t.Fatalf("实体状态不符：%+v", state)
		}

		// 第二次读取：与 Java 一致不缓存，直接读取最新值，非数字原样返回
		state2, err := svc.Entity(t.Context(), "sensor.power")
		if err != nil {
			t.Fatal(err)
		}
		if calls.Load() != 2 || state2.State != "unavailable" || state2.Unit != nil {
			t.Fatalf("第二次读取不符：calls=%d state=%+v", calls.Load(), state2)
		}
	})
}

func TestLegacyCiphertextAndJavaFixtureDecrypt(t *testing.T) {
	testdb.EachMigrated(t, func(t *testing.T, db *database.DB) {
		store := settings.NewStore(db)
		box := openBox(t)
		svc := NewService(store, box, printer.NewStore(db))

		// Java v1.0.7 夹具中的密文必须能正常解密
		javaCipher := "v1:ggYvElR5zbs8d8c66lzdBx6C+3RYXJiSkK8JvvXkWeUcltp2hznDZm6fbWOR+w=="
		if err := store.Set(t.Context(), keyAPIKey, javaCipher); err != nil {
			t.Fatal(err)
		}
		info, err := svc.configInfo(t.Context())
		if err != nil || info.APIKey == nil {
			t.Fatalf("无法读取 Java 加密的令牌：info=%+v err=%v", info, err)
		}

		// 旧版十六进制密文：配置页返回 null 允许重新填写，调用接口时提示重填
		if err := store.Set(t.Context(), keyBaseURL, "http://127.0.0.1:8123"); err != nil {
			t.Fatal(err)
		}
		if err := store.Set(t.Context(), keyAPIKey, strings.Repeat("ab", 16)); err != nil {
			t.Fatal(err)
		}
		info, err = svc.configInfo(t.Context())
		if err != nil || info.APIKey != nil {
			t.Fatalf("旧密文应返回 null：info=%+v err=%v", info, err)
		}
		if _, err := svc.Entity(t.Context(), "sensor.a"); err == nil || !strings.Contains(err.Error(), "填写 Home Assistant 令牌") {
			t.Fatalf("旧密文调用应提示重填：%v", err)
		}
	})
}

func TestPrinterPowerEndpoint(t *testing.T) {
	testdb.EachMigrated(t, func(t *testing.T, db *database.DB) {
		haServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte(`{"entity_id":"sensor.p1s_power","state":"88.5","attributes":{"unit_of_measurement":"W"}}`))
		}))
		defer haServer.Close()

		if _, err := db.Exec(`INSERT INTO printers (id, user_id, name, device_id, power_entity_id) VALUES (1, 1, '一号机', 'D1', 'sensor.p1s_power'), (2, 1, '二号机', 'D2', NULL), (3, 2, '别人的', 'D3', 'sensor.p1s_power')`); err != nil {
			t.Fatal(err)
		}
		store := settings.NewStore(db)
		svc := NewService(store, openBox(t), printer.NewStore(db))
		base, key := haServer.URL, "secret-token-1234"
		if err := svc.saveConfig(t.Context(), configSaveRequest{BaseURL: &base, APIKey: &key}); err != nil {
			t.Fatal(err)
		}

		router := api.NewRouter(stubAuth{id: 1}, nil, http.NotFoundHandler())
		svc.Register(router, stubAdmin{})

		get := func(path string) (int, map[string]any) {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
			var body map[string]any
			_ = json.Unmarshal(rec.Body.Bytes(), &body)
			return rec.Code, body
		}

		_, body := get("/api/device/power/printer?printerId=1")
		data := body["data"].(map[string]any)
		if data["state"] != "88.50" || data["unit"] != "W" {
			t.Fatalf("功率返回不符：%v", body)
		}
		_, body = get("/api/device/power/printer?printerId=2")
		if body["code"].(float64) != 0 || body["data"] != nil {
			t.Fatalf("未绑定实体应返回 null：%v", body)
		}
		_, body = get("/api/device/power/printer?printerId=3")
		if body["code"].(float64) != api.CodeNotFound {
			t.Fatalf("别人的打印机应返回 40400：%v", body)
		}
	})
}
