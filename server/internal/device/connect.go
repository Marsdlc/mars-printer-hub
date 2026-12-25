package device

import (
	"context"
	"crypto/tls"
	"errors"
	"log/slog"
	"math/rand/v2"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/eclipse/paho.mqtt.golang/packets"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/mqtt"
	"github.com/Marsdlc/mars-printer-hub/server/internal/notify"
	"github.com/Marsdlc/mars-printer-hub/server/internal/printer"
	"github.com/Marsdlc/mars-printer-hub/server/internal/settings"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
	"github.com/Marsdlc/mars-printer-hub/server/internal/user"
)

const (
	lanUsername   = "bblp"
	maxConnecting = 10

	cloudHostChina = "cn.mqtt.bambulab.com"
	cloudHostOther = "us.mqtt.bambulab.com"
)

// 启动时在这段时间内随机错开连接，避免同时请求拓竹云。
var startJitter = 5 * time.Second

// 断线后的重试间隔。前几次只重试原来的局域网连接，最后一次才改用云端，
// 避免打印机短暂重启后一直停留在云端。都失败时等待定时检查。
var retryDelays = []time.Duration{5 * time.Second, 15 * time.Second, 30 * time.Second, time.Minute, 2 * time.Minute}

func (s *Service) lanTarget(p *printer.Printer) (mqtt.Target, bool) {
	if !s.config.Intranet || !s.config.LANConnect || p == nil || api.Blank(p.IPAddress) || api.Blank(p.AccessCode) {
		return mqtt.Target{}, false
	}
	return mqtt.Target{DeviceID: p.DeviceID, Kind: mqtt.LAN, Host: *p.IPAddress, Username: lanUsername, Password: *p.AccessCode}, true
}

func (s *Service) cloudTarget(u *user.User, deviceID string) mqtt.Target {
	host := cloudHostChina
	if s.config.CloudHost != "" {
		host = s.config.CloudHost
	} else if u.BambuRegion == user.Other {
		host = cloudHostOther
	}
	return mqtt.Target{DeviceID: deviceID, Kind: mqtt.Cloud, Host: host, Username: "u_" + *u.BambuUserID, Password: *u.BambuToken}
}

// connect 连接打印机，优先局域网，失败后改用云端。lanOnly 为 true 时不使用云端。
func (s *Service) connect(ctx context.Context, u *user.User, p *printer.Printer, lanOnly bool) error {
	if u == nil || u.BambuUserID == nil || u.BambuToken == nil {
		return api.Fail(api.CodeDeviceProtocol, "认证失败")
	}
	lock, _ := s.connecting.LoadOrStore(p.DeviceID, &sync.Mutex{})
	lock.(*sync.Mutex).Lock()
	defer lock.(*sync.Mutex).Unlock()

	s.owners.Store(p.DeviceID, u.ID)
	err := errNoLAN
	if target, ok := s.lanTarget(p); ok {
		if err = s.open(ctx, target); err == nil {
			return nil
		}
	}
	if lanOnly {
		return err
	}
	return s.open(ctx, s.cloudTarget(u, p.DeviceID))
}

var errNoLAN = errors.New("没有局域网连接信息")

func (s *Service) open(ctx context.Context, target mqtt.Target) error {
	name := map[mqtt.Kind]string{mqtt.LAN: "局域网", mqtt.Cloud: "云端"}[target.Kind]
	if err := s.mqtt.Connect(ctx, target); err != nil {
		slog.Warn("连接打印机失败", "deviceId", target.DeviceID, "type", name, "reason", reason(err))
		return err
	}
	slog.Info("已连接打印机", "deviceId", target.DeviceID, "type", name)
	s.notify(target.DeviceID)
	return nil
}

// reason 概括连接失败的原因。原始错误包含打印机地址，不能写进日志。
func reason(err error) string {
	var certificate *tls.CertificateVerificationError
	var network net.Error
	switch {
	case errors.Is(err, packets.ErrorRefusedBadUsernameOrPassword), errors.Is(err, packets.ErrorRefusedNotAuthorised):
		return "访问码或令牌不正确"
	case errors.As(err, &certificate):
		return "证书校验失败"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &network) && network.Timeout():
		return "连接超时"
	case errors.Is(err, context.Canceled):
		return "已取消"
	}
	return "无法连接"
}

// disconnect 断开打印机并清除状态。
func (s *Service) disconnect(ctx context.Context, deviceID string) error {
	s.mqtt.Disconnect(deviceID)
	s.owners.Delete(deviceID)
	return s.tracker.forget(ctx, deviceID)
}

