package record

import (
	"context"
	"net/http"
	"strings"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/spool"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

type view struct {
	Record
	StatusText *string      `json:"statusText"`
	DeviceName *string      `json:"deviceName"`
	Spool      *spool.Spool `json:"spoolVO"`
}

func statusText(status int) *string {
	switch status {
	case StatusSuccess:
		return new("成功")
	case StatusCancel:
		return new("已取消")
	case StatusPrinting:
		return new("正在打印")
	}
	return nil
}

func (s *Store) views(ctx context.Context, records []Record, includeSpool bool) ([]view, error) {
	out := make([]view, len(records))
	if len(records) == 0 {
		return out, nil
	}
	userID := api.UserID(ctx)
	ids := []types.ID{}
	needCost := false
	for _, v := range records {
		if v.Cost == nil {
			needCost = true
		}
		if v.SpoolID != nil && (includeSpool || v.Cost == nil) {
			ids = append(ids, *v.SpoolID)
		}
	}
	spools, err := spool.FindOwned(ctx, s.db, userID, ids)
	if err != nil {
		return nil, err
	}
	var rates Rates
	if needCost {
		rates, err = UserRates(ctx, s.db, userID)
		if err != nil {
			return nil, err
		}
	}
	var printers []struct {
		DeviceID string `db:"device_id"`
		Name     string
	}
	if err := s.db.SelectContext(ctx, &printers, "SELECT device_id,name FROM printers WHERE user_id=?", userID); err != nil {
		return nil, err
	}
	names := map[string]*string{}
	for _, p := range printers {
		names[p.DeviceID] = &p.Name
	}
	for i, v := range records {
		var item *spool.Spool
		if v.SpoolID != nil {
			item = spools[*v.SpoolID]
		}
		if v.Cost == nil {
			if item != nil {
				rates.fill(&v, item.Price, item.NetWeight)
			} else {
				rates.fill(&v, nil, nil)
			}
		}
		if !includeSpool {
			item = nil
		}
		out[i] = view{Record: v, StatusText: statusText(v.Status), Spool: item}
		if !api.Blank(v.DeviceID) {
			out[i].DeviceName = names[*v.DeviceID]
		}
	}
	return out, nil
}

const base = " FROM spool_used_records WHERE user_id=? AND is_delete=0"

// billable 比 base 多了随整卷耗材一起删除的记录：删除时两者的 update_time 相同。这些耗材确实用掉了，仍要计入订单成本。
const billable = ` FROM spool_used_records WHERE user_id=? AND (is_delete=0 OR EXISTS (SELECT 1 FROM spools s
	WHERE s.id=spool_used_records.spool_id AND s.is_delete=1 AND s.update_time=spool_used_records.update_time))`
const newest = " ORDER BY create_time DESC,id DESC"

func (s *Store) list(ctx context.Context, where string, args []any, limit string, include bool) ([]view, error) {
	var rows []Record
	if err := s.db.SelectContext(ctx, &rows, "SELECT "+columns+base+where+newest+limit, args...); err != nil {
		return nil, err
	}
	return s.views(ctx, rows, include)
}

func (s *Store) page(_ http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	f := api.Form{Values: r.URL.Query()}
	p := f.Paging()
	where := ""
	args := []any{api.UserID(ctx)}
	if v := f.Get("title"); strings.TrimSpace(v) != "" {
		where += " AND title LIKE ?"
		args = append(args, "%"+v+"%")
	}
	if v := f.Get("deviceId"); strings.TrimSpace(v) != "" {
		where += " AND device_id=?"
		args = append(args, v)
	}
	for _, k := range []struct {
		key, col string
		bits     int
	}{{"spoolId", "spool_id", 64}, {"status", "status", 32}, {"orderId", "order_id", 64}} {
		if n := f.Number(k.key, k.bits); n != nil {
			where += " AND " + k.col + "=?"
			args = append(args, *n)
		}
	}
	if bind := f.Number("isBindOrder", 32); bind != nil {
		switch *bind {
		case 0:
			where += " AND order_id IS NULL"
		case 1:
			where += " AND order_id IS NOT NULL"
		}
	}
	if f.Err != nil {
		return nil, f.Err
	}
	var total int64
	if err := s.db.GetContext(ctx, &total, "SELECT COUNT(*)"+base+where, args...); err != nil {
		return nil, err
	}
	rows, err := s.list(ctx, where, append(args, p.Size, p.Offset()), " LIMIT ? OFFSET ?", false)
	return api.NewPage(p, total, rows), err
}

func (s *Store) bySpool(_ http.ResponseWriter, r *http.Request) (any, error) {
	id, err := api.PathID(r, "spoolId")
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	if _, err := spool.Owned(ctx, s.db, id, "无权限查看此耗材", ""); err != nil {
		return nil, err
	}
	return s.list(ctx, " AND spool_id=?", []any{api.UserID(ctx), id}, "", true)
}

func (s *Store) byOrder(_ http.ResponseWriter, r *http.Request) (any, error) {
	id, err := api.PathID(r, "orderId")
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	return s.list(ctx, " AND order_id=? AND EXISTS(SELECT 1 FROM order_info WHERE id=? AND user_id=? AND is_delete=0)", []any{api.UserID(ctx), id, id, api.UserID(ctx)}, "", true)
}

func (s *Store) detail(_ http.ResponseWriter, r *http.Request) (any, error) {
	id, err := api.PathID(r, "id")
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	v, err := s.owned(ctx, s.db, id, "无权限查看此记录", false)
	if err != nil {
		return nil, err
	}
	rows, err := s.views(ctx, []Record{*v}, false)
	if err != nil {
		return nil, err
	}
	return rows[0], nil
}

func (s *Store) snapshots(_ http.ResponseWriter, r *http.Request) (any, error) {
	id, err := api.PathID(r, "recordId")
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	if _, err := s.owned(ctx, s.db, id, "无权限查看此记录", false); err != nil {
		return nil, err
	}
	rows := []Snapshot{}
	err = s.db.SelectContext(ctx, &rows, `SELECT id,record_id,percent,image_url,create_time FROM spool_used_snapshots
		WHERE record_id=? AND EXISTS(SELECT 1 FROM spool_used_records WHERE id=? AND user_id=? AND is_delete=0) ORDER BY percent DESC`, id, id, api.UserID(ctx))
	return rows, err
}
