package spool

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

func TestInboundDatesAndPriceRanges(t *testing.T) {
	now := time.Date(2026, 1, 2, 1, 0, 0, 0, time.Local)
	var items []Spool
	for i, price := range []string{"9.99", "10", "19.99", "50", "90.02"} {
		items = append(items, Spool{Price: &types.Decimal{Decimal: decimal.RequireFromString(price)}, CreateTime: types.Time{Time: now.AddDate(0, 0, []int{-30, -29, -29, -1, 0}[i])}})
	}
	v := summarize(items, now)
	if len(v.Days) != 30 || v.Days[0].Count != 2 || v.Days[0].Amount.String() != "29.99" || v.Days[28].Amount.String() != "50" || v.Days[29].Date != "2026-01-02" || v.Days[29].Count != 1 {
		t.Fatal(v.Days)
	}
	if v.Price.String() != "180" || v.Prices[0].Count != 1 || v.Prices[1].Count != 2 || v.Prices[5].Count != 2 {
		t.Fatal(v.Price, v.Prices)
	}
}
