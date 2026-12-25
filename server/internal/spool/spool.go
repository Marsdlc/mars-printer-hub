// Package spool 管理耗材。
package spool

import (
	"context"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

// Spool 是一卷耗材，字段与接口返回的格式相同。
type Spool struct {
	ID           types.ID       `db:"id" json:"id"`
	Name         string         `db:"name" json:"name"`
	MaterialType *string        `db:"material_type" json:"materialType"`
	Color        *string        `db:"color" json:"color"`
	Brand        *string        `db:"brand" json:"brand"`
	NetWeight    *types.Decimal `db:"net_weight" json:"netWeight"`
	SpoolWeight  *types.Decimal `db:"spool_weight" json:"spoolWeight"`
	UsedWeight   *types.Decimal `db:"used_weight" json:"usedWeight"`
	Price        *types.Decimal `db:"price" json:"price"`
	Remark       *string        `db:"remark" json:"remark"`
	Appearance   *int           `db:"appearance" json:"appearance"`
	// 剩余重量和百分比由净重和已用重量算出。
	RemainingWeight     types.Decimal `db:"-" json:"remainingWeight"`
	RemainingPercentage types.Decimal `db:"-" json:"remainingPercentage"`
	FirstUsedTime       *types.Time   `db:"first_used_time" json:"firstUsedTime"`
	LastUsedTime        *types.Time   `db:"last_used_time" json:"lastUsedTime"`
	UserID              types.ID      `db:"user_id" json:"userId"`
	CreateTime          types.Time    `db:"create_time" json:"createTime"`
	UpdateTime          types.Time    `db:"update_time" json:"updateTime"`
}

const columns = `id, name, material_type, color, brand, net_weight, spool_weight, used_weight, price, remark, appearance,
	first_used_time, last_used_time, user_id, create_time, update_time`

func (s *Spool) computeRemaining() {
	if s.NetWeight == nil {
		return
	}
	hundred := decimal.NewFromInt(100)
	s.RemainingWeight, s.RemainingPercentage = *s.NetWeight, types.Decimal{Decimal: hundred}
	if s.UsedWeight == nil {
		return
	}
	s.RemainingWeight = types.Decimal{Decimal: s.NetWeight.Sub(s.UsedWeight.Decimal)}
	if s.NetWeight.IsPositive() {
		s.RemainingPercentage = types.Decimal{Decimal: s.RemainingWeight.DivRound(s.NetWeight.Decimal, 4).Mul(hundred).Round(2)}
	}
}

// Find 查询多卷耗材，结果按 ID 索引，已删除的不返回。
func Find(ctx context.Context, db database.Querier, ids []types.ID) (map[types.ID]*Spool, error) {
	found := map[types.ID]*Spool{}
	if len(ids) == 0 {
		return found, nil
	}
	query, args, err := sqlx.In("SELECT "+columns+" FROM spools WHERE is_delete = 0 AND id IN (?)", ids)
	if err != nil {
		return nil, err
	}
	var spools []*Spool
	if err := db.SelectContext(ctx, &spools, query, args...); err != nil {
		return nil, err
	}
	for _, s := range spools {
		s.computeRemaining()
		found[s.ID] = s
	}
	return found, nil
}
