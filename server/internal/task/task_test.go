package task

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/Marsdlc/mars-printer-hub/server/internal/auth"
	"github.com/Marsdlc/mars-printer-hub/server/internal/bambu"
	"github.com/Marsdlc/mars-printer-hub/server/internal/cloud"
	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
	"github.com/Marsdlc/mars-printer-hub/server/internal/notify"
	"github.com/Marsdlc/mars-printer-hub/server/internal/order"
	"github.com/Marsdlc/mars-printer-hub/server/internal/printer"
	"github.com/Marsdlc/mars-printer-hub/server/internal/record"
	"github.com/Marsdlc/mars-printer-hub/server/internal/settings"
	"github.com/Marsdlc/mars-printer-hub/server/internal/sse"
	"github.com/Marsdlc/mars-printer-hub/server/internal/testdb"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
	"github.com/Marsdlc/mars-printer-hub/server/internal/user"
)

const id = "MOCK1"

// world 是测试中的外部环境：拓竹云、对象存储、摄像头和打印机。
type world struct {
	t       *testing.T
	db      *database.DB
	records *record.Store

	mu       sync.Mutex
	tasks    []*cloud.Task
	offline  bool
	calls    int
	status   *bambu.Status
	messages []notify.Message
	lights   []bool
	uploads  []string
	// last 是上一次收到消息的时间，零值表示刚刚
	last time.Time
	// print 只在 printed 中使用
	print bambu.Print
}

func (w *world) Tasks(_ context.Context, _ *user.User, deviceID string, limit int) ([]*cloud.Task, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.calls++
	if w.offline {
		return nil, errors.New("拓竹云无法访问")
	}
	var tasks []*cloud.Task
	for _, t := range w.tasks {
		if t.DeviceID.V == deviceID && t.ID.V > 0 {
			copied := *t
			copied.AMSDetailMapping = slices.Clone(t.AMSDetailMapping)
			tasks = append(tasks, &copied)
		}
	}
	slices.SortStableFunc(tasks, func(a, b *cloud.Task) int { return b.Started().Compare(a.Started()) })
	return tasks[:min(limit, len(tasks))], nil
}

func (w *world) TaskByID(_ context.Context, _ *user.User, taskID int64) (*cloud.Task, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, t := range w.tasks {
		if t.ID.Is(types.ID(taskID)) && !w.offline {
			return t, nil
		}
	}
	return nil, nil
}

func (w *world) Status(string) *bambu.Status { return w.status }

func (w *world) SetLight(_ *printer.Printer, on bool) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.lights = append(w.lights, on)
	return nil
}

func (w *world) Capture(context.Context, *printer.Printer) ([]byte, error) {
	return []byte("webp"), nil
}

func (w *world) Available(context.Context) bool { return true }

