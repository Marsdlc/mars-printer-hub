// Package device 管理打印机连接和实时状态，并提供设备页面的接口。
package device

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/Marsdlc/mars-printer-hub/server/internal/bambu"
	"github.com/Marsdlc/mars-printer-hub/server/internal/cloud"
	"github.com/Marsdlc/mars-printer-hub/server/internal/config"
	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
	"github.com/Marsdlc/mars-printer-hub/server/internal/homeassistant"
	"github.com/Marsdlc/mars-printer-hub/server/internal/mqtt"
	"github.com/Marsdlc/mars-printer-hub/server/internal/notify"
	"github.com/Marsdlc/mars-printer-hub/server/internal/printer"
	"github.com/Marsdlc/mars-printer-hub/server/internal/settings"
	"github.com/Marsdlc/mars-printer-hub/server/internal/sse"
	"github.com/Marsdlc/mars-printer-hub/server/internal/task"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
	"github.com/Marsdlc/mars-printer-hub/server/internal/user"
)

// Dependencies 是本模块用到的其他模块。
type Dependencies struct {
	Config   config.Config
	DB       *database.DB
	Printers *printer.Store
	Users    *user.Service
	Settings *settings.Store
	Hub      *sse.Hub
	Tasks    *task.Service
	Cloud    *cloud.Client
	Notify   func(message notify.Message)
	// Entity 读取 Home Assistant 实体，为空时不显示功率和温湿度传感器。
	Entity func(ctx context.Context, entityID string) (*homeassistant.State, error)
}

// Service 是设备相关的业务。
type Service struct {
	config   config.Config
	db       *database.DB
	printers *printer.Store
	users    *user.Service
	settings *settings.Store
	hub      *sse.Hub
	tasks    *task.Service
	cloud    *cloud.Client
	message  func(message notify.Message)
	entity   func(ctx context.Context, entityID string) (*homeassistant.State, error)

	mqtt    *mqtt.Client
	tracker *tracker
	// owners 是已连接打印机的用户，键为设备 ID，值为 types.ID
	owners sync.Map
	// connecting 是每台打印机的连接锁，键为设备 ID，值为 *sync.Mutex
	connecting  sync.Map
	retryDelays []time.Duration

	ctx        context.Context
	stop       context.CancelFunc
	background sync.WaitGroup
}

// Start 恢复上次的状态并开始连接打印机。
func Start(ctx context.Context, d Dependencies) (*Service, error) {
	s := &Service{config: d.Config, db: d.DB, printers: d.Printers, users: d.Users, settings: d.Settings, hub: d.Hub, tasks: d.Tasks, cloud: d.Cloud, message: d.Notify,
		entity: d.Entity, retryDelays: retryDelays}
	// 停止时要先断开连接，再等待后台任务，所以不直接使用传入的 ctx
	s.ctx, s.stop = context.WithCancel(context.WithoutCancel(ctx))
	s.tracker = newTracker(d.DB, d.Tasks, s.updated)
	if err := s.tracker.restore(ctx); err != nil {
		return nil, err
	}
	s.mqtt = &mqtt.Client{
		Port:        d.Config.PrinterPort,
		ObserveOnly: d.Config.ObserveOnly,
		OnMessage:   func(deviceID string, payload []byte) { s.tracker.handle(s.ctx, deviceID, payload) },
		OnLost:      s.lost,
	}
	if d.Config.ObserveOnly {
		slog.Info("只读模式：只读取打印机状态，不发送控制指令")
	}
	if err := d.Tasks.Start(ctx, s); err != nil {
		return nil, err
	}
	s.background.Go(s.run)
	return s, nil
}

// Close 断开所有打印机并保存状态，应在关闭数据库之前调用。
func (s *Service) Close() {
	s.tasks.Close() // 截图后要关灯，必须在断开连接之前
	s.mqtt.Close()
	flush, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s.tracker.flush(flush)
	s.stop()
	s.background.Wait()
}

// updated 处理状态变化。在消息处理过程中调用，不能长时间阻塞。
func (s *Service) updated(ctx context.Context, update Update) {
	for _, event := range update.Events {
		switch event.Kind {
		case bambu.LayoutChanged:
			if err := s.syncLayout(ctx, update); err != nil {
				slog.Error("补建槽位记录失败", "deviceId", update.DeviceID, "error", err)
			}
		case bambu.Changed:
			s.notify(update.DeviceID)
		}
	}
}

func (s *Service) syncLayout(ctx context.Context, update Update) error {
	p, err := s.printers.ByDeviceID(ctx, update.DeviceID)
	if err != nil || p == nil {
		return err
	}
	return s.printers.SyncLayout(ctx, p, update.Current)
}

// notify 通知打印机所属用户的页面刷新，只在自部署模式使用。
func (s *Service) notify(deviceID string) {
	if owner, ok := s.owners.Load(deviceID); ok && s.config.Intranet {
		s.hub.NotifyDevice(owner.(types.ID), deviceID)
	}
}

// Status 返回打印机的实时状态，没有或已过期时返回 nil。调用方需要先检查打印机属于当前用户。
func (s *Service) Status(deviceID string) *bambu.Status {
	if snapshot := s.tracker.current(deviceID); snapshot != nil {
		return snapshot.Status
	}
	return nil
}

// Send 向打印机发送控制指令，并转换为用户可读错误。
func (s *Service) Send(deviceID string, command any) error { return s.send(deviceID, command) }

// RequestStatus 请求打印机推送完整状态。
func (s *Service) RequestStatus(deviceID string) error { return s.mqtt.RequestStatus(deviceID) }
