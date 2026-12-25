package order

import (
	"context"
	"net/http"
	"strings"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

const base = " FROM order_info WHERE user_id=? AND is_delete=0"

func (s *Store) list(ctx context.Context, tail string, args ...any) ([]view, error) {
	rows := []view{}
	err := s.db.SelectContext(ctx, &rows, "SELECT "+columns+base+tail, args...)
	for i := range rows {
		rows[i].profit()
	}
	return rows, err
}

func (s *Store) processing(_ http.ResponseWriter, r *http.Request) (any, error) {
	return s.list(r.Context(), " AND status=? ORDER BY id", api.UserID(r.Context()), processing)
}

func (s *Store) summary(_ http.ResponseWriter, r *http.Request) (any, error) {
	var rows []view
	err := s.db.SelectContext(r.Context(), &rows, `SELECT total_income,material_cost,electricity_cost,logistics_cost,design_cost,labor_cost,other_cost`+base+" AND status=?", api.UserID(r.Context()), completed)
	if err != nil {
		return nil, err
	}
	var income, cost types.Decimal
	for _, v := range rows {
		income.Decimal = income.Add(zero(v.Income))
		cost.Decimal = cost.Add(v.totalCost())
	}
	return map[string]types.Decimal{"totalIncome": income, "totalCost": cost, "totalProfit": {Decimal: income.Sub(cost.Decimal)}}, nil
}

func (s *Store) page(_ http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	f := api.Form{Values: r.URL.Query()}
	p := f.Paging()
	tail := ""
	args := []any{api.UserID(ctx)}
	for _, k := range [][2]string{{"orderName", "order_name"}, {"customerName", "customer_name"}, {"customerSource", "customer_source"}} {
		if val := f.Get(k[0]); strings.TrimSpace(val) != "" {
			tail += " AND " + k[1] + " LIKE ?"
			args = append(args, "%"+val+"%")
		}
	}
	if status := f.Number("status", 32); status != nil {
		tail += " AND status=?"
		args = append(args, *status)
	}
	if f.Err != nil {
		return nil, f.Err
	}
	sort := f.Sort(map[string]string{"id": "id", "orderName": "order_name", "customerName": "customer_name", "customerSource": "customer_source", "status": "status"}, "create_time DESC,id DESC")
	var total int64
	if err := s.db.GetContext(ctx, &total, "SELECT COUNT(*)"+base+tail, args...); err != nil {
		return nil, err
	}
	rows, err := s.list(ctx, tail+" ORDER BY "+sort+" LIMIT ? OFFSET ?", append(args, p.Size, p.Offset())...)
	return api.NewPage(p, total, rows), err
}
