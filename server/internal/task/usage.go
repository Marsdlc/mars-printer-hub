package task

import (
	"cmp"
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
	printInfo
}

// printInfo 是用来找到对应的任务和耗材的信息。
type printInfo struct {
	Job bambu.Job `json:"job,omitzero"`
	// TaskID 是开始打印后从拓竹云确认的任务，没有时 Previous 是当时已经结束的任务。
	TaskID   types.ID   `json:"taskId,omitzero"`
	Previous []types.ID `json:"previous,omitzero"`
	// Slots 是打印开始时的槽位绑定。
	Slots []slotSpool `json:"bindings,omitzero"`
	// Emptied 是打印途中取走的料盘，只包括没有出现在 usage.Slots 中的槽位。
	Emptied []slotSpool `json:"emptied,omitzero"`
	// Closed 表示打印已经结束，其他内容已移到结束事件中。
	Closed bool `json:"closed,omitzero"`
}

type usedSlot struct {
	AMS  int  `json:"ams"`
	Slot int  `json:"slot"`
	Tray tray `json:"tray"`
	// SpoolID 是使用时绑定的耗材。Emptied 表示之后料盘已被取走。
	SpoolID types.ID `json:"spoolId,omitzero"`
	Emptied bool     `json:"emptied,omitzero"`
}

func (u *usage) use(slot usedSlot) {
	u.Slots = append(slices.DeleteFunc(u.Slots, func(other usedSlot) bool { return other == slot }), slot)
}

// covers 判断这些信息是不是在打印该任务时收集的。
func (u *usage) covers(t *cloud.Task) bool {
	switch {
	case u.Closed || u.Started == nil:
		return false
	case len(u.Job.IDs) > 0:
		return slices.Contains(u.Job.IDs, t.ID.V)
	case u.TaskID != 0:
		return u.TaskID == t.ID.V
	}
	ended, end := t.Ended()
	return !slices.Contains(u.Previous, t.ID.V) && !t.Started().After(u.Started.Add(clockError)) &&
		(!ended || end.IsZero() || end.After(u.Started.Time))
}

// settlement 是一次结算需要的信息。
type settlement struct {
	printer *printer.Printer
	task    *cloud.Task
	// percent 是任务结束时的进度，100 表示成功。
	percent int
	status  *bambu.Status
	usage   *usage
	// slots 是任务结束时槽位绑定的耗材。
	slots bindings
	// split 为 true 时，一卷用完后的部分由打印过程中续上的耗材分摊。为空时使用当前的设置。
	split *bool
	// stale 表示没有及时处理，slots 可能已经不是当时的，优先使用开始打印时的耗材。
	stale bool
	// end 是看到任务结束的时间，不知道时为零值。
	end time.Time
	// trigger 是正在处理的事件，已被删除时不能再扣减。finish 表示结算后在同一事务中删除它。
	trigger types.ID
	finish  bool
}

// bindings 是槽位绑定的耗材，0 表示没有绑定，不存在的槽位没有对应的键。
type bindings map[boundSlot]types.ID

type boundSlot struct{ AMS, Slot int }

func toBindings(slots []slotSpool) bindings {
	b := bindings{}
	for _, slot := range slots {
		b[boundSlot{slot.AMS, slot.Slot}] = slot.SpoolID
	}
	return b
}

