package spool

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

type priceRange struct {
	Label string `json:"priceRange"`
	Min   int    `json:"minPrice"`
	Max   *int   `json:"maxPrice"`
	Count int    `json:"count"`
}

type day struct {
	Date   string        `json:"date"`
	Count  int           `json:"count"`
	Amount types.Decimal `json:"amount"`
}

type usage struct {
	Unused   int `json:"unused"`
	InUse    int `json:"inUse"`
	Finished int `json:"finished"`
}

type summary struct {
	Count        int            `json:"totalCount"`
	Price        types.Decimal  `json:"totalPrice"`
	Net          types.Decimal  `json:"totalNetWeight"`
	Used         types.Decimal  `json:"totalUsedWeight"`
	Remaining    types.Decimal  `json:"totalRemainingWeight"`
	Cost         types.Decimal  `json:"totalCost"`
	Electricity  types.Decimal  `json:"totalElectricityCost"`
	Depreciation types.Decimal  `json:"totalDepreciationCost"`
	Materials    map[string]int `json:"materialTypeDistribution"`
	Brands       map[string]int `json:"brandDistribution"`
	Colors       map[string]int `json:"colorDistribution"`
	Appearances  map[string]int `json:"appearanceDistribution"`
	Usage        *usage         `json:"usageStatusDistribution"`
	Prices       []priceRange   `json:"priceRangeDistribution"`
	Days         []day          `json:"recent30DaysInboundStats"`
}

func add(total *types.Decimal, value *types.Decimal) {
	if value != nil {
		total.Decimal = total.Add(value.Decimal)
	}
}

func summarize(rows []Spool, today time.Time) summary {
	out := summary{Count: len(rows), Days: make([]day, 30)}
	days := map[string]*day{}
	for i := range out.Days {
		date := today.AddDate(0, 0, i-29).Format(time.DateOnly)
		out.Days[i].Date = date
		days[date] = &out.Days[i]
	}
	if len(rows) == 0 {
		return out
	}
	out.Materials, out.Brands, out.Colors, out.Appearances = map[string]int{}, map[string]int{}, map[string]int{}, map[string]int{}
	out.Usage = &usage{}
	out.Prices = []priceRange{}
	count := func(m map[string]int, k *string) {
		if !api.Blank(k) {
			m[*k]++
		}
	}
	for _, v := range rows {
		add(&out.Price, v.Price)
		add(&out.Net, v.NetWeight)
		add(&out.Used, v.UsedWeight)
		count(out.Materials, v.MaterialType)
		count(out.Brands, v.Brand)
		count(out.Colors, v.Color)
		a := 0
		if v.Appearance != nil {
			a = *v.Appearance
		}
		out.Appearances[strconv.Itoa(a)]++
		if v.UsedWeight == nil || v.UsedWeight.IsZero() {
			out.Usage.Unused++
		}
		if v.UsedWeight != nil && v.NetWeight != nil && v.UsedWeight.GreaterThanOrEqual(v.NetWeight.Decimal) {
			out.Usage.Finished++
		}
		if d := days[v.CreateTime.In(today.Location()).Format(time.DateOnly)]; d != nil {
			d.Count++
			add(&d.Amount, v.Price)
		}
		if v.Price != nil {
			if len(out.Prices) == 0 {
				for i, label := range []string{"0-10元", "10-20元", "20-30元", "30-40元", "40-50元", ">50元"} {
					p := priceRange{Label: label, Min: i * 10}
					if i < 5 {
						p.Max = new(i*10 + 10)
					}
					out.Prices = append(out.Prices, p)
				}
			}
			if !v.Price.IsNegative() {
				for i, p := range out.Prices {
					if p.Max == nil || v.Price.LessThan(decimal.NewFromInt(int64(*p.Max))) {
						out.Prices[i].Count++
						break
					}
				}
			}
		}
	}
	out.Usage.InUse = out.Count - out.Usage.Unused - out.Usage.Finished
	out.Remaining.Decimal = out.Net.Sub(out.Used.Decimal)
	return out
}

func (s *Store) summary(_ http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	q := r.URL.Query()
	var tail string
	switch strings.ToLower(strings.TrimSpace(q.Get("excludeFinished"))) {
	case "true", "1", "yes", "on":
		tail = " AND (net_weight IS NULL OR used_weight IS NULL OR used_weight<net_weight)"
	case "", "false", "0", "no", "off":
	default:
		return nil, api.Fail(api.CodeSystem, "系统错误")
	}
	args := []any{}
	for _, filter := range [][2]string{{"brand", "brand"}, {"materialType", "material_type"}} {
		if v := strings.TrimSpace(q.Get(filter[0])); v != "" {
			tail += " AND " + filter[1] + "=?"
			args = append(args, v)
		}
	}
	spools, err := s.selectSpools(ctx, tail, args...)
	if err != nil {
		return nil, err
	}
	out := summarize(spools, time.Now())
	// 成本按用户的全部记录累计，不受库存筛选影响。逐条累加避免 SQLite 的浮点 SUM。
	rows, err := s.db.QueryContext(ctx, "SELECT cost,electricity_cost,depreciation_cost FROM spool_used_records WHERE "+owned, api.UserID(ctx))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var cost, electricity, depreciation *types.Decimal
		if err := rows.Scan(&cost, &electricity, &depreciation); err != nil {
			return nil, err
		}
		add(&out.Cost, cost)
		add(&out.Electricity, electricity)
		add(&out.Depreciation, depreciation)
	}
	return out, rows.Err()
}
