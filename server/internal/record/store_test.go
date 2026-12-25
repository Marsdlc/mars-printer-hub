package record

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
	"github.com/Marsdlc/mars-printer-hub/server/internal/testdb"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

func TestTaskLifecycle(t *testing.T) {
	testdb.EachMigrated(t, func(t *testing.T, db *database.DB) {
		ctx := t.Context()
		store := NewStore(db)
		if _, err := db.Exec(`INSERT INTO spools(id,user_id,name,price,net_weight) VALUES(1,1,'PLA',59.9,1000),(2,2,'ABS',80,500)`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO user_config(user_id,config_json) VALUES(1,'{"powerWatt":350,"electricityPricePerKwh":0.65,"depreciationPerHour":0.25}')`); err != nil {
			t.Fatal(err)
		}
		start := types.Now()
		r := Record{UserID: 1, SpoolID: new(types.ID(1)), TaskID: new(types.ID(19)), AMSRef: new(0), Status: StatusPrinting, StartTime: &start, ActualWeight: &types.Decimal{Decimal: decimal.NewFromInt(50)}}
		if err := db.InTx(ctx, func(tx *sqlx.Tx) error {
			if err := store.Save(ctx, tx, &r); err != nil {
				return err
			}
			r.EndTime = &types.Time{Time: start.Add(90 * time.Minute)}
			r.Status = StatusSuccess
			if err := store.FillCost(ctx, tx, &r); err != nil {
				return err
			}
			return store.Save(ctx, tx, &r)
		}); err != nil {
			t.Fatal(err)
		}
		saved, err := store.FindTask(ctx, db, 19, 0)
		if err != nil || saved == nil || saved.ID != r.ID || saved.Status != 2 || saved.Cost.String() != "3.72" || saved.ElectricityCost.String() != "0.34" || saved.DepreciationCost.String() != "0.38" {
			t.Fatal(saved, err)
		}
		r.UserID = 2
		if err := store.Save(ctx, db, &r); !errors.Is(err, sql.ErrNoRows) {
			t.Fatal("不应更新其他用户的记录", err)
		}
		if err := store.FillCost(ctx, db, &r); err != nil || r.Cost.String() != "0.23" {
			t.Fatal("默认电价，不能计入他人耗材", r.Cost, err)
		}
		saved.Deleted = true
		if err := store.Save(ctx, db, saved); err != nil {
			t.Fatal(err)
		}
		if row, err := store.FindTask(ctx, db, 19, 0); err != nil || row == nil || !row.Deleted {
			t.Fatal(row, err)
		}
		if row, err := store.FindTask(ctx, db, 19, 1); err != nil || row != nil {
			t.Fatal(row, err)
		}
	})
}
