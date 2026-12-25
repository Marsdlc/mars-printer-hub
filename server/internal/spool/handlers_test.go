package spool_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
	"github.com/Marsdlc/mars-printer-hub/server/internal/record"
	"github.com/Marsdlc/mars-printer-hub/server/internal/spool"
	"github.com/Marsdlc/mars-printer-hub/server/internal/testdb"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

type auth struct{}

func (auth) Authenticate(*http.Request) (types.ID, error) { return 1, nil }

func TestConcurrentUseAndRollback(t *testing.T) {
	testdb.EachMigrated(t, func(t *testing.T, db *database.DB) {
		if _, err := db.Exec("INSERT INTO spools(id,user_id,name,net_weight,used_weight,price) VALUES(1,1,'PLA',5,0,20)"); err != nil {
			t.Fatal(err)
		}
		service := spool.NewStore(db)
		records := record.NewStore(db)
		use := func(handler http.Handler) int {
			req := httptest.NewRequest("POST", "/api/spool/use", strings.NewReader(`{"spoolId":1,"usedWeight":1.25}`))
			res := httptest.NewRecorder()
			handler.ServeHTTP(res, req)
			var body struct{ Code int }
			if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
				t.Error(err)
				return -1
			}
			return body.Code
		}
		failed := api.NewRouter(auth{}, nil, http.NotFoundHandler())
		service.Register(failed, func(ctx context.Context, q database.Querier, user, id types.ID, weight *types.Decimal, now types.Time) error {
			if err := records.ManualUse(ctx, q, user, id, weight, now); err != nil {
				return err
			}
			return api.Fail(api.CodeOperation, "模拟写入失败")
		}, nil)
		if code := use(failed); code != api.CodeOperation {
			t.Fatal(code)
		}
		router := api.NewRouter(auth{}, nil, http.NotFoundHandler())
		service.Register(router, records.ManualUse, nil)
		results := make(chan int, 8)
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() { results <- use(router) })
		}
		wg.Wait()
		close(results)
		counts := map[int]int{}
		for code := range results {
			counts[code]++
		}
		if counts[0] != 4 || counts[api.CodeParams] != 4 {
			t.Fatal(counts)
		}
		var weight types.Decimal
		var rows int
		if err := db.Get(&weight, "SELECT used_weight FROM spools WHERE id=1"); err != nil || weight.String() != "5" {
			t.Fatal(weight, err)
		}
		if err := db.Get(&rows, "SELECT COUNT(*) FROM spool_used_records"); err != nil || rows != 4 {
			t.Fatal(rows, err)
		}
	})
}

func TestDecimalWeightAtLimit(t *testing.T) {
	testdb.EachMigrated(t, func(t *testing.T, db *database.DB) {
		if _, err := db.Exec("INSERT INTO spools(id,user_id,name,net_weight,used_weight) VALUES(1,1,'PLA',0.3,0.1)"); err != nil {
			t.Fatal(err)
		}
		router := api.NewRouter(auth{}, nil, http.NotFoundHandler())
		spool.NewStore(db).Register(router, record.NewStore(db).ManualUse, nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("POST", "/api/spool/use", strings.NewReader(`{"spoolId":1,"usedWeight":0.2}`)))
		var weight types.Decimal
		if err := db.Get(&weight, "SELECT used_weight FROM spools WHERE id=1"); err != nil || weight.String() != "0.3" {
			t.Fatal(weight, err, w.Body.String())
		}
	})
}
