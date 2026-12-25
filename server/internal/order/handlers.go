package order

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

func (s *Store) Register(router *api.Router) {
	router.Handle("GET /api/order/{id}", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		id, err := api.SpringPathID(r, "id")
		if err != nil {
			return nil, err
		}
		return s.get(r.Context(), s.db, id, "无权限查看此订单", false)
	})
	router.Handle("GET /api/order/{id}/print-duration", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		id, err := api.SpringPathID(r, "id")
		if err != nil {
			return nil, err
		}
		return s.records.OrderDuration(r.Context(), id)
	})
	router.Handle("POST /api/order/add", s.add)
	router.Handle("PUT /api/order/update", s.update)
	router.Handle("PUT /api/order/update/assets", s.assets)
	router.Handle("PUT /api/order/update/other-cost", s.otherCost)
	router.Handle("PUT /api/order/update/quantity", s.quantity)
	router.Handle("POST /api/order/{id}/status", s.status)
	router.Handle("POST /api/order/bind", s.bind(false))
	router.Handle("POST /api/order/unbind", s.bind(true))
	router.Handle("DELETE /api/order/delete/{id}", s.remove)
	router.Handle("GET /api/order/list/page", s.page)
	router.Handle("GET /api/order/list/processing", s.processing)
	router.Handle("GET /api/order/summary", s.summary)
	router.Handle("GET /api/order/draft/list", s.drafts)
	router.Handle("POST /api/order/draft/add", s.addDraft)
	router.Handle("DELETE /api/order/draft/{id}", s.deleteDraft)
}

type request struct {
	ID       *types.ID      `json:"id"`
	Name     *string        `json:"orderName"`
	Customer *string        `json:"customerName"`
	Source   *string        `json:"customerSource"`
	Income   *types.Decimal `json:"totalIncome"`
	Remark   *string        `json:"remark"`
	costs
}

const missingID = "订单 ID 不能为空"

