package home

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/bambu"
	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
	"github.com/Marsdlc/mars-printer-hub/server/internal/printer"
	"github.com/Marsdlc/mars-printer-hub/server/internal/record"
	"github.com/Marsdlc/mars-printer-hub/server/internal/spool"
	"github.com/Marsdlc/mars-printer-hub/server/internal/testdb"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

type auth struct{}

func (auth) Authenticate(*http.Request) (types.ID, error) { return 1, nil }

func TestWeeklyAndLiveStatus(t *testing.T) {
	testdb.EachMigrated(t, func(t *testing.T, db *database.DB) {
		if _, err := db.Exec("INSERT INTO printers(user_id,name,device_id) VALUES(1,'测试','TEST'),(2,'其他','OTHER')"); err != nil {
			t.Fatal(err)
		}
		now := time.Date(2026, 1, 4, 23, 59, 59, 0, time.Local)
		start, end := week(now)
		if start.Format(time.DateOnly) != "2025-12-29" || end.Format(time.DateOnly) != "2026-01-05" {
			t.Fatal(start, end)
		}
		for i, v := range []struct {
			task, user, status int
			created            types.Time
		}{
			{1, 1, 2, start}, {1, 1, 2, start}, {2, 1, 3, types.Time{Time: now}},
			{3, 1, 4, start}, {4, 1, 2, end}, {5, 1, 2, types.Time{Time: start.Add(-time.Second)}}, {6, 2, 2, start},
		} {
			if _, err := db.Exec(`INSERT INTO spool_used_records(user_id,task_id,ams_ref,status,actual_weight,start_time,end_time,create_time)
				VALUES(?,?,?,?,1.25,?,?,?)`, v.user, v.task, i, v.status, start, types.Time{Time: start.Add(45 * time.Minute)}, v.created); err != nil {
				t.Fatal(err)
			}
		}
		s := NewService(printer.NewStore(db), spool.NewStore(db), record.NewStore(db), func(id string) *bambu.Status {
			if id != "TEST" {
				t.Errorf("不应访问 %s", id)
			}
			return &bambu.Status{GcodeState: bambu.Some("RUNNING"), McPercent: bambu.Some(42), McRemainingTime: bambu.Some(35)}
		})
		router := api.NewRouter(auth{}, nil, http.NotFoundHandler())
		router.Handle("GET /api/home/summary", func(_ http.ResponseWriter, r *http.Request) (any, error) { return s.summary(r.Context(), now) })
		res := httptest.NewRecorder()
		router.ServeHTTP(res, httptest.NewRequest("GET", "/api/home/summary", nil))
		var got struct{ Data summary }
		if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		v := got.Data
		if v.Hours.String() != "1.5" || v.Successful != 1 || v.Weight.String() != "3.75" || len(v.Printers) != 1 || v.Printers[0].Status != "RUNNING" || v.Printers[0].Percent != 42 || v.Printers[0].Remaining != 35 {
			t.Fatal(res.Body.String())
		}
	})
}
