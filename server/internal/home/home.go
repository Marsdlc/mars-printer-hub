// Package home 组装首页的本周统计、打印机状态、耗材和使用记录。
package home

import (
	"context"
	"net/http"
	"time"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/bambu"
	"github.com/Marsdlc/mars-printer-hub/server/internal/printer"
	"github.com/Marsdlc/mars-printer-hub/server/internal/spool"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

type Records interface {
	Weekly(context.Context, types.Time, types.Time) (types.Decimal, int, types.Decimal, error)
	Recent(context.Context) (any, error)
}

type Service struct {
	printers *printer.Store
	spools   *spool.Store
	records  Records
	status   func(string) *bambu.Status
}

func NewService(printers *printer.Store, spools *spool.Store, records Records, status func(string) *bambu.Status) *Service {
	return &Service{printers, spools, records, status}
}

func (s *Service) Register(router *api.Router) {
	router.Handle("GET /api/home/summary", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return s.summary(r.Context(), time.Now())
	})
}

type printerView struct {
	ID        types.ID `json:"id"`
	Name      string   `json:"name"`
	Model     *string  `json:"model"`
	DeviceID  string   `json:"deviceId"`
	Status    string   `json:"status"`
	Percent   int      `json:"mcPercent"`
	Remaining int      `json:"remainingTime"`
	Sort      *int     `json:"sort"`
}

type spoolView struct {
	ID                  types.ID      `json:"id"`
	Name                string        `json:"name"`
	MaterialType        *string       `json:"materialType"`
	Color               *string       `json:"color"`
	Brand               *string       `json:"brand"`
	Appearance          *int          `json:"appearance"`
	RemainingWeight     types.Decimal `json:"remainingWeight"`
	RemainingPercentage types.Decimal `json:"remainingPercentage"`
	CreateTime          types.Time    `json:"createTime"`
}

func spoolViews(items []spool.Spool) []spoolView {
	result := make([]spoolView, len(items))
	for i, v := range items {
		result[i] = spoolView{v.ID, v.Name, v.MaterialType, v.Color, v.Brand, v.Appearance, v.RemainingWeight, v.RemainingPercentage, v.CreateTime}
	}
	return result
}

type summary struct {
	Hours      types.Decimal `json:"weeklyUsedTime"`
	Successful int           `json:"successfulPrints"`
	Weight     types.Decimal `json:"totalUsedSpoolsWeight"`
	Printers   []printerView `json:"printers"`
	Recent     []spoolView   `json:"recentlyAdded"`
	LowStock   []spoolView   `json:"lowStock"`
	Records    any           `json:"last10UsedRecords"`
}

func week(now time.Time) (types.Time, types.Time) {
	offset := (int(now.Weekday()) + 6) % 7
	monday := time.Date(now.Year(), now.Month(), now.Day()-offset, 0, 0, 0, 0, now.Location())
	return types.Time{Time: monday}, types.Time{Time: monday.AddDate(0, 0, 7)}
}

func (s *Service) summary(ctx context.Context, now time.Time) (*summary, error) {
	start, end := week(now)
	hours, count, weight, err := s.records.Weekly(ctx, start, end)
	if err != nil {
		return nil, err
	}
	printers, err := s.printers.ByUser(ctx, api.UserID(ctx))
	if err != nil {
		return nil, err
	}
	views := make([]printerView, len(printers))
	for i, p := range printers {
		v := printerView{ID: p.ID, Name: p.Name, DeviceID: p.DeviceID, Model: p.ModelName(), Sort: p.Sort, Status: "OFFLINE"}
		if live := s.status(p.DeviceID); live != nil {
			if live.GcodeState.OK {
				v.Status = live.GcodeState.V
			}
			v.Percent = live.McPercent.V
			v.Remaining = live.McRemainingTime.V
		}
		views[i] = v
	}
	recent, err := s.spools.Latest(ctx)
	if err != nil {
		return nil, err
	}
	low, err := s.spools.LowStock(ctx)
	if err != nil {
		return nil, err
	}
	records, err := s.records.Recent(ctx)
	if err != nil {
		return nil, err
	}
	return &summary{hours, count, weight, views, spoolViews(recent), spoolViews(low), records}, nil
}