// settle 在一个事务中写入任务记录、扣减耗材并保存截图。
// 已经处理过的记录和还没有用量的耗材会跳过，因此可以重复执行。
func (s *Service) settle(ctx context.Context, d settlement) error {
	if d.split == nil {
		split, err := s.Settings.Enabled(ctx, settings.AutoReplenishSplitDeduction)
		if err != nil {
			return err
		}
		d.split = &split
	}
	if d.usage.Cover == nil {
		url, err := s.uploadCover(ctx, d.task)
		if err == nil {
			d.usage.Cover = &url
		} else if !errors.Is(err, errNoCover) {
			logCover(d.printer, err)
		}
	}
	s.settling.Lock()
	defer s.settling.Unlock()
	return s.DB.InTx(ctx, func(tx *sqlx.Tx) error {
		if d.trigger != 0 {
			if err := s.present(ctx, tx, d.trigger); err != nil {
				return err
			}
		}
		if d.finish {
			if err := deleteEvent(ctx, tx, d.trigger); err != nil {
				return err
			}
		}
		// 处理期间打印机可能已经解绑，或由别人重新绑定
		var printerID types.ID
		if err := tx.GetContext(ctx, &printerID, "SELECT id FROM printers WHERE id = ? AND user_id = ?"+s.DB.ForUpdate(), d.printer.ID, d.printer.UserID); errors.Is(err, sql.ErrNoRows) {
			return errGone
		} else if err != nil {
			return err
		}
		if err := s.Records.LockOrders(ctx, tx, "task_id = ?", d.task.ID.V); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "SELECT id FROM spool_used_records WHERE task_id = ?"+s.DB.ForUpdate(), d.task.ID.V); err != nil {
			return err
		}
		orders := map[types.ID]bool{}
		for _, filament := range filaments(d.task) {
			if filament.Weight == nil {
				continue
			}
			r, err := s.settleFilament(ctx, tx, &d, filament)
			if err != nil {
				return err
			}
			if r == nil {
				continue
			}
			if r.OrderID != nil {
				orders[*r.OrderID] = true
			}
		}
		for orderID := range orders {
			if err := s.Orders.RecalculateTx(ctx, tx, d.printer.UserID, orderID); err != nil {
				return err
			}
		}
		return nil
	})
}

// settleFilament 处理任务中的一种耗材，已经处理过时返回 nil。
func (s *Service) settleFilament(ctx context.Context, tx *sqlx.Tx, d *settlement, filament filament) (*record.Record, error) {
	taskID, ref := d.task.ID.V, filament.Ref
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
	if start := d.task.Started(); !start.IsZero() {
		// 记录可能由 Java 版在另一个时区下建立，沿用会算错打印时长和电费
		r.StartTime = &types.Time{Time: start}
	}
	r.DeviceID, r.EndTime, r.PrintProgress = &d.printer.DeviceID, &types.Time{Time: d.endTime(r)}, &d.percent
	r.Status = record.StatusCancel
	if d.percent == 100 {
		r.Status = record.StatusSuccess
	}
	if url := d.usage.Cover; url != nil && len(*url) <= maxURL {
		r.CoverURL = url
	}

	slot, _ := d.slot(ref)
	spools := d.chain(slot, r)
	percent := d.percent
	if len(d.task.AMSDetailMapping) > 1 && percent > 70 {
		percent = 100 // 多色打印换料浪费多，后期失败也按全部用量计算
	}
	r.TaskWeight = &types.Decimal{Decimal: *filament.Weight}
	r.ActualWeight = &types.Decimal{Decimal: portion(*filament.Weight, percent)}
	r.SpoolID = nil // 只有真正扣减了的才算在这一卷上，否则删除记录时会多退
	if spools[0] == 0 {
		slog.Warn("槽位没有绑定耗材，只保存任务记录", "taskId", taskID, "amsRef", ref)
	} else {
		selected, err := s.lockSpool(ctx, tx, d.printer.UserID, spools[0])
		if err != nil {
			return nil, err
		}
		if selected == nil {
			slog.Warn("使用的耗材已删除，只保存任务记录", "taskId", taskID, "amsRef", ref, "spoolId", spools[0])
		} else {
			r.SpoolID = &selected.ID
			if err := s.deduct(ctx, tx, d, r, selected, spools[1:]); err != nil {
				return nil, err
			}
		}
	}
	if err := s.Records.FillCost(ctx, tx, r); err != nil {
		return nil, err
	}
	if err := s.Records.Save(ctx, tx, r); err != nil {
		return nil, err
	}
	return r, s.saveSnapshots(ctx, tx, r.ID, d.usage.Snapshots)
}

