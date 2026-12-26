// Package app 把各模块组装成完整的服务。
package app

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/apikey"
	"github.com/Marsdlc/mars-printer-hub/server/internal/auth"
	"github.com/Marsdlc/mars-printer-hub/server/internal/backup"
	"github.com/Marsdlc/mars-printer-hub/server/internal/camera"
	"github.com/Marsdlc/mars-printer-hub/server/internal/cloud"
	"github.com/Marsdlc/mars-printer-hub/server/internal/config"
	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
	"github.com/Marsdlc/mars-printer-hub/server/internal/device"
	"github.com/Marsdlc/mars-printer-hub/server/internal/home"
	"github.com/Marsdlc/mars-printer-hub/server/internal/homeassistant"
	"github.com/Marsdlc/mars-printer-hub/server/internal/notify"
	"github.com/Marsdlc/mars-printer-hub/server/internal/openapi"
	"github.com/Marsdlc/mars-printer-hub/server/internal/order"
	"github.com/Marsdlc/mars-printer-hub/server/internal/passkey"
	"github.com/Marsdlc/mars-printer-hub/server/internal/printer"
	"github.com/Marsdlc/mars-printer-hub/server/internal/record"
	"github.com/Marsdlc/mars-printer-hub/server/internal/secret"
	"github.com/Marsdlc/mars-printer-hub/server/internal/settings"
	"github.com/Marsdlc/mars-printer-hub/server/internal/spool"
	"github.com/Marsdlc/mars-printer-hub/server/internal/sse"
	"github.com/Marsdlc/mars-printer-hub/server/internal/storage"
	"github.com/Marsdlc/mars-printer-hub/server/internal/task"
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
	settingsStore.PasskeyRPID, settingsStore.PasskeyOrigins = c.PasskeyRPID, c.PasskeyOrigins
	users := user.NewService(db, sessions, settingsStore, c.Intranet)
	hub := sse.NewHub(ctx)
	printers := printer.NewStore(db)
	records := record.NewStore(db)
	orders := order.NewStore(db, records)
	spools := spool.NewStore(db)
	bambuCloud := cloud.NewClient(c.CloudAPI)
	assistant := homeassistant.NewService(settingsStore, box, printers)
	objects := storage.NewStore(ctx, settingsStore, box)
	cameras := camera.NewService(ctx, c.Intranet, printers)
	notifier := notify.NewService(ctx, db, settingsStore, c.ObserveOnly)
	tasks := task.New(task.Dependencies{DB: db, Intranet: c.Intranet, Printers: printers, Users: users, Settings: settingsStore, Records: records,
		Orders: orders, Cloud: bambuCloud, Storage: objects, Camera: cameras, Notify: notifier.Notify, Hub: hub})
	devices, err := device.Start(ctx, device.Dependencies{Config: c, DB: db, Printers: printers, Users: users, Settings: settingsStore, Hub: hub,
		Tasks: tasks, Cloud: bambuCloud, Notify: notifier.Notify, Entity: assistant.Entity})
	if err != nil {
		notifier.Close()
		cameras.Close()
		db.Close()
		return nil, err
	}

	router := api.NewRouter(sessions, c.CORSOrigins, web.Handler(c.WebDir))
	router.Public("GET /api/health/check", func(w http.ResponseWriter, _ *http.Request) (any, error) {
		w.Header().Set("Content-Type", "text/plain;charset=UTF-8")
		w.Write([]byte("ok"))
		return api.Raw, nil
	})
	openapi.Register(router)
	users.Register(router)
	passkey.NewService(db, users, settingsStore).Register(router)
	apikey.NewService(db, devices.Status, tasks.Cover).Register(router)
	settingsStore.Register(router, users)
	hub.Register(router)
	devices.Register(router)
	tasks.Register(router)
	accounts := cloud.NewService(bambuCloud, users, devices.RemoveAll)
	accounts.Register(router)
	// 不同区域的账号和设备不通用，切换后需要重新登录
	users.OnRegionChange = accounts.Unbind
	orders.Register(router)
	records.Register(router, orders.RecalculateTx)
	spools.Register(router, records.ManualUse, assistant.Scale)
	home.NewService(printers, spools, records, devices.Status).Register(router)
	notifier.Register(router, users)
	assistant.Register(router, users)
	objects.Register(router, users)
	cameras.Register(router, devices)
	backup.NewService(db).Register(router, users)

	go sessions.RunCleanup(ctx)
	return &App{router, db, devices, cameras, notifier, db.Description}, nil
}

// Close 断开打印机并关闭数据库，应在 HTTP 服务停止后调用。
func (a *App) Close() error {
	// 先停止处理打印机消息，它会用到截图和通知
	a.devices.Close()
	a.cameras.Close()
	a.notifier.Close()
	return a.db.Close()
}
