package device

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/auth"
	"github.com/Marsdlc/mars-printer-hub/server/internal/config"
	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
	"github.com/Marsdlc/mars-printer-hub/server/internal/fakeprinter"
	"github.com/Marsdlc/mars-printer-hub/server/internal/mqtt"
	"github.com/Marsdlc/mars-printer-hub/server/internal/notify"
	"github.com/Marsdlc/mars-printer-hub/server/internal/printer"
	"github.com/Marsdlc/mars-printer-hub/server/internal/record"
	"github.com/Marsdlc/mars-printer-hub/server/internal/settings"
	"github.com/Marsdlc/mars-printer-hub/server/internal/sse"
	"github.com/Marsdlc/mars-printer-hub/server/internal/task"
	"github.com/Marsdlc/mars-printer-hub/server/internal/testdb"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
	"github.com/Marsdlc/mars-printer-hub/server/internal/user"
)

const (
	id      = "MOCK1"
	running = `{"print":{"gcode_state":"RUNNING","mc_percent":42,"bed_temper":60}}`
)

type fixture struct {
	t        *testing.T
	db       *database.DB
	printers *fakeprinter.Printers
	sessions *auth.Sessions
	config   config.Config
}

// each 准备一个用户和一台打印机，在两种数据库上运行 test。
func each(t *testing.T, test func(f *fixture)) {
	startJitter = 0
	retryDelays = []time.Duration{20 * time.Millisecond, 50 * time.Millisecond, 200 * time.Millisecond}
	testdb.EachMigrated(t, func(t *testing.T, db *database.DB) {
		for _, statement := range []string{
			`INSERT INTO user (id, username, password, role, bambu_username, bambu_user_id, bambu_token, bambu_token_expire_time, last_login_time)
				VALUES (1, 'admin', 'x', 'admin', 'mock', '10001', 'mock-token', '2099-01-01 00:00:00.000', '2098-01-01 00:00:00.000')`,
			`INSERT INTO printers (id, user_id, name, device_id, model, access_code, ip_address) VALUES (1, 1, '一号机', 'MOCK1', 'C12', '12345678', '127.0.0.1')`,
		} {
			if _, err := db.Exec(statement); err != nil {
				t.Fatal(err)
			}
		}
		printers, err := fakeprinter.Start("127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(printers.Close)
		test(&fixture{t, db, printers, auth.NewSessions(db), config.Config{
			Intranet: true, LANConnect: true, ConnectOnStart: true, PrinterPort: printers.Port, CloudHost: "127.0.0.1"}})
	})
}

func (f *fixture) start() *Service {
	f.t.Helper()
	store := settings.NewStore(f.db)
	printers, users, hub := printer.NewStore(f.db), user.NewService(f.db, f.sessions, store, true), sse.NewHub(f.t.Context())
	message := func(notify.Message) {}
	tasks := task.New(task.Dependencies{DB: f.db, Intranet: true, Printers: printers, Users: users, Settings: store, Records: record.NewStore(f.db), Notify: message, Hub: hub})
	s, err := Start(f.t.Context(), Dependencies{Config: f.config, DB: f.db, Printers: printers, Users: users, Settings: store, Hub: hub, Tasks: tasks, Notify: message})
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(s.Close)
	return s
}

func (f *fixture) publish(deviceID string, messages ...string) {
	f.t.Helper()
	for _, message := range messages {
		if err := f.printers.Publish(deviceID, []byte(message)); err != nil {
			f.t.Fatal(err)
		}
	}
}

func eventually(t *testing.T, what string, condition func() bool) {
	t.Helper()
	for deadline := time.Now().Add(8 * time.Second); !condition(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("等待超时：" + what)
		}
	}
}

