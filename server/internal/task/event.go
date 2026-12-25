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
	"time"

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
)

// 事件类型，与 bambu.Kind 对应。kindCover 由设备页面触发，不是打印机的变化。
const (
	kindStarted     = "started"
	kindPaused      = "paused"
	kindFinished    = "finished"
	kindEnded       = "ended"
	kindFirstLayer  = "first_layer"
	kindMilestone   = "milestone"
	kindSlotEmptied = "slot_emptied"
	kindSlotInUse   = "slot_in_use"
	kindHumidity    = "humidity_high"
	kindCover       = "cover"
)

var kinds = map[bambu.Kind]string{
	bambu.Started: kindStarted, bambu.Paused: kindPaused, bambu.Finished: kindFinished, bambu.Ended: kindEnded, bambu.FirstLayer: kindFirstLayer,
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
	AMS     int        `json:"ams,omitzero"`
	Slot    int        `json:"slot,omitzero"`
	Percent int        `json:"percent,omitzero"`
	Tray    *tray      `json:"tray,omitzero"`
	Ended   *endedData `json:"ended,omitzero"`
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
func (s *Service) Record(ctx context.Context, q database.Querier, deviceID string, status *bambu.Status, events []bambu.Event) error {
	for _, e := range events {
		data := eventData{AMS: e.Slot.AMS, Slot: e.Slot.No, Percent: e.Percent.V}
		if e.Tray != nil {
			data.Tray = new(newTray(e.Tray))
		}
		if e.Kind == bambu.Ended {
			if !e.Percent.OK && e.State == bambu.StateFinish {
				data.Percent = 100
			}
			data.Ended = &endedData{Status: status}
		}
		if err := insertEvent(ctx, q, deviceID, kinds[e.Kind], data); err != nil {
			return err
		}
	}
	return nil
}

func insertEvent(ctx context.Context, q database.Querier, deviceID, kind string, data eventData) error {
	content, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_, err = q.ExecContext(ctx, "INSERT INTO printer_event (device_id, kind, data, create_time) VALUES (?, ?, ?, ?)", deviceID, kind, string(content), types.Now())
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

// handle 处理一个事件并删除它。结束事件由 ended 自己决定是删除还是稍后重试，其他事件失败时只记录日志。
func (s *Service) handle(e *event) error {
	var data eventData
	err := jsonv2.Unmarshal(e.Data, &data)
	if err == nil {
		err = s.recovered(func() error {
			if e.Kind == kindEnded {
				return s.ended(e, &data)
			}
			return s.dispatch(e, data)
		})
	}
	switch {
	case s.ctx.Err() != nil:
		return nil
	case e.Kind == kindEnded && data.Ended != nil:
		if err == nil {
			return nil
		}
		return s.retry(e, err)
	case err != nil:
		slog.Error("处理打印机事件失败", "deviceId", e.DeviceID, "event", e.Kind, "error", err)
	}
	return deleteEvent(s.ctx, s.DB, e.ID)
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
		return s.started(p, e)
	case kindSlotInUse:
		return s.useSlot(e.DeviceID, data)
	case kindMilestone:
		if age < snapshotLifetime && s.Intranet {
			return s.snapshot(p, data.Percent)
		}
		return nil
	}
	if age > noticeLifetime {
		return nil
	}
	switch e.Kind {
	case kindFirstLayer, kindCover:
		return s.refreshCover(p, e.Kind == kindFirstLayer)
	case kindPaused:
		s.notice(p, notify.Paused(p.Name))
	case kindFinished:
		s.notice(p, notify.Finished(p.Name))
	case kindHumidity:
		s.notice(p, notify.HumidityHigh(p.Name, data.AMS))
	case kindSlotEmptied:
		return s.slotEmptied(p, data.AMS, data.Slot)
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
}

// loadPrint 读取本次打印的信息，没有记录时返回空的信息。
func loadPrint(ctx context.Context, q database.Querier, deviceID string) (*usage, error) {
	var row printTask
	err := q.GetContext(ctx, &row, "SELECT device_id, cover_url, used_slots, snapshots, start_time FROM print_task WHERE device_id = ?", deviceID)
	if errors.Is(err, sql.ErrNoRows) {
		return &usage{}, nil
	}
	if err != nil {
		return nil, err
	}
	u := &usage{Cover: row.CoverURL, Started: row.StartTime}
	return u, errors.Join(json.Unmarshal(row.UsedSlots, &u.Slots), json.Unmarshal(row.Snapshots, &u.Snapshots))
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
	query := "INSERT INTO print_task (device_id, cover_url, used_slots, snapshots, start_time, update_time) VALUES (?, ?, ?, ?, ?, ?) "
	if s.DB.Type == config.MySQL {
		query += `ON DUPLICATE KEY UPDATE cover_url = VALUES(cover_url), used_slots = VALUES(used_slots), snapshots = VALUES(snapshots),
			start_time = VALUES(start_time), update_time = VALUES(update_time)`
	} else {
		query += `ON CONFLICT (device_id) DO UPDATE SET cover_url = excluded.cover_url, used_slots = excluded.used_slots, snapshots = excluded.snapshots,
			start_time = excluded.start_time, update_time = excluded.update_time`
	}
	_, err = q.ExecContext(ctx, query, deviceID, u.Cover, string(slots), string(snapshots), u.Started, types.Now())
	return err
}

// changePrint 修改本次打印的信息。只能由该打印机的后台处理调用，因此不需要加锁。
func (s *Service) changePrint(deviceID string, change func(u *usage)) error {
	u, err := loadPrint(s.ctx, s.DB, deviceID)
	if err != nil {
		return err
	}
	change(u)
	return s.savePrint(s.ctx, s.DB, deviceID, u)
}

// useSlot 记录正在使用的槽位。按最后使用时间排序，续料时据此判断后来换到了哪个槽位。
func (s *Service) useSlot(deviceID string, data eventData) error {
	if data.Tray == nil {
		return nil
	}
	return s.changePrint(deviceID, func(u *usage) { u.use(usedSlot{data.AMS, data.Slot, *data.Tray}) })
}