func (w *world) Upload(_ context.Context, key string, body io.Reader, size int64, contentType string) (string, error) {
	data, err := io.ReadAll(body)
	if err != nil || int64(len(data)) != size {
		return "", fmt.Errorf("上传内容长度不符：%v", err)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	_, name, _ := strings.Cut(key, "_")
	w.uploads = append(w.uploads, name+" "+contentType+" "+string(data))
	return "https://cdn/" + name, nil
}

func (w *world) set(change func()) {
	w.mu.Lock()
	defer w.mu.Unlock()
	change()
}

// each 准备一台 P1S，槽位 0、1 绑定耗材 1、2，在两种数据库上运行 test。
func each(t *testing.T, test func(t *testing.T, w *world)) {
	retryDelay, lightDelay = 50*time.Millisecond, time.Millisecond
	testdb.EachMigrated(t, func(t *testing.T, db *database.DB) {
		for _, statement := range []string{
			`INSERT INTO user (id, username, password, role, bambu_username, bambu_user_id, bambu_token, bambu_token_expire_time) VALUES (1, 'admin', 'x', 'admin', 'mock', '10001', 'token', '2099-01-01 00:00:00.000')`,
			`INSERT INTO printers (id, user_id, name, device_id, model, access_code, ip_address) VALUES (1, 1, '一号机', 'MOCK1', 'C12', '12345678', '127.0.0.1')`,
			`INSERT INTO ams (id, printer_id, user_id, ams_no) VALUES (11, 1, 1, 0)`,
			`INSERT INTO ams_slots (id, ams_id, user_id, slot_no, spool_id) VALUES (111, 11, 1, 0, 1), (112, 11, 1, 1, 2), (113, 11, 1, 2, NULL)`,
			`INSERT INTO spools (id, user_id, name, material_type, net_weight, used_weight, price) VALUES (1, 1, '红色', 'PLA', 1000, 0, 100), (2, 1, '蓝色', 'PLA', 1000, 0, 100), (3, 1, '绿色', 'PLA', 1000, 0, 100)`,
		} {
			if _, err := db.Exec(statement); err != nil {
				t.Fatal(err)
			}
		}
		status, _ := bambu.Parse([]byte(`{"print":{"gcode_state":"RUNNING","ams":{"tray_now":"0","ams":[{"id":"0","tray":[{"id":"0","tray_type":"PLA","tray_color":"FF0000FF"},{"id":"1","tray_type":"PLA","tray_color":"FF0000FF"}]}]}}}`))
		test(t, &world{t: t, db: db, records: record.NewStore(db), status: status})
	})
}

func (w *world) start() *Service {
	w.t.Helper()
	store := settings.NewStore(w.db)
	s := New(Dependencies{DB: w.db, Intranet: true, Printers: printer.NewStore(w.db), Users: user.NewService(w.db, auth.NewSessions(w.db), store, true),
		Settings: store, Records: w.records, Orders: order.NewStore(w.db, w.records), Cloud: w, Storage: w, Camera: w, Hub: sse.NewHub(w.t.Context()),
		Notify: func(m notify.Message) { w.set(func() { w.messages = append(w.messages, m) }) }})
	if err := s.Start(w.t.Context(), w); err != nil {
		w.t.Fatal(err)
	}
	w.t.Cleanup(s.Close)
	return s
}

func (w *world) record(s *Service, events ...bambu.Event) {
	w.t.Helper()
	observed := []Observed{{Status: w.status, Time: time.Now(), Since: w.last, Events: events}}
	if err := w.db.InTx(w.t.Context(), func(tx *sqlx.Tx) error { return s.Record(w.t.Context(), tx, id, observed) }); err != nil {
		w.t.Fatal(err)
	}
	s.Wake(id)
}

func (w *world) flags(json string) {
	w.t.Helper()
	if err := settings.NewStore(w.db).Set(w.t.Context(), "device_settings", json); err != nil {
		w.t.Fatal(err)
	}
}

// done 等待所有事件处理完。查找正在打印的任务可能要重试很久，只等第一次。
func (w *world) done() {
	w.t.Helper()
	w.eventually("处理完所有事件", func() bool {
		return w.count("SELECT COUNT(*) FROM printer_event WHERE kind <> 'register' OR attempts = 0") == 0
	})
}

func (w *world) eventually(what string, condition func() bool) {
	w.t.Helper()
	for deadline := time.Now().Add(8 * time.Second); !condition(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			w.t.Fatal("等待超时：" + what)
		}
	}
}

func (w *world) count(query string) (count int) {
	w.t.Helper()
	if err := w.db.Get(&count, query); err != nil {
		w.t.Fatal(err)
	}
	return count
}

func (w *world) used(want ...string) {
	w.t.Helper()
	var weights []types.Decimal
	if err := w.db.Select(&weights, "SELECT used_weight FROM spools ORDER BY id"); err != nil {
		w.t.Fatal(err)
	}
	if got := fmt.Sprint(weights); got != fmt.Sprint(want) {
		w.t.Fatalf("已用重量为 %s，应为 %s", got, want)
	}
}