func (f *fixture) connected(s *Service) {
	f.t.Helper()
	eventually(f.t, "连接打印机", func() bool { return s.mqtt.Kind(id) == mqtt.LAN && f.printers.Subscribed(id) })
	// 订阅后还要请求一次状态才算连接完成，在此之前断线会被当作连接失败，不会触发重连
	if lock, ok := s.connecting.Load(id); ok {
		lock.(*sync.Mutex).Lock()
		defer lock.(*sync.Mutex).Unlock()
	}
}

func percent(s *Service) int {
	if status := s.Status(id); status != nil {
		return status.McPercent.V
	}
	return -1
}

func TestStatusSurvivesRestart(t *testing.T) {
	each(t, func(f *fixture) {
		f.printers.Reply(id, []byte(running))
		s := f.start()
		eventually(f.t, "收到状态", func() bool { return percent(s) == 42 })
		// 温度变化不会立即保存，正常停止时才保存
		f.publish(id, `{"print":{"bed_temper":61}}`)
		eventually(f.t, "收到温度", func() bool { return s.Status(id).BedTemper.V == 61 })
		s.Close()

		f.printers.Refuse(true)
		s = f.start()
		if status := s.Status(id); status == nil || status.McPercent.V != 42 || status.BedTemper.V != 61 || !status.GcodeState.Is("RUNNING") {
			f.t.Fatalf("重启后状态没有恢复：%+v", status)
		}
	})
}

// 直接断电时来不及保存，进度这类关键变化必须已经在数据库里。
func TestProgressIsSavedImmediately(t *testing.T) {
	each(t, func(f *fixture) {
		s := f.start()
		f.connected(s)
		f.publish(id, `{"print":{"mc_percent":1}}`, `{"print":{"gcode_state":"RUNNING"}}`,
			`{"print":{"ams":{"tray_now":"1","ams":[{"id":"0","tray":[{"id":"1","tray_type":"PLA"}]}]}}}`)
		eventually(f.t, "写入数据库", func() bool {
			var saved string
			f.db.Get(&saved, "SELECT status FROM printer_status WHERE device_id = ?", id)
			return strings.Contains(saved, `"RUNNING"`) && strings.Contains(saved, `"PLA"`)
		})
	})
}

func TestStaleStatusIsIgnored(t *testing.T) {
	each(t, func(f *fixture) {
		f.printers.Refuse(true)
		if _, err := f.db.Exec(`INSERT INTO printer_status (device_id, status, update_time) VALUES ('MOCK1', '{"mc_percent":5}', '2020-01-01 00:00:00.000'),
			('MOCK2', 'not json', '2098-01-01 00:00:00.000')`); err != nil {
			f.t.Fatal(err)
		}
		if s := f.start(); s.Status(id) != nil || s.Status("MOCK2") != nil {
			f.t.Fatal("过期或损坏的状态不应恢复")
		}
	})
}

func TestReconnects(t *testing.T) {
	each(t, func(f *fixture) {
		s := f.start()
		f.connected(s)
		f.printers.Refuse(true)
		f.printers.Drop()
		eventually(f.t, "发现断线", func() bool { return s.mqtt.Kind(id) == mqtt.None })
		time.Sleep(40 * time.Millisecond) // 第一次重试失败
		f.printers.Refuse(false)
		f.connected(s)
		f.publish(id, running)
		eventually(f.t, "重连后收到状态", func() bool { return percent(s) == 42 })
	})
}

func TestReconnectCanBeDisabled(t *testing.T) {
	each(t, func(f *fixture) {
		s := f.start()
		f.connected(s)
		if _, err := f.db.Exec(`DELETE FROM sys_app_config WHERE config_key = 'device_settings'`); err != nil {
			f.t.Fatal(err)
		}
		if _, err := f.db.Exec(`INSERT INTO sys_app_config (config_key, config_value) VALUES ('device_settings', '{"MQTT_AUTO_RECONNECT":false}')`); err != nil {
			f.t.Fatal(err)
		}
		f.printers.Drop()
		eventually(f.t, "发现断线", func() bool { return s.mqtt.Kind(id) == mqtt.None })
		time.Sleep(400 * time.Millisecond)
		if s.mqtt.Kind(id) != mqtt.None {
			f.t.Fatal("关闭自动重连后不应重连")
		}
	})
}

