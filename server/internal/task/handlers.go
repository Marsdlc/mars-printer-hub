package task

import (
	"log/slog"
	"net/http"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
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
	for _, filament := range t.AMSDetailMapping {
		if !filament.AMS.OK {
			continue
		}
		existing, err := s.Records.FindTask(ctx, s.DB, *body.ID, filament.AMS.V)
		switch {
		case err != nil:
			return nil, err
		case existing == nil || existing.Deleted:
		case existing.UserID != p.UserID:
			return nil, api.Fail(api.CodeNoAuth, "无权操作该任务记录")
		case existing.Status == record.StatusSuccess, existing.Status == record.StatusCancel:
			return nil, api.Fail(api.CodeSystem, "任务已经处理过，请勿重复操作")
		}
	}
	collected, err := loadPrint(ctx, s.DB, p.DeviceID)
	if err != nil {
		return nil, err
	}
	return true, s.settleTask(ctx, p, t, 100, collected)
}
