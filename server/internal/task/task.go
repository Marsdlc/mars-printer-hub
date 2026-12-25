// Package task 处理打印任务：记录用量并扣减耗材，保存封面和截图，发送通知。
//
// 打印机状态变化先写入 printer_event，再由后台按发生顺序逐条处理，处理完删除。
// 因此处理到一半重启，或拓竹云暂时无法访问，都不会漏扣。
package task

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/Marsdlc/mars-printer-hub/server/internal/bambu"
	"github.com/Marsdlc/mars-printer-hub/server/internal/cloud"
	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
	"github.com/Marsdlc/mars-printer-hub/server/internal/notify"
	"github.com/Marsdlc/mars-printer-hub/server/internal/printer"
	"github.com/Marsdlc/mars-printer-hub/server/internal/ratelimit"
	"github.com/Marsdlc/mars-printer-hub/server/internal/record"
	"github.com/Marsdlc/mars-printer-hub/server/internal/settings"
	"github.com/Marsdlc/mars-printer-hub/server/internal/sse"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
	"github.com/Marsdlc/mars-printer-hub/server/internal/user"
)

// Cloud 查询拓竹云的打印任务。
type Cloud interface {
	// Tasks 返回打印机的任务，最近开始的在前。limit 是查询账号下最近多少个任务。
	Tasks(ctx context.Context, u *user.User, deviceID string, limit int) ([]*cloud.Task, error)
	TaskByID(ctx context.Context, u *user.User, id int64) (*cloud.Task, error)
}

// Orders 在耗材用量变化后重新计算订单成本。
type Orders interface {
	RecalculateTx(ctx context.Context, q database.Querier, userID, orderID types.ID) error
}

// Storage 是对象存储。
type Storage interface {
	Available(ctx context.Context) bool
	Upload(ctx context.Context, key string, body io.Reader, size int64, contentType string) (string, error)
}

// Camera 拍摄 WebP 格式的截图。
type Camera interface {
	Capture(ctx context.Context, p *printer.Printer) ([]byte, error)
}

// Devices 提供实时状态和灯光控制。
type Devices interface {
	Status(deviceID string) *bambu.Status
	SetLight(p *printer.Printer, on bool) error
}

// Dependencies 是本模块用到的其他模块。
type Dependencies struct {
	DB       *database.DB
	Intranet bool
	Printers *printer.Store
	Users    *user.Service
	Settings *settings.Store
	Records  *record.Store
	Orders   Orders
	Cloud    Cloud
	Storage  Storage
	Camera   Camera
	Notify   func(message notify.Message)
	Hub      *sse.Hub
}

// Service 处理打印机事件。
type Service struct {
	Dependencies
	devices Devices

	// settling 保证同一任务不会被后台和手动处理同时扣减。
	settling sync.Mutex
	covers   *ratelimit.Limiter[string]
	http     *http.Client

	ctx        context.Context
	stop       context.CancelFunc
	background sync.WaitGroup

	mu sync.Mutex
	// workers 是每台打印机的唤醒信号。Start 之前为 nil。
	workers map[string]chan struct{}
}

func New(d Dependencies) *Service {
	return &Service{Dependencies: d, http: &http.Client{Timeout: 30 * time.Second},
		covers: ratelimit.New[string](ratelimit.Rule{Limit: 1, Period: 5 * time.Minute})}
}

// Start 开始处理事件，包括上次停止时没有处理完的。
func (s *Service) Start(ctx context.Context, devices Devices) error {
	s.ctx, s.stop = context.WithCancel(context.WithoutCancel(ctx))
	s.devices = devices
	s.mu.Lock()
	s.workers = map[string]chan struct{}{}
	s.mu.Unlock()
	var pending []string
	if err := s.DB.SelectContext(ctx, &pending, "SELECT DISTINCT device_id FROM printer_event"); err != nil {
		return err
	}
	for _, deviceID := range pending {
		s.Wake(deviceID)
	}
	return nil
}

// Close 停止处理。没有处理完的事件下次启动时继续。
func (s *Service) Close() {
	s.mu.Lock()
	s.stop()
	s.mu.Unlock()
	s.background.Wait()
}

// Wake 通知后台有新事件，应在事件提交到数据库之后调用。
func (s *Service) Wake(deviceID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.workers == nil || s.ctx.Err() != nil {
		return // 尚未启动或已经停止，启动时会检查所有事件
	}
	signal := s.workers[deviceID]
	if signal == nil {
		signal = make(chan struct{}, 1)
		s.workers[deviceID] = signal
		s.background.Go(func() { s.work(deviceID, signal) })
	}
	select {
	case signal <- struct{}{}:
	default:
	}
}

// work 依次处理一台打印机的事件。
func (s *Service) work(deviceID string, signal chan struct{}) {
	for {
		wait, err := s.process(deviceID)
		if s.ctx.Err() != nil {
			return
		}
		if err != nil {
			slog.Error("处理打印机事件失败，稍后重试", "deviceId", deviceID, "error", err)
			wait = databaseRetry
		}
		var retry <-chan time.Time
		if wait > 0 {
			retry = time.After(wait)
		}
		select {
		case <-s.ctx.Done():
			return
		case <-signal:
		case <-retry:
		}
	}
}

// refreshPage 通知打印机所属用户的页面刷新。
func (s *Service) refreshPage(p *printer.Printer) {
	if s.Intranet {
		s.Hub.NotifyDevice(p.UserID, p.DeviceID)
	}
}

func (s *Service) enabled(flag settings.DeviceFlag) bool {
	enabled, err := s.Settings.Enabled(s.ctx, flag)
	if err != nil {
		slog.Error("读取设备开关失败", "key", flag, "error", err)
	}
	return err == nil && enabled
}