func TestUnboundPrinterIsForgotten(t *testing.T) {
	each(t, func(f *fixture) {
		s := f.start()
		f.connected(s)
		f.publish(id, running)
		eventually(f.t, "收到状态", func() bool { return percent(s) == 42 })
		if err := s.disconnect(f.t.Context(), id); err != nil {
			f.t.Fatal(err)
		}
		if _, err := f.db.Exec("DELETE FROM printers"); err != nil {
			f.t.Fatal(err)
		}
		time.Sleep(200 * time.Millisecond)
		var saved int
		if err := f.db.Get(&saved, "SELECT COUNT(*) FROM printer_status"); err != nil {
			f.t.Fatal(err)
		}
		if saved != 0 || s.Status(id) != nil || s.mqtt.Kind(id) != mqtt.None || f.printers.Connected() != 0 {
			f.t.Fatal("解绑后仍有连接或状态")
		}
	})
}

// 料架的槽位由打印机上报后自动建立，重复上报不会改动已有绑定。
func TestRackSlotsAreCreatedOnce(t *testing.T) {
	each(t, func(f *fixture) {
		s := f.start()
		f.connected(s)
		if _, err := f.db.Exec("UPDATE printers SET model = 'N10'"); err != nil {
			f.t.Fatal(err)
		}
		rack := `{"print":{"ams":{"ams":[{"id":"32","info":"240002006","tray":[{"id":"0","tray_type":"PLA"}]}]},"vir_slot":[{"id":"255"}]}}`
		f.publish(id, rack)
		slots := func() (count int) {
			f.db.Get(&count, "SELECT COUNT(*) FROM ams_slots")
			return count
		}
		eventually(f.t, "建立槽位", func() bool { return slots() > 1 })
		before := slots()
		if _, err := f.db.Exec("UPDATE ams_slots SET spool_id = 7 WHERE slot_no = 0"); err != nil {
			f.t.Fatal(err)
		}
		p, err := s.printers.ByDeviceID(f.t.Context(), id)
		if err != nil {
			f.t.Fatal(err)
		}
		if err := s.printers.SyncLayout(f.t.Context(), p, s.Status(id)); err != nil {
			f.t.Fatal(err)
		}
		var bound int
		if err := f.db.Get(&bound, "SELECT COUNT(*) FROM ams_slots WHERE spool_id = 7"); err != nil || bound != 1 || slots() != before {
			f.t.Fatalf("重复上报改动了槽位：绑定 %d，槽位 %d → %d，%v", bound, before, slots(), err)
		}
	})
}

// serve 启动接口服务，返回用户 1 的登录凭证。
func (f *fixture) serve(s *Service) (*httptest.Server, *http.Cookie) {
	f.t.Helper()
	router := api.NewRouter(f.sessions, nil, http.NotFoundHandler())
	s.Register(router)
	s.hub.Register(router)
	server := httptest.NewServer(router)
	f.t.Cleanup(server.Close)
	recorder := httptest.NewRecorder()
	if _, err := f.sessions.Create(context.Background(), recorder, 1); err != nil {
		f.t.Fatal(err)
	}
	return server, recorder.Result().Cookies()[0]
}

func call(t *testing.T, server *httptest.Server, cookie *http.Cookie, method, path, body string) *http.Response {
	t.Helper()
	request, _ := http.NewRequestWithContext(t.Context(), method, server.URL+path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.AddCookie(cookie)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { response.Body.Close() })
	return response
}

