package device

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/bambu"
	"github.com/Marsdlc/mars-printer-hub/server/internal/mqtt"
	"github.com/Marsdlc/mars-printer-hub/server/internal/printer"
	"github.com/Marsdlc/mars-printer-hub/server/internal/spool"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

// Register 注册设备接口。
func (s *Service) Register(router *api.Router) {
	s.printers.Register(router, s.remove)
	router.Handle("POST /api/printer/sync", s.syncAll)
	router.Handle("POST /api/printer/refresh", s.refreshConnection)

	router.Handle("GET /api/device/list", s.list)
	router.Handle("GET /api/device/{id}/complete", s.getComplete)
	router.Handle("POST /api/device/bind", s.bind)
	router.Handle("PUT /api/device/ams/entity", s.setEntities)
	router.Handle("POST /api/device/{deviceId}/light/chamber", s.toggleLight(chamberLight))
	router.Handle("POST /api/device/{deviceId}/light/chamber2", s.toggleLight(chamberLight2))

	s.handleDevice(router, "POST /api/bambu/mqtt/connect/{deviceId}", s.reconnect)
	s.handleDevice(router, "POST /api/bambu/mqtt/refresh/{deviceId}", s.refresh)

	s.handleDevice(router, "GET /api/bambu/devices/{deviceId}/status", func(_ context.Context, p *printer.Printer) (any, error) {
		return snapshotView(p.DeviceID, s.tracker.current(p.DeviceID), "设备状态不存在或设备离线")
	})
	s.handleDevice(router, "GET /api/bambu/devices/{deviceId}/status/latest", func(_ context.Context, p *printer.Printer) (any, error) {
		return snapshotView(p.DeviceID, s.tracker.previous(p.DeviceID), "设备最新状态不存在")
	})
	s.handleSnapshot(router, "GET /api/bambu/devices/{deviceId}/print/progress", func(deviceID string, current *Snapshot) (any, error) {
		status := current.Status
		return map[string]any{
			"deviceId": deviceID, "progress": status.McPercent, "remainingTime": status.McRemainingTime, "currentLayer": status.LayerNum,
			"totalLayers": status.TotalLayerNum, "printStatus": status.Summary(), "timestamp": localTime(current.Time),
		}, nil
	})
	s.handleSnapshot(router, "GET /api/bambu/devices/{deviceId}/print/status", func(deviceID string, current *Snapshot) (any, error) {
		status := current.Status
		return map[string]any{
			"deviceId": deviceID, "isPrintStarted": status.Printing(), "isPrintCompleted": status.GcodeState.Is(bambu.StateFinish),
			"isPrintPaused": status.GcodeState.Is(bambu.StatePause), "isPrintFailed": status.GcodeState.Is(bambu.StateFailed),
			"printProgress": status.McPercent, "remainingTime": status.McRemainingTime, "currentLayer": status.LayerNum,
			"totalLayers": status.TotalLayerNum, "statusSummary": status.Summary(), "timestamp": localTime(current.Time),
		}, nil
	})
	s.handleSnapshot(router, "GET /api/bambu/devices/{deviceId}/ams/status", func(_ string, current *Snapshot) (any, error) {
		if current.Status.AMS == nil {
			return nil, api.Fail(api.CodeNotFound, "AMS状态信息不可用")
		}
		return current.Status.AMS, nil
	})
	s.handleDevice(router, "DELETE /api/bambu/devices/{deviceId}/cache", func(ctx context.Context, p *printer.Printer) (any, error) {
		return "设备缓存清除成功", s.tracker.forget(ctx, p.DeviceID)
	})
}

// handleDevice 注册针对当前用户某台打印机的接口。
func (s *Service) handleDevice(router *api.Router, pattern string, handler func(ctx context.Context, p *printer.Printer) (any, error)) {
	router.Handle(pattern, func(_ http.ResponseWriter, r *http.Request) (any, error) {
		p, err := s.printers.OwnedDevice(r.Context(), r.PathValue("deviceId"))
		if err != nil {
			return nil, err
		}
		return handler(r.Context(), p)
	})
}

func (s *Service) handleSnapshot(router *api.Router, pattern string, handler func(deviceID string, current *Snapshot) (any, error)) {
	s.handleDevice(router, pattern, func(_ context.Context, p *printer.Printer) (any, error) {
		current := s.tracker.current(p.DeviceID)
		if current == nil {
			return nil, api.Fail(api.CodeNotFound, "设备状态不存在")
		}
		return handler(p.DeviceID, current)
	})
}

// localTime 是 Java LocalDateTime 的格式，没有时区。
func localTime(t time.Time) string { return t.In(time.Local).Format("2006-01-02T15:04:05.000") }

