package device

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/Marsdlc/mars-printer-hub/server/internal/bambu"
	"github.com/Marsdlc/mars-printer-hub/server/internal/config"
	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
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
	// onUpdate 在新状态保存之后调用。同一台打印机按顺序调用。
	onUpdate func(ctx context.Context, update Update)

	mu      sync.Mutex
	devices map[string]*tracked
}

type tracked struct {
	// handling 保证同一台打印机的消息逐条处理
	handling sync.Mutex
	// 以下字段由 tracker.mu 保护
	current, previous *Snapshot
	unsaved           bool
	parseLogged       time.Time
}

func newTracker(db *database.DB, onUpdate func(context.Context, Update)) *tracker {
	return &tracker{db: db, onUpdate: onUpdate, devices: map[string]*tracked{}}
}

// restore 读取上次运行保存的状态。停机期间开始或结束的打印，会在收到第一条消息时被发现。
func (t *tracker) restore(ctx context.Context) error {
	var rows []struct {
		DeviceID   string     `db:"device_id"`
		Status     []byte     `db:"status"`
		UpdateTime types.Time `db:"update_time"`
	}
	if err := t.db.SelectContext(ctx, &rows, "SELECT device_id, status, update_time FROM printer_status WHERE update_time > ?",
		types.Time{Time: time.Now().Add(-statusLifetime)}); err != nil {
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
	important := needsSaving(before, status, events)

	t.mu.Lock()
	if t.devices[deviceID] != d { // 处理期间打印机被解绑
		t.mu.Unlock()
		return
	}
	d.previous, d.current, d.unsaved = previous, snapshot, !important
	t.mu.Unlock()
	if important {
		if err := t.save(ctx, deviceID, snapshot); err != nil {
			slog.Error("保存打印机状态失败", "deviceId", deviceID, "error", err)
			t.mu.Lock()
			d.unsaved = true
			t.mu.Unlock()
		}
	}
	t.onUpdate(ctx, Update{deviceID, before, status, events})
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

func (t *tracker) save(ctx context.Context, deviceID string, snapshot *Snapshot) error {
	data, err := json.Marshal(snapshot.Status)
	if err != nil {
		return err
	}
	query := "INSERT INTO printer_status (device_id, status, update_time) VALUES (?, ?, ?) "
	if t.db.Type == config.MySQL {
		query += "ON DUPLICATE KEY UPDATE status = VALUES(status), update_time = VALUES(update_time)"
	} else {
		query += "ON CONFLICT (device_id) DO UPDATE SET status = excluded.status, update_time = excluded.update_time"
	}
	_, err = t.db.ExecContext(ctx, query, deviceID, string(data), types.Time{Time: snapshot.Time})
	return err
}

// flush 保存尚未写入数据库的状态，在停止服务时调用。
func (t *tracker) flush(ctx context.Context) {
	t.mu.Lock()
	pending := map[string]*Snapshot{}
	for deviceID, d := range t.devices {
		if d.unsaved {
			pending[deviceID], d.unsaved = d.current, false
		}
	}
	t.mu.Unlock()
	for deviceID, snapshot := range pending {
		if err := t.save(ctx, deviceID, snapshot); err != nil {
			slog.Error("保存打印机状态失败", "deviceId", deviceID, "error", err)
		}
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

// forget 清除打印机的状态。
func (t *tracker) forget(ctx context.Context, deviceID string) error {
	t.mu.Lock()
	delete(t.devices, deviceID)
	t.mu.Unlock()
	_, err := t.db.ExecContext(ctx, "DELETE FROM printer_status WHERE device_id = ?", deviceID)
	return err
}
