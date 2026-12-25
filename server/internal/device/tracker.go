package device

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/Marsdlc/mars-printer-hub/server/internal/bambu"
	"github.com/Marsdlc/mars-printer-hub/server/internal/config"
	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
	"github.com/Marsdlc/mars-printer-hub/server/internal/task"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

const (
	// 超过这个时间没有收到消息，状态作废，页面显示为离线
	statusLifetime = 24 * time.Hour
	// 同一台打印机的解析错误最多多久记录一次
	parseLogInterval = 10 * time.Minute
)

// Snapshot 是某一时刻的打印机状态，不可修改。
type Snapshot struct {
	Status *bambu.Status
	Time   time.Time
}

func (s *Snapshot) valid() bool { return s != nil && time.Since(s.Time) < statusLifetime }

// Update 是一条消息引起的变化。Previous 在第一次收到消息时为 nil。
type Update struct {
	DeviceID          string
	Previous, Current *bambu.Status
	Events            []bambu.Event
}

// tracker 在内存中保存所有打印机的状态，关键变化同时写入数据库。
type tracker struct {
	db *database.DB
	// tasks 处理打印开始、结束等事件。事件与状态在同一事务中保存，不会丢失也不会重复。
	tasks *task.Service
	// onUpdate 在新状态保存之后调用。同一台打印机按顺序调用。
	onUpdate func(ctx context.Context, update Update)

	mu      sync.Mutex
	devices map[string]*tracked
}

type tracked struct {
	// handling 保证同一台打印机的消息逐条处理
	handling sync.Mutex
	// 以下字段由 handling 保护。pending 是还没有保存到数据库的事件，inUse 是最后记录的正在使用的槽位。
	// last 是状态被清除或过期之前的内容，收到新的打印状态后，用来判断期间有没有任务开始或结束。
	pending []task.Observed
	inUse   *bambu.Event
	last    *Snapshot
	// 以下字段由 tracker.mu 保护
	current, previous *Snapshot
	unsaved           bool
	parseLogged       time.Time
}

func newTracker(db *database.DB, tasks *task.Service, onUpdate func(context.Context, Update)) *tracker {
	return &tracker{db: db, tasks: tasks, onUpdate: onUpdate, devices: map[string]*tracked{}}
}