func snapshotView(deviceID string, snapshot *Snapshot, missing string) (any, error) {
	if snapshot == nil {
		return nil, api.Fail(api.CodeNotFound, missing)
	}
	return map[string]any{"deviceId": deviceID, "message": snapshot.Status, "timestamp": localTime(snapshot.Time)}, nil
}

func (s *Service) list(_ http.ResponseWriter, r *http.Request) (any, error) {
	printers, err := s.printers.ByUser(r.Context(), api.UserID(r.Context()))
	if err != nil {
		return nil, err
	}
	views := make([]simpleView, len(printers))
	for i, p := range printers {
		views[i] = simpleView{p.ID, p.Name, p.ModelName(), p.DeviceID, p.Sort}
	}
	return views, nil
}

func (s *Service) getComplete(_ http.ResponseWriter, r *http.Request) (any, error) {
	id, err := api.PathID(r, "id")
	if err != nil {
		return nil, err
	}
	p, err := s.printers.Owned(r.Context(), id)
	var denied *api.Error
	if errors.As(err, &denied) {
		return nil, api.Fail(api.CodeNotFound, "打印机不存在")
	}
	if err != nil {
		return nil, err
	}
	return s.complete(r.Context(), p)
}

type entityRequest struct {
	AMSID               *types.ID `json:"amsId"`
	TemperatureEntityID *string   `json:"temperatureEntityId"`
	HumidityEntityID    *string   `json:"humidityEntityId"`
}

func (d *entityRequest) Validate() error { return api.NotNil(d.AMSID, "AMS ID不能为空") }

func (s *Service) setEntities(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := api.Bind[entityRequest](w, r)
	if err != nil {
		return nil, err
	}
	ams, err := s.printers.OwnedAMS(r.Context(), *body.AMSID, "无权限")
	if err != nil {
		return nil, err
	}
	return true, s.printers.SetEntities(r.Context(), ams.ID, body.TemperatureEntityID, body.HumidityEntityID)
}

type bindRequest struct {
	AMSID  *types.ID `json:"amsId"`
	SlotNo *int      `json:"slotNo"`
	// SpoolID 为 0 表示清空槽位。
	SpoolID *types.ID `json:"spoolId"`
	// SyncUpdateDevice 表示同时把耗材信息写到打印机，TrayInfoIdx 是要写入的拓竹耗材编号。
	SyncUpdateDevice *bool   `json:"syncUpdateDevice"`
	TrayInfoIdx      *string `json:"trayInfoIdx"`
}

func (d *bindRequest) Validate() error {
	if err := api.Check(api.NotNil(d.AMSID, "AMS ID不能为空"), api.NotNil(d.SlotNo, "槽位编号不能为空"), api.NotNil(d.SpoolID, "耗材ID不能为空")); err != nil {
		return err
	}
	if *d.SlotNo < 0 {
		return api.Fail(api.CodeParams, "槽位编号最小为0")
	}
	return nil
}

func (s *Service) bind(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := api.Bind[bindRequest](w, r)
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	ams, err := s.printers.OwnedAMS(ctx, *body.AMSID, "无权限操作该 AMS")
	if err != nil {
		return nil, err
	}
	if ams.Slot(*body.SlotNo) == nil {
		return nil, api.Fail(api.CodeNotFound, "AMS 槽位不存在")
	}
	if *body.SpoolID != 0 {
		spools, err := spool.Find(ctx, s.db, []types.ID{*body.SpoolID})
		if err != nil {
			return nil, err
		}
		selected := spools[*body.SpoolID]
		if selected == nil {
			return nil, api.Fail(api.CodeNotFound, "耗材不存在")
		}
		if selected.UserID != ams.UserID {
			return nil, api.Fail(api.CodeNoAuth, "无权限查看此耗材")
		}
		if body.SyncUpdateDevice != nil && *body.SyncUpdateDevice && !api.Blank(body.TrayInfoIdx) && s.config.Intranet {
			// 先写打印机再保存绑定，打印机拒绝时绑定关系不变
			if err := s.writeTray(ctx, ams, *body.SlotNo, selected, *body.TrayInfoIdx); err != nil {
				return nil, err
			}
		}
	}
	return true, s.printers.Bind(ctx, ams.UserID, ams.ID, *body.SlotNo, *body.SpoolID)
}

