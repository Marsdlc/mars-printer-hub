package task

import (
	"context"
	jsonv2 "encoding/json/v2"
	"errors"
	"log/slog"
	"net/http"
	"slices"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/bambu"
	"github.com/Marsdlc/mars-printer-hub/server/internal/cloud"
	"github.com/Marsdlc/mars-printer-hub/server/internal/record"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

// Register 注册接口。
func (s *Service) Register(router *api.Router) {
	router.Handle("POST /api/bambu/tasks/handle/{deviceId}", s.settleManually)
}

// settleManually 由用户选择一个没有记录的任务，按打印成功结算。
func (s *Service) settleManually(w http.ResponseWriter, r *http.Request) (any, error) {
	body, err := api.Bind[struct {
		ID *types.ID `json:"id"`
	}](w, r)
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	p, err := s.Printers.OwnedDevice(ctx, r.PathValue("deviceId"))
	if err != nil {
		return nil, err
	}
	if body.ID == nil {
		return nil, api.Fail(api.CodeNotFound, "请求数据不存在")
	}
	u, err := s.Users.Current(ctx)
	if err != nil {
		return nil, err
	}
	t, err := s.Cloud.TaskByID(ctx, u, int64(*body.ID))
	switch {
	case err != nil:
		slog.Error("查询拓竹任务失败", "error", cloud.Reason(err))
		return nil, api.Fail(api.CodeSystem, "系统内部异常")
	case t == nil:
		return nil, api.Fail(api.CodeNotFound, "任务不存在")
	case !t.DeviceID.Is(p.DeviceID):
		return nil, api.Fail(api.CodeNoAuth, "任务不属于该设备")
	}
	needed := filaments(t)
	deleted := 0
	for _, filament := range needed {
		existing, err := s.Records.FindTask(ctx, s.DB, *body.ID, filament.AMS.V)
		switch {
		case err != nil:
			return nil, err
		case existing == nil:
		case existing.Deleted:
			deleted++
		case existing.UserID != p.UserID:
			return nil, api.Fail(api.CodeNoAuth, "无权操作该任务记录")
		case existing.Status == record.StatusSuccess, existing.Status == record.StatusCancel:
			return nil, api.Fail(api.CodeSystem, "任务已经处理过，请勿重复操作")
		}
	}
	if deleted > 0 && deleted == len(needed) {
		return nil, api.Fail(api.CodeSystem, "任务的使用记录已被删除，不会重复扣减")
	}
	collected, err := loadPrint(ctx, s.DB, p.DeviceID)
	if err != nil {
		return nil, err
	}
	ended, _ := t.Ended()
	if status := s.devices.Status(p.DeviceID); !ended && status != nil && (status.Printing() || status.GcodeState.Is(bambu.StatePause)) &&
		(collected.covers(t) || slices.Contains(status.Job().IDs, t.ID.V)) {
		return nil, api.Fail(api.CodeSystem, "任务仍在打印，结束后会自动记录")
	}
	e, d, err := s.waiting(ctx, p.DeviceID, t)
	if err != nil {
		return nil, err
	}
	if d == nil {
		_, err = s.settleTask(ctx, p, t, 100, collected)
		return true, err
	}
	// 正在等待自动结算，使用当时保存的进度和耗材
	percent, err := d.percent(t, true)
	if err != nil {
		percent = 100
	}
	_, err = s.settle(ctx, d.settlement(p, t, percent, e))
	if errors.Is(err, errGone) {
		err = nil // 刚刚已由后台处理
	}
	return true, err
}

// waiting 返回等待自动结算的 t，没有时返回 nil。
func (s *Service) waiting(ctx context.Context, deviceID string, t *cloud.Task) (*event, *endedData, error) {
	var events []event
	if err := s.DB.SelectContext(ctx, &events, "SELECT "+eventColumns+" FROM printer_event WHERE device_id = ? AND kind = ? ORDER BY id", deviceID, kindEnded); err != nil {
		return nil, nil, err
	}
	for _, e := range events {
		var data eventData
		if err := jsonv2.Unmarshal(e.Data, &data); err != nil || data.Ended == nil || data.Ended.Usage == nil {
			continue
		}
		if d := data.Ended; slices.Contains(d.ids(), t.ID.V) || d.Usage.TaskID == t.ID.V {
			return &e, d, nil
		}
	}
	return nil, nil, nil
}
