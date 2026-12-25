package record

import (
	"context"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

// Weekly 返回本周打印时长、成功任务数和消耗克数。多色任务的时间只算一次，重量逐条累加。
func (s *Store) Weekly(ctx context.Context, start, end types.Time) (types.Decimal, int, types.Decimal, error) {
	var rows []Record
	err := s.db.SelectContext(ctx, &rows, "SELECT task_id,title,status,actual_weight,start_time,end_time"+base+
		" AND create_time>=? AND create_time<? AND status IN (?,?) ORDER BY id", api.UserID(ctx), start, end, StatusSuccess, StatusCancel)
	if err != nil {
		return types.Decimal{}, 0, types.Decimal{}, err
	}
	var weight types.Decimal
	for _, r := range rows {
		if r.ActualWeight != nil {
			weight.Decimal = weight.Add(r.ActualWeight.Decimal)
		}
	}
	var millis int64
	success := 0
	for _, r := range distinct(rows, false) {
		millis += duration(&r)
		if r.Status == StatusSuccess && !r.refill() {
			success++
		}
	}
	return types.Decimal{Decimal: hours(millis, 1)}, success, weight, nil
}

// refill 判断是同一次打印中续上的耗材，不是另一次打印。
func (r *Record) refill() bool {
	return r.TaskID == nil && r.Title != nil && (*r.Title == AutoRefill || *r.Title == ManualRefill)
}

type brief struct {
	ID               types.ID       `json:"id"`
	SpoolID          *types.ID      `json:"spoolId"`
	SpoolName        *string        `json:"spoolName"`
	Title            *string        `json:"title"`
	CoverURL         *string        `json:"coverUrl"`
	Status           int            `json:"status"`
	StatusText       *string        `json:"statusText"`
	ActualWeight     *types.Decimal `json:"actualWeight"`
	Cost             *types.Decimal `json:"cost"`
	ElectricityCost  *types.Decimal `json:"electricityCost"`
	DepreciationCost *types.Decimal `json:"depreciationCost"`
	CreateTime       types.Time     `json:"createTime"`
}

// Recent 返回首页最近十条记录的精简视图。
func (s *Store) Recent(ctx context.Context) (any, error) {
	rows, err := s.list(ctx, "", []any{api.UserID(ctx)}, " LIMIT 10", true)
	if err != nil {
		return nil, err
	}
	out := make([]brief, len(rows))
	for i, v := range rows {
		var name *string
		if v.Spool != nil {
			name = &v.Spool.Name
		}
		out[i] = brief{v.ID, v.SpoolID, name, v.Title, v.CoverURL, v.Status, v.StatusText, v.ActualWeight, v.Cost, v.ElectricityCost, v.DepreciationCost, v.CreateTime}
	}
	return out, nil
}