// writeTray 把耗材信息写到打印机的槽位。料架机型的指令没有验证过，不发送。
func (s *Service) writeTray(ctx context.Context, ams *printer.AMS, slotNo int, selected *spool.Spool, infoIdx string) error {
	p, err := s.printers.Owned(ctx, ams.PrinterID)
	if err != nil {
		return err
	}
	if s.Status(p.DeviceID).UsesToolRack(p.ModelCode(), p.DeviceID) {
		return nil
	}
	filament, err := s.filament(infoIdx)
	if err != nil {
		return err
	}
	if filament == nil {
		return nil // 自定义耗材没有预设参数，只保存绑定
	}
	amsNo := ams.No
	if bambu.FindModel(p.ModelCode()) == bambu.A1 && amsNo == bambu.TrayExternal {
		amsNo = bambu.TrayNone // A1 的外挂料盘在指令中是 255
	}
	color := ""
	if selected.Color != nil {
		color = strings.ReplaceAll(*selected.Color, "#", "")
	}
	return s.send(p.DeviceID, map[string]any{"print": map[string]any{
		"sequence_id": 0, "command": "ams_filament_setting", "ams_id": amsNo, "tray_id": slotNo, "tray_info_idx": infoIdx,
		"tray_color": color + "FF", "tray_type": filament.Type, "nozzle_temp_max": filament.High, "nozzle_temp_min": filament.Low,
	}})
}

type filament struct {
	Type string `json:"filament_type"`
	High int    `json:"nozzle_temperature_range_high"`
	Low  int    `json:"nozzle_temperature_range_low"`
}

// filament 从前端也在使用的耗材预设中查找，不存在时返回 nil。
func (s *Service) filament(infoIdx string) (*filament, error) {
	data, err := os.ReadFile(filepath.Join(s.config.WebDir, "filaments.json"))
	if err != nil {
		return nil, err
	}
	var presets map[string]*filament
	if err := json.Unmarshal(data, &presets); err != nil {
		return nil, err
	}
	return presets[infoIdx], nil
}

// send 发送控制指令，把错误转换成用户能看懂的说明。
func (s *Service) send(deviceID string, command any) error {
	err := s.mqtt.Send(deviceID, command)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, mqtt.ErrObserveOnly):
		return api.Fail(api.CodeForbidden, "只读模式不控制打印机")
	}
	slog.Error("发送指令失败", "deviceId", deviceID, "reason", reason(err))
	return api.Fail(api.CodeDeviceProtocol, "发送消息失败")
}

func (s *Service) toggleLight(node string) api.Handler {
	return func(_ http.ResponseWriter, r *http.Request) (any, error) {
		if !s.config.Intranet {
			return nil, api.Fail(api.CodeSystem, "该功能仅内网部署可用")
		}
		p, err := s.printers.OwnedDevice(r.Context(), r.PathValue("deviceId"))
		if err != nil {
			return nil, err
		}
		status := s.Status(p.DeviceID)
		if status == nil {
			return nil, api.Fail(api.CodeDeviceProtocol, "打印机未连接")
		}
		return "主打印腔灯切换命令发送成功", s.setLight(p, status, node, !status.Light(node).Is("on"))
	}
}

func (s *Service) setLight(p *printer.Printer, status *bambu.Status, node string, on bool) error {
	if status.UsesToolRack(p.ModelCode(), p.DeviceID) {
		return api.Fail(api.CodeForbidden, "该机型的设备写入待真机验证")
	}
	mode := "off"
	if on {
		mode = "on"
	}
	return s.send(p.DeviceID, map[string]any{"system": map[string]any{
		"sequence_id": "0", "command": "ledctrl", "led_node": node, "led_mode": mode,
		"led_on_time": 500, "led_off_time": 500, "loop_times": 0, "interval_time": 0,
	}})
}

// SetLight 开关主打印腔灯。
func (s *Service) SetLight(p *printer.Printer, on bool) error {
	return s.setLight(p, s.Status(p.DeviceID), chamberLight, on)
}

func (s *Service) reconnect(ctx context.Context, p *printer.Printer) (any, error) {
	u, err := s.users.Current(ctx)
	if err != nil {
		return nil, err
	}
	err = s.connect(ctx, u, p, false)
	var business *api.Error
	if err != nil && !errors.As(err, &business) {
		return nil, api.Fail(api.CodeDeviceProtocol, "连接失败")
	}
	return "连接成功", err
}

// refresh 清除状态后重新连接，最多等待 3 秒让新状态到达。
func (s *Service) refresh(ctx context.Context, p *printer.Printer) (any, error) {
	if err := s.disconnect(ctx, p.DeviceID); err != nil {
		return nil, err
	}
	if _, err := s.reconnect(ctx, p); err != nil {
		return nil, err
	}
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline) && s.Status(p.DeviceID) == nil; {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	return "刷新成功", nil
}