func at(ago time.Duration) bambu.Opt[string] {
	return bambu.Some(time.Now().Add(-ago).UTC().Format(time.RFC3339))
}

func printing(taskID int64, weights ...float64) *cloud.Task {
	t := &cloud.Task{ID: bambu.Some(types.ID(taskID)), Title: bambu.Some("任务"), DeviceID: bambu.Some(id), Status: bambu.Some(cloud.TaskPrinting), StartTime: at(0)}
	for i, weight := range weights {
		t.AMSDetailMapping = append(t.AMSDetailMapping, cloud.Filament{AMS: bambu.Some(i), Weight: bambu.Some(weight), FilamentType: bambu.Some("PLA")})
	}
	return t
}

// ended 是任务结束，进度不到 100 时为取消。
func ended(percent int) bambu.Event {
	state := bambu.StateFinish
	if percent < 100 {
		state = bambu.StateFailed
	}
	return bambu.Event{Kind: bambu.Ended, State: state, Percent: bambu.Some(percent)}
}

var started = bambu.Event{Kind: bambu.Started}

func inUse(slot int) bambu.Event {
	return bambu.Event{Kind: bambu.SlotInUse, Slot: bambu.Slot{No: slot}, Tray: &bambu.Tray{Type: bambu.Some("PLA"), Color: bambu.Some("FF0000FF")}}
}

func TestRepeatedEndDeductsOnce(t *testing.T) {
	each(t, func(t *testing.T, w *world) {
		w.tasks = []*cloud.Task{printing(1, 10)}
		s := w.start()
		w.record(s, withJob(started, 1), withJob(ended(100), 1), withJob(ended(100), 1))
		w.done()
		w.used("10", "0", "0")
		if w.count("SELECT COUNT(*) FROM spool_used_records WHERE status = 2") != 1 {
			t.Fatal("应当只有一条记录")
		}
	})
}

// 拓竹云断开期间打印结束，之后又开始了下一个任务。恢复后两个任务各扣各的。
func TestCloudOutageDoesNotLoseOrMixTasks(t *testing.T) {
	each(t, func(t *testing.T, w *world) {
		first := printing(1, 10)
		first.StartTime = at(3 * time.Hour)
		w.tasks = []*cloud.Task{first}
		s := w.start()
		w.record(s, started, inUse(0))
		w.done()
		w.set(func() { w.offline = true })
		w.record(s, ended(50))
		w.eventually("至少重试两次", func() bool { return w.count("SELECT COALESCE(MAX(attempts), 0) FROM printer_event") >= 2 })
		w.used("0", "0", "0")

		// 结束发生在两小时前；期间用户把槽位 0 换成了绿色耗材，并开始了新任务
		s.Close()
		if _, err := w.db.Exec("UPDATE printer_event SET create_time = ?", types.Time{Time: time.Now().Add(-2 * time.Hour)}); err != nil {
			t.Fatal(err)
		}
		if err := printer.NewStore(w.db).Bind(t.Context(), 1, 11, 0, 3); err != nil {
			t.Fatal(err)
		}
		w.set(func() { w.offline, w.tasks = false, append(w.tasks, printing(2, 7)) })
		s = w.start()
		w.record(s, started, ended(100))
		w.done()
		w.used("5", "0", "7")
	})
}

func TestTokenExpiredIsRetried(t *testing.T) {
	each(t, func(t *testing.T, w *world) {
		w.tasks = []*cloud.Task{printing(1, 10)}
		s := w.start()
		w.db.MustExec("UPDATE user SET bambu_token_expire_time = '2020-01-01 00:00:00.000'")
		w.record(s, ended(100))
		w.eventually("等待重试", func() bool { return w.count("SELECT COUNT(*) FROM printer_event WHERE next_time IS NOT NULL") == 1 })
		w.db.MustExec("UPDATE user SET bambu_token_expire_time = '2099-01-01 00:00:00.000'")
		w.done()
		w.used("10", "0", "0")
	})
}

