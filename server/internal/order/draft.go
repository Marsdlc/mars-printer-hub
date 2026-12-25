package order

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

type consumable struct {
	Material *int           `json:"material"`
	Weight   *int           `json:"weight"`
	Price    *types.Decimal `json:"price"`
}

type quote struct {
	Logistics *types.Decimal `json:"logistics"`
	Design    *types.Decimal `json:"design"`
	Other     *types.Decimal `json:"other"`
}

type draft struct {
	ID               types.ID       `json:"id"`
	Timestamp        *types.ID      `json:"timestamp"`
	OrderName        *string        `json:"orderName"`
	CustomerName     *string        `json:"customerName"`
	PrintDuration    *int           `json:"printDuration"`
	Power            *int           `json:"power"`
	ElectricityPrice *types.Decimal `json:"electricityPrice"`
	LaborHourlyRate  *types.Decimal `json:"laborHourlyRate"`
	Consumables      []*consumable  `json:"consumables"`
	FinalQuote       *quote         `json:"finalQuote"`
	TotalIncome      *types.Decimal `json:"totalIncome"`
}

const draftLimit = 20

func draftCutoff(now types.Time) types.Time { return types.Time{Time: now.Add(-14 * 24 * time.Hour)} }

func (s *Store) addDraft(w http.ResponseWriter, r *http.Request) (any, error) {
	d, err := api.Bind[draft](w, r)
	if err != nil {
		return nil, err
	}
	return true, s.saveDraft(r.Context(), api.UserID(r.Context()), d, types.Now())
}

func (s *Store) saveDraft(ctx context.Context, userID types.ID, d draft, now types.Time) error {
	return s.db.InTx(ctx, func(tx *sqlx.Tx) error {
		// 同一用户的新增串行执行，避免两个请求各自读取到 19 条后同时插入。
		var owner types.ID
		if err := tx.GetContext(ctx, &owner, "SELECT id FROM user WHERE id=? AND is_delete=0"+s.db.ForUpdate(), userID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM order_draft WHERE user_id=? AND create_time<=?", owner, draftCutoff(now)); err != nil {
			return err
		}
		d.ID = types.ID(time.Now().UnixNano())
		content, err := json.Marshal(d)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO order_draft(id,user_id,content,create_time) VALUES(?,?,?,?)", d.ID, owner, string(content), now); err != nil {
			return err
		}
		var ids []types.ID
		if err := tx.SelectContext(ctx, &ids, "SELECT id FROM order_draft WHERE user_id=? ORDER BY create_time DESC,id DESC", owner); err != nil {
			return err
		}
		if len(ids) <= draftLimit {
			return nil
		}
		query, args, err := sqlx.In("DELETE FROM order_draft WHERE user_id=? AND id IN (?)", owner, ids[draftLimit:])
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, query, args...)
		return err
	})
}

func (s *Store) drafts(_ http.ResponseWriter, r *http.Request) (any, error) {
	return s.listDrafts(r.Context(), api.UserID(r.Context()), types.Now())
}

func (s *Store) listDrafts(ctx context.Context, userID types.ID, now types.Time) ([]draft, error) {
	cutoff := draftCutoff(now)
	if _, err := s.db.ExecContext(ctx, "DELETE FROM order_draft WHERE user_id=? AND create_time<=?", userID, cutoff); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT id,content FROM order_draft WHERE user_id=? AND create_time>? ORDER BY create_time DESC,id DESC LIMIT ?", userID, cutoff, draftLimit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []draft{}
	for rows.Next() {
		var id types.ID
		var data []byte
		if err := rows.Scan(&id, &data); err != nil {
			return nil, err
		}
		var item draft
		if err := json.Unmarshal(data, &item); err != nil {
			return nil, err
		}
		item.ID = id
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Store) deleteDraft(_ http.ResponseWriter, r *http.Request) (any, error) {
	id, err := api.SpringPathID(r, "id")
	if err != nil {
		return nil, err
	}
	_, err = s.db.ExecContext(r.Context(), "DELETE FROM order_draft WHERE user_id=? AND id=?", api.UserID(r.Context()), id)
	return true, err
}
