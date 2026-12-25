package printer

import (
	"context"
	"net/http"
	"strings"

	"github.com/jmoiron/sqlx"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

type view struct {
	ID                  types.ID   `json:"id"`
	UserID              types.ID   `json:"userId"`
	Name                string     `json:"name"`
	DeviceID            string     `json:"deviceId"`
	Model               *string    `json:"model"`
	AccessCode          *string    `json:"accessCode"`
	IPAddress           *string    `json:"ipAddress"`
	Location            *string    `json:"location"`
	PowerEntityID       *string    `json:"powerEntityId"`
	ChamberTempEntityID *string    `json:"chamberTempEntityId"`
	CustomCameraRTSPURL *string    `json:"customCameraRtspUrl"`
	CreateTime          types.Time `json:"createTime"`
	UpdateTime          types.Time `json:"updateTime"`
}

func (p *Printer) view() view {
	return view{p.ID, p.UserID, p.Name, p.DeviceID, p.ModelName(), p.AccessCode, p.IPAddress, p.Location,
		p.PowerEntityID, p.ChamberTempEntityID, p.CustomCameraRTSPURL, p.CreateTime, p.UpdateTime}
}

// updateRequest 是所有只改一个字段的接口共用的请求体，每个接口只读取自己的字段。
type updateRequest struct {
	PrinterID           *types.ID `json:"printerId"`
	Location            *string   `json:"location"`
	PowerEntityID       *string   `json:"powerEntityId"`
	ChamberTempEntityID *string   `json:"chamberTempEntityId"`
	CustomCameraRTSPURL *string   `json:"customCameraRtspUrl"`
}

func (d *updateRequest) Validate() error { return api.NotNil(d.PrinterID, "打印机 ID 不能为空") }

type unbindRequest struct {
	PrinterID *types.ID `json:"printerId"`
}

func (d *unbindRequest) Validate() error { return api.NotNil(d.PrinterID, "打印机id不能为空") }

type sortItem struct {
	ID   *types.ID `json:"id"`
	Sort *int      `json:"sort"`
}

// Register 注册打印机接口。disconnect 在删除打印机之前断开连接并清除状态。
func (s *Store) Register(router *api.Router, disconnect func(ctx context.Context, deviceID string) error) {
	router.Handle("GET /api/printer/{id}", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		id, err := api.PathID(r, "id")
		if err != nil {
			return nil, err
		}
		printer, err := s.Owned(r.Context(), id)
		if err != nil {
			return nil, err
		}
		return printer.view(), nil
	})
	router.Handle("GET /api/printer/list/page", s.page)
	router.Handle("POST /api/printer/sort", func(w http.ResponseWriter, r *http.Request) (any, error) {
		items, err := api.Bind[[]*sortItem](w, r)
		if err != nil {
			return nil, err
		}
		return true, s.setSort(r.Context(), items)
	})
	router.Handle("POST /api/printer/unbind", func(w http.ResponseWriter, r *http.Request) (any, error) {
		body, err := api.Bind[unbindRequest](w, r)
		if err != nil {
			return nil, err
		}
		printer, err := s.Owned(r.Context(), *body.PrinterID)
		if err != nil {
			return nil, err
		}
		if err := disconnect(r.Context(), printer.DeviceID); err != nil {
			return nil, err
		}
		return true, s.delete(r.Context(), printer.ID)
	})

	trim := func(value *string) *string {
		if value == nil {
			return nil
		}
		trimmed := strings.TrimSpace(*value)
		return &trimmed
	}
	s.updateField(router, "location", "location", func(d updateRequest) (*string, bool) { return d.Location, d.Location != nil })
	s.updateField(router, "power-entity", "power_entity_id", func(d updateRequest) (*string, bool) { return trim(d.PowerEntityID), true })
	s.updateField(router, "chamber-temp-entity", "chamber_temp_entity_id", func(d updateRequest) (*string, bool) { return trim(d.ChamberTempEntityID), true })
	s.updateField(router, "custom-camera-rtsp-url", "custom_camera_rtsp_url", func(d updateRequest) (*string, bool) { return trim(d.CustomCameraRTSPURL), true })
}

// updateField 注册只改一个字段的接口。value 的第二个返回值为 false 时不修改。
func (s *Store) updateField(router *api.Router, path, column string, value func(updateRequest) (*string, bool)) {
	router.Handle("PUT /api/printer/"+path, func(w http.ResponseWriter, r *http.Request) (any, error) {
		body, err := api.Bind[updateRequest](w, r)
		if err != nil {
			return nil, err
		}
		printer, err := s.Owned(r.Context(), *body.PrinterID)
		if err != nil {
			return nil, err
		}
		if text, change := value(body); change {
			_, err = s.db.ExecContext(r.Context(), "UPDATE printers SET "+column+" = ? WHERE id = ?", text, printer.ID)
		}
		return true, err
	})
}

func (s *Store) setSort(ctx context.Context, items []*sortItem) error {
	userID := api.UserID(ctx)
	return s.db.InTx(ctx, func(tx *sqlx.Tx) error {
		for _, item := range items {
			if item == nil || item.ID == nil || item.Sort == nil {
				return api.Fail(api.CodeParams, "打印机 ID 和排序值不能为空")
			}
			result, err := tx.ExecContext(ctx, "UPDATE printers SET sort = ? WHERE id = ? AND user_id = ?", *item.Sort, *item.ID, userID)
			if err != nil {
				return err
			}
			if count, err := result.RowsAffected(); err != nil || count == 0 {
				if err == nil {
					err = api.Fail(api.CodeNoAuth, "无权操作该打印机")
				}
				return err
			}
		}
		return nil
	})
}

func (s *Store) page(_ http.ResponseWriter, r *http.Request) (any, error) {
	paging, err := api.QueryPage(r)
	if err != nil {
		return nil, err
	}
	query := r.URL.Query()
	where, args := "user_id = ?", []any{api.UserID(r.Context())}
	if name := query.Get("name"); strings.TrimSpace(name) != "" {
		where, args = where+" AND name LIKE ?", append(args, "%"+name+"%")
	}
	for _, filter := range [][2]string{{"deviceId", "device_id"}, {"model", "model"}, {"ipAddress", "ip_address"}} {
		if value := query.Get(filter[0]); strings.TrimSpace(value) != "" {
			where, args = where+" AND "+filter[1]+" = ?", append(args, value)
		}
	}
	var total int64
	if err := s.db.GetContext(r.Context(), &total, "SELECT COUNT(*) FROM printers WHERE "+where, args...); err != nil {
		return nil, err
	}
	var printers []*Printer
	if err := s.db.SelectContext(r.Context(), &printers, "SELECT "+columns+" FROM printers WHERE "+where+
		" ORDER BY sort, create_time DESC LIMIT ? OFFSET ?", append(args, paging.Size, paging.Offset())...); err != nil {
		return nil, err
	}
	views := make([]view, len(printers))
	for i, p := range printers {
		views[i] = p.view()
	}
	return api.NewPage(paging, total, views), nil
}
