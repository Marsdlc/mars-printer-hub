package apikey

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/auth"
	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
	"github.com/Marsdlc/mars-printer-hub/server/internal/testdb"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

func TestLimit(t *testing.T) {
	var l limiter
	now := time.Now()
	var wg sync.WaitGroup
	var ok atomic.Int32
	for range 100 {
		wg.Go(func() {
			if l.allow(1, now) {
				ok.Add(1)
			}
		})
	}
	wg.Wait()
	if ok.Load() != 60 || !l.allow(2, now) {
		t.Fatal("每个用户的突发容量应独立且为 60")
	}
	if l.allow(1, now.Add(time.Second-1)) || !l.allow(1, now.Add(time.Second)) || l.allow(1, now.Add(time.Second)) {
		t.Fatal("应每秒补一个令牌")
	}
	if !l.allow(1, now.Add(2500*time.Millisecond)) || !l.allow(1, now.Add(3*time.Second)) {
		t.Fatal("丢失了不足一秒的补充进度")
	}
	if !l.allow(1, now.Add(2*time.Minute)) || len(l.full) != 1 {
		t.Fatal("未清理闲置用户")
	}
}

func TestRotation(t *testing.T) {
	testdb.EachMigrated(t, func(t *testing.T, db *database.DB) {
		db.MustExec("INSERT INTO user (id, username, password) VALUES (1,'tester','unused')")
		sessions := auth.NewSessions(db)
		w := httptest.NewRecorder()
		token, err := sessions.Create(t.Context(), w, 1)
		if err != nil {
			t.Fatal(err)
		}
		router := api.NewRouter(sessions, nil, http.NotFoundHandler())
		service := NewService(db, nil, nil)
		service.Register(router)
		request := func(method, path, key string, status, code int) string {
			t.Helper()
			req := httptest.NewRequest(method, "/api/"+path, strings.NewReader(`{"name":"test"}`))
			req.Header.Set("Authorization", token)
			req.Header.Set("X-API-Key", key)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			var out struct {
				Code int
				Data struct {
					APIKey    string
					KeyPrefix string
				}
			}
			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != status || out.Code != code {
				t.Fatalf("%s 返回状态 %d，业务码 %d", path, w.Code, out.Code)
			}
			if key := out.Data.APIKey; key != "" {
				hash := sha256.Sum256([]byte(key))
				var saved string
				if err := db.Get(&saved, "SELECT secret_hash FROM user_api_key WHERE user_id=1"); err != nil || saved != hex.EncodeToString(hash[:]) || len(key) != 68 || !strings.HasPrefix(key, "mph_") || key[:12] != out.Data.KeyPrefix {
					t.Fatal("API Key 格式或哈希不兼容")
				}
			}
			return out.Data.APIKey
		}
		old := request("POST", "user/api-key/current", "", 200, 0)
		request("GET", "open/whoami", old, 200, 0)
		service.limit.full = map[types.ID]time.Time{1: time.Now().Add(time.Hour)}
		request("GET", "open/device/MISSING", old, 429, api.CodeTooMany)
		key := request("PUT", "user/api-key/current/reset", "", 200, 0)
		request("GET", "open/whoami", old, 200, api.CodeNotLogin)
		request("GET", "open/whoami", key, 200, 0)
		request("GET", "open/device/MISSING", key, 429, api.CodeTooMany)
	})
}
