package task

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/bambu"
	"github.com/Marsdlc/mars-printer-hub/server/internal/cloud"
	"github.com/Marsdlc/mars-printer-hub/server/internal/record"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
	"github.com/Marsdlc/mars-printer-hub/server/internal/user"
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
	if err := s.unsettled(ctx, p.UserID, t); err != nil {
		return nil, err
	}
	if err := s.waitIncoming(ctx, p.DeviceID); err != nil {
		return nil, err
	}
	if s.unsettled(ctx, p.UserID, t) != nil {
		return true, nil // 等待期间已自动记录
	}
	collected, err := loadPrint(ctx, s.DB, p.DeviceID)
	if err != nil {
		return nil, err
	}
	status := s.devices.Status(p.DeviceID)
	printing := status != nil && (status.Printing() || status.GcodeState.Is(bambu.StatePause))
	if printing && collected.covers(t) {
		return nil, errPrinting
	}
	e, d, err := s.waiting(ctx, u, p.DeviceID, t)
	if err != nil {
		slog.Error("查询拓竹任务失败", "error", cloud.Reason(err))
		return nil, api.Fail(api.CodeSystem, "系统内部异常")
	}
	ended, end := t.Ended()
	if d == nil && !ended && (status == nil || printing || time.Since(t.Started()) < patience) {
		return nil, errPrinting // 拓竹云还没有结果，也没有别的依据说明已经结束
	}
	if d != nil {
		end = e.CreateTime.Time
	}
	if !ready(t, end) {
		return nil, api.Fail(api.CodeSystem, "拓竹云中还没有这个任务完整的耗材用量，请稍后再试")
	}
	var plan settlement
	if d == nil {
		plan, err = s.oldSettlement(ctx, p, t, 100, collected)
	} else {
		// 正在等待自动结算，使用当时保存的进度和耗材
		percent, undecided := d.percent(t, time.Since(end))
		if undecided != nil && d.State != bambu.StateFinish {
			return nil, api.Fail(api.CodeSystem, "拓竹云还没有更新任务的结果，之后会自动记录")
		} else if undecided != nil {
			percent = 100
		}
		plan = d.settlement(p, t, percent, e)
	}
	if err != nil {
		return nil, err
	}
	if err := s.settle(ctx, plan); err != nil && !errors.Is(err, errGone) { // errGone 表示刚刚已由后台处理
		return nil, err
	}
	return true, nil
}

var errPrinting = api.Fail(api.CodeSystem, "任务仍在打印，结束后会自动记录")

// unsettled 检查任务还可以结算。
func (s *Service) unsettled(ctx context.Context, userID types.ID, t *cloud.Task) error {
	needed := filaments(t)
	settled, deleted := 0, 0
	for _, filament := range needed {
		existing, err := s.Records.FindTask(ctx, s.DB, t.ID.V, filament.Ref)
		switch {
		case err != nil:
			return err
		case existing == nil:
		case existing.Deleted:
			deleted++
		case existing.UserID != userID:
			return api.Fail(api.CodeNoAuth, "无权操作该任务记录")
		case existing.Status == record.StatusSuccess, existing.Status == record.StatusCancel:
			settled++
		}
	}
	switch {
	case deleted > 0 && deleted == len(needed):
		return api.Fail(api.CodeSystem, "任务的使用记录已被删除，不会重复扣减")
	case settled > 0 && settled+deleted == len(needed):
		return api.Fail(api.CodeSystem, "任务已经处理过，请勿重复操作")
	}
	return nil
}

// waitIncoming 等后台保存完已收到的消息，否则会漏掉刚刚结束的任务。
func (s *Service) waitIncoming(ctx context.Context, deviceID string) error {
	s.Wake(deviceID)
	for deadline := time.Now().Add(10 * time.Second); ; {
		var events []event
		if err := s.DB.SelectContext(ctx, &events, "SELECT "+eventColumns+" FROM printer_event WHERE device_id = ? AND next_time IS NULL", deviceID); err != nil {
			return err
		}
		if !slices.ContainsFunc(events, func(e event) bool { return e.collects() && !e.collected() }) {
			return nil
		}
		if time.Now().After(deadline) {
			return api.Fail(api.CodeSystem, "正在处理打印机的消息，请稍后再试")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// waiting 返回等待自动结算的 t，没有时返回 nil。
func (s *Service) waiting(ctx context.Context, u *user.User, deviceID string, t *cloud.Task) (*event, *endedData, error) {
	events, ends, err := s.waitingEvents(ctx, deviceID)
	if err != nil {
		return nil, nil, err
	}
	for i, d := range ends {
		if d.Usage == nil {
			continue
		}
		if len(d.ids()) > 0 {
			if slices.Contains(d.ids(), t.ID.V) {
				return &events[i], d, nil
			}
			continue
		}
		// 没有编号，与自动结算使用同样的方法判断
		found, err := s.find(ctx, u, &events[i], d)
		if err != nil {
			return nil, nil, err
		}
		if found != nil && found.ID.V == t.ID.V {
			return &events[i], d, nil
		}
	}
	return nil, nil, nil
}