func TestPagesAreNotified(t *testing.T) {
	each(t, func(f *fixture) {
		s := f.start()
		f.connected(s)
		server, cookie := f.serve(s)
		lines := bufio.NewScanner(call(f.t, server, cookie, "GET", "/api/sse/connect", "").Body)
		received := make(chan string, 10)
		go func() {
			for lines.Scan() {
				if data, ok := strings.CutPrefix(lines.Text(), "data:"); ok && strings.Contains(data, id) {
					received <- data
				}
			}
		}()
		time.Sleep(50 * time.Millisecond)
		f.publish(id, running)
		select {
		case <-received:
		case <-time.After(5 * time.Second):
			f.t.Fatal("页面没有收到通知")
		}
	})
}

func TestObserveOnlyNeverControls(t *testing.T) {
	each(t, func(f *fixture) {
		f.config.ObserveOnly = true
		for _, statement := range []string{
			"INSERT INTO ams (id, printer_id, user_id, ams_no) VALUES (1, 1, 1, 0)", "INSERT INTO ams_slots (id, ams_id, user_id, slot_no) VALUES (1, 1, 1, 0)",
			"INSERT INTO spools (id, user_id, name, color) VALUES (1, 1, 'PLA', '#FFFFFF')",
		} {
			if _, err := f.db.Exec(statement); err != nil {
				f.t.Fatal(err)
			}
		}
		f.config.WebDir = "../../../frontend/public"
		f.printers.Reply(id, []byte(running))
		s := f.start()
		eventually(f.t, "只读模式仍能收到状态", func() bool { return percent(s) == 42 })
		server, cookie := f.serve(s)
		for _, request := range [][2]string{
			{"/api/device/MOCK1/light/chamber", ""},
			{"/api/device/bind", `{"amsId":1,"slotNo":0,"spoolId":1,"syncUpdateDevice":true,"trayInfoIdx":"GFA00"}`},
		} {
			var result struct {
				Code    int
				Message string
			}
			if err := json.NewDecoder(call(f.t, server, cookie, "POST", request[0], request[1]).Body).Decode(&result); err != nil {
				f.t.Fatal(err)
			}
			if result.Code != api.CodeForbidden || !strings.Contains(result.Message, "只读模式") {
				f.t.Errorf("%s 返回 %+v", request[0], result)
			}
		}
		if commands := f.printers.Commands(id); len(commands) != 0 {
			f.t.Fatalf("只读模式发送了指令：%s", commands)
		}
	})
}

