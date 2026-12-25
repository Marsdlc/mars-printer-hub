package task

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"github.com/Marsdlc/mars-printer-hub/server/internal/bambu"
	"github.com/Marsdlc/mars-printer-hub/server/internal/cloud"
	"github.com/Marsdlc/mars-printer-hub/server/internal/config"
	"github.com/Marsdlc/mars-printer-hub/server/internal/printer"
	"github.com/Marsdlc/mars-printer-hub/server/internal/record"
	"github.com/Marsdlc/mars-printer-hub/server/internal/settings"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

// usage 是一次打印过程中收集到的信息。
type usage struct {
	Cover *string `json:"cover,omitzero"`
	// Slots 是用过的槽位，按最后使用时间从早到晚排列。
	Slots []usedSlot `json:"slots,omitzero"`
	// Snapshots 是截图地址，键为进度。
	Snapshots map[int]string `json:"snapshots,omitzero"`
	Started   *types.Time    `json:"started,omitzero"`
}

type usedSlot struct {
	AMS  int  `json:"ams"`
	Slot int  `json:"slot"`
	Tray tray `json:"tray"`
}

func (u *usage) use(slot usedSlot) {
	u.Slots = append(slices.DeleteFunc(u.Slots, func(other usedSlot) bool { return other == slot }), slot)
}

// clockError 是本机与拓竹云之间允许的时间误差。
const clockError = 5 * time.Minute

// covers 判断这些信息是不是在打印该任务时收集的。
func (u *usage) covers(t *cloud.Task) bool {
	if u.Started == nil {
		return false
	}
	start, err := time.Parse(time.RFC3339, t.StartTime.V)
	return (err != nil || !start.After(u.Started.Add(clockError))) && !u.startedAfter(t)
}

// startedAfter 判断任务是否在本次打印开始之前就已结束，即本次打印不是从拓竹云发起的。
func (u *usage) startedAfter(t *cloud.Task) bool {
	ended, end := t.Ended()
	return ended && !end.IsZero() && u.Started != nil && end.Before(u.Started.Add(-clockError))
}

// settlement 是一次结算需要的信息。
type settlement struct {
	printer *printer.Printer
	task    *cloud.Task
	// percent 是任务结束时的进度，100 表示成功。
	percent int
	status  *bambu.Status
	usage   *usage
	// slots 是任务结束时槽位绑定的耗材，不存在的槽位没有对应的键。
	slots bindings
	// eventID 不为 0 时，在同一事务中删除这个事件。
	eventID types.ID
}

// bindings 是槽位绑定的耗材，0 表示没有绑定。
type bindings map[boundSlot]types.ID

type boundSlot struct{ AMS, Slot int }

