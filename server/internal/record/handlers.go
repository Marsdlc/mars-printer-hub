package record

import (
	"context"
	"database/sql"
	"errors"
	"net/http"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
	"github.com/Marsdlc/mars-printer-hub/server/internal/spool"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

// Recalculate 在迁移或删除记录的事务内刷新关联订单。
type Recalculate func(ctx context.Context, q database.Querier, userID, orderID types.ID) error

func (s *Store) Register(router *api.Router, recalculate Recalculate) {
	router.Handle("GET /api/record/list/page", s.page)
	router.Handle("GET /api/record/list/by-spool/{spoolId}", s.bySpool)
	router.Handle("GET /api/record/list/by-order/{orderId}", s.byOrder)
	router.Handle("GET /api/record/list/snapshot/{recordId}", s.snapshots)
	router.Handle("GET /api/record/{id}", s.detail)
	router.Handle("DELETE /api/record/delete/{id}", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		id, err := api.PathID(r, "id")
		if err != nil {
			return nil, err
		}
		return true, s.remove(r.Context(), id, recalculate)
	})
	router.Handle("PUT /api/record/transfer/{id}/{newSpoolId}", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		id, err := api.PathID(r, "id")
		if err != nil {
			return nil, err
		}
		target, err := api.PathID(r, "newSpoolId")
		if err != nil {
			return nil, err
		}
		return true, s.transfer(r.Context(), id, target, recalculate)
	})
}

func (s *Store) owned(ctx context.Context, q database.Querier, id types.ID, denied string, lock bool) (*Record, error) {
	query := "SELECT " + columns + " FROM spool_used_records WHERE id=? AND is_delete=0"
	if lock {
		query += s.db.ForUpdate()
	}
	var v Record
	if err := q.GetContext(ctx, &v, query, id); errors.Is(err, sql.ErrNoRows) {
		return nil, api.Fail(api.CodeNotFound, "记录不存在")
	} else if err != nil {
		return nil, err
	}
	if v.UserID != api.UserID(ctx) {
		return nil, api.Fail(api.CodeNoAuth, denied)
	}
	return &v, nil
}

// ManualUse 与耗材重量在同一个事务中写入。
func (s *Store) ManualUse(ctx context.Context, q database.Querier, userID, spoolID types.ID, weight *types.Decimal, now types.Time) error {
	v := Record{UserID: userID, SpoolID: &spoolID, Title: new("手动使用"), Status: StatusSuccess, PrintProgress: new(100), TaskWeight: weight, ActualWeight: weight, StartTime: &now, EndTime: &now}
	if err := s.FillCost(ctx, q, &v); err != nil {
		return err
	}
	return s.Save(ctx, q, &v)
}

// LockOrders 先锁定记录所属的订单，再由调用方锁定记录。订单接口也按这个顺序加锁，避免互相等待。
func (s *Store) LockOrders(ctx context.Context, q database.Querier, where string, args ...any) error {
	if s.db.ForUpdate() == "" {
		return nil
	}
	var ids []types.ID
	if err := q.SelectContext(ctx, &ids, "SELECT DISTINCT order_id FROM spool_used_records WHERE order_id IS NOT NULL AND "+where+" ORDER BY order_id", args...); err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := q.ExecContext(ctx, "SELECT id FROM order_info WHERE id = ?"+s.db.ForUpdate(), id); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) transfer(ctx context.Context, id, target types.ID, recalculate Recalculate) error {
	return s.db.InTx(ctx, func(tx *sqlx.Tx) error {
		if err := s.LockOrders(ctx, tx, "id = ?", id); err != nil {
			return err
		}
		v, err := s.owned(ctx, tx, id, "无权限修改此记录", true)
		if err != nil {
			return err
		}
		next, err := spool.Owned(ctx, tx, target, "无权限查看此耗材", s.db.ForUpdate())
		if err != nil {
			return err
		}
		weight := decimal.Zero
		if v.ActualWeight != nil {
			weight = v.ActualWeight.Decimal
		}
		// 同卷迁移只刷新费用，不增减库存。
		if v.SpoolID == nil || *v.SpoolID != target {
			now := types.Now()
			if v.SpoolID != nil {
				old, err := spool.Owned(ctx, tx, *v.SpoolID, "无权限查看此耗材", s.db.ForUpdate())
				if err != nil {
					return err
				}
				if old.Used().LessThan(weight) {
					return api.Fail(api.CodeOperation, "旧耗材重量不足，无法迁移")
				}
				if err := old.AdjustWeight(ctx, tx, weight.Neg(), now, false); err != nil {
					return err
				}
			}
			if err := next.AdjustWeight(ctx, tx, weight, now, false); err != nil {
				return err
			}
		}
		v.SpoolID = &target
		if err := s.FillCost(ctx, tx, v); err != nil {
			return err
		}
		if err := s.Save(ctx, tx, v); err != nil {
			return err
		}
		if v.OrderID != nil {
			return recalculate(ctx, tx, v.UserID, *v.OrderID)
		}
		return nil
	})
}

func (s *Store) remove(ctx context.Context, id types.ID, recalculate Recalculate) error {
	return s.db.InTx(ctx, func(tx *sqlx.Tx) error {
		if err := s.LockOrders(ctx, tx, "id = ?", id); err != nil {
			return err
		}
		v, err := s.owned(ctx, tx, id, "无权限操作此记录", true)
		if err != nil {
			return err
		}
		now := types.Now()
		if v.SpoolID != nil && v.ActualWeight != nil {
			old, err := spool.Owned(ctx, tx, *v.SpoolID, "无权限查看此耗材", s.db.ForUpdate())
			if err != nil {
				return err
			}
			weight := decimal.Min(old.Used(), v.ActualWeight.Decimal)
			if err := old.AdjustWeight(ctx, tx, weight.Neg(), now, true); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "UPDATE spool_used_records SET is_delete=1,update_time=? WHERE id=? AND user_id=? AND is_delete=0", now, id, v.UserID); err != nil || v.OrderID == nil {
			return err
		}
		return recalculate(ctx, tx, v.UserID, *v.OrderID)
	})
}
