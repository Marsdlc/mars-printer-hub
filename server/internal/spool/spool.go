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
	return find(ctx, db, nil, ids)
}

// FindOwned 按所属用户查询多卷耗材，避免错误的历史关联暴露其他用户的数据。
func FindOwned(ctx context.Context, db database.Querier, userID types.ID, ids []types.ID) (map[types.ID]*Spool, error) {
	// 按耗材列出记录时，同一卷可能对应成千上万条记录。
	seen := make(map[types.ID]bool)
	unique := make([]types.ID, 0)
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			unique = append(unique, id)
		}
	}
	return find(ctx, db, &userID, unique)
}

// Prices 返回用户的耗材，包括已删除的，用来计算以前的成本。
func Prices(ctx context.Context, db database.Querier, userID types.ID, ids []types.ID) (map[types.ID]*Spool, error) {
	return query(ctx, db, "1 = 1", &userID, ids)
}

func find(ctx context.Context, db database.Querier, userID *types.ID, ids []types.ID) (map[types.ID]*Spool, error) {
	return query(ctx, db, "is_delete = 0", userID, ids)
}

func query(ctx context.Context, db database.Querier, where string, userID *types.ID, ids []types.ID) (map[types.ID]*Spool, error) {
	found := map[types.ID]*Spool{}
	if len(ids) == 0 {
		return found, nil
	}
	query, args, err := sqlx.In("SELECT "+columns+" FROM spools WHERE "+where+" AND id IN (?)", ids)
	if err != nil {
		return nil, err
	}
	if userID != nil {
		query += " AND user_id=?"
		args = append(args, *userID)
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

// Used 返回已用重量，旧数据中的空值按零处理。
func (s *Spool) Used() decimal.Decimal {
	if s.UsedWeight == nil {
		return decimal.Zero
	}
	return s.UsedWeight.Decimal
}

// AdjustWeight 在已锁定的耗材上原子增减用量。按两个操作数中较细的精度消除
// 数据库加法产生的尾差，例如 0.1 + 0.2。迁移记录不改变首次和末次使用时间。
func (s *Spool) AdjustWeight(ctx context.Context, q database.Querier, delta decimal.Decimal, now types.Time, touch bool) error {
	scale := max(0, -s.Used().Exponent(), -delta.Exponent())
	query := "UPDATE spools SET used_weight=ROUND(COALESCE(used_weight,0)+?,?),update_time=?"
	args := []any{delta, scale, now}
	if touch {
		query += ",first_used_time=COALESCE(first_used_time,?),last_used_time=?"
		args = append(args, now, now)
	}
	_, err := q.ExecContext(ctx, query+" WHERE id=? AND user_id=? AND is_delete=0", append(args, s.ID, s.UserID)...)
	return err
}
