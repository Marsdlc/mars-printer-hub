package record

import (
	"context"

	"github.com/shopspring/decimal"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
	"github.com/Marsdlc/mars-printer-hub/server/internal/spool"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

// 多色打印优先按任务编号去重，旧数据没有任务编号才比较起止时间。
type taskKey struct {
	task       types.ID
	hasTask    bool
	start, end int64
}

func distinct(records []Record, validOnly bool) []Record {
	seen := map[taskKey]bool{}
	var result []Record
	for _, r := range records {
		valid := r.StartTime != nil && r.EndTime != nil && !r.EndTime.Before(r.StartTime.Time)
		var key taskKey
		if validOnly && !valid {
			continue
		}
		if r.TaskID != nil {
			key.task = *r.TaskID
			key.hasTask = true
		} else if valid {
			key.start = r.StartTime.UnixMilli()
			key.end = r.EndTime.UnixMilli()
		} else {
			continue
		}
		if !seen[key] {
			seen[key] = true
			result = append(result, r)
		}
	}
	return result
}

// OrderDuration 统计非打印中任务的总时长，按小时保留一位小数。
func (s *Store) OrderDuration(ctx context.Context, id types.ID) (types.Decimal, error) {
	var rows []Record
	err := s.db.SelectContext(ctx, &rows, `SELECT task_id,status,start_time,end_time`+base+
		" AND order_id=? AND EXISTS(SELECT 1 FROM order_info WHERE id=? AND user_id=? AND is_delete=0)"+newest, api.UserID(ctx), id, id, api.UserID(ctx))
	var millis int64
	for _, r := range distinct(rows, false) {
		if r.Status != StatusPrinting {
			millis += duration(&r)
		}
	}
	return types.Decimal{Decimal: hours(millis, 1)}, err
}

// OrderCosts 按每卷耗材分别舍入材料成本，电费则按去重后的总时长计算。
func (s *Store) OrderCosts(ctx context.Context, q database.Querier, userID, id types.ID) (material, electricity types.Decimal, earliest *types.Time, err error) {
	var rows []Record
	err = q.SelectContext(ctx, &rows, "SELECT task_id,spool_id,start_time,end_time,actual_weight"+billable+" AND order_id=?"+newest, userID, id)
	if err != nil {
		return
	}
	ids := []types.ID{}
	for _, r := range rows {
		if r.SpoolID != nil {
			ids = append(ids, *r.SpoolID)
		}
		if r.StartTime != nil && (earliest == nil || r.StartTime.Before(earliest.Time)) {
			earliest = r.StartTime
		}
	}
	spools, err := spool.Prices(ctx, q, userID, ids)
	if err != nil {
		return
	}
	for _, r := range rows {
		if r.SpoolID == nil || r.ActualWeight == nil {
			continue
		}
		item := spools[*r.SpoolID]
		if item == nil || item.Price == nil {
			continue
		}
		net := decimal.NewFromInt(1)
		if item.NetWeight != nil {
			net = item.NetWeight.Decimal
		}
		if net.IsPositive() {
			material.Decimal = material.Add(item.Price.Mul(r.ActualWeight.Decimal).DivRound(net, 2))
		}
	}
	var millis int64
	for _, r := range distinct(rows, true) {
		millis += duration(&r)
	}
	rates, err := UserRates(ctx, q, userID)
	if err != nil {
		return
	}
	energy := hours(millis, 4).Mul(rates.PowerWatt.Decimal).DivRound(decimal.NewFromInt(1000), 6)
	electricity.Decimal = energy.Mul(rates.ElectricityPricePerKwh.Decimal).Round(2)
	return
}

// SetOrder 修改记录归属，返回原订单 ID，供调用方重算。
func (s *Store) SetOrder(ctx context.Context, q database.Querier, id, orderID types.ID, unbind bool) (*types.ID, error) {
	v, err := s.owned(ctx, q, id, "无权限操作此记录", true)
	if err != nil {
		return nil, err
	}
	if unbind {
		if v.OrderID == nil || *v.OrderID != orderID {
			return nil, api.Fail(api.CodeParams, "记录未绑定到该订单")
		}
		_, err = q.ExecContext(ctx, "UPDATE spool_used_records SET order_id=NULL,update_time=? WHERE id=? AND user_id=? AND order_id=? AND is_delete=0", types.Now(), id, v.UserID, orderID)
	} else {
		if err := s.FillCost(ctx, q, v); err != nil {
			return nil, err
		}
		_, err = q.ExecContext(ctx, "UPDATE spool_used_records SET order_id=?,cost=?,update_time=? WHERE id=? AND user_id=? AND is_delete=0", orderID, v.Cost, types.Now(), id, v.UserID)
	}
	return v.OrderID, err
}