func (s *Service) bindings(ctx context.Context, p *printer.Printer) (bindings, error) {
	units, err := s.Printers.AMSList(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	slots := bindings{}
	for _, ams := range units {
		for _, slot := range ams.Slots {
			var spoolID types.ID
			if slot.SpoolID != nil {
				spoolID = *slot.SpoolID
			}
			slots[boundSlot{ams.No, slot.No}] = spoolID
		}
	}
	return slots, nil
}

// settle 在一个事务中写入任务记录、扣减耗材并保存截图。已经处理过的记录会跳过，因此可以重复执行。
func (s *Service) settle(ctx context.Context, d settlement) error {
	split, err := s.Settings.Enabled(ctx, settings.AutoReplenishSplitDeduction)
	if err != nil {
		return err
	}
	s.settling.Lock()
	defer s.settling.Unlock()
	return s.DB.InTx(ctx, func(tx *sqlx.Tx) error {
		// 必须是事务中的第一条查询，MySQL 才会在锁定之后读取最新的记录
		if _, err := tx.ExecContext(ctx, "SELECT id FROM spool_used_records WHERE task_id = ?"+s.forUpdate(), d.task.ID.V); err != nil {
			return err
		}
		orders := map[types.ID]bool{}
		for _, filament := range d.task.AMSDetailMapping {
			if !filament.AMS.OK {
				continue
			}
			r, err := s.settleFilament(ctx, tx, &d, filament, split)
			if err != nil {
				return err
			}
			if r != nil && r.OrderID != nil {
				orders[*r.OrderID] = true
			}
		}
		for orderID := range orders {
			if err := s.Orders.RecalculateTx(ctx, tx, d.printer.UserID, orderID); err != nil {
				return err
			}
		}
		if d.eventID == 0 {
			return nil
		}
		return deleteEvent(ctx, tx, d.eventID)
	})
}

// settleFilament 处理任务中的一种耗材，已经处理过时返回 nil。
func (s *Service) settleFilament(ctx context.Context, tx *sqlx.Tx, d *settlement, filament cloud.Filament, split bool) (*record.Record, error) {
	taskID, ref := types.ID(d.task.ID.V), filament.AMS.V
	r, err := s.Records.FindTask(ctx, tx, taskID, ref)
	switch {
	case err != nil:
		return nil, err
	case r == nil:
		r = newRecord(d.printer, d.task, ref)
	case r.Deleted, r.EndTime != nil:
		slog.Info("任务记录已处理过或已删除，不再扣减", "taskId", taskID, "amsRef", ref)
		return nil, nil
	case r.UserID != d.printer.UserID:
		slog.Warn("任务记录属于其他用户，不再扣减", "taskId", taskID, "amsRef", ref)
		return nil, nil
	}
	now := types.Now()
	r.DeviceID, r.EndTime, r.PrintProgress = &d.printer.DeviceID, &now, &d.percent
	r.Status = record.StatusCancel
	if d.percent == 100 {
		r.Status = record.StatusSuccess
	}
	if d.usage.Cover != nil {
		r.CoverURL = d.usage.Cover
	}

	slot, found := d.slot(ref)
	spoolID := d.slots[slot]
	if spoolID == 0 && r.SpoolID != nil {
		// 打印途中料盘用完或被取走，槽位已解除绑定，仍然扣减开始打印时的耗材
		spoolID = *r.SpoolID
	}
	var weight decimal.Decimal
	if filament.Weight.OK {
		weight = decimal.NewFromFloat(filament.Weight.V)
		r.TaskWeight = &types.Decimal{Decimal: weight}
		if r.ActualWeight == nil {
			r.ActualWeight = &types.Decimal{Decimal: portion(weight, d.percent)}
		}
	}
	if spoolID != 0 {
		selected, err := s.lockSpool(ctx, tx, d.printer.UserID, spoolID)
		if err != nil {
			return nil, err
		}
		if selected != nil {
			r.SpoolID = &selected.ID
			percent := d.percent
			if len(d.task.AMSDetailMapping) > 1 && percent > 70 {
				percent = 100 // 多色打印换料浪费多，后期失败也按全部用量计算
			}
			if filament.Weight.OK {
				if err := s.deduct(ctx, tx, d, selected, portion(weight, percent), slot, split && found); err != nil {
					return nil, err
				}
			}
		}
	} else {
		slog.Warn("槽位没有绑定耗材，只保存任务记录", "taskId", taskID, "amsRef", ref)
	}
	if err := s.Records.FillCost(ctx, tx, r); err != nil {
		return nil, err
	}
	if err := s.Records.Save(ctx, tx, r); err != nil {
		return nil, err
	}
	return r, s.saveSnapshots(ctx, tx, r.ID, d.usage.Snapshots)
}

// slot 返回任务中的槽位编号对应的槽位。
func (d *settlement) slot(ref int) (boundSlot, bool) {
	slot, ok := d.status.TaskSlot(d.printer.ModelCode(), ref)
	if !ok {
		return boundSlot{-1, -1}, false
	}
	return boundSlot{slot.AMS, slot.No}, true
}

func newRecord(p *printer.Printer, t *cloud.Task, ref int) *record.Record {
	r := &record.Record{UserID: p.UserID, TaskID: new(types.ID(t.ID.V)), DeviceID: &p.DeviceID, AMSRef: &ref,
		Title: new(t.DisplayTitle()), Status: record.StatusPrinting}
	if start, err := time.Parse(time.RFC3339, t.StartTime.V); err == nil {
		r.StartTime = &types.Time{Time: start}
	}
	return r
}

func portion(weight decimal.Decimal, percent int) decimal.Decimal {
	return weight.Mul(decimal.NewFromInt(int64(percent))).DivRound(decimal.NewFromInt(100), 2)
}

// stock 是扣减时锁定的耗材。
type stock struct {
	ID     types.ID       `db:"id"`
	UserID types.ID       `db:"user_id"`
	Net    *types.Decimal `db:"net_weight"`
	Used   *types.Decimal `db:"used_weight"`
}

func (s *stock) used() decimal.Decimal {
	if s.Used == nil {
		return decimal.Zero
	}
	return s.Used.Decimal
}

// lockSpool 锁定并读取耗材，不存在时返回 nil。
func (s *Service) lockSpool(ctx context.Context, tx *sqlx.Tx, userID, id types.ID) (*stock, error) {
	var item stock
	err := tx.GetContext(ctx, &item, "SELECT id, user_id, net_weight, used_weight FROM spools WHERE id = ? AND user_id = ? AND is_delete = 0"+s.forUpdate(), id, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &item, err
}

// forUpdate 在 MySQL 中锁定查询到的行。SQLite 的写事务会锁住整个库，不需要。
func (s *Service) forUpdate() string {
	if s.DB.Type == config.MySQL {
		return " FOR UPDATE"
	}
	return ""
}

func setUsed(ctx context.Context, tx *sqlx.Tx, item *stock, weight decimal.Decimal) error {
	now := types.Now()
	item.Used = &types.Decimal{Decimal: weight}
	_, err := tx.ExecContext(ctx, "UPDATE spools SET used_weight = ?, first_used_time = COALESCE(first_used_time, ?), last_used_time = ?, update_time = ? WHERE id = ?",
		weight, now, now, now, item.ID)
	return err
}

// deduct 扣减耗材。split 为 true 时，超出净重的部分由打印过程中续上的耗材分摊。
func (s *Service) deduct(ctx context.Context, tx *sqlx.Tx, d *settlement, item *stock, weight decimal.Decimal, slot boundSlot, split bool) error {
	total := item.used().Add(weight)
	if !split || item.Net == nil || total.LessThan(item.Net.Decimal) {
		return setUsed(ctx, tx, item, total)
	}
	overflow := total.Sub(item.Net.Decimal)
	if err := setUsed(ctx, tx, item, item.Net.Decimal); err != nil {
		return err
	}
	if !overflow.IsPositive() {
		return nil
	}
	replenished := false
	for _, spoolID := range d.replenished(slot) {
		next, err := s.lockSpool(ctx, tx, d.printer.UserID, spoolID)
		if err != nil {
			return err
		}
		if next == nil || next.Net == nil {
			continue
		}
		remaining := next.Net.Sub(next.used())
		if !remaining.IsPositive() {
			continue
		}
		part := decimal.Min(overflow, remaining)
		if err := setUsed(ctx, tx, next, next.used().Add(part)); err != nil {
			return err
		}
		if err := s.saveExtra(ctx, tx, next, part, "自动续料"); err != nil {
			return err
		}
		replenished = true
		if overflow = overflow.Sub(part); !overflow.IsPositive() {
			break
		}
	}
	if replenished {
		return nil
	}
	return s.saveExtra(ctx, tx, item, overflow, "手动续料")
}

// replenished 返回在 slot 之后使用过、并且装有同种耗材的槽位所绑定的耗材。
func (d *settlement) replenished(slot boundSlot) (spools []types.ID) {
	slots := d.usage.Slots
	i := slices.IndexFunc(slots, func(u usedSlot) bool { return u.AMS == slot.AMS && u.Slot == slot.Slot })
	if i < 0 {
		return nil
	}
	current := d.tray(slots[i])
	if strings.TrimSpace(current.Type) == "" || strings.TrimSpace(current.Color) == "" {
		return nil
	}
	for _, next := range slots[i+1:] {
		if spoolID := d.slots[boundSlot{next.AMS, next.Slot}]; spoolID != 0 && current.same(d.tray(next)) {
			spools = append(spools, spoolID)
		}
	}
	return spools
}

// tray 优先使用打印时记录的资料，没有时使用打印机最后上报的。
func (d *settlement) tray(slot usedSlot) tray {
	if strings.TrimSpace(slot.Tray.InfoIdx+slot.Tray.Type+slot.Tray.Color) == "" && d.status != nil {
		if reported := d.status.Tray(bambu.Slot{AMS: slot.AMS, No: slot.Slot}); reported != nil {
			return newTray(reported)
		}
	}
	return slot.Tray
}

func (t tray) same(other tray) bool {
	equal := func(a, b string) bool {
		clean := func(text string) string { return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(text), "#")) }
		return strings.EqualFold(clean(a), clean(b))
	}
	return equal(t.InfoIdx, other.InfoIdx) && equal(t.Type, other.Type) && equal(t.Color, other.Color)
}

