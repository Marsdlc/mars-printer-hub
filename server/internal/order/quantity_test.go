package order

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
	"github.com/Marsdlc/mars-printer-hub/server/internal/testdb"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

type auth struct{}

func (auth) Authenticate(*http.Request) (types.ID, error) { return 1, nil }

func TestConcurrentOutbound(t *testing.T) {
	testdb.EachMigrated(t, func(t *testing.T, db *database.DB) {
		if _, err := db.Exec("INSERT INTO order_info(id,user_id,quantity,total_income) VALUES(1,1,4,0.01)"); err != nil {
			t.Fatal(err)
		}
		router := api.NewRouter(auth{}, nil, http.NotFoundHandler())
		NewStore(db, nil).Register(router)
		results := make(chan int, 8)
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				w := httptest.NewRecorder()
				router.ServeHTTP(w, httptest.NewRequest("PUT", "/api/order/update/quantity", strings.NewReader(`{"orderId":1,"operation":"OUTBOUND","quantity":1,"unitPrice":0.15}`)))
				var result struct{ Code int }
				if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
					t.Error(err)
					return
				}
				results <- result.Code
			})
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
		var v view
		if err := db.Get(&v, "SELECT quantity,total_income FROM order_info WHERE id=1"); err != nil || v.Quantity != 0 || v.Income.String() != "0.61" {
			t.Fatal(v.Quantity, v.Income, err)
		}
	})
}