// endTime 返回任务的结束时间。推迟处理或断线期间结束时，拓竹云的时间更准确。
func (d *settlement) endTime(r *record.Record) time.Time {
	end := d.end
	if ended, reported := d.task.Ended(); ended && (end.IsZero() || reported.Before(end.Add(-clockError))) &&
		!reported.IsZero() && (r.StartTime == nil || reported.After(r.StartTime.Time)) {
		return reported
	}
	if end.IsZero() {
		return time.Now()
	}
	return end
}

// slot 返回任务中的槽位编号对应的槽位。
func (d *settlement) slot(ref int) (boundSlot, bool) {
	slot, ok := d.status.TaskSlot(d.printer.ModelCode(), ref)
	if !ok {
		return boundSlot{-1, -1}, false
	}
	return boundSlot{slot.AMS, slot.No}, true
}

// chain 返回任务中一种耗材依次使用的各卷。第一卷可能为 0，表示不知道用的是哪一卷，后面的只有打开拆分时才有。
func (d *settlement) chain(slot boundSlot, r *record.Record) []types.ID {
	slots, first := d.usage.Slots, -1
	for i, used := range slots {
		if used.AMS == slot.AMS && used.Slot == slot.Slot && (first < 0 || !*d.split) {
			first = i // 不拆分时全部计入最后用的那一卷
		}
	}
	var spool types.ID
	switch {
	case d.stale && r.SpoolID != nil:
		spool = *r.SpoolID
	case first >= 0:
		spool = d.spool(slots[first])
	default:
		// 没有收到使用槽位的消息
		used := usedSlot{AMS: slot.AMS, Slot: slot.Slot}
		if i := slices.IndexFunc(d.usage.Emptied, func(s slotSpool) bool { return s.AMS == slot.AMS && s.Slot == slot.Slot }); i >= 0 {
			used.Emptied, used.SpoolID = true, d.usage.Emptied[i].SpoolID
		}
		spool = d.spool(used)
	}
	if spool == 0 && r.SpoolID != nil {
		// 打印途中料盘用完或被取走，槽位已解除绑定，仍然扣减开始打印时的耗材
		spool = *r.SpoolID
	}
	spools := []types.ID{spool}
	if !*d.split || first < 0 {
		return spools
	}
	current := d.tray(slots[first])
	if strings.TrimSpace(current.Type) == "" || strings.TrimSpace(current.Color) == "" {
		return spools
	}
	for _, next := range slots[first+1:] {
		if spool := d.spool(next); spool != 0 && !slices.Contains(spools, spool) && current.same(d.tray(next)) {
			spools = append(spools, spool)
		}
	}
	return spools
}

// spool 返回打印中用过的槽位当时装的是哪一卷。料盘没有取走时以结束时的绑定为准，用户可能在打印途中才绑定或更正。
func (d *settlement) spool(used usedSlot) types.ID {
	started, last := spoolIn(d.usage.printInfo.Slots, used.AMS, used.Slot), d.slots[boundSlot{used.AMS, used.Slot}]
	switch {
	case used.Emptied:
		return cmp.Or(used.SpoolID, started) // 之后绑定的是另一卷
	case d.stale:
		return cmp.Or(used.SpoolID, started, last)
	}
	return cmp.Or(last, used.SpoolID, started)
}

// maxTitle 是使用记录中标题的长度上限。
const maxTitle = 200

