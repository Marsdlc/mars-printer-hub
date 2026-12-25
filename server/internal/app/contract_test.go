package app_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Marsdlc/mars-printer-hub/server/internal/app"
	"github.com/Marsdlc/mars-printer-hub/server/internal/config"
	"github.com/Marsdlc/mars-printer-hub/server/internal/contract"
	"github.com/Marsdlc/mars-printer-hub/server/internal/fakecloud"
	"github.com/Marsdlc/mars-printer-hub/server/internal/fakeprinter"
	"github.com/Marsdlc/mars-printer-hub/server/internal/testdb"
)

func start(t *testing.T, c config.Config) *httptest.Server {
	t.Helper()
	c.ConfigKey = testdb.JavaFixtureKey
	if c.WebDir == "" {
		c.WebDir = t.TempDir()
	}
	a, err := app.New(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(a)
	t.Cleanup(func() { server.Close(); a.Close() })
	return server
}

// TestContract 对 testdata/contract/cases 中的每个文件，检查 Go 版与 Java 版的响应是否一致。
func TestContract(t *testing.T) {
	const directory = "../../testdata/contract"
	files, err := filepath.Glob(directory + "/cases/*.json")
	if err != nil || len(files) == 0 {
		t.Fatal("没有找到用例", err)
	}
	for _, file := range files {
		suite := strings.TrimSuffix(filepath.Base(file), ".json")
		t.Run(suite, func(t *testing.T) {
			steps, err := contract.Load[[]contract.Step](file)
			if err != nil {
				t.Fatal(err)
			}
			golden, err := contract.Load[[]contract.Result](filepath.Join(directory, "golden", suite+".json"))
			if err != nil {
				t.Fatal(err)
			}
			testdb.Each(t, func(t *testing.T, c config.Config) {
				printers, err := fakeprinter.Start("127.0.0.1:0")
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(printers.Close)
				bambuCloud, err := fakecloud.Start("", nil)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(bambuCloud.Close)
				c.CloudAPI = bambuCloud.URL
				// 假打印机的证书不可信，所以走云端的连接一定失败
				c.LANConnect, c.PrinterPort, c.CloudHost = true, printers.Port, "127.0.0.1"
				c.WebDir = "../../../backend/src/main/resources/static"
				server := start(t, c)
				target := contract.Target{BaseURL: server.URL, DB: testdb.Open(t, c, false).DB.DB, Printers: printers, Cloud: bambuCloud}
				actual, err := contract.Run(target, steps, golden)
				if err != nil {
					t.Fatal(err)
				}
				for _, difference := range contract.Diff(steps, golden, actual) {
					t.Error(difference)
				}
			})
		})
	}
}

func login(t *testing.T, base, username, password string) *http.Cookie {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"username": username, "password": password})
	response, err := http.Post(base+"/api/user/login", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if cookies := response.Cookies(); len(cookies) == 1 {
		return cookies[0]
	}
	t.Fatalf("%s 登录失败：%d", username, response.StatusCode)
	return nil
}

func status(t *testing.T, base string, cookie *http.Cookie) int {
	t.Helper()
	request, _ := http.NewRequest(http.MethodGet, base+"/api/user/current", nil)
	request.AddCookie(cookie)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	return response.StatusCode
}

// 旧账号能用原密码登录旧数据库，并且重启后不用重新登录。
func TestJavaUsersCanLogInAndSessionSurvivesRestart(t *testing.T) {
	testdb.Each(t, func(t *testing.T, c config.Config) {
		testdb.LoadJavaFixture(t, c)
		first := start(t, c)
		admin := login(t, first.URL, "admin", "password123")
		login(t, first.URL, "user1", "resetpw123")
		if !admin.HttpOnly || admin.SameSite != http.SameSiteLaxMode {
			t.Error("登录 Cookie 应当禁止脚本读取和跨站携带")
		}
		first.Close()
		if code := status(t, start(t, c).URL, admin); code != http.StatusOK {
			t.Fatalf("重启后会话失效：%d", code)
		}
	})
}
