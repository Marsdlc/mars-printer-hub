package device

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/bambu"
	"github.com/Marsdlc/mars-printer-hub/server/internal/cloud"
	"github.com/Marsdlc/mars-printer-hub/server/internal/mqtt"
	"github.com/Marsdlc/mars-printer-hub/server/internal/printer"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
	"github.com/Marsdlc/mars-printer-hub/server/internal/user"
)

// 同步时等待打印机上报完整状态的最长时间，以及收到后继续等待后续消息的时间。
var (
	syncTimeout = 5 * time.Second
	syncSettle  = 500 * time.Millisecond
)

// syncAll 从拓竹云读取打印机列表，保存打印机信息并补建槽位。
func (s *Service) syncAll(_ http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	u, err := s.users.Current(ctx)
	if err != nil {
		return nil, err
	}
	devices, err := s.cloud.ListDevices(ctx, u)
	if err != nil {
		return nil, err
	}
	for _, d := range devices {
		if d.ID.V == "" {
			continue
		}
		if err := s.syncDevice(ctx, u, d); err != nil {
			slog.Warn("同步打印机失败，已跳过", "deviceId", d.ID.V, "error", err)
		}
	}
	printers, err := s.printers.ByUser(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, p := range printers {
		if s.mqtt.Kind(p.DeviceID) == mqtt.None {
			continue
		}
		if strings.TrimSpace(p.Name) == "" {
			p.Name = p.DeviceID
		}
		names = append(names, p.Name)
	}
	message := "未同步成功"
	if len(names) > 0 {
		message = "同步成功：" + strings.Join(names, "、")
	}
	return api.WithMessage{Data: true, Message: message}, nil
}

func (s *Service) syncDevice(ctx context.Context, u *user.User, d *cloud.Device) error {
	existing, err := s.printers.ByDeviceID(ctx, d.ID.V)
	if err != nil {
		return err
	}
	if existing != nil && existing.UserID != u.ID {
		// 设备已换到当前用户的拓竹账号下，原来的连接和待处理的任务属于原用户
		if err := s.remove(ctx, d.ID.V); err != nil {
			return err
		}
	}
	target := existing
	if target == nil {
		target = &printer.Printer{DeviceID: d.ID.V}
	}
	since := time.Now()
	connected := s.mqtt.Kind(d.ID.V) != mqtt.None
	if connected {
		connected = s.mqtt.RequestStatus(d.ID.V) == nil
	} else {
		connected = s.connect(ctx, u, target, false) == nil
	}
	var status *bambu.Status
	if connected {
		if status, err = s.waitStatus(ctx, d.ID.V, since); err != nil {
			return err
		}
	}
	synced := printer.Synced{DeviceID: d.ID.V, Name: d.Name.V, Model: func(previous string) *string { return modelCode(d, status, previous) }}
	if d.AccessCode.OK {
		synced.AccessCode = &d.AccessCode.V
	}
	if status != nil {
		synced.IPAddress = status.IP()
	}
	p, err := s.printers.Save(ctx, u.ID, synced)
	if err != nil || p == nil || status == nil {
		return err
	}
	return s.printers.SyncAll(ctx, p, status)
}

// waitStatus 等待 since 之后的状态，超时后返回已有的状态。
func (s *Service) waitStatus(ctx context.Context, deviceID string, since time.Time) (*bambu.Status, error) {
	for deadline := time.Now().Add(syncTimeout); time.Now().Before(deadline); {
		current := s.tracker.current(deviceID)
		wait := 50 * time.Millisecond
		if current != nil && current.Time.After(since) && current.Status.GcodeState.OK {
			// 版本信息和状态分两条消息到达，多等一会儿
			deadline = time.Now().Add(min(syncSettle, time.Until(deadline)))
			wait = syncSettle
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
		}
	}
	return s.Status(deviceID), nil
}

// modelCode 确定型号代码。云端可能给出未知代码，料架机型还可以从商品名或打印机自报的信息识别。
func modelCode(d *cloud.Device, status *bambu.Status, previous string) *string {
	code := d.ModelName.V
	racks := []*bambu.Model{bambu.H3C, bambu.P3C}
	if product := bambu.FindModel(d.ProductName.V); slices.Contains(racks, product) {
		code = product.Code()
	} else if reported := status.ReportedModel(); reported != nil {
		code = reported.Code()
	} else if slices.Contains(racks, bambu.FindModel(previous)) && bambu.FindModel(code) == nil {
		code = previous
	}
	if code == "" {
		return nil
	}
	return &code
}

type refreshRequest struct {
	PrinterID *types.ID `json:"printerId"`
}

func (d *refreshRequest) Validate() error { return api.NotNil(d.PrinterID, "打印机id不能为空") }

// refreshConnection 更新打印机的访问码和局域网地址。查询失败时保留原值，页面只关心打印机是否存在。
func (s *Service) refreshConnection(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := api.Bind[refreshRequest](w, r)
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	p, err := s.printers.Owned(ctx, *body.PrinterID)
	if err != nil {
		return nil, err
	}
	u, err := s.users.Current(ctx)
	if err != nil {
		return nil, err
	}
	devices, err := s.cloud.ListDevices(ctx, u)
	i := slices.IndexFunc(devices, func(d *cloud.Device) bool { return d.ID.Is(p.DeviceID) })
	if err != nil || i < 0 {
		slog.Warn("没有从拓竹云查到打印机，连接信息不变", "deviceId", p.DeviceID)
		return true, nil
	}
	var accessCode *string
	if devices[i].AccessCode.OK {
		accessCode = &devices[i].AccessCode.V
	}
	ip := ""
	if status := s.Status(p.DeviceID); status != nil {
		ip = status.IP()
	}
	return true, s.printers.SetConnection(ctx, p.ID, accessCode, ip)
}
