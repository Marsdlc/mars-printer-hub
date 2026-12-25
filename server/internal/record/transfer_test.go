package record

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
	"github.com/Marsdlc/mars-printer-hub/server/internal/testdb"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

type auth struct{}

func (auth) Authenticate(*http.Request) (types.ID, error) { return 1, nil }

func TestRecalculationFailureRollsBackTransfer(t *testing.T) {
	testdb.EachMigrated(t, func(t *testing.T, db *database.DB) {
		for _, query := range []string{
			"INSERT INTO spools(id,user_id,name,used_weight) VALUES(1,1,'PLA',12.55),(2,1,'ABS',5.5)",
			"INSERT INTO spool_used_records(id,user_id,spool_id,status,actual_weight,order_id) VALUES(1,1,1,2,10,1)",
		} {
			if _, err := db.Exec(query); err != nil {
				t.Fatal(err)
			}
		}
		router := api.NewRouter(auth{}, nil, http.NotFoundHandler())
		called := false
		NewStore(db).Register(router, func(ctx context.Context, q database.Querier, userID, orderID types.ID) error {
			called = true
			var id types.ID
			if err := q.GetContext(ctx, &id, "SELECT spool_id FROM spool_used_records WHERE id=1"); err != nil || id != 2 || userID != 1 || orderID != 1 {
				t.Error(id, userID, orderID, err)
			}
			return api.Fail(api.CodeOperation, "模拟重算失败")
		})
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("PUT", "/api/record/transfer/1/2", nil))
		var id types.ID
		if err := db.Get(&id, "SELECT spool_id FROM spool_used_records WHERE id=1"); err != nil || id != 1 || !called {
			t.Fatal(id, err, w.Body.String())
		}
		var weights []types.Decimal
		if err := db.Select(&weights, "SELECT used_weight FROM spools ORDER BY id"); err != nil || len(weights) != 2 || weights[0].String() != "12.55" || weights[1].String() != "5.5" {
			t.Fatal(weights, err)
		}
	})
}
