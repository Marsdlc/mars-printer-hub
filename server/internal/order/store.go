// Package order 管理订单、库存和报价草稿。
package order

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

type Records interface {
	OrderCosts(context.Context, database.Querier, types.ID, types.ID) (types.Decimal, types.Decimal, *types.Time, error)
	OrderDuration(context.Context, types.ID) (types.Decimal, error)
	SetOrder(context.Context, database.Querier, types.ID, types.ID, bool) (*types.ID, error)
}

type Store struct {
	db      *database.DB
	records Records
}

func NewStore(db *database.DB, records Records) *Store { return &Store{db: db, records: records} }

type assets []*string

func (a *assets) Scan(src any) error {
	switch v := src.(type) {
	case nil:
		*a = nil
		return nil
	case []byte:
		return json.Unmarshal(v, a)
	case string:
		return json.Unmarshal([]byte(v), a)
	}
	return errors.New("订单资源格式错误")
}

type costs struct {
	Electricity *types.Decimal `db:"electricity_cost" json:"electricityCost"`
	Logistics   *types.Decimal `db:"logistics_cost" json:"logisticsCost"`
	Design      *types.Decimal `db:"design_cost" json:"designCost"`
	Labor       *types.Decimal `db:"labor_cost" json:"laborCost"`
	Other       *types.Decimal `db:"other_cost" json:"otherCost"`
}

type view struct {
	ID        types.ID       `db:"id" json:"id"`
	UserID    types.ID       `db:"user_id" json:"userId"`
	Name      *string        `db:"order_name" json:"orderName"`
	Customer  *string        `db:"customer_name" json:"customerName"`
	Source    *string        `db:"customer_source" json:"customerSource"`
	Status    *int           `db:"status" json:"status"`
	StartTime *types.Time    `db:"start_time" json:"startTime"`
	EndTime   *types.Time    `db:"end_time" json:"endTime"`
	Material  *types.Decimal `db:"material_cost" json:"materialCost"`
	costs
	Income     *types.Decimal `db:"total_income" json:"totalIncome"`
	Quantity   int            `db:"quantity" json:"quantity"`
	Profit     types.Decimal  `db:"-" json:"profit"`
	Remark     *string        `db:"remark" json:"remark"`
	Images     assets         `db:"images" json:"images"`
	Models     assets         `db:"models" json:"models"`
	CreateTime types.Time     `db:"create_time" json:"createTime"`
}

func zero(v *types.Decimal) decimal.Decimal {
	if v == nil {
		return decimal.Zero
	}
	return v.Decimal
}

func (v view) totalCost() decimal.Decimal {
	return decimal.Sum(zero(v.Material), zero(v.Electricity), zero(v.Logistics), zero(v.Design), zero(v.Labor), zero(v.Other))
}

func (v *view) profit() { v.Profit.Decimal = zero(v.Income).Sub(v.totalCost()) }

const columns = `id,user_id,order_name,customer_name,customer_source,status,start_time,end_time,material_cost,
	electricity_cost,logistics_cost,design_cost,labor_cost,other_cost,total_income,quantity,remark,images,models,create_time`
const byID = " FROM order_info WHERE is_delete=0 AND id=?"
const owned = " WHERE is_delete=0 AND id=? AND user_id=?"
const denied = "无权操作此订单"

func (s *Store) get(ctx context.Context, q database.Querier, id types.ID, message string, lock bool) (*view, error) {
	query := "SELECT " + columns + byID
	if lock {
		query += s.db.ForUpdate()
	}
	var v view
	err := q.GetContext(ctx, &v, query, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, api.Fail(api.CodeNotFound, "订单不存在")
	}
	if err != nil {
		return nil, err
	}
	if v.UserID != api.UserID(ctx) {
		return nil, api.Fail(api.CodeNoAuth, message)
	}
	v.profit()
	return &v, nil
}

// Recalculate 供后台扣料提交后调用，从订单本身取得用户 ID，不依赖登录会话。
func (s *Store) Recalculate(ctx context.Context, orderID types.ID) error {
	return s.db.InTx(ctx, func(tx *sqlx.Tx) error {
		var userID types.ID
		err := tx.GetContext(ctx, &userID, "SELECT user_id"+byID+s.db.ForUpdate(), orderID)
		if errors.Is(err, sql.ErrNoRows) {
			return api.Fail(api.CodeNotFound, "订单不存在")
		}
		if err != nil {
			return err
		}
		return s.calculate(ctx, tx, userID, orderID)
	})
}

// RecalculateTx 由记录迁移在原事务中调用，只重算该用户的订单。
func (s *Store) RecalculateTx(ctx context.Context, q database.Querier, userID, orderID types.ID) error {
	var id types.ID
	err := q.GetContext(ctx, &id, "SELECT id FROM order_info"+owned+s.db.ForUpdate(), orderID, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return api.Fail(api.CodeNotFound, "订单不存在")
	}
	if err != nil {
		return err
	}
	return s.calculate(ctx, q, userID, orderID)
}

func (s *Store) calculate(ctx context.Context, q database.Querier, userID, orderID types.ID) error {
	material, electricity, start, err := s.records.OrderCosts(ctx, q, userID, orderID)
	if err != nil {
		return err
	}
	_, err = q.ExecContext(ctx, "UPDATE order_info SET material_cost=?,electricity_cost=?,start_time=COALESCE(start_time,?),update_time=?"+owned, material, electricity, start, types.Now(), orderID, userID)
	return err
}

// change 锁定订单，完成修改后在同一事务内读取结果。
func (s *Store) change(ctx context.Context, id types.ID, fn func(*sqlx.Tx, *view) error) (*view, error) {
	var out *view
	err := s.db.InTx(ctx, func(tx *sqlx.Tx) error {
		v, err := s.get(ctx, tx, id, denied, true)
		if err != nil {
			return err
		}
		if err := fn(tx, v); err != nil {
			return err
		}
		out, err = s.get(ctx, tx, id, denied, false)
		return err
	})
	return out, err
}