// restore 读取上次运行保存的状态。停机期间开始或结束的打印，会在收到第一条消息时被发现，
// 因此过期的状态也要读取，只是不再显示。
func (t *tracker) restore(ctx context.Context) error {
	var rows []struct {
		DeviceID   string     `db:"device_id"`
		Status     []byte     `db:"status"`
		UpdateTime types.Time `db:"update_time"`
	}
	if err := t.db.SelectContext(ctx, &rows, "SELECT device_id, status, update_time FROM printer_status"); err != nil {
		return err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, row := range rows {
		status, err := bambu.Load(row.Status)
		if err != nil || status == nil {
			slog.Warn("保存的打印机状态无法读取，已忽略", "deviceId", row.DeviceID)
			continue
		}
		t.devices[row.DeviceID] = &tracked{current: &Snapshot{status, row.UpdateTime.Time}}
	}
	return nil
}

func (t *tracker) device(deviceID string) *tracked {
	t.mu.Lock()
	defer t.mu.Unlock()
	d := t.devices[deviceID]
	if d == nil {
		d = &tracked{}
		t.devices[deviceID] = d
	}
	return d
}

// handle 处理一条 MQTT 消息。
func (t *tracker) handle(ctx context.Context, deviceID string, payload []byte) {
	d := t.device(deviceID)
	d.handling.Lock()
	defer d.handling.Unlock()
	message, err := bambu.Parse(payload)
	if err != nil {
		if time.Since(d.parseLogged) > parseLogInterval {
			d.parseLogged = time.Now()
			slog.Warn("打印机消息无法解析，已忽略", "deviceId", deviceID, "bytes", len(payload), "error", err)
		}
		return
	}
	if message == nil {
		return
	}
	previous := t.current(deviceID)
	var before *bambu.Status
	if previous != nil {
		before = previous.Status
	}
	status, events := bambu.Apply(before, message)
	snapshot := &Snapshot{status, time.Now()}

	t.mu.Lock()
	if previous == nil && d.last == nil {
		d.last = d.current // 已过期
	}
	t.mu.Unlock()
	since := previous
	if d.last != nil {
		since = d.last
		if status.GcodeState.OK {
			events = append(bambu.Resume(d.last.Status, status), events...)
			d.last = nil
		}
	}
	d.queue(status, snapshot.Time, since, events)
	// 还不知道打印状态时不保存，否则重启后就无法与之前的状态比较
	important := len(d.pending) > 0 || d.last == nil && needsSaving(before, status, events)

	t.mu.Lock()
	if t.devices[deviceID] != d { // 处理期间打印机被解绑
		t.mu.Unlock()
		return
	}
	d.previous, d.current, d.unsaved = previous, snapshot, !important && d.last == nil
	t.mu.Unlock()
	if important {
		if err := t.save(ctx, deviceID, snapshot, d.pending); err != nil {
			// 事件留在 pending 中，收到下一条消息时再保存
			slog.Error("保存打印机状态失败", "deviceId", deviceID, "error", err)
			t.mu.Lock()
			d.unsaved = d.last == nil
			t.mu.Unlock()
		} else if len(d.pending) > 0 {
			d.pending = nil
			t.tasks.Wake(deviceID)
		}
	}
	t.onUpdate(ctx, Update{deviceID, before, status, events})
}

// queue 挑出需要保存的事件。正在使用的槽位每条消息都有，只在换了槽位或料盘、或开始新任务时保存。
func (d *tracked) queue(status *bambu.Status, now time.Time, previous *Snapshot, events []bambu.Event) {
	observed := task.Observed{Status: status, Time: now}
	if previous != nil {
		observed.Since = previous.Time
	}
	for _, event := range events {
		if !task.Handles(event.Kind) {
			continue
		}
		if event.Kind == bambu.Started {
			d.inUse = nil
		}
		if event.Kind == bambu.SlotInUse {
			if d.inUse != nil && d.inUse.Slot == event.Slot && d.inUse.Tray.SameMaterial(event.Tray) {
				continue
			}
			d.inUse = &event
		}
		observed.Events = append(observed.Events, event)
	}
	if len(observed.Events) > 0 {
		d.pending = append(d.pending, observed)
	}
}

// needsSaving 判断变化是否值得立即写入数据库。温度等频繁变化的内容只在停止服务时保存。
func needsSaving(before, after *bambu.Status, events []bambu.Event) bool {
	if before == nil || before.McPercent != after.McPercent || before.GcodeState != after.GcodeState {
		return true
	}
	for _, event := range events {
		if event.Kind != bambu.Changed && event.Kind != bambu.SlotInUse {
			return true
		}
	}
	slotBefore, _ := before.ActiveSlot()
	slotAfter, _ := after.ActiveSlot()
	return slotBefore != slotAfter || bambu.SlotsChanged(before, after)
}

func (t *tracker) save(ctx context.Context, deviceID string, snapshot *Snapshot, events []task.Observed) error {
	data, err := snapshot.Status.Save()
	if err != nil {
		return err
	}
	query := "INSERT INTO printer_status (device_id, status, update_time) VALUES (?, ?, ?) "
	if t.db.Type == config.MySQL {
		query += "ON DUPLICATE KEY UPDATE status = VALUES(status), update_time = VALUES(update_time)"
	} else {
		query += "ON CONFLICT (device_id) DO UPDATE SET status = excluded.status, update_time = excluded.update_time"
	}
	return t.db.InTx(ctx, func(tx *sqlx.Tx) error {
		if _, err := tx.ExecContext(ctx, query, deviceID, string(data), types.Time{Time: snapshot.Time}); err != nil {
			return err
		}
		return t.tasks.Record(ctx, tx, deviceID, events)
	})
}

// flush 保存尚未写入数据库的状态，在停止服务时调用。
func (t *tracker) flush(ctx context.Context) {
	t.mu.Lock()
	unsaved := map[string]*tracked{}
	for deviceID, d := range t.devices {
		if d.unsaved {
			unsaved[deviceID], d.unsaved = d, false
		}
	}
	t.mu.Unlock()
	for deviceID, d := range unsaved {
		d.handling.Lock()
		if err := t.save(ctx, deviceID, d.current, d.pending); err != nil {
			slog.Error("保存打印机状态失败", "deviceId", deviceID, "error", err)
		} else {
			d.pending = nil
		}
		d.handling.Unlock()
	}
}

// current 返回当前状态，没有或已过期时返回 nil。
func (t *tracker) current(deviceID string) *Snapshot {
	t.mu.Lock()
	defer t.mu.Unlock()
	if d := t.devices[deviceID]; d != nil && d.current.valid() {
		return d.current
	}
	return nil
}

// previous 返回上一条消息之后的状态。
func (t *tracker) previous(deviceID string) *Snapshot {
	t.mu.Lock()
	defer t.mu.Unlock()
	if d := t.devices[deviceID]; d != nil && d.previous.valid() {
		return d.previous
	}
	return nil
}

// reset 清除页面上显示的状态，等待打印机重新上报。正在打印的任务仍然记得，不会漏掉它的结束。
func (t *tracker) reset(deviceID string) {
	d := t.device(deviceID)
	d.handling.Lock()
	defer d.handling.Unlock()
	t.mu.Lock()
	defer t.mu.Unlock()
	if d.last == nil {
		d.last = d.current
	}
	d.current, d.previous, d.unsaved = nil, nil, false
}

// forget 清除打印机的状态，在解绑时使用。
func (t *tracker) forget(ctx context.Context, deviceID string) error {
	d := t.device(deviceID)
	d.handling.Lock() // 等正在处理的消息保存完，否则删除后又会写入
	defer d.handling.Unlock()
	t.mu.Lock()
	delete(t.devices, deviceID)
	t.mu.Unlock()
	_, err := t.db.ExecContext(ctx, "DELETE FROM printer_status WHERE device_id = ?", deviceID)
	return err
}
