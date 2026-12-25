// Package backup 提供当前数据库信息查询和 SQLite 在线流式备份下载。
package backup

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/config"
	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
)

// AdminChecker 要求当前用户是管理员。
type AdminChecker interface {
	RequireAdmin(ctx context.Context) error
}

// Info 是当前数据库类型信息，字段与 Java 版 DatabaseInfoVO 一致。
type Info struct {
	Type                    string `json:"type"`
	BackupDownloadSupported bool   `json:"backupDownloadSupported"`
}

// Service 管理数据库信息与 SQLite 备份下载。
type Service struct {
	db  *database.DB
	sem chan struct{}
}

// NewService 创建数据库备份服务。
func NewService(db *database.DB) *Service {
	return &Service{db: db, sem: make(chan struct{}, 1)}
}

// Register 注册数据库信息与备份接口。
func (s *Service) Register(router *api.Router, admin AdminChecker) {
	router.Handle("GET /api/sys/database/info", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		if err := admin.RequireAdmin(r.Context()); err != nil {
			return nil, err
		}
		return Info{
			Type:                    string(s.db.Type),
			BackupDownloadSupported: s.db.Type == config.SQLite,
		}, nil
	})
	router.Handle("GET /api/sys/database/backup", func(w http.ResponseWriter, r *http.Request) (any, error) {
		if err := admin.RequireAdmin(r.Context()); err != nil {
			return nil, err
		}
		return s.download(w, r)
	})
}

func (s *Service) download(w http.ResponseWriter, r *http.Request) (any, error) {
	if s.db.Type != config.SQLite {
		return nil, api.Fail(api.CodeOperation, "MySQL 部署请用 mysqldump 等数据库工具备份")
	}
	select {
	case s.sem <- struct{}{}:
		defer func() { <-s.sem }()
	default:
		return nil, api.Fail(api.CodeTooMany, "已有备份正在生成，请稍后再试")
	}

	dir, err := os.MkdirTemp("", "mph-backup-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)

	snapshot := filepath.Join(dir, "snapshot.db")
	started := time.Now()
	// VACUUM INTO 在 WAL 模式下只持读事务，生成一致性快照，不阻塞写入。
	if _, err := s.db.ExecContext(r.Context(), "VACUUM INTO ?", snapshot); err != nil {
		return nil, fmt.Errorf("生成 SQLite 备份失败: %w", err)
	}
	f, err := os.Open(snapshot)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	slog.Info("SQLite 备份已生成", "bytes", info.Size(), "elapsedMs", time.Since(started).Milliseconds())

	filename := "mars-printer-hub-" + time.Now().In(time.Local).Format("20060102-150405") + ".db"
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)

	if _, err := io.Copy(w, f); err != nil && r.Context().Err() == nil {
		slog.Warn("传输 SQLite 备份中断", "error", err)
	}
	return api.Raw, nil
}