func TestGivesUpAfterThreeDays(t *testing.T) {
	each(t, func(t *testing.T, w *world) {
		w.offline = true
		s := w.start()
		w.record(s, ended(100))
		w.eventually("等待重试", func() bool { return w.count("SELECT COUNT(*) FROM printer_event WHERE next_time IS NOT NULL") == 1 })
		w.db.MustExec("UPDATE printer_event SET create_time = ?", types.Time{Time: time.Now().Add(-73 * time.Hour)})
		w.done()
	})
}

// 停止服务时还没有处理的事件，下次启动后继续处理。
func TestPendingEventsSurviveRestart(t *testing.T) {
	each(t, func(t *testing.T, w *world) {
		w.tasks = []*cloud.Task{printing(1, 10)}
		s := w.start()
		w.record(s, started)
		w.done()
		s.Close()
		w.record(s, ended(40))
		w.used("0", "0", "0")
		w.start()
		w.done()
		w.used("4", "0", "0")
	})
}

// 从 SD 卡或局域网发起的打印，拓竹云里只有以前的任务，不能再扣一次。
func TestLocalPrintDoesNotDeductPreviousTask(t *testing.T) {
	each(t, func(t *testing.T, w *world) {
		old := printing(1, 10)
		old.Status, old.StartTime, old.EndTime = bambu.Some(cloud.TaskSuccess), at(5*time.Hour), at(4*time.Hour)
		w.tasks = []*cloud.Task{old}
		s := w.start()
		local := bambu.Job{Local: true}
		w.record(s, bambu.Event{Kind: bambu.Started, Job: local}, bambu.Event{Kind: bambu.Ended, State: bambu.StateFinish, Percent: bambu.Some(100), Job: local})
		w.retried()
		w.age(patience + time.Minute)
		w.done()
		w.used("0", "0", "0")
		if w.count("SELECT COUNT(*) FROM spool_used_records") != 0 {
			t.Fatal("不应建立记录")
		}
	})
}

func TestDeletedRecordStaysDeleted(t *testing.T) {
	each(t, func(t *testing.T, w *world) {
		w.tasks = []*cloud.Task{printing(1, 10, 20)}
		s := w.start()
		w.record(s, started)
		w.done()
		w.db.MustExec("UPDATE spool_used_records SET is_delete = 1 WHERE ams_ref = 0")
		w.record(s, ended(100))
		w.done()
		w.used("0", "20", "0")
	})
}

// 料盘用完后槽位自动解绑，仍要扣减开始打印时的耗材，并由续上的耗材分摊超出部分。
func TestRunOutSpoolIsStillDeducted(t *testing.T) {
	each(t, func(t *testing.T, w *world) {
		w.flags(`{"AMS_SLOT_AUTO_UNBIND":true,"AUTO_REPLENISH_SPLIT_DEDUCTION":true}`)
		w.db.MustExec("UPDATE spools SET used_weight = 970 WHERE id = 1")
		w.tasks = []*cloud.Task{printing(1, 50)}
		w.status, _ = bambu.Parse([]byte(`{"print":{"ams":{"ams":[{"id":"0","tray":[{"id":"0","state":10},{"id":"1","tray_type":"PLA"}]}]}}}`))
		s := w.start()
		w.record(s, started, inUse(0), inUse(1), bambu.Event{Kind: bambu.SlotEmptied, Slot: bambu.Slot{No: 0}}, ended(100))
		w.done()
		w.used("1000", "20", "0")
		if w.count("SELECT COUNT(*) FROM ams_slots WHERE spool_id = 1") != 0 {
			t.Fatal("槽位应当已解绑")
		}
	})
}

