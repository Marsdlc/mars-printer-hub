package task

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/bambu"
	"github.com/Marsdlc/mars-printer-hub/server/internal/cloud"
	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
	"github.com/Marsdlc/mars-printer-hub/server/internal/order"
	"github.com/Marsdlc/mars-printer-hub/server/internal/spool"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
	"github.com/Marsdlc/mars-printer-hub/server/internal/user"
)

// 本文件的用例来自对扣耗材的独立审查，都是正常流程之外的情况。

type loggedIn struct{}

func (loggedIn) Authenticate(*http.Request) (types.ID, error) { return 1, nil }

// call 以用户 1 的身份调用接口，返回响应内容。
func (w *world) call(s *Service, method, path, body string) string {
	w.t.Helper()
	router := api.NewRouter(loggedIn{}, nil, http.NotFoundHandler())
	orders := order.NewStore(w.db, w.records)
	s.Register(router)
	orders.Register(router)
	w.records.Register(router, orders.RecalculateTx)
	spool.NewStore(w.db).Register(router, w.records.ManualUse, nil)
	response := httptest.NewRecorder()
	request := httptest.NewRequest(method, "/api/"+path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(response, request)
	return response.Body.String()
}

func (w *world) ok(s *Service, method, path, body string) {
	w.t.Helper()
	if got := w.call(s, method, path, body); !strings.Contains(got, `"code":0`) {
		w.t.Fatal(got)
	}
}

func (w *world) run(s *Service, events ...bambu.Event) {
	w.t.Helper()
	w.record(s, events...)
	w.done()
}

// begin 开始打印 t。
func (w *world) begin(t *cloud.Task) *Service {
	w.t.Helper()
	w.tasks = []*cloud.Task{t}
	s := w.start()
	w.run(s, started)
	return s
}

func (w *world) bind(s *Service, slot int, spool types.ID) {
	w.t.Helper()
	if err := s.Printers.Bind(w.t.Context(), 1, 11, slot, spool); err != nil {
		w.t.Fatal(err)
	}
}

// finish 修改拓竹云中任务的结果。
func (w *world) finish(t *cloud.Task, status int, ago time.Duration) {
	w.set(func() { t.Status, t.EndTime = bambu.Some(status), at(ago) })
}

// link 把任务 1 的记录关联到新建的订单 1。
func (w *world) link() {
	w.db.MustExec("INSERT INTO order_info (id, user_id, order_name, status, total_income) VALUES (1, 1, '订单', 1, 100)")
	w.db.MustExec("UPDATE spool_used_records SET order_id = 1 WHERE task_id = 1")
}

// split 打开续料拆分，并设置耗材 1 的已用重量。
func (w *world) split(used int) {
	w.flags(`{"AUTO_REPLENISH_SPLIT_DEDUCTION":true}`)
	w.db.MustExec("UPDATE spools SET used_weight = ? WHERE id = 1", used)
}

func (w *world) check(query string, want int) {
	w.t.Helper()
	if got := w.count(query); got != want {
		w.t.Errorf("%s 得到 %d，应为 %d", query, got, want)
	}
}

// retried 等待结束事件至少处理过一次。
func (w *world) retried() {
	w.t.Helper()
	w.eventually("处理结束事件", func() bool {
		return w.count("SELECT COUNT(*) FROM printer_event WHERE kind = 'ended' AND attempts = 0") == 0
	})
}

func (w *world) age(ago time.Duration) {
	w.db.MustExec("UPDATE printer_event SET create_time = ?", types.Time{Time: time.Now().Add(-ago)})
}

func withJob(e bambu.Event, ids ...types.ID) bambu.Event {
	e.Job = bambu.Job{IDs: ids}
	return e
}

func TestDeduction(t *testing.T) {
	for _, test := range []struct {
		name string
		run  func(w *world)
	}{
		{"结束事件推迟处理时下一个任务已经开始", func(w *world) {
			a := printing(1, 10)
			a.StartTime = at(time.Hour)
			s := w.begin(a)
			s.Close()
			w.record(s, ended(50))
			w.age(30 * time.Second)
			w.finish(a, cloud.TaskCanceled, 30*time.Second)
			w.tasks = append(w.tasks, printing(2, 80))
			w.start()
			w.done()
			w.used("5", "0", "0")
			w.check("SELECT COUNT(*) FROM spool_used_records WHERE task_id = 2", 0)
		}},
		{"按打印机上报的编号找任务", func(w *world) {
			mine, newer := printing(1, 10), printing(2, 80)
			mine.StartTime = at(time.Hour)
			w.tasks = []*cloud.Task{newer, mine}
			s := w.start()
			w.run(s, withJob(started, 9001, 1), withJob(ended(100), 9001, 1))
			w.used("10", "0", "0")
		}},
		{"编号对应的任务还没有出现时不能用别的任务代替", func(w *world) {
			other := printing(2, 80)
			w.tasks = []*cloud.Task{other}
			s := w.start()
			w.record(s, withJob(started, 1), withJob(ended(100), 1))
			w.retried()
			w.used("0", "0", "0")
			w.set(func() { w.tasks = append(w.tasks, printing(1, 10)) })
			w.done()
			w.used("10", "0", "0")
		}},
		{"拓竹云暂时查不到任务", func(w *world) {
			a := printing(1, 10)
			s := w.begin(a)
			w.set(func() { w.tasks = nil })
			w.record(s, ended(30))
			w.retried()
			w.check("SELECT COUNT(*) FROM printer_event WHERE kind = 'ended'", 1)
			w.finish(a, cloud.TaskCanceled, 0)
			w.set(func() { w.tasks = []*cloud.Task{a} })
			w.done()
			w.used("3", "0", "0")
		}},
		{"本地打印不能认领刚结束的云任务", func(w *world) {
			a := printing(1, 40)
			a.StartTime = at(time.Hour)
			w.finish(a, cloud.TaskSuccess, 2*time.Minute)
			s := w.begin(a)
			w.record(s, ended(100))
			w.retried()
			w.used("0", "0", "0")
			w.age(3 * time.Hour) // 一直查不到就不再等待
			w.done()
			w.used("0", "0", "0")
		}},
		{"重放开始事件时任务已经取消", func(w *world) {
			a := printing(1, 100)
			s := w.begin(a)
			s.Close()
			w.finish(a, cloud.TaskCanceled, 0)
			w.record(s, started, ended(40))
			w.start()
			w.done()
			w.used("40", "0", "0")
		}},
		{"重复的开始事件不清除已用过的槽位", func(w *world) {
			w.split(990)
			w.tasks = []*cloud.Task{printing(1, 20)}
			s := w.start()
			w.run(s, withJob(started, 1), inUse(0), withJob(started, 1), inUse(1), withJob(ended(100), 1))
			w.used("1000", "10", "0")
		}},
		{"结束后才处理时已经换了耗材", func(w *world) {
			s := w.begin(printing(1, 50))
			s.Close()
			w.record(s, ended(100))
			w.bind(s, 0, 3)
			w.start()
			w.done()
			w.used("50", "0", "0")
		}},
		{"补做旧任务时已经换了耗材", func(w *world) {
			a := printing(1, 10)
			a.StartTime = at(time.Hour)
			s := w.begin(a)
			w.bind(s, 0, 3)
			w.finish(a, cloud.TaskSuccess, 0)
			w.set(func() { w.tasks = append(w.tasks, printing(2, 50)) })
			w.run(s, started)
			w.used("10", "0", "0")
		}},
		{"用完的料盘取走后槽位换了新料", func(w *world) {
			s := w.begin(printing(1, 50))
			w.run(s, inUse(0), inUse(1), bambu.Event{Kind: bambu.SlotEmptied, Slot: bambu.Slot{No: 0}})
			w.bind(s, 0, 3)
			w.run(s, ended(100))
			w.used("50", "0", "0")
		}},
		{"打印途中更正绑定", func(w *world) {
			s := w.begin(printing(1, 50))
			w.run(s, inUse(0))
			w.bind(s, 0, 3)
			w.run(s, ended(100))
			w.used("0", "0", "50")
		}},
		{"开始时拓竹云离线，之后解绑", func(w *world) {
			w.offline, w.tasks = true, []*cloud.Task{printing(1, 50)}
			s := w.start()
			w.record(s, started, inUse(0))
			w.eventually("处理开始事件", func() bool { return w.count("SELECT COUNT(*) FROM printer_event WHERE kind <> 'register'") == 0 })
			w.bind(s, 0, 0)
			w.set(func() { w.offline = false })
			w.run(s, ended(100))
			w.used("50", "0", "0")
		}},
		{"两种颜色使用同一个槽位", func(w *world) {
			a := printing(1, 10, 20)
			a.AMSDetailMapping[1].AMS = bambu.Some(0)
			w.run(w.begin(a), ended(100))
			w.used("30", "0", "0")
			w.check("SELECT COUNT(*) FROM spool_used_records WHERE actual_weight = 30", 1)
		}},
		{"外挂料盘的两种编号是同一卷", func(w *world) {
			a := printing(1, 10, 20)
			a.AMSDetailMapping[0].AMS, a.AMSDetailMapping[1].AMS = bambu.Some(254), bambu.Some(255)
			w.db.MustExec("INSERT INTO ams (id, printer_id, user_id, ams_no) VALUES (12, 1, 1, 254)")
			w.db.MustExec("INSERT INTO ams_slots (id, ams_id, user_id, slot_no, spool_id) VALUES (114, 12, 1, 254, 3)")
			w.run(w.begin(a), ended(100), ended(100))
			w.used("0", "0", "30")
		}},
		{"连续续料三卷，中间一卷已解绑", func(w *world) {
			w.split(990)
			w.db.MustExec("UPDATE spools SET used_weight = 995 WHERE id = 2")
			s := w.begin(printing(1, 30))
			w.bind(s, 2, 3)
			w.run(s, inUse(0), inUse(1))
			w.bind(s, 1, 0)
			w.run(s, inUse(2), ended(100))
			w.used("1000", "1000", "15")
		}},
		{"最后一次换料与结束在同一条消息", func(w *world) {
			w.split(990)
			s := w.begin(printing(1, 20))
			w.run(s, inUse(0))
			w.run(s, ended(100), inUse(1))
			w.used("1000", "10", "0")
		}},
		{"续料后仍不够", func(w *world) {
			w.split(990)
			w.db.MustExec("UPDATE spools SET used_weight = 995 WHERE id = 2")
			s := w.begin(printing(1, 30))
			w.run(s, inUse(0), inUse(1), ended(100))
			w.used("1000", "1000", "0")
			w.check("SELECT COUNT(*) FROM spool_used_records WHERE title = '手动续料' AND actual_weight = 15 AND spool_id IS NULL", 1)
			// 用户选择实际续的耗材后补扣
			w.ok(s, "PUT", "record/transfer/3/3", "")
			w.used("1000", "1000", "15")
		}},
		{"以前超用的部分不算到这次续料上", func(w *world) {
			w.split(1010)
			w.run(w.begin(printing(1, 5)), inUse(0), inUse(1), ended(100))
			w.used("1010", "5", "0")
		}},
		{"拆分后的重量、成本和退回", func(w *world) {
			w.split(970)
			w.db.MustExec("UPDATE spools SET price = 200 WHERE id = 2")
			s := w.begin(printing(1, 50))
			w.link()
			w.run(s, inUse(0), inUse(1), ended(100))
			w.used("1000", "20", "0")
			w.check("SELECT COUNT(*) FROM order_info WHERE material_cost = 7", 1)
			w.check("SELECT COUNT(*) FROM (SELECT SUM(actual_weight) AS total FROM spool_used_records) AS v WHERE total = 50", 1)
			w.ok(s, "DELETE", "record/delete/1", "")
			w.ok(s, "DELETE", "record/delete/2", "")
			w.used("970", "0", "0")
			w.check("SELECT COUNT(*) FROM order_info WHERE material_cost = 0", 1)
		}},
		{"多色取消后删除记录要全部退回", func(w *world) {
			s := w.begin(printing(1, 100, 40))
			w.run(s, ended(75))
			w.used("100", "40", "0")
			w.ok(s, "DELETE", "record/delete/1", "")
			w.used("0", "40", "0")
		}},
		{"超过净重后仍可删除记录", func(w *world) {
			w.db.MustExec("UPDATE spools SET used_weight = 995 WHERE id = 1")
			s := w.begin(printing(1, 10))
			w.run(s, ended(100))
			w.db.MustExec("INSERT INTO spool_used_records (id, user_id, spool_id, actual_weight, status) VALUES (2, 1, 1, 1, 2)")
			w.ok(s, "DELETE", "record/delete/2", "")
			w.used("1004", "0", "0")
		}},
		{"正在打印时不能手动结算", func(w *world) {
			a := printing(1, 100)
			s := w.begin(a)
			if got := w.call(s, "POST", "bambu/tasks/handle/"+id, `{"id":1}`); !strings.Contains(got, "仍在打印") {
				w.t.Error(got)
			}
			w.finish(a, cloud.TaskCanceled, 0)
			w.run(s, ended(30))
			w.used("30", "0", "0")
		}},
		{"等待自动结算时手动处理，使用当时的进度", func(w *world) {
			a := printing(1, 100)
			s := w.begin(a)
			w.set(func() { w.offline = true })
			w.record(s, ended(30))
			w.retried()
			w.bind(s, 0, 3)
			w.status, _ = bambu.Parse([]byte(`{"print":{"gcode_state":"IDLE"}}`))
			w.set(func() { w.offline = false })
			w.ok(s, "POST", "bambu/tasks/handle/"+id, `{"id":1}`)
			w.done()
			w.used("30", "0", "0")
		}},
		{"已删除的记录不能再手动处理", func(w *world) {
			a := printing(1, 10)
			s := w.begin(a)
			w.ok(s, "DELETE", "record/delete/1", "")
			w.finish(a, cloud.TaskSuccess, 0)
			if got := w.call(s, "POST", "bambu/tasks/handle/"+id, `{"id":1}`); !strings.Contains(got, "已被删除") {
				w.t.Error(got)
			}
			w.used("0", "0", "0")
		}},
		{"手动补旧任务不使用当前任务的截图", func(w *world) {
			w.flags(`{"AUTO_SNAPSHOT":true}`)
			a := printing(1, 10)
			a.StartTime = at(time.Hour)
			w.finish(a, cloud.TaskSuccess, 2*time.Minute)
			w.tasks = []*cloud.Task{a, printing(2, 20)}
			s := w.start()
			w.run(s, started, bambu.Event{Kind: bambu.Milestone, Percent: bambu.Some(10)})
			w.ok(s, "POST", "bambu/tasks/handle/"+id, `{"id":1}`)
			w.check("SELECT COUNT(*) FROM spool_used_snapshots", 0)
		}},
		{"完成但进度还是断线前的", func(w *world) {
			a := printing(1, 100)
			s := w.begin(a)
			finish := ended(100)
			finish.Percent = bambu.Some(40)
			w.record(s, finish)
			w.retried()
			w.used("0", "0", "0")
			w.finish(a, cloud.TaskSuccess, 0)
			w.done()
			w.used("100", "0", "0")
			w.check("SELECT COUNT(*) FROM spool_used_records WHERE status = 2", 1)
		}},
		{"99% 失败时等拓竹云的结果", func(w *world) {
			a := printing(1, 100)
			s := w.begin(a)
			w.record(s, ended(99))
			w.retried()
			w.used("0", "0", "0")
			w.finish(a, cloud.TaskCanceled, 0)
			w.done()
			w.used("99", "0", "0")
		}},
		{"没有看到结束时以拓竹云的结果为准", func(w *world) {
			a := printing(1, 100)
			s := w.begin(a)
			w.finish(a, cloud.TaskSuccess, 0)
			w.run(s, bambu.Event{Kind: bambu.Ended, Percent: bambu.Some(42)})
			w.used("100", "0", "0")
		}},
		{"准备阶段取消时进度还是上一个任务的", func(w *world) {
			cancel := ended(100)
			cancel.State, cancel.Preparing = bambu.StateFailed, true
			w.run(w.begin(printing(1, 100)), cancel)
			w.used("0", "0", "0")
		}},
		{"用量还不完整", func(w *world) {
			a := printing(1, 10, 20)
			s := w.begin(a)
			w.set(func() { a.AMSDetailMapping[1].Weight = bambu.Opt[float64]{} })
			w.record(s, ended(100))
			w.retried()
			w.used("0", "0", "0")
			w.set(func() { a.AMSDetailMapping[1].Weight = bambu.Some(20.) })
			w.done()
			w.used("10", "20", "0")
		}},
		{"用量是负数", func(w *world) {
			s := w.begin(printing(1, -10))
			w.record(s, ended(100))
			w.retried()
			w.age(time.Hour)
			w.done()
			w.used("0", "0", "0")
		}},
		{"任务没有编号", func(w *world) {
			a := printing(0, 10)
			s := w.begin(a)
			w.record(s, ended(100))
			w.retried()
			w.used("0", "0", "0")
			w.set(func() { a.ID = bambu.Some(types.ID(1)) })
			w.done()
			w.used("10", "0", "0")
		}},
		{"封面地址太长不影响扣减", func(w *world) {
			s := w.begin(printing(1, 10))
			w.db.MustExec("UPDATE print_task SET cover_url = ?", "https://example.invalid/"+strings.Repeat("a", 250))
			w.run(s, ended(100))
			w.used("10", "0", "0")
		}},
		{"推迟处理的时间不算打印时间", func(w *world) {
			a := printing(1, 100)
			a.StartTime = at(3 * time.Hour)
			s := w.begin(a)
			w.link()
			s.Close()
			w.finish(a, cloud.TaskSuccess, 2*time.Hour)
			w.record(s, ended(100))
			w.age(2 * time.Hour)
			w.start()
			w.done()
			w.used("100", "0", "0")
			w.check("SELECT COUNT(*) FROM order_info WHERE electricity_cost = 0.15", 1)
		}},
		{"自动扣减与手动使用同时发生", func(w *world) {
			s := w.begin(printing(1, 2.01))
			result := make(chan string, 1)
			go func() { result <- w.call(s, "POST", "spool/use", `{"spoolId":1,"usedWeight":3}`) }()
			w.run(s, ended(50), ended(50))
			if got := <-result; !strings.Contains(got, `"code":0`) {
				w.t.Fatal(got)
			}
			w.used("4.01", "0", "0")
		}},
	} {
		t.Run(test.name, func(t *testing.T) { each(t, func(_ *testing.T, w *world) { test.run(w) }) })
	}
}

type slowCloud struct {
	*world
	entered, release chan struct{}
}

func (c slowCloud) Tasks(ctx context.Context, u *user.User, deviceID string, limit int) ([]*cloud.Task, error) {
	close(c.entered)
	<-c.release
	return c.world.Tasks(ctx, u, deviceID, limit)
}

// 正在等拓竹云响应时解绑打印机，已删除的事件不能再扣减。
func TestForgetWhileSettling(t *testing.T) {
	each(t, func(t *testing.T, w *world) {
		s := w.begin(printing(1, 10))
		c := slowCloud{w, make(chan struct{}), make(chan struct{})}
		s.Cloud = c
		w.record(s, ended(100))
		<-c.entered
		if err := s.Forget(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		if err := s.Printers.Delete(t.Context(), 1); err != nil {
			t.Fatal(err)
		}
		close(c.release)
		w.run(s, bambu.Event{Kind: bambu.Paused}) // 处理完说明上一个事件已经返回
		w.used("0", "0", "0")
	})
}

// hookedOrders 在结算即将重算订单时执行 before。
type hookedOrders struct {
	Orders
	before func()
}

func (o hookedOrders) RecalculateTx(ctx context.Context, q database.Querier, userID, orderID types.ID) error {
	o.before()
	return o.Orders.RecalculateTx(ctx, q, userID, orderID)
}

// 结算和关联订单同时发生，两边都要算进订单成本。SQLite 的写事务不会交错，不需要测试。
func TestSettleWhileBindingOrder(t *testing.T) {
	each(t, func(t *testing.T, w *world) {
		if w.db.ForUpdate() == "" {
			t.Skip("仅 MySQL")
		}
		s := w.begin(printing(1, 10))
		w.link()
		w.db.MustExec("INSERT INTO spool_used_records (id, user_id, spool_id, actual_weight, status) VALUES (2, 1, 2, 20, 2)")
		result := make(chan string, 1)
		s.Orders = hookedOrders{s.Orders, func() {
			go func() { result <- w.call(s, "POST", "order/bind", `{"orderId":1,"recordIds":[2,1]}`) }()
			time.Sleep(100 * time.Millisecond)
		}}
		w.run(s, ended(100))
		if got := <-result; !strings.Contains(got, `"code":0`) {
			t.Fatal(got)
		}
		w.check("SELECT COUNT(*) FROM order_info WHERE material_cost = 3", 1)
	})
}
