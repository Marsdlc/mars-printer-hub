package order

import (
	"testing"
	"time"

	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
	"github.com/Marsdlc/mars-printer-hub/server/internal/record"
	"github.com/Marsdlc/mars-printer-hub/server/internal/testdb"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

func TestRecalculateWithoutLogin(t *testing.T) {
	testdb.EachMigrated(t, func(t *testing.T, db *database.DB) {
		for _, stmt := range []string{
			"INSERT INTO order_info(id,user_id) VALUES(1,1),(2,2)",
			"INSERT INTO spools(id,user_id,name,price,net_weight) VALUES(1,1,'PLA',10,1000),(2,2,'ABS',80,200)",
			`INSERT INTO spool_used_records(user_id,spool_id,order_id,task_id,ams_ref,actual_weight,status,start_time,end_time,is_delete) VALUES
				(1,1,1,1,0,0.5,2,'2020-01-01 09:00:00','2020-01-01 10:30:00',0),
				(1,1,1,1,1,0.5,2,'2020-01-01 09:00:00','2020-01-01 10:30:00',0),
				(1,2,1,2,0,10,4,NULL,NULL,0),
				(1,1,1,3,0,20,2,'2020-01-01 07:00:00','2020-01-01 10:30:00',1),
				(2,2,1,4,0,20,2,'2020-01-01 06:00:00','2020-01-01 10:30:00',0)`,
		} {
			if _, err := db.Exec(stmt); err != nil {
				t.Fatal(err)
			}
		}
		store := NewStore(db, record.NewStore(db))
		if err := store.Recalculate(t.Context(), 1); err != nil {
			t.Fatal(err)
		}
		var row view
		if err := db.Get(&row, "SELECT material_cost,electricity_cost,start_time FROM order_info WHERE id=1"); err != nil {
			t.Fatal(err)
		}
		if row.Material.String() != "0.02" || row.Electricity.String() != "0.23" || row.StartTime.Hour() != 9 {
			t.Fatal(row.Material, row.Electricity, row.StartTime)
		}
		db.MustExec("UPDATE order_info SET material_cost=9 WHERE id=1")
		if err := store.RecalculateTx(t.Context(), db, 2, 1); err != nil {
			t.Fatal(err)
		}
		if err := db.Get(&row, "SELECT material_cost FROM order_info WHERE id=1"); err != nil || row.Material.String() != "9" {
			t.Fatal("不能重算其他用户的订单", row.Material, err)
		}
		if err := store.Recalculate(t.Context(), 99); err == nil {
			t.Fatal("未找到订单")
		}
	})
}

func TestDraftLimitAndExpiry(t *testing.T) {
	testdb.EachMigrated(t, func(t *testing.T, db *database.DB) {
		if _, err := db.Exec("INSERT INTO user(id,username,password) VALUES(1,'one','mock'),(2,'two','mock')"); err != nil {
			t.Fatal(err)
		}
		ctx := t.Context()
		s := NewStore(db, nil)
		now := types.Now()
		for i := range 21 {
			if err := s.saveDraft(ctx, 1, draft{ID: 123, PrintDuration: &i}, now); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.saveDraft(ctx, 2, draft{}, now); err != nil {
			t.Fatal(err)
		}
		drafts, err := s.listDrafts(ctx, 1, types.Time{Time: now.Add(14*24*time.Hour - time.Millisecond)})
		if err != nil || len(drafts) != 20 || *drafts[0].PrintDuration != 20 || *drafts[19].PrintDuration != 1 || drafts[0].ID == 123 {
			t.Fatal(drafts, err)
		}
		var count int
		if err := db.Get(&count, "SELECT COUNT(*) FROM order_draft WHERE user_id=1"); err != nil || count != 20 {
			t.Fatal(count, err)
		}
		if got, err := s.listDrafts(ctx, 1, types.Time{Time: now.Add(14 * 24 * time.Hour)}); err != nil || len(got) != 0 {
			t.Fatal(got, err)
		}
		if got, err := s.listDrafts(ctx, 2, now); err != nil || len(got) != 1 {
			t.Fatal(got, err)
		}
		// 访问过期草稿后不再保存正文。
		if err := db.Get(&count, "SELECT COUNT(*) FROM order_draft WHERE user_id=1"); err != nil || count != 0 {
			t.Fatal(count, err)
		}
	})
}