// saveExtra 为续料用掉的重量单独保存一条记录。
func (s *Service) saveExtra(ctx context.Context, tx *sqlx.Tx, item *stock, weight decimal.Decimal, title string) error {
	now := types.Now()
	rounded := &types.Decimal{Decimal: weight.Round(2)}
	r := &record.Record{UserID: item.UserID, SpoolID: &item.ID, Title: &title, Status: record.StatusSuccess, PrintProgress: new(100),
		TaskWeight: rounded, ActualWeight: rounded, StartTime: &now, EndTime: &now}
	return errors.Join(s.Records.FillCost(ctx, tx, r), s.Records.Save(ctx, tx, r))
}

func (s *Service) saveSnapshots(ctx context.Context, tx *sqlx.Tx, recordID types.ID, snapshots map[int]string) error {
	query := "INSERT INTO spool_used_snapshots (record_id, percent, image_url, create_time) VALUES (?, ?, ?, ?)"
	if s.DB.Type == config.MySQL {
		query += " ON DUPLICATE KEY UPDATE id = id"
	} else {
		query += " ON CONFLICT DO NOTHING"
	}
	for percent, url := range snapshots {
		if _, err := tx.ExecContext(ctx, query, recordID, percent, url, types.Now()); err != nil {
			return err
		}
	}
	return nil
}

// saveStart 在任务开始时建立记录，状态为正在打印。已有的记录不变。
func (s *Service) saveStart(ctx context.Context, p *printer.Printer, t *cloud.Task, status *bambu.Status, slots bindings) error {
	d := settlement{printer: p, status: status}
	return s.DB.InTx(ctx, func(tx *sqlx.Tx) error {
		for _, filament := range t.AMSDetailMapping {
			if !filament.AMS.OK {
				continue
			}
			existing, err := s.Records.FindTask(ctx, tx, types.ID(t.ID.V), filament.AMS.V)
			if err != nil {
				return err
			}
			if existing != nil {
				continue
			}
			r := newRecord(p, t, filament.AMS.V)
			if slot, ok := d.slot(filament.AMS.V); ok && slots[slot] != 0 {
				r.SpoolID = new(slots[slot])
			}
			if err := s.Records.Save(ctx, tx, r); err != nil {
				return err
			}
		}
		return nil
	})
}
