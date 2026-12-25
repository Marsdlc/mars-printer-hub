package spool

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
)

const owned = "user_id=? AND is_delete=0"
const bound = "id IN (SELECT spool_id FROM ams_slots WHERE user_id=? AND spool_id IS NOT NULL)"

func (s *Store) selectSpools(ctx context.Context, tail string, args ...any) ([]Spool, error) {
	out := []Spool{}
	err := s.db.SelectContext(ctx, &out, "SELECT "+columns+" FROM spools WHERE "+owned+tail, append([]any{api.UserID(ctx)}, args...)...)
	for i := range out {
		out[i].computeRemaining()
	}
	return out, err
}

// Latest 查询最近添加的五卷耗材。
func (s *Store) Latest(ctx context.Context) ([]Spool, error) {
	return s.selectSpools(ctx, " ORDER BY create_time DESC,id LIMIT 5")
}

// LowStock 查询剩余量大于零且不足一成的耗材。
func (s *Store) LowStock(ctx context.Context) ([]Spool, error) {
	return s.selectSpools(ctx, " AND net_weight>used_weight AND (net_weight-used_weight)*10<net_weight ORDER BY used_weight DESC,id")
}

func (s *Store) list(name string) api.Handler {
	return func(_ http.ResponseWriter, r *http.Request) (any, error) {
		ctx := r.Context()
		switch name {
		case "latest5":
			return s.Latest(ctx)
		case "bound":
			return s.selectSpools(ctx, " AND "+bound+" ORDER BY id", api.UserID(ctx))
		case "available":
			return s.selectSpools(ctx, " AND net_weight>COALESCE(used_weight,0) ORDER BY id")
		case "available/with-id":
			id, err := api.QueryID(r, "spoolId")
			if err != nil {
				if r.URL.Query().Get("spoolId") == "" {
					return nil, err
				}
				return nil, api.Fail(api.CodeSystem, "系统错误")
			}
			return s.selectSpools(ctx, " AND (id=? OR net_weight>COALESCE(used_weight,0)) ORDER BY id", id)
		default:
			return s.selectSpools(ctx, " ORDER BY (net_weight=used_weight),net_weight-used_weight,id")
		}
	}
}

func (s *Store) options(_ http.ResponseWriter, r *http.Request) (any, error) {
	out := struct {
		Materials   []string `json:"materialTypes"`
		Brands      []string `json:"brand"`
		Appearances []int    `json:"appearance"`
	}{[]string{}, []string{}, []int{}}
	for _, item := range []struct {
		col  string
		dest any
	}{{"material_type", &out.Materials}, {"brand", &out.Brands}, {"appearance", &out.Appearances}} {
		query := "SELECT " + item.col + " FROM spools WHERE " + owned + " AND " + item.col + " IS NOT NULL GROUP BY " + item.col + " ORDER BY COUNT(*) DESC," + item.col + " DESC"
		if err := s.db.SelectContext(r.Context(), item.dest, query, api.UserID(r.Context())); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Store) page(_ http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	f := api.Form{Values: r.URL.Query()}
	page := f.Paging()
	tail := ""
	args := []any{}
	add := func(condition string, values ...any) { tail += " AND " + condition; args = append(args, values...) }
	if id := f.Number("id", 64); id != nil {
		add("id=?", *id)
	}
	for _, key := range []string{"name", "brand"} {
		if v := f.Get(key); strings.TrimSpace(v) != "" {
			add(key+" LIKE ?", "%"+v+"%")
		}
	}
	if k := strings.TrimSpace(f.Get("keyword")); k != "" {
		if id, err := strconv.ParseUint(k, 10, 63); err == nil {
			add("(id=? OR name LIKE ?)", id, "%"+k+"%")
		} else {
			add("name LIKE ?", "%"+k+"%")
		}
	}
	for _, filter := range []struct{ key, col string }{{"materialType", "material_type"}, {"appearance", "appearance"}} {
		vals := f.Values[filter.key]
		if len(vals) == 1 {
			vals = strings.Split(vals[0], ",")
		}
		var items []any
		for _, v := range vals {
			v = strings.TrimSpace(v)
			if v == "" {
				continue
			}
			if filter.key == "appearance" {
				n, err := strconv.ParseInt(v, 10, 32)
				if err != nil {
					return nil, api.Fail(api.CodeParams, fmt.Sprintf(`Failed to convert property value of type 'java.lang.String' to required type 'java.util.List' for property 'appearance'; For input string: "%s"`, v))
				}
				items = append(items, n)
			} else {
				items = append(items, v)
			}
		}
		if len(items) > 0 {
			cond, values, err := sqlx.In(filter.col+" IN (?)", items)
			if err != nil {
				return nil, err
			}
			add(cond, values...)
		}
	}
	for _, filter := range []struct{ key, op string }{{"minPrice", ">="}, {"maxPrice", "<="}} {
		if v := f.Get(filter.key); v != "" {
			price, err := decimal.NewFromString(v)
			if err != nil {
				bad := strings.IndexFunc(v, func(r rune) bool { return !strings.ContainsRune("0123456789.eE+-", r) })
				reason := "No digits found."
				if bad >= 0 {
					reason = fmt.Sprintf("Character %c is neither a decimal digit number, decimal point, nor \"e\" notation exponential mark.", []rune(v[bad:])[0])
				}
				return nil, api.Fail(api.CodeParams, fmt.Sprintf("Failed to convert property value of type 'java.lang.String' to required type 'java.math.BigDecimal' for property '%s'; %s", filter.key, reason))
			}
			add("price"+filter.op+"?", price)
		}
	}
	if status := f.Number("status", 32); status != nil {
		switch *status {
		case 0:
			add("used_weight=0")
		case 1:
			add(bound, api.UserID(ctx))
		case 2:
			add("used_weight>=net_weight")
		case 3:
			add("used_weight<net_weight")
		}
	}
	if f.Err != nil {
		return nil, f.Err
	}
	sort := f.Sort(map[string]string{"name": "name", "id": "id", "materialType": "material_type", "price": "price", "appearance": "appearance", "remainingWeight": "(net_weight-used_weight)"}, "last_used_time DESC,id DESC")
	var total int64
	if err := s.db.GetContext(ctx, &total, "SELECT COUNT(*) FROM spools WHERE "+owned+tail, append([]any{api.UserID(ctx)}, args...)...); err != nil {
		return nil, err
	}
	rows, err := s.selectSpools(ctx, tail+" ORDER BY "+sort+" LIMIT ? OFFSET ?", append(args, page.Size, page.Offset())...)
	return api.NewPage(page, total, rows), err
}
