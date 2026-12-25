package backup

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/config"
	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
	"github.com/Marsdlc/mars-printer-hub/server/internal/testdb"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

type stubAdmin struct{ err error }

func (a stubAdmin) RequireAdmin(context.Context) error { return a.err }

type stubAuth struct{}

func (stubAuth) Authenticate(*http.Request) (types.ID, error) { return 1, nil }

func TestDatabaseInfoAndBackup(t *testing.T) {
	testdb.EachMigrated(t, func(t *testing.T, db *database.DB) {
		svc := NewService(db)
		router := api.NewRouter(stubAuth{}, nil, http.NotFoundHandler())
		svc.Register(router, stubAdmin{})

		// 1. /api/sys/database/info
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/sys/database/info", nil))
		var infoResp struct {
			Code int  `json:"code"`
			Data Info `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &infoResp); err != nil {
			t.Fatal(err)
		}
		wantSupported := db.Type == config.SQLite
		if infoResp.Code != 0 || infoResp.Data.Type != string(db.Type) || infoResp.Data.BackupDownloadSupported != wantSupported {
			t.Fatalf("database/info 返回不符：%+v", infoResp)
		}

		// 2. /api/sys/database/backup
		bakRec := httptest.NewRecorder()
		router.ServeHTTP(bakRec, httptest.NewRequest(http.MethodGet, "/api/sys/database/backup", nil))
		if db.Type == config.MySQL {
			var errResp struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			}
			if err := json.Unmarshal(bakRec.Body.Bytes(), &errResp); err != nil {
				t.Fatal(err)
			}
			if errResp.Code != api.CodeOperation || !strings.Contains(errResp.Message, "mysqldump") {
				t.Fatalf("MySQL 备份提示不符：%+v", errResp)
			}
			return
		}

		if bakRec.Code != http.StatusOK || bakRec.Header().Get("Content-Type") != "application/octet-stream" ||
			bakRec.Header().Get("Cache-Control") != "no-store" ||
			!strings.HasPrefix(bakRec.Header().Get("Content-Disposition"), `attachment; filename="mars-printer-hub-`) {
			t.Fatalf("SQLite 备份响应头不符：code=%d headers=%v", bakRec.Code, bakRec.Header())
		}
		data := bakRec.Body.Bytes()
		if !bytes.HasPrefix(data, []byte("SQLite format 3\x00")) {
			t.Fatalf("备份内容不是有效 SQLite 文件，长度=%d", len(data))
		}
		// 校验下载的快照文件可正常打开且包含完整表结构
		restoredPath := filepath.Join(t.TempDir(), "restored.db")
		if err := os.WriteFile(restoredPath, data, 0o600); err != nil {
			t.Fatal(err)
		}
		restored, err := sql.Open("sqlite", restoredPath)
		if err != nil {
			t.Fatal(err)
		}
		defer restored.Close()
		var channels int
		if err := restored.QueryRow("SELECT COUNT(*) FROM sys_notification_config").Scan(&channels); err != nil || channels != 4 {
			t.Fatalf("恢复后的备份数据异常：channels=%d err=%v", channels, err)
		}
	})
}

func TestBackupRejectsConcurrentRequest(t *testing.T) {
	testdb.EachMigrated(t, func(t *testing.T, db *database.DB) {
		if db.Type != config.SQLite {
			return
		}
		svc := NewService(db)
		// 占住信号量模拟正在生成备份
		svc.sem <- struct{}{}
		defer func() { <-svc.sem }()

		router := api.NewRouter(stubAuth{}, nil, http.NotFoundHandler())
		svc.Register(router, stubAdmin{})
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/sys/database/backup", nil))
		var resp struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		if resp.Code != api.CodeTooMany || !strings.Contains(resp.Message, "已有备份正在生成") {
			t.Fatalf("并发备份拦截返回不符：%+v", resp)
		}
	})
}