// reset 断开打印机并清除页面上的状态，用于重新连接。
func (s *Service) reset(deviceID string) {
	s.mqtt.Disconnect(deviceID)
	s.owners.Delete(deviceID)
	s.tracker.reset(deviceID)
}

// remove 在解绑打印机前断开连接，并清除与它有关的所有状态。
func (s *Service) remove(ctx context.Context, deviceID string) error {
	if err := s.disconnect(ctx, deviceID); err != nil {
		return err
	}
	return s.tasks.Forget(ctx, deviceID)
}

// RemoveAll 断开并删除用户的所有打印机，用于解绑拓竹账号和切换区域。耗材和使用记录保留。
func (s *Service) RemoveAll(ctx context.Context, userID types.ID) error {
	printers, err := s.printers.ByUser(ctx, userID)
	if err != nil {
		return err
	}
	for _, p := range printers {
		if err := s.remove(ctx, p.DeviceID); err != nil {
			return err
		}
		if err := s.printers.Delete(ctx, p.ID); err != nil {
			return err
		}
	}
	return nil
}

// lost 在连接意外断开时调用。
func (s *Service) lost(deviceID string, kind mqtt.Kind) {
	slog.Warn("打印机连接已断开", "deviceId", deviceID)
	s.notify(deviceID)
	s.background.Go(func() { s.recover(deviceID, kind) })
}

// recover 按间隔重试，直到连上、关闭了自动重连或打印机被解绑。
func (s *Service) recover(deviceID string, kind mqtt.Kind) {
	for attempt, delay := range s.retryDelays {
		select {
		case <-s.ctx.Done():
			return
		case <-time.After(delay):
		}
		if s.mqtt.Kind(deviceID) != mqtt.None || !s.autoReconnect() {
			return
		}
		p, err := s.printers.ByDeviceID(s.ctx, deviceID)
		if err != nil || p == nil {
			return
		}
		u, err := s.users.Find(s.ctx, p.UserID)
		if err != nil || u == nil {
			return
		}
		if s.connect(s.ctx, u, p, kind == mqtt.LAN && attempt < len(s.retryDelays)-1) == nil {
			return
		}
	}
}

func (s *Service) autoReconnect() bool {
	enabled, err := s.settings.Enabled(s.ctx, settings.MQTTAutoReconnect)
	if err != nil && s.ctx.Err() == nil {
		slog.Error("读取自动重连设置失败", "error", err)
	}
	return err == nil && enabled
}

// run 启动时连接所有打印机，之后每到整点和半点检查一次。
func (s *Service) run() {
	if s.config.ConnectOnStart {
		s.connectAll(startJitter)
	}
	for {
		next := time.Now().Truncate(30 * time.Minute).Add(30 * time.Minute)
		select {
		case <-s.ctx.Done():
			return
		case <-time.After(time.Until(next)):
		}
		if s.autoReconnect() {
			if succeeded, failed := s.connectAll(0); succeeded+failed > 0 && s.config.Intranet {
				s.message(notify.Reconnected(succeeded, failed))
			}
		}
	}
}

// connectAll 连接所有未连接的打印机，返回成功和失败的数量。已改用云端的，局域网恢复后换回局域网，不计入数量。
func (s *Service) connectAll(jitter time.Duration) (succeeded, failed int) {
	users, err := s.users.WithBambu(s.ctx)
	if s.ctx.Err() != nil {
		return 0, 0
	}
	if err != nil {
		slog.Error("查询需要连接的用户失败", "error", err)
		return 0, 0
	}
	var connected, refused atomic.Int32
	var group sync.WaitGroup
	slots := make(chan struct{}, maxConnecting)
	for _, u := range users {
		printers, err := s.printers.ByUser(s.ctx, u.ID)
		if err != nil {
			slog.Error("查询打印机失败", "userId", u.ID, "error", err)
			continue
		}
		for _, p := range printers {
			kind := s.mqtt.Kind(p.DeviceID)
			if _, ok := s.lanTarget(p); kind == mqtt.LAN || kind == mqtt.Cloud && !ok {
				continue
			}
			group.Go(func() {
				if jitter > 0 {
					select {
					case <-s.ctx.Done():
						return
					case <-time.After(rand.N(jitter)):
					}
				}
				slots <- struct{}{}
				defer func() { <-slots }()
				if s.ctx.Err() != nil {
					return
				}
				switch err := s.connect(s.ctx, u, p, kind == mqtt.Cloud); {
				case kind == mqtt.Cloud:
				case err == nil:
					connected.Add(1)
				default:
					refused.Add(1)
				}
			})
		}
	}
	group.Wait()
	return int(connected.Load()), int(refused.Load())
}