func (s *Store) add(w http.ResponseWriter, r *http.Request) (any, error) {
	d, err := api.Bind[request](w, r)
	if err != nil {
		return nil, err
	}
	if err := api.Check(api.NotNil(d.Name, "订单名称不能为空"), api.NotNil(d.Customer, "客户名称不能为空"), api.NotNil(d.Income, "收入不能为空")); err != nil {
		return nil, err
	}
	for _, v := range []struct {
		name  string
		value *types.Decimal
	}{
		{"收入", d.Income}, {"电力成本", d.Electricity}, {"物流成本", d.Logistics}, {"设计成本", d.Design}, {"人工成本", d.Labor}, {"其他成本", d.Other},
	} {
		if zero(v.value).IsNegative() {
			return nil, api.Fail(api.CodeParams, v.name+"不能小于0")
		}
	}
	ctx := r.Context()
	now := types.Now()
	result, err := s.db.ExecContext(ctx, `INSERT INTO order_info(id,user_id,order_name,customer_name,customer_source,total_income,electricity_cost,logistics_cost,design_cost,labor_cost,other_cost,remark,create_time,update_time)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, d.ID, api.UserID(ctx), d.Name, d.Customer, d.Source, d.Income, zero(d.Electricity), zero(d.Logistics), zero(d.Design), zero(d.Labor), zero(d.Other), d.Remark, now, now)
	if err != nil {
		return nil, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return nil, err
	}
	return s.get(ctx, s.db, types.ID(id), denied, false)
}

func (s *Store) edit(ctx context.Context, id *types.ID, fields string, args ...any) (any, error) {
	if id == nil {
		return nil, api.Fail(api.CodeParams, missingID)
	}
	return s.change(ctx, *id, func(tx *sqlx.Tx, v *view) error {
		_, err := tx.ExecContext(ctx, "UPDATE order_info SET "+fields+",update_time=?"+owned, append(args, types.Now(), v.ID, v.UserID)...)
		return err
	})
}

func (s *Store) update(w http.ResponseWriter, r *http.Request) (any, error) {
	d, err := api.Bind[request](w, r)
	if err != nil {
		return nil, err
	}
	return s.edit(r.Context(), d.ID, `order_name=COALESCE(?,order_name),customer_name=COALESCE(?,customer_name),customer_source=COALESCE(?,customer_source),
		total_income=COALESCE(?,total_income),other_cost=COALESCE(?,other_cost),remark=COALESCE(?,remark)`, d.Name, d.Customer, d.Source, d.Income, d.Other, d.Remark)
}

func (s *Store) otherCost(w http.ResponseWriter, r *http.Request) (any, error) {
	d, err := api.Bind[struct {
		ID *types.ID `json:"id"`
		costs
	}](w, r)
	if err != nil {
		return nil, err
	}
	return s.edit(r.Context(), d.ID, `electricity_cost=COALESCE(?,electricity_cost),logistics_cost=COALESCE(?,logistics_cost),
		design_cost=COALESCE(?,design_cost),labor_cost=COALESCE(?,labor_cost),other_cost=COALESCE(?,other_cost)`, d.Electricity, d.Logistics, d.Design, d.Labor, d.Other)
}

type assetsRequest struct {
	ID     *types.ID `json:"id"`
	Images assets    `json:"images"`
	Models assets    `json:"models"`
}

func (s *Store) assets(w http.ResponseWriter, r *http.Request) (any, error) {
	d, err := api.Bind[assetsRequest](w, r)
	if err != nil {
		return nil, err
	}
	encode := func(items assets) *string {
		if items == nil {
			return nil
		}
		data, _ := json.Marshal(items)
		return new(string(data))
	}
	return s.edit(r.Context(), d.ID, "images=COALESCE(?,images),models=COALESCE(?,models)", encode(d.Images), encode(d.Models))
}

type quantityRequest struct {
	OrderID   *types.ID      `json:"orderId"`
	Operation string         `json:"operation"`
	Quantity  *int32         `json:"quantity"`
	UnitPrice *types.Decimal `json:"unitPrice"`
}

func (s *Store) quantity(w http.ResponseWriter, r *http.Request) (any, error) {
	d, err := api.Bind[quantityRequest](w, r)
	if err != nil {
		return nil, err
	}
	op := strings.ToUpper(d.Operation)
	switch {
	case d.OrderID == nil:
		return nil, api.Fail(api.CodeParams, missingID)
	case op != "INBOUND" && op != "OUTBOUND":
		return nil, api.Fail(api.CodeParams, "操作类型不能为空")
	case d.Quantity == nil:
		return nil, api.Fail(api.CodeParams, "数量不能为空")
	case *d.Quantity <= 0:
		return nil, api.Fail(api.CodeParams, "数量必须大于 0")
	case zero(d.UnitPrice).IsNegative():
		return nil, api.Fail(api.CodeParams, "单价不能小于 0")
	}
	ctx := r.Context()
	return s.change(ctx, *d.OrderID, func(tx *sqlx.Tx, v *view) error {
		delta := int(*d.Quantity)
		if op == "INBOUND" {
			_, err := tx.ExecContext(ctx, "UPDATE order_info SET quantity=quantity+?,update_time=?"+owned, delta, types.Now(), v.ID, v.UserID)
			return err
		}
		if delta > v.Quantity {
			return api.Fail(api.CodeParams, "出库后数量不能小于 0")
		}
		if d.UnitPrice == nil {
			return api.Fail(api.CodeParams, "出库时单价不能为空")
		}
		income := zero(v.Income).Add(d.UnitPrice.Mul(decimal.NewFromInt(int64(delta))))
		_, err := tx.ExecContext(ctx, "UPDATE order_info SET quantity=quantity-?,total_income=?,update_time=?"+owned, delta, income, types.Now(), v.ID, v.UserID)
		return err
	})
}

const (
	processing = 1
	completed  = 2
	cancelled  = 3
	inStock    = 4
)

func (s *Store) status(w http.ResponseWriter, r *http.Request) (any, error) {
	id, err := api.SpringPathID(r, "id")
	if err != nil {
		return nil, err
	}
	d, err := api.Bind[struct {
		Status *int `json:"status"`
	}](w, r)
	if err != nil {
		return nil, err
	}
	if d.Status == nil {
		return nil, api.Fail(api.CodeParams, "订单状态不能为空")
	}
	status := *d.Status
	if status < processing || status > inStock {
		return nil, api.Fail(api.CodeParams, "订单状态错误")
	}
	ctx := r.Context()
	return s.change(ctx, id, func(tx *sqlx.Tx, v *view) error {
		if v.Status != nil && *v.Status == status {
			return nil
		}
		now := types.Now()
		var start, end *types.Time
		switch status {
		case processing:
			start = &now
		case completed, cancelled:
			end = &now
			if status == completed {
				if err := s.calculate(ctx, tx, v.UserID, id); err != nil {
					return err
				}
			}
		}
		_, err := tx.ExecContext(ctx, "UPDATE order_info SET status=?,start_time=COALESCE(?,start_time),end_time=COALESCE(?,end_time),update_time=?"+owned, status, start, end, now, id, v.UserID)
		return err
	})
}

type bindRequest struct {
	OrderID   *types.ID  `json:"orderId"`
	RecordIDs []types.ID `json:"recordIds"`
	RecordID  *types.ID  `json:"recordId"`
}

func (s *Store) bind(unbind bool) api.Handler {
	return func(w http.ResponseWriter, r *http.Request) (any, error) {
		d, err := api.Bind[bindRequest](w, r)
		if err != nil {
			return nil, err
		}
		if d.OrderID == nil {
			return nil, api.Fail(api.CodeParams, missingID)
		}
		if unbind {
			if d.RecordID == nil {
				return nil, api.Fail(api.CodeParams, "记录 ID 不能为空")
			}
			d.RecordIDs = []types.ID{*d.RecordID}
		}
		if len(d.RecordIDs) == 0 {
			return nil, api.Fail(api.CodeParams, "记录 ID 不能为空")
		}
		ctx := r.Context()
		return true, s.db.InTx(ctx, func(tx *sqlx.Tx) error {
			v, err := s.get(ctx, tx, *d.OrderID, denied, true)
			if err != nil {
				return err
			}
			seen := map[types.ID]bool{v.ID: true}
			var previous []types.ID
			for _, id := range d.RecordIDs {
				old, err := s.records.SetOrder(ctx, tx, id, v.ID, unbind)
				if err != nil {
					return err
				}
				if old != nil && !seen[*old] {
					previous = append(previous, *old)
					seen[*old] = true
				}
			}
			for _, old := range previous {
				if err := s.RecalculateTx(ctx, tx, v.UserID, old); err != nil {
					return err
				}
			}
			return s.calculate(ctx, tx, v.UserID, v.ID)
		})
	}
}

func (s *Store) remove(_ http.ResponseWriter, r *http.Request) (any, error) {
	id, err := api.SpringPathID(r, "id")
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	return true, s.db.InTx(ctx, func(tx *sqlx.Tx) error {
		v, err := s.get(ctx, tx, id, "无权限操作此订单", true)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE order_info SET is_delete=1,update_time=?"+owned, types.Now(), v.ID, v.UserID); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE spool_used_records SET order_id=NULL,update_time=? WHERE order_id=? AND user_id=? AND is_delete=0", types.Now(), v.ID, v.UserID)
		return err
	})
}