func newRecord(p *printer.Printer, t *cloud.Task, ref int) *record.Record {
	title := []rune(t.DisplayTitle())
	r := &record.Record{UserID: p.UserID, TaskID: new(t.ID.V), DeviceID: &p.DeviceID, AMSRef: &ref,
		Title: new(string(title[:min(len(title), maxTitle)])), Status: record.StatusPrinting}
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
	err := tx.GetContext(ctx, &item, "SELECT id, user_id, net_weight, used_weight FROM spools WHERE id = ? AND user_id = ? AND is_delete = 0"+s.DB.ForUpdate(), id, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &item, err
}

func setUsed(ctx context.Context, tx *sqlx.Tx, item *stock, weight decimal.Decimal) error {
	now := types.Now()
	item.Used = &types.Decimal{Decimal: weight}
	_, err := tx.ExecContext(ctx, "UPDATE spools SET used_weight = ?, first_used_time = COALESCE(first_used_time, ?), last_used_time = ?, update_time = ? WHERE id = ?",
		weight, now, now, now, item.ID)
	return err
}

// deduct 扣减耗材，并把 r 的实际用量改为从 item 扣减的重量，这样删除或迁移记录时能准确退回。
// 打开拆分时，超出剩余重量的部分由后面续上的耗材分摊，各有一条单独的记录。
func (s *Service) deduct(ctx context.Context, tx *sqlx.Tx, d *settlement, r *record.Record, item *stock, next []types.ID) error {
	left := r.ActualWeight.Decimal
	take := func(item *stock) (decimal.Decimal, error) {
		part := left
		if *d.split && item.Net != nil {
			part = decimal.Min(left, decimal.Max(item.Net.Sub(item.used()), decimal.Zero))
		}
		left = left.Sub(part)
		return part, setUsed(ctx, tx, item, item.used().Add(part))
	}
	part, err := take(item)
	if err != nil {
		return err
	}
	r.ActualWeight = &types.Decimal{Decimal: part}
	for _, spoolID := range next {
		if !left.IsPositive() {
			break
		}
		item, err := s.lockSpool(ctx, tx, d.printer.UserID, spoolID)
		if err != nil {
			return err
		}
		if item == nil || item.Net == nil || !item.Net.GreaterThan(item.used()) {
			continue
		}
		part, err := take(item)
		if err != nil {
			return err
		}
		if err := s.saveExtra(ctx, tx, r, &item.ID, part, record.AutoRefill); err != nil {
			return err
		}
	}
	if left.IsPositive() {
		// 不知道续的是哪一卷。记录不绑定耗材，由用户在使用记录中选择
		return s.saveExtra(ctx, tx, r, nil, left, record.ManualRefill)
	}
	return nil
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

// saveExtra 为 task 的续料单独保存一条记录，归属同一个订单。
func (s *Service) saveExtra(ctx context.Context, tx *sqlx.Tx, task *record.Record, spoolID *types.ID, weight decimal.Decimal, title string) error {
	used := &types.Decimal{Decimal: weight}
	r := &record.Record{UserID: task.UserID, SpoolID: spoolID, Title: &title, Status: task.Status, PrintProgress: task.PrintProgress,
		TaskWeight: used, ActualWeight: used, StartTime: task.EndTime, EndTime: task.EndTime, OrderID: task.OrderID}
	if err := s.Records.FillCost(ctx, tx, r); err != nil {
		return err
	}
	return s.Records.Save(ctx, tx, r)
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
func (s *Service) saveStart(p *printer.Printer, e *event, t *cloud.Task, status *bambu.Status, slots bindings) error {
	d := settlement{printer: p, status: status}
	return s.update(e, func(tx *sqlx.Tx) error {
		for _, filament := range filaments(t) {
			existing, err := s.Records.FindTask(s.ctx, tx, t.ID.V, filament.Ref)
			if err != nil {
				return err
			}
			if existing != nil {
				continue
			}
			r := newRecord(p, t, filament.Ref)
			if slot, ok := d.slot(filament.Ref); ok && slots[slot] != 0 {
				r.SpoolID = new(slots[slot])
			}
			if err := s.Records.Save(s.ctx, tx, r); err != nil {
				return err
			}
		}
		return nil
	})
}
