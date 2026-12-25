package record

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/shopspring/decimal"

	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

// Rates 是用户的打印计费参数。
type Rates struct {
	PowerWatt              types.Decimal `json:"powerWatt"`
	ElectricityPricePerKwh types.Decimal `json:"electricityPricePerKwh"`
	DepreciationPerHour    types.Decimal `json:"depreciationPerHour"`
}

// UserRates 只读取计费字段，缺失或无法解析时沿用默认值。
func UserRates(ctx context.Context, q database.Querier, userID types.ID) (Rates, error) {
	defaults := Rates{PowerWatt: types.Decimal{Decimal: decimal.NewFromInt(300)}, ElectricityPricePerKwh: types.Decimal{Decimal: decimal.New(5, -1)}}
	var raw []byte
	err := q.GetContext(ctx, &raw, "SELECT config_json FROM user_config WHERE user_id = ?", userID)
	if errors.Is(err, sql.ErrNoRows) {
		return defaults, nil
	}
	if err != nil {
		return Rates{}, err
	}
	rates := defaults
	if json.Unmarshal(raw, &rates) != nil {
		return defaults, nil
	}
	return rates, nil
}

func duration(r *Record) int64 {
	if r.StartTime == nil || r.EndTime == nil || r.EndTime.Before(r.StartTime.Time) {
		return 0
	}
	return r.EndTime.UnixMilli() - r.StartTime.UnixMilli()
}

func hours(millis int64, scale int32) decimal.Decimal {
	return decimal.NewFromInt(millis).DivRound(decimal.NewFromInt(3600000), scale)
}

func (rates Rates) fill(r *Record, price, net *types.Decimal) {
	h := hours(duration(r), 4)
	kw := rates.PowerWatt.DivRound(decimal.NewFromInt(1000), 6)
	electricity := h.Mul(kw).Mul(rates.ElectricityPricePerKwh.Decimal).Round(2)
	depreciation := h.Mul(rates.DepreciationPerHour.Decimal).Round(2)
	material := decimal.Zero
	if price != nil && net != nil && net.IsPositive() && r.ActualWeight != nil {
		material = price.Mul(r.ActualWeight.Decimal).DivRound(net.Decimal, 6)
	}
	r.ElectricityCost = &types.Decimal{Decimal: electricity}
	r.DepreciationCost = &types.Decimal{Decimal: depreciation}
	r.Cost = &types.Decimal{Decimal: material.Add(electricity).Add(depreciation).Round(2)}
}

// FillCost 按记录所属用户的设置和耗材价格重算成本，不写数据库。
func (s *Store) FillCost(ctx context.Context, q database.Querier, r *Record) error {
	if r == nil {
		return nil
	}
	if r.UserID == 0 {
		Rates{}.fill(r, nil, nil)
		return nil
	}
	rates, err := UserRates(ctx, q, r.UserID)
	if err != nil {
		return err
	}
	var price, net *types.Decimal
	if r.SpoolID != nil {
		err := q.QueryRowxContext(ctx, "SELECT price,net_weight FROM spools WHERE id=? AND user_id=? AND is_delete=0", *r.SpoolID, r.UserID).Scan(&price, &net)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	rates.fill(r, price, net)
	return nil
}