// 看不到打印结束或开始时，下次收到状态后要能发现。
func TestMissedPrintsAreDetected(t *testing.T) {
	const (
		first    = `{"print":{"gcode_state":"RUNNING","mc_percent":42,"task_id":"101","subtask_id":"201"}}`
		finished = `{"print":{"gcode_state":"FINISH","mc_percent":100}}`
	)
	for _, test := range []struct {
		name  string
		pause func(ctx context.Context, tr *tracker) *tracker
		after []string
		want  string
	}{
		{"正常结束", nil, []string{finished, finished}, "[ended:FINISH:100:101]"},
		{"刷新连接", func(_ context.Context, tr *tracker) *tracker { tr.reset(id); return tr },
			[]string{`{"print":{"bed_temper":60}}`, finished, finished}, "[ended:FINISH:100:101]"},
		{"刷新后先收到槽位再断电", func(ctx context.Context, tr *tracker) *tracker {
			tr.reset(id)
			tr.handle(ctx, id, []byte(`{"print":{"ams":{"tray_now":"0","ams":[{"id":"0","tray":[{"id":"0","tray_type":"PLA"}]}]}}}`))
			tr.handle(ctx, id, []byte(`{"print":{"bed_temper":60}}`))
			return nil
		}, []string{finished}, "[ended:FINISH:100:101]"},
		{"从没有打印信息的版本升级", func(_ context.Context, tr *tracker) *tracker {
			tr.db.MustExec("UPDATE printer_status SET print = NULL")
			return nil
		}, []string{finished}, "[ended:FINISH:100:101]"},
		{"刷新后重启", func(ctx context.Context, tr *tracker) *tracker {
			tr.reset(id)
			tr.handle(ctx, id, []byte(`{"print":{"bed_temper":60}}`))
			tr.flush(ctx)
			return nil
		}, []string{finished}, "[ended:FINISH:100:101]"},
		{"停机超过一天", func(_ context.Context, tr *tracker) *tracker {
			tr.db.MustExec("UPDATE printer_status SET update_time = ?", types.Time{Time: time.Now().Add(-25 * time.Hour)})
			return nil
		}, []string{finished}, "[ended:FINISH:100:101]"},
		{"期间已开始下一个任务", nil, []string{`{"print":{"gcode_state":"RUNNING","mc_percent":1,"task_id":"102","subtask_id":"202"}}`},
			"[ended::42:101 started:102]"},
		{"期间下一个任务也已结束", nil, []string{`{"print":{"gcode_state":"FAILED","mc_percent":7,"task_id":"102","subtask_id":"202"}}`},
			"[ended::42:101 started:102 ended:FAILED:7:102]"},
		{"结束时清空了编号", nil, []string{`{"print":{"gcode_state":"FINISH","mc_percent":100,"task_id":"0","subtask_id":"0"}}`}, "[ended:FINISH:100:101]"},
	} {
		t.Run(test.name, func(t *testing.T) {
			testdb.EachMigrated(t, func(t *testing.T, db *database.DB) {
				fresh := func() *tracker {
					return newTracker(db, task.New(task.Dependencies{DB: db}), func(context.Context, Update) {})
				}
				tr := fresh()
				tr.handle(t.Context(), id, []byte(first))
				if test.pause != nil {
					if tr = test.pause(t.Context(), tr); tr == nil {
						tr = fresh()
						if err := tr.restore(t.Context()); err != nil {
							t.Fatal(err)
						}
					}
				}
				for _, message := range test.after {
					tr.handle(t.Context(), id, []byte(message))
				}
				if got := printEvents(t, db); got != test.want {
					t.Fatalf("得到 %s，应为 %s", got, test.want)
				}
			})
		})
	}
}

// 数据库暂时无法写入时，补写的事件仍要带着当时的状态。
func TestUnsavedEventKeepsItsStatus(t *testing.T) {
	testdb.EachMigrated(t, func(t *testing.T, db *database.DB) {
		tr := newTracker(db, task.New(task.Dependencies{DB: db}), func(context.Context, Update) {})
		tr.handle(t.Context(), id, []byte(running))
		canceled, cancel := context.WithCancel(t.Context())
		cancel()
		tr.handle(canceled, id, []byte(`{"print":{"gcode_state":"FINISH","mc_percent":100}}`))
		tr.handle(t.Context(), id, []byte(`{"print":{"gcode_state":"PREPARE","mc_percent":0}}`))
		var data string
		if err := db.Get(&data, "SELECT data FROM printer_event WHERE kind = 'ended'"); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(data, `"gcode_state":"FINISH"`) {
			t.Fatal(data)
		}
	})
}

// printEvents 返回保存的开始和结束事件。
func printEvents(t *testing.T, db *database.DB) string {
	t.Helper()
	var rows []struct{ Kind, Data string }
	if err := db.Select(&rows, "SELECT kind, data FROM printer_event WHERE kind IN ('started', 'ended') ORDER BY id"); err != nil {
		t.Fatal(err)
	}
	type job struct{ IDs []int }
	result := []string{}
	for _, row := range rows {
		var data struct {
			Job   job
			Ended struct {
				State   string
				Percent int
				Job     job
			}
		}
		if err := json.Unmarshal([]byte(row.Data), &data); err != nil {
			t.Fatal(err)
		}
		if row.Kind == "started" {
			result = append(result, fmt.Sprint("started:", data.Job.IDs[0]))
		} else {
			result = append(result, fmt.Sprintf("ended:%s:%d:%d", data.Ended.State, data.Ended.Percent, data.Ended.Job.IDs[0]))
		}
	}
	return fmt.Sprint(result)
}