// 处理到取走料盘的事件时，用户已经放入并绑定了新料盘，不能解绑。
func TestReloadedSlotIsNotUnbound(t *testing.T) {
	each(t, func(t *testing.T, w *world) {
		w.flags(`{"AMS_SLOT_AUTO_UNBIND":true}`)
		s := w.start()
		w.record(s, bambu.Event{Kind: bambu.SlotEmptied, Slot: bambu.Slot{No: 0}})
		w.done()
		if w.count("SELECT COUNT(*) FROM ams_slots WHERE spool_id = 1") != 1 {
			t.Fatal("不应解绑")
		}
	})
}

func TestCoverSnapshotsAndLight(t *testing.T) {
	each(t, func(t *testing.T, w *world) {
		covers := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) { io.WriteString(rw, "png") }))
		t.Cleanup(covers.Close)
		w.flags(`{"P1S_AUTO_OFF_LIGHT":true,"AUTO_SNAPSHOT":true}`)
		job := printing(1, 10, 2000)
		job.Cover = bambu.Some(covers.URL)
		w.tasks = []*cloud.Task{job}
		s := w.start()
		w.record(s, started)
		w.done()
		w.record(s, bambu.Event{Kind: bambu.Milestone, Percent: bambu.Some(10)}, bambu.Event{Kind: bambu.Milestone, Percent: bambu.Some(10)},
			bambu.Event{Kind: bambu.Milestone, Percent: bambu.Some(20)}, bambu.Event{Kind: bambu.Paused})
		w.done()
		if url, err := s.Cover(t.Context(), id, true); err != nil || url == nil || *url != "https://cdn/taskCover.png" {
			t.Fatal("封面不正确", url, err)
		}
		w.record(s, ended(30))
		w.done()
		if got := fmt.Sprint(w.uploads); got != "[taskCover.png image/png png 10.webp image/webp webp 20.webp image/webp webp]" {
			t.Fatal(got)
		}
		if got := fmt.Sprint(w.lights); got != "[false true false true false]" {
			t.Fatal("开关灯顺序不正确", got)
		}
		if w.count("SELECT COUNT(*) FROM spool_used_snapshots") != 4 || w.count("SELECT COUNT(*) FROM spool_used_records WHERE cover_url = 'https://cdn/taskCover.png'") != 2 {
			t.Fatal("每条记录都应当有封面和两张截图")
		}
		if len(w.messages) != 2 { // 耗材不足、暂停
			t.Fatal(w.messages)
		}
		if url, _ := s.Cover(t.Context(), id, false); url == nil {
			t.Fatal("打印结束后仍应显示封面")
		}
	})
}

// 打印途中才开始使用本程序时，打开设备页面会补上封面。
func TestCoverIsFetchedOnDemand(t *testing.T) {
	each(t, func(t *testing.T, w *world) {
		covers := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) { io.WriteString(rw, "png") }))
		t.Cleanup(covers.Close)
		job := printing(1, 10)
		job.Cover = bambu.Some(covers.URL)
		w.tasks = []*cloud.Task{job}
		s := w.start()
		for range 3 {
			if _, err := s.Cover(t.Context(), id, true); err != nil {
				t.Fatal(err)
			}
		}
		w.eventually("获取封面", func() bool { url, _ := s.Cover(t.Context(), id, true); return url != nil })
		if len(w.uploads) != 1 {
			t.Fatal("不应重复获取封面", w.uploads)
		}
	})
}

func TestForgetClearsEverything(t *testing.T) {
	each(t, func(t *testing.T, w *world) {
		w.offline = true
		s := w.start()
		w.record(s, inUse(0), ended(100))
		w.eventually("等待重试", func() bool { return w.count("SELECT COUNT(*) FROM printer_event WHERE next_time IS NOT NULL") == 1 })
		if err := s.Forget(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		if w.count("SELECT (SELECT COUNT(*) FROM printer_event) + (SELECT COUNT(*) FROM print_task)") != 0 {
			t.Fatal("解绑后应当没有残留")
		}
	})
}
