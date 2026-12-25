// Package app 把各模块组装成完整的服务。
package app

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/auth"
	"github.com/Marsdlc/mars-printer-hub/server/internal/backup"
	"github.com/Marsdlc/mars-printer-hub/server/internal/camera"
	"github.com/Marsdlc/mars-printer-hub/server/internal/config"
	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
	"github.com/Marsdlc/mars-printer-hub/server/internal/device"
	"github.com/Marsdlc/mars-printer-hub/server/internal/homeassistant"
	"github.com/Marsdlc/mars-printer-hub/server/internal/notify"
	"github.com/Marsdlc/mars-printer-hub/server/internal/printer"
	"github.com/Marsdlc/mars-printer-hub/server/internal/secret"
	"github.com/Marsdlc/mars-printer-hub/server/internal/settings"
	"github.com/Marsdlc/mars-printer-hub/server/internal/sse"
	"github.com/Marsdlc/mars-printer-hub/server/internal/storage"
	"github.com/Marsdlc/mars-printer-hub/server/internal/user"
	"github.com/Marsdlc/mars-printer-hub/server/internal/web"
)

// App 是运行中的服务。
type App struct {
	http.Handler
	db       *database.DB
	devices  *device.Service
	cameras  *camera.Service
	notifier *notify.Service
	// Storage 用于启动日志。
	Storage string
}

// New 打开数据库、执行升级并注册所有接口。ctx 结束后后台任务停止。
func New(ctx context.Context, c config.Config) (*App, error) {
	// 密钥有问题时要在改动数据库之前就停止
	box, err := secret.Open(c.ConfigKey, c.ConfigKeyFile)
	if err != nil {
		return nil, err
	}
	db, err := database.Open(ctx, c)
	if err != nil {
		return nil, err
	}
	if err := db.Migrate(ctx); err != nil {
		db.Close()
		return nil, err
	}

	if _, err := os.Stat(filepath.Join(c.WebDir, "index.html")); err != nil {
		slog.Warn("没有找到前端页面，只提供接口。可用 MPH_WEB_DIR 指定前端构建目录", "directory", c.WebDir)
	}
	sessions := auth.NewSessions(db)
	settingsStore := settings.NewStore(db)
	users := user.NewService(db, sessions, settingsStore, c.Intranet)
	printers := printer.NewStore(db)
	ha := homeassistant.NewService(settingsStore, box, printers)
	hub := sse.NewHub(ctx)
	devices, err := device.Start(ctx, device.Dependencies{Config: c, DB: db, Printers: printers, Users: users, Settings: settingsStore, Hub: hub, Entity: ha.Entity})
	if err != nil {
		db.Close()
		return nil, err
	}
	notifier := notify.NewService(ctx, db, settingsStore, c.ObserveOnly)
	objectStorage := storage.NewStore(ctx, settingsStore, box)
	cameras := camera.NewService(ctx, camera.Dependencies{
		Config: c, Printers: printers, Settings: settingsStore,
		Status: devices.Status, Send: devices.Send, RequestStatus: devices.RequestStatus,
	})
	backups := backup.NewService(db)

	router := api.NewRouter(sessions, c.CORSOrigins, web.Handler(c.WebDir))
	router.Public("GET /api/health/check", func(w http.ResponseWriter, _ *http.Request) (any, error) {
		w.Header().Set("Content-Type", "text/plain;charset=UTF-8")
		w.Write([]byte("ok"))
		return api.Raw, nil
	})
	users.Register(router)
	settingsStore.Register(router, users)
	hub.Register(router)
	devices.Register(router)
	notifier.Register(router, users)
	ha.Register(router, users)
	objectStorage.Register(router, users)
	cameras.Register(router)
	backups.Register(router, users)

	go sessions.RunCleanup(ctx)
	return &App{router, db, devices, cameras, notifier, db.Description}, nil
}

// Close 断开打印机并关闭数据库，应在 HTTP 服务停止后调用。
func (a *App) Close() error {
	a.cameras.Close()
	a.notifier.Close()
	a.devices.Close()
	return a.db.Close()
}
