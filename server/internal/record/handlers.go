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

// Recalculate 在记录迁移的事务内刷新关联订单。
type Recalculate func(ctx context.Context, q database.Querier, userID, orderID types.ID) error

func (s *Store) Register(router *api.Router, recalculate Recalculate) {
	router.Handle("GET /api/record/list/page", s.page)
	router.Handle("GET /api/record/list/by-spool/{spoolId}", s.bySpool)
	router.Handle("GET /api/record/list/by-order/{orderId}", s.byOrder)
	router.Handle("GET /api/record/list/snapshot/{recordId}", s.snapshots)
	router.Handle("GET /api/record/{id}", s.detail)
	router.Handle("DELETE /api/record/delete/{id}", s.remove)
	router.Handle("PUT /api/record/transfer/{id}/{newSpoolId}", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		id, err := api.SpringPathID(r, "id")
		if err != nil {
			return nil, err
		}
		target, err := api.SpringPathID(r, "newSpoolId")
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

func (s *Store) transfer(ctx context.Context, id, target types.ID, recalculate Recalculate) error {
	return s.db.InTx(ctx, func(tx *sqlx.Tx) error {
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

func (s *Store) remove(_ http.ResponseWriter, r *http.Request) (any, error) {
	id, err := api.SpringPathID(r, "id")
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	return true, s.db.InTx(ctx, func(tx *sqlx.Tx) error {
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
			used := old.Used()
			weight := decimal.Min(used, v.ActualWeight.Decimal)
			if old.NetWeight != nil && used.Sub(weight).GreaterThan(old.NetWeight.Decimal) {
				return api.Fail(api.CodeParams, "使用重量超过耗材净重")
			}
			if err := old.AdjustWeight(ctx, tx, weight.Neg(), now, true); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, "UPDATE spool_used_records SET is_delete=1,update_time=? WHERE id=? AND user_id=? AND is_delete=0", now, id, v.UserID)
		return err
	})
}
