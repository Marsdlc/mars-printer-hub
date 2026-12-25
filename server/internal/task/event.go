package task

import (
	"context"
	"database/sql"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"slices"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/Marsdlc/mars-printer-hub/server/internal/bambu"
	"github.com/Marsdlc/mars-printer-hub/server/internal/config"
	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
	"github.com/Marsdlc/mars-printer-hub/server/internal/notify"
	"github.com/Marsdlc/mars-printer-hub/server/internal/printer"
	"github.com/Marsdlc/mars-printer-hub/server/internal/settings"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

const (
	// 超过这些时间才处理到的通知和截图已经没有意义，直接丢弃
	noticeLifetime   = 10 * time.Minute
	snapshotLifetime = 2 * time.Minute
	databaseRetry    = 30 * time.Second
	// 与扣减有关的信息保存失败时，最多重试这么多次
	maxAttempts = 10
)

// errGone 表示处理期间事件已被删除，例如打印机已解绑，不再继续。
var errGone = errors.New("事件已删除")

// 事件类型，与 bambu.Kind 对应。kindRegister 在打印开始后查询拓竹云并建立记录，kindCover 由设备页面触发，两者都不是打印机的变化。
const (
	kindStarted     = "started"
	kindPaused      = "paused"
	kindFinished    = "finished"
	kindEnded       = "ended"
	kindIdentified  = "identified"
	kindFirstLayer  = "first_layer"
	kindMilestone   = "milestone"
	kindSlotEmptied = "slot_emptied"
	kindSlotInUse   = "slot_in_use"
	kindHumidity    = "humidity_high"
	kindCover       = "cover"
	kindRegister    = "register"
)

var kinds = map[bambu.Kind]string{
	bambu.Started: kindStarted, bambu.Paused: kindPaused, bambu.Finished: kindFinished, bambu.Ended: kindEnded, bambu.Identified: kindIdentified, bambu.FirstLayer: kindFirstLayer,
	bambu.Milestone: kindMilestone, bambu.SlotEmptied: kindSlotEmptied, bambu.SlotInUse: kindSlotInUse, bambu.HumidityHigh: kindHumidity,
}

type event struct {
	ID         types.ID    `db:"id"`
	DeviceID   string      `db:"device_id"`
	Kind       string      `db:"kind"`
	Data       []byte      `db:"data"`
	Attempts   int         `db:"attempts"`
	NextTime   *types.Time `db:"next_time"`
	CreateTime types.Time  `db:"create_time"`
}

const eventColumns = "id, device_id, kind, data, attempts, next_time, create_time"

// eventData 是事件的内容，没有用到的字段为空。
type eventData struct {
	AMS     int   `json:"ams,omitzero"`
	Slot    int   `json:"slot,omitzero"`
	Percent int   `json:"percent,omitzero"`
	Tray    *tray `json:"tray,omitzero"`
	// Idle 表示取走料盘时没有在打印。
	Idle bool `json:"idle,omitzero"`
	// SpoolID 是事件发生时槽位绑定的耗材，Slots 是打印开始时所有槽位的绑定。
	SpoolID types.ID    `json:"spoolId,omitzero"`
	Slots   []slotSpool `json:"slots,omitzero"`
	Job     bambu.Job   `json:"job,omitzero"`
	Ended   *endedData  `json:"ended,omitzero"`
}

// slotSpool 是一个槽位绑定的耗材，0 表示没有绑定。
type slotSpool struct {
	AMS     int      `json:"ams" db:"ams_no"`
	Slot    int      `json:"slot" db:"slot_no"`
	SpoolID types.ID `json:"spoolId" db:"spool_id"`
	// changed 是绑定最后一次改动的时间，只在保存事件时使用。
	changed time.Time
}

// Observed 是一条消息带来的事件。Since 是上一次收到消息的时间。
type Observed struct {
	Status      *bambu.Status
	Time, Since time.Time
	Events      []bambu.Event
}

// tray 是槽位中耗材的资料，用来判断续料前后是不是同一种耗材。
type tray struct {
	InfoIdx string `json:"infoIdx"`
	Type    string `json:"type"`
	Color   string `json:"color"`
}

func newTray(t *bambu.Tray) tray { return tray{t.InfoIdx.V, t.Type.V, t.Color.V} }

// Handles 判断事件是否需要由本模块处理。
func Handles(kind bambu.Kind) bool { return kinds[kind] != "" }

// Record 保存待处理的事件，应与打印机状态在同一事务中写入。提交后调用 Wake。
//
// 槽位绑定也在这时保存：后台可能过一段时间才处理，届时用户已经换了耗材。
func (s *Service) Record(ctx context.Context, q database.Querier, deviceID string, observed []Observed) error {
	var slots []slotSpool
	for _, o := range observed {
		for _, e := range o.Events {
			if slots == nil {
				var err error
				if slots, err = boundSpools(ctx, q, deviceID); err != nil {
					return err
				}
			}
			since := o.Since
			if since.IsZero() {
				since = o.Time
			}
			data := eventData{AMS: e.Slot.AMS, Slot: e.Slot.No, Percent: e.Percent.V}
			switch e.Kind {
			case bambu.SlotInUse:
				data.Tray, data.SpoolID = new(newTray(e.Tray)), spoolIn(boundAt(slots, o.Time), data.AMS, data.Slot)
			case bambu.SlotEmptied:
				data.Idle, data.SpoolID = e.Idle, spoolIn(boundAt(slots, since), data.AMS, data.Slot)
			case bambu.Started:
				data.Job, data.Slots = e.Job, boundAt(slots, o.Time)
			case bambu.Identified:
				data.Job = e.Job
			case bambu.Ended:
				data.Ended = &endedData{Status: o.Status, State: e.State, Percent: e.Percent, Job: e.Job, Slots: boundAt(slots, since)}
				if e.Status != nil {
					data.Ended.Status = e.Status
				}
				if e.Preparing {
					data.Ended.Percent = bambu.Some(0)
				}
				if !o.Since.IsZero() {
					data.Ended.Since = &types.Time{Time: o.Since}
				}
			}
			if err := insertEvent(ctx, q, deviceID, kinds[e.Kind], data, o.Time); err != nil {
				return err
			}
		}
	}
	return nil
}

// boundSpools 返回打印机所有槽位当前绑定的耗材，没有槽位时返回空列表。
func boundSpools(ctx context.Context, q database.Querier, deviceID string) ([]slotSpool, error) {
	var rows []struct {
		slotSpool
		Changed types.Time `db:"update_time"`
	}
	if err := q.SelectContext(ctx, &rows, `SELECT a.ams_no, s.slot_no, COALESCE(s.spool_id, 0) AS spool_id, s.update_time FROM ams_slots s
		JOIN ams a ON a.id = s.ams_id JOIN printers p ON p.id = a.printer_id WHERE p.device_id = ? ORDER BY a.ams_no, s.slot_no`, deviceID); err != nil {
		return nil, err
	}
	slots := make([]slotSpool, len(rows))
	for i, row := range rows {
		slots[i] = row.slotSpool
		slots[i].changed = row.Changed.Time
	}
	return slots, nil
}

// boundAt 返回 at 时的绑定。之后改过的槽位不知道当时是哪一卷，记为 0，例如断线期间结束了任务又换了耗材。
func boundAt(slots []slotSpool, at time.Time) []slotSpool {
	slots, now := slices.Clone(slots), time.Now()
	for i := range slots {
		// MySQL 的这个字段只精确到秒。时间在将来说明数据库的时区不同，不能用来判断
		if changed := slots[i].changed; changed.After(at.Add(time.Second)) && !changed.After(now.Add(time.Minute)) {
			slots[i].SpoolID = 0
		}
	}
	return slots
}

func spoolIn(slots []slotSpool, ams, slot int) types.ID {
	for _, s := range slots {
		if s.AMS == ams && s.Slot == slot {
			return s.SpoolID
		}
	}
	return 0
}

func insertEvent(ctx context.Context, q database.Querier, deviceID, kind string, data eventData, now time.Time) error {
	content, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_, err = q.ExecContext(ctx, "INSERT INTO printer_event (device_id, kind, data, create_time) VALUES (?, ?, ?, ?)", deviceID, kind, string(content), types.Time{Time: now})
	return err
}

// Forget 在解绑打印机时清除它的事件和打印信息。
func (s *Service) Forget(ctx context.Context, deviceID string) error {
	for _, table := range []string{"printer_event", "print_task"} {
		if _, err := s.DB.ExecContext(ctx, "DELETE FROM "+table+" WHERE device_id = ?", deviceID); err != nil {
			return err
		}
	}
	return nil
}

func deleteEvent(ctx context.Context, q database.Querier, id types.ID) error {
	_, err := q.ExecContext(ctx, "DELETE FROM printer_event WHERE id = ?", id)
	return err
}

// process 处理所有到时间的事件，返回距离下一次重试的时间，没有等待重试的事件时为 0。
// 返回错误表示数据库不可用，事件都还在。
func (s *Service) process(deviceID string) (time.Duration, error) {
	for s.ctx.Err() == nil {
		var e event
		err := s.DB.GetContext(s.ctx, &e, "SELECT "+eventColumns+" FROM printer_event WHERE device_id = ? AND (next_time IS NULL OR next_time <= ?) ORDER BY id LIMIT 1",
			deviceID, types.Now())
		if errors.Is(err, sql.ErrNoRows) {
			break
		}
		if err != nil {
			return 0, err
		}
		if err := s.handle(&e); err != nil {
			return 0, err
		}
	}
	var next []types.Time
	if err := s.DB.SelectContext(s.ctx, &next, "SELECT next_time FROM printer_event WHERE device_id = ? AND next_time IS NOT NULL ORDER BY next_time LIMIT 1", deviceID); err != nil || len(next) == 0 {
		return 0, err
	}
	return max(time.Until(next[0].Time), time.Millisecond), nil
}

// handle 处理一个事件并删除它。结算和 kindRegister 失败时稍后重试，其间继续处理后面的事件。
// 返回错误时事件都还在，必须先处理完这一个：它保存的信息会影响扣减，不能被后面的打印覆盖。
func (s *Service) handle(e *event) error {
	var data eventData
	err := jsonv2.Unmarshal(e.Data, &data)
	if err == nil {
		err = s.recovered(func() error {
			if e.Kind == kindEnded && data.Ended != nil {
				return s.ended(e, data.Ended)
			}
			return s.dispatch(e, data)
		})
	}
	switch {
	case s.ctx.Err() != nil, errors.Is(err, errGone):
		return nil
	case err != nil && e.Attempts < maxAttempts && e.collects() && (data.Ended == nil || data.Ended.Usage == nil):
		if _, failed := s.DB.ExecContext(s.ctx, "UPDATE printer_event SET attempts = attempts + 1 WHERE id = ?", e.ID); failed != nil {
			return failed
		}
		return err
	case err != nil && (data.Ended != nil || e.Kind == kindRegister):
		return s.retry(e, err)
	case err != nil:
		slog.Error("处理打印机事件失败", "deviceId", e.DeviceID, "event", e.Kind, "error", err)
	}
	return deleteEvent(s.ctx, s.DB, e.ID)
}

// collects 判断事件中有扣减需要的信息。
func (e *event) collects() bool {
	switch e.Kind {
	case kindStarted, kindIdentified, kindSlotInUse, kindSlotEmptied, kindEnded:
		return true
	}
	return false
}

// collected 判断结束事件已经收集完打印信息，正在查询拓竹云。
func (e *event) collected() bool {
	var data eventData
	return e.Kind == kindEnded && jsonv2.Unmarshal(e.Data, &data) == nil && data.Ended != nil && data.Ended.Usage != nil
}

// update 在事务中保存处理结果。解绑打印机会删除它的事件，此时返回 errGone，不能再写入。
func (s *Service) update(e *event, save func(tx *sqlx.Tx) error) error {
	return s.DB.InTx(s.ctx, func(tx *sqlx.Tx) error {
		if err := s.present(s.ctx, tx, e.ID); err != nil {
			return err
		}
		return save(tx)
	})
}

// present 锁定事件，已删除时返回 errGone。
func (s *Service) present(ctx context.Context, tx *sqlx.Tx, id types.ID) error {
	err := tx.GetContext(ctx, &id, "SELECT id FROM printer_event WHERE id = ?"+s.DB.ForUpdate(), id)
	if errors.Is(err, sql.ErrNoRows) {
		return errGone
	}
	return err
}

// recovered 避免一个有问题的事件让程序反复崩溃。
func (s *Service) recovered(fn func() error) (err error) {
	defer func() {
		if cause := recover(); cause != nil {
			slog.Error("处理打印机事件时发生 panic", "error", cause, "stack", string(debug.Stack()))
			err = fmt.Errorf("panic: %v", cause)
		}
	}()
	return fn()
}

func (s *Service) dispatch(e *event, data eventData) error {
	p, err := s.Printers.ByDeviceID(s.ctx, e.DeviceID)
	if err != nil || p == nil {
		return err
	}
	age := time.Since(e.CreateTime.Time)
	switch e.Kind {
	case kindStarted:
		return s.started(p, e, data)
	case kindIdentified:
		return s.identified(e, data.Job)
	case kindRegister:
		return s.register(p, e)
	case kindSlotInUse:
		return s.useSlot(e, data)
	case kindMilestone:
		if age < snapshotLifetime && s.Intranet {
			return s.snapshot(p, e, data.Percent)
		}
		return nil
	case kindSlotEmptied:
		if err := s.emptySlot(e, data); err != nil {
			return err
		}
	}
	if age > noticeLifetime {
		return nil
	}
	switch e.Kind {
	case kindFirstLayer, kindCover:
		return s.refreshCover(p, e)
	case kindPaused:
		s.notice(p, notify.Paused(p.Name))
	case kindFinished:
		s.notice(p, notify.Finished(p.Name))
	case kindHumidity:
		s.notice(p, notify.HumidityHigh(p.Name, data.AMS))
	case kindSlotEmptied:
		if err := s.slotEmptied(p, data.AMS, data.Slot); err != nil {
			slog.Error("自动解绑槽位失败", "deviceId", p.DeviceID, "error", err)
		}
	}
	return nil
}

// notice 发送通知并刷新页面，只在自部署模式使用。
func (s *Service) notice(p *printer.Printer, message notify.Message) {
	if s.Intranet {
		s.Notify(message)
		s.refreshPage(p)
	}
}

// slotEmptied 在料盘被取走后解除槽位绑定。
func (s *Service) slotEmptied(p *printer.Printer, amsNo, slotNo int) error {
	if !s.Intranet {
		return nil
	}
	units, err := s.Printers.AMSList(s.ctx, p.ID)
	if err != nil {
		return err
	}
	for _, ams := range units {
		if ams.No != amsNo {
			continue
		}
		if s.enabled(settings.AMSSlotAutoUnbind) && s.stillEmpty(p, amsNo, slotNo) {
			if err := s.Printers.Bind(s.ctx, ams.UserID, ams.ID, slotNo, 0); err != nil {
				return err
			}
			s.notice(p, notify.SlotUnbound(p.Name, amsNo, slotNo))
		}
		s.notice(p, notify.SlotEmpty(p.Name, amsNo, slotNo))
	}
	return nil
}

// stillEmpty 确认处理到这个事件时，用户还没有放入新的料盘。料架必须明确上报为空。
func (s *Service) stillEmpty(p *printer.Printer, amsNo, slotNo int) bool {
	status := s.devices.Status(p.DeviceID)
	presence := bambu.Unknown
	if status != nil {
		if current := status.Tray(bambu.Slot{AMS: amsNo, No: slotNo}); current != nil {
			presence = current.Presence()
		}
	}
	if status.UsesToolRack(p.ModelCode(), p.DeviceID) {
		return presence == bambu.Empty
	}
	return presence != bambu.Loaded
}

// printTask 是一台打印机本次打印的信息。
type printTask struct {
	DeviceID  string      `db:"device_id"`
	CoverURL  *string     `db:"cover_url"`
	UsedSlots []byte      `db:"used_slots"`
	Snapshots []byte      `db:"snapshots"`
	StartTime *types.Time `db:"start_time"`
	Info      []byte      `db:"info"`
}

// loadPrint 读取本次打印的信息，没有记录时返回空的信息。
func loadPrint(ctx context.Context, q database.Querier, deviceID string) (*usage, error) {
	var row printTask
	err := q.GetContext(ctx, &row, "SELECT device_id, cover_url, used_slots, snapshots, start_time, info FROM print_task WHERE device_id = ?", deviceID)
	if errors.Is(err, sql.ErrNoRows) {
		return &usage{}, nil
	}
	if err != nil {
		return nil, err
	}
	u := &usage{Cover: row.CoverURL, Started: row.StartTime, printInfo: printInfo{Closed: row.Info == nil}} // 以前的版本没有保存 info，不知道有没有结束
	if row.Info != nil {
		err = json.Unmarshal(row.Info, &u.printInfo)
	}
	return u, errors.Join(err, json.Unmarshal(row.UsedSlots, &u.Slots), json.Unmarshal(row.Snapshots, &u.Snapshots))
}

func (s *Service) savePrint(ctx context.Context, q database.Querier, deviceID string, u *usage) error {
	slots, err := json.Marshal(u.Slots)
	if err != nil {
		return err
	}
	snapshots, err := json.Marshal(u.Snapshots)
	if err != nil {
		return err
	}
	info, err := json.Marshal(u.printInfo)
	if err != nil {
		return err
	}
	query := "INSERT INTO print_task (device_id, cover_url, used_slots, snapshots, start_time, info, update_time) VALUES (?, ?, ?, ?, ?, ?, ?) "
	if s.DB.Type == config.MySQL {
		query += `ON DUPLICATE KEY UPDATE cover_url = VALUES(cover_url), used_slots = VALUES(used_slots), snapshots = VALUES(snapshots),
			start_time = VALUES(start_time), info = VALUES(info), update_time = VALUES(update_time)`
	} else {
		query += `ON CONFLICT (device_id) DO UPDATE SET cover_url = excluded.cover_url, used_slots = excluded.used_slots, snapshots = excluded.snapshots,
			start_time = excluded.start_time, info = excluded.info, update_time = excluded.update_time`
	}
	_, err = q.ExecContext(ctx, query, deviceID, u.Cover, string(slots), string(snapshots), u.Started, string(info), types.Now())
	return err
}

// changePrint 在处理事件 e 时修改本次打印的信息。只能由该打印机的后台处理调用。
func (s *Service) changePrint(e *event, change func(u *usage)) error {
	return s.update(e, func(tx *sqlx.Tx) error {
		u, err := loadPrint(s.ctx, tx, e.DeviceID)
		if err != nil {
			return err
		}
		change(u)
		return s.savePrint(s.ctx, tx, e.DeviceID, u)
	})
}

// identified 补上打印开始之后才收到的任务编号，并重新查找任务。之前按时间猜的可能是另一个任务。
func (s *Service) identified(e *event, job bambu.Job) error {
	return s.update(e, func(tx *sqlx.Tx) error {
		u, err := loadPrint(s.ctx, tx, e.DeviceID)
		if err != nil || u.Closed {
			return err
		}
		u.Job = job
		if err := s.savePrint(s.ctx, tx, e.DeviceID, u); err != nil || u.Started == nil {
			return err
		}
		return s.registerLater(tx, e.DeviceID, u.Started.Time)
	})
}

// useSlot 记录正在使用的槽位。按最后使用时间排序，续料时据此判断后来换到了哪个槽位。
func (s *Service) useSlot(e *event, data eventData) error {
	if data.Tray == nil {
		return nil
	}
	return s.changePrint(e, func(u *usage) {
		u.use(usedSlot{AMS: data.AMS, Slot: data.Slot, Tray: *data.Tray, SpoolID: data.SpoolID})
	})
}

// emptySlot 记下打印途中取走的料盘，之后绑定到这个槽位的是另一卷耗材。
func (s *Service) emptySlot(e *event, data eventData) error {
	if data.Idle {
		return nil
	}
	return s.changePrint(e, func(u *usage) {
		seen := false
		for i := range u.Slots {
			used := &u.Slots[i]
			if used.AMS != data.AMS || used.Slot != data.Slot {
				continue
			}
			seen = true
			if !used.Emptied {
				used.Emptied = true
				if data.SpoolID != 0 {
					used.SpoolID = data.SpoolID
				}
			}
		}
		if !seen && !slices.ContainsFunc(u.Emptied, func(s slotSpool) bool { return s.AMS == data.AMS && s.Slot == data.Slot }) {
			u.Emptied = append(u.Emptied, slotSpool{AMS: data.AMS, Slot: data.Slot, SpoolID: data.SpoolID})
		}
	})
}
