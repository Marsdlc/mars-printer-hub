package task

import (
	"bytes"
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/Marsdlc/mars-printer-hub/server/internal/bambu"
	"github.com/Marsdlc/mars-printer-hub/server/internal/cloud"
	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
	"github.com/Marsdlc/mars-printer-hub/server/internal/notify"
	"github.com/Marsdlc/mars-printer-hub/server/internal/printer"
	"github.com/Marsdlc/mars-printer-hub/server/internal/record"
	"github.com/Marsdlc/mars-printer-hub/server/internal/settings"
	"github.com/Marsdlc/mars-printer-hub/server/internal/spool"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

const (
	// 拓竹云无法访问时，任务结束后最多重试这么久
	settleLifetime = 72 * time.Hour
	// 打印开始后，查询任务最多重试这么久
	registerLifetime = 30 * time.Minute
	maxRetryDelay    = time.Hour
	maxCoverSize     = 20 << 20
	// maxURL 是使用记录中封面地址的长度上限
	maxURL = 255
)

// retryDelay 是第一次重试前的等待时间，之后每次加倍。
var retryDelay = 30 * time.Second

// lightDelay 是开灯后等待画面稳定的时间。
var lightDelay = 5 * time.Second

// endedData 是任务结束时保存下来的信息。结算可能因为拓竹云无法访问而推迟，不能使用届时的状态。
type endedData struct {
	Status *bambu.Status `json:"status"`
	// State 和 Percent 见 bambu.Ended，Since 是在此之前最后一次收到消息的时间。
	State   string         `json:"state"`
	Percent bambu.Opt[int] `json:"percent"`
	Since   *types.Time    `json:"since,omitzero"`
	Job     bambu.Job      `json:"job,omitzero"`
	Slots   []slotSpool    `json:"slots"`
	// 以下字段在第一次处理时填写。Split 是当时的续料拆分设置。
	Usage *usage `json:"usage,omitzero"`
	Split *bool  `json:"split,omitzero"`
}

var (
	errToken   = errors.New("拓竹账号未登录或登录已过期")
	errNoCover = errors.New("任务没有封面")
)

// started 处理新任务开始。查询拓竹云由 register 完成，失败时可以重试。
func (s *Service) started(p *printer.Printer, e *event, data eventData) error {
	previous, err := loadPrint(s.ctx, s.DB, p.DeviceID)
	if err != nil {
		return err
	}
	if !previous.Closed && previous.Started != nil && (previous.Started.UnixMilli() == e.CreateTime.UnixMilli() || previous.Job.Same(data.Job)) {
		return s.registerLater(s.DB, e.DeviceID, e.CreateTime.Time) // 重复的开始事件，不能清除已收集的信息
	}
	if err := s.settleWaiting(p); err != nil {
		return err
	}
	if err := s.settleStale(p, e, previous, data.Job); errors.Is(err, errGone) {
		return err
	} else if err != nil {
		slog.Error("补做以前的任务失败", "deviceId", p.DeviceID, "error", err)
	}
	if err := s.update(e, func(tx *sqlx.Tx) error {
		if err := s.savePrint(s.ctx, tx, p.DeviceID, &usage{Started: &e.CreateTime, printInfo: printInfo{Job: data.Job, Slots: data.Slots}}); err != nil {
			return err
		}
		return s.registerLater(tx, e.DeviceID, e.CreateTime.Time)
	}); err != nil {
		return err
	}
	if time.Since(e.CreateTime.Time) < noticeLifetime && s.Intranet && bambu.FindModel(p.ModelCode()) == bambu.P1S && s.enabled(settings.P1SAutoOffLight) {
		s.light(p, false)
	}
	return nil
}

func (s *Service) registerLater(q database.Querier, deviceID string, started time.Time) error {
	if err := s.cancelRegister(q, deviceID); err != nil {
		return err
	}
	return insertEvent(s.ctx, q, deviceID, kindRegister, eventData{}, started)
}

func (s *Service) cancelRegister(q database.Querier, deviceID string) error {
	_, err := q.ExecContext(s.ctx, "DELETE FROM printer_event WHERE device_id = ? AND kind = ?", deviceID, kindRegister)
	return err
}

// register 从拓竹云查询正在打印的任务，建立使用记录并保存封面。
func (s *Service) register(p *printer.Printer, e *event) error {
	current, err := loadPrint(s.ctx, s.DB, p.DeviceID)
	if err != nil {
		return err
	}
	if current.Closed || current.Started == nil || current.Job.Local {
		return nil // 已经结束的由 ended 处理
	}
	u, err := s.Users.Find(s.ctx, p.UserID)
	if err != nil {
		return err
	}
	if !cloud.Authenticated(u) {
		return errToken
	}
	tasks, err := s.Cloud.Tasks(s.ctx, u, p.DeviceID, 20)
	if err != nil {
		return err
	}
	t := current.current(tasks)
	if t != nil {
		claimed, _, err := s.waitingTasks(p.DeviceID)
		if err != nil {
			return err
		}
		settled, err := s.settled(s.ctx, t)
		if err != nil {
			return err
		}
		if settled || slices.Contains(claimed, t.ID.V) {
			t = nil
		}
	}
	if t == nil {
		if ids := current.Job.IDs; len(ids) > 0 {
			if byID(tasks, ids...) != nil {
				return nil // 任务已经结束或结算过
			}
			return errNoTask
		}
		if err := s.changePrint(e, func(u *usage) {
			u.Previous = nil
			for _, t := range tasks {
				if ended, end := t.Ended(); ended && end.Before(u.Started.Time) {
					u.Previous = append(u.Previous, t.ID.V)
				}
			}
		}); err != nil {
			return err
		}
		return errNoTask
	}
	if err := s.changePrint(e, func(u *usage) { u.TaskID = t.ID.V }); err != nil {
		return err
	}
	slog.Info("已找到正在打印的任务", "deviceId", p.DeviceID, "taskId", t.ID.V, "byPrinterJobId", len(current.Job.IDs) > 0)
	slots, status := toBindings(current.printInfo.Slots), s.devices.Status(p.DeviceID)
	if err := s.saveStart(p, e, t, status, slots); err != nil {
		return err
	}
	if time.Since(e.CreateTime.Time) < noticeLifetime && s.Intranet {
		if err := s.checkFilaments(p, t, status, slots); err != nil {
			slog.Error("检查任务所需耗材失败", "deviceId", p.DeviceID, "error", err)
		}
	}
	return s.saveCover(p, e, t)
}

// waitingEvents 返回还没有结算的结束事件。
func (s *Service) waitingEvents(ctx context.Context, deviceID string) ([]event, []*endedData, error) {
	var events []event
	if err := s.DB.SelectContext(ctx, &events, "SELECT "+eventColumns+" FROM printer_event WHERE device_id = ? AND kind = ? ORDER BY id", deviceID, kindEnded); err != nil {
		return nil, nil, err
	}
	var waiting []event
	var ends []*endedData
	for _, e := range events {
		var data eventData
		if err := jsonv2.Unmarshal(e.Data, &data); err != nil || data.Ended == nil {
			continue
		}
		waiting, ends = append(waiting, e), append(ends, data.Ended)
	}
	return waiting, ends, nil
}

// waitingTasks 返回等待结算的任务。unknown 为 true 时，还有不知道对应哪个任务的。
func (s *Service) waitingTasks(deviceID string) (ids []types.ID, unknown bool, err error) {
	_, ends, err := s.waitingEvents(s.ctx, deviceID)
	for _, d := range ends {
		switch {
		case d.Usage == nil:
			unknown = true
		case len(d.ids()) > 0:
			ids = append(ids, d.ids()...)
		case d.Usage.TaskID != 0:
			ids = append(ids, d.Usage.TaskID)
		default:
			unknown = unknown || !d.local()
		}
	}
	return ids, unknown, err
}

// settleWaiting 在新任务开始前，再试一次等待重试的任务。
func (s *Service) settleWaiting(p *printer.Printer) error {
	var waiting []event
	if err := s.DB.SelectContext(s.ctx, &waiting, "SELECT "+eventColumns+" FROM printer_event WHERE device_id = ? AND kind = ? AND next_time IS NOT NULL ORDER BY id",
		p.DeviceID, kindEnded); err != nil {
		return err
	}
	for _, e := range waiting {
		if err := s.handle(&e); err != nil {
			return err
		}
	}
	return nil
}

// settleStale 处理仍显示为正在打印的旧任务，例如结束时本程序没有运行。job 是刚开始的任务。
func (s *Service) settleStale(p *printer.Printer, e *event, previous *usage, job bambu.Job) error {
	waiting, unknown, err := s.waitingTasks(p.DeviceID)
	if err != nil || unknown {
		return err // 等它们处理完，下次再检查
	}
	var taskIDs []types.ID
	if err := s.DB.SelectContext(s.ctx, &taskIDs, `SELECT DISTINCT task_id FROM spool_used_records
		WHERE device_id = ? AND user_id = ? AND status = ? AND task_id IS NOT NULL AND is_delete = 0 ORDER BY task_id`, p.DeviceID, p.UserID, record.StatusPrinting); err != nil {
		return err
	}
	return s.settleOld(p, e, previous, slices.DeleteFunc(taskIDs, func(id types.ID) bool { return slices.Contains(job.IDs, id) || slices.Contains(waiting, id) }))
}

// settleOld 按拓竹云的结果结算旧任务，还没有结果的保持原状。
func (s *Service) settleOld(p *printer.Printer, e *event, previous *usage, taskIDs []types.ID) error {
	if len(taskIDs) == 0 {
		return nil
	}
	u, err := s.Users.Find(s.ctx, p.UserID)
	if err != nil {
		return err
	}
	if !cloud.Authenticated(u) {
		return errToken
	}
	for _, id := range taskIDs {
		t, err := s.Cloud.TaskByID(s.ctx, u, int64(id))
		if err != nil {
			return err
		}
		if t == nil {
			slog.Warn("拓竹云中已查不到旧任务，保持原状", "deviceId", p.DeviceID, "taskId", id)
			continue
		}
		if ended, end := t.Ended(); !ended || !ready(t, end) {
			continue
		}
		percent := 0
		if t.Status.V == cloud.TaskSuccess {
			percent = 100
		}
		d, err := s.oldSettlement(s.ctx, p, t, percent, previous)
		if err != nil {
			return err
		}
		d.trigger = e.ID
		if err := s.settle(s.ctx, d); err != nil {
			return err
		}
		slog.Info("已补做旧任务", "deviceId", p.DeviceID, "taskId", id, "percent", percent)
	}
	return nil
}

// oldSettlement 用来结算一个没有保存结束信息的任务。collected 是最近一次打印的信息，属于这个任务时才使用。
func (s *Service) oldSettlement(ctx context.Context, p *printer.Printer, t *cloud.Task, percent int, collected *usage) (settlement, error) {
	bound, err := boundSpools(ctx, s.DB, p.DeviceID)
	d := settlement{printer: p, task: t, percent: percent, status: s.devices.Status(p.DeviceID), usage: &usage{}, slots: toBindings(bound), stale: true}
	if collected.covers(t) {
		d.usage = new(*collected)
	}
	return d, err
}

// ended 结算刚结束的任务。返回错误时稍后重试。
func (s *Service) ended(e *event, d *endedData) error {
	p, err := s.Printers.ByDeviceID(s.ctx, e.DeviceID)
	if err != nil {
		return err
	}
	if p == nil {
		return nil
	}
	if d.Usage == nil {
		if err := s.collect(e, d); err != nil {
			return err
		}
	}
	u, err := s.Users.Find(s.ctx, p.UserID)
	if err != nil {
		return err
	}
	if !cloud.Authenticated(u) {
		return errToken
	}
	t, err := s.find(s.ctx, u, e, d)
	switch {
	case err != nil:
		return err
	case t == nil && d.local():
		return errLocal
	case t == nil && (len(d.ids()) > 0 || d.Usage.TaskID != 0):
		return errNoTask
	case t == nil:
		return errNotFound
	}
	if guessed := d.Usage.TaskID; guessed != 0 && guessed != t.ID.V {
		// 开始时猜错了任务。那是以前的打印，不能一直显示为正在打印
		if err := s.settleOld(p, e, &usage{}, []types.ID{guessed}); err != nil {
			return err
		}
	}
	open, err := s.open(s.ctx, t)
	switch {
	case err != nil:
		return err
	case !open && complete(t):
		return nil // 已经处理过
	case !open, !ready(t, e.CreateTime.Time):
		return errIncomplete
	}
	percent, err := d.percent(t, time.Since(e.CreateTime.Time))
	if err != nil {
		return err
	}
	if err := s.settle(s.ctx, d.settlement(p, t, percent, e)); err != nil {
		return err
	}
	slog.Info("任务已结算", "deviceId", p.DeviceID, "taskId", t.ID.V, "percent", percent, "complete", complete(t))
	s.refreshPage(p)
	if !complete(t) {
		return errIncomplete // 其余的等资料补齐
	}
	return nil
}

// settlement 用结束时保存的信息结算 t。资料不完整时保留事件，补齐后再结算其余的耗材。
func (d *endedData) settlement(p *printer.Printer, t *cloud.Task, percent int, e *event) settlement {
	return settlement{printer: p, task: t, percent: percent, status: d.Status, usage: d.Usage, slots: toBindings(d.Slots), split: d.Split,
		end: e.CreateTime.Time, trigger: e.ID, finish: complete(t)}
}

// collect 把本次打印收集到的信息移到事件中，后面的打印不会影响它。封面留在原处，设备页面还要显示。
func (s *Service) collect(e *event, d *endedData) error {
	split, err := s.Settings.Enabled(s.ctx, settings.AutoReplenishSplitDeduction)
	if err != nil {
		return err
	}
	return s.update(e, func(tx *sqlx.Tx) error {
		collected, err := loadPrint(s.ctx, tx, e.DeviceID)
		if err != nil {
			return err
		}
		left := &usage{Cover: collected.Cover, Started: collected.Started, printInfo: printInfo{Closed: true}}
		if collected.Closed {
			// 没有收到这次打印的开始，只有用过的槽位和截图是这次的
			collected = &usage{Slots: collected.Slots, Snapshots: collected.Snapshots, printInfo: printInfo{Emptied: collected.Emptied, Job: collected.Job}}
		}
		saved := *d
		saved.Usage, saved.Split = collected, &split
		content, err := json.Marshal(eventData{Ended: &saved})
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(s.ctx, "UPDATE printer_event SET data = ? WHERE id = ?", string(content), e.ID); err != nil {
			return err
		}
		if err := s.cancelRegister(tx, e.DeviceID); err != nil {
			return err
		}
		if err := s.savePrint(s.ctx, tx, e.DeviceID, left); err != nil {
			return err
		}
		*d = saved
		return nil
	})
}

// retry 安排下一次重试。
func (s *Service) retry(e *event, cause error) error {
	age := time.Since(e.CreateTime.Time)
	switch {
	case e.Kind == kindRegister:
		if age > registerLifetime {
			slog.Info("没有查到正在打印的任务，结束时再处理", "deviceId", e.DeviceID, "reason", cloud.Reason(cause))
			return deleteEvent(s.ctx, s.DB, e.ID)
		}
	case errors.Is(cause, errNotFound) && age > searchLifetime, errors.Is(cause, errLocal) && age > patience:
		slog.Info("拓竹云中没有这次打印的任务，不扣减耗材", "deviceId", e.DeviceID)
		return deleteEvent(s.ctx, s.DB, e.ID)
	case age > settleLifetime:
		slog.Error("多次重试后仍无法结算任务，已放弃。可在设备的任务列表中手动处理", "deviceId", e.DeviceID, "error", cause)
		return deleteEvent(s.ctx, s.DB, e.ID)
	}
	delay := min(retryDelay<<min(e.Attempts, 10), maxRetryDelay)
	slog.Warn("暂时无法处理任务，稍后重试", "deviceId", e.DeviceID, "event", e.Kind, "after", delay.String(), "error", cause)
	_, err := s.DB.ExecContext(s.ctx, "UPDATE printer_event SET attempts = attempts + 1, next_time = ? WHERE id = ?", types.Time{Time: time.Now().Add(delay)}, e.ID)
	return err
}

// checkFilaments 检查任务需要的耗材与槽位绑定的是否相符，不符时发送通知。
func (s *Service) checkFilaments(p *printer.Printer, t *cloud.Task, status *bambu.Status, slots bindings) error {
	spools, err := spool.Find(s.ctx, s.DB, slices.Collect(maps.Values(slots)))
	if err != nil {
		return err
	}
	d := settlement{printer: p, status: status}
	for _, filament := range filaments(t) {
		ref := filament.Ref
		if !filament.Type.OK || filament.Weight == nil {
			continue
		}
		slot, _ := d.slot(ref)
		spoolID, exists := slots[slot]
		if !exists {
			continue
		}
		selected := spools[spoolID]
		switch {
		case spoolID == 0:
			s.Notify(notify.FilamentNotBound(p.Name, ref))
			continue
		case selected == nil:
			s.Notify(notify.FilamentNotFound(p.Name, spoolID))
			continue
		}
		if selected.MaterialType == nil || *selected.MaterialType != filament.Type.V {
			s.Notify(notify.FilamentMismatch(p.Name, ref, filament.Type.V, selected.MaterialType, selected.Name))
		}
		if available := selected.RemainingWeight.InexactFloat64(); selected.NetWeight != nil && filament.Weight.InexactFloat64() > available {
			s.Notify(notify.FilamentInsufficient(p.Name, ref, selected.Name, filament.Weight.InexactFloat64(), available))
		}
	}
	return nil
}

// Cover 返回设备页面显示的任务封面。正在打印但还没有封面时，在后台获取。
func (s *Service) Cover(ctx context.Context, deviceID string, printing bool) (*string, error) {
	u, err := loadPrint(ctx, s.DB, deviceID)
	if err != nil || u.Cover != nil {
		return u.cover(), err
	}
	if printing && s.covers.Allow(deviceID) {
		if err := insertEvent(ctx, s.DB, deviceID, kindCover, eventData{}, time.Now()); err != nil {
			return nil, err
		}
		s.Wake(deviceID)
	}
	return nil, nil
}

func (u *usage) cover() *string {
	if u == nil {
		return nil
	}
	return u.Cover
}

// refreshCover 重新获取当前任务的封面。由设备页面触发时，已有封面就不再获取。
func (s *Service) refreshCover(p *printer.Printer, e *event) error {
	current, err := loadPrint(s.ctx, s.DB, p.DeviceID)
	if err != nil || current.Cover != nil && e.Kind == kindCover {
		return err
	}
	u, err := s.Users.Find(s.ctx, p.UserID)
	if err != nil {
		return err
	}
	if !cloud.Authenticated(u) {
		return errToken
	}
	tasks, err := s.Cloud.Tasks(s.ctx, u, p.DeviceID, 20)
	if err != nil {
		return err
	}
	if t := current.current(tasks); t != nil {
		return s.saveCover(p, e, t)
	}
	return nil
}

func (s *Service) saveCover(p *printer.Printer, e *event, t *cloud.Task) error {
	url, err := s.uploadCover(s.ctx, t)
	if errors.Is(err, errNoCover) {
		return nil
	}
	if err != nil {
		logCover(p, err)
		return nil
	}
	if err := s.changePrint(e, func(u *usage) { u.Cover = &url }); err != nil {
		return err
	}
	s.refreshPage(p)
	return nil
}

func logCover(p *printer.Printer, err error) {
	slog.Warn("保存任务封面失败", "deviceId", p.DeviceID, "error", cloud.Reason(err))
}

// uploadCover 把拓竹的临时封面保存到自己的对象存储。没有封面或没有配置对象存储时返回 errNoCover。
func (s *Service) uploadCover(ctx context.Context, t *cloud.Task) (string, error) {
	if strings.TrimSpace(t.Cover.V) == "" || !s.Storage.Available(ctx) {
		return "", errNoCover
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, t.Cover.V, nil)
	if err != nil {
		return "", err
	}
	response, err := s.http.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", cloud.StatusError(response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxCoverSize+1))
	if err != nil {
		return "", err
	}
	if len(data) > maxCoverSize {
		return "", fmt.Errorf("封面超过 %d MB", maxCoverSize>>20)
	}
	url, err := s.Storage.Upload(ctx, timestamp()+"_taskCover.png", bytes.NewReader(data), int64(len(data)), "image/png")
	if err == nil && len(url) > maxURL {
		return "", fmt.Errorf("封面地址超过 %d 个字符，请缩短对象存储的访问地址", maxURL)
	}
	return url, err
}

func timestamp() string { return strings.ReplaceAll(time.Now().Format("20060102150405.000"), ".", "") }

// snapshot 在打印到指定进度时保存一张截图。
func (s *Service) snapshot(p *printer.Printer, e *event, percent int) error {
	if !s.enabled(settings.AutoSnapshot) || !s.Storage.Available(s.ctx) || p.IPAddress == nil || p.AccessCode == nil ||
		strings.TrimSpace(*p.IPAddress) == "" || strings.TrimSpace(*p.AccessCode) == "" {
		return nil
	}
	current, err := loadPrint(s.ctx, s.DB, p.DeviceID)
	if err != nil || current.Snapshots[percent] != "" {
		return err
	}
	image, err := s.capture(p)
	if err != nil {
		return fmt.Errorf("截图失败：%w", err)
	}
	url, err := s.Storage.Upload(s.ctx, timestamp()+"_"+strconv.Itoa(percent)+".webp", bytes.NewReader(image), int64(len(image)), "image/webp")
	if err != nil {
		return fmt.Errorf("上传截图失败：%w", err)
	}
	return s.changePrint(e, func(u *usage) {
		if u.Snapshots == nil {
			u.Snapshots = map[int]string{}
		}
		u.Snapshots[percent] = url
	})
}

// darkModels 是打印时会自动关灯的机型，截图前需要先开灯。
var darkModels = []*bambu.Model{bambu.P1P, bambu.P1S, bambu.A1, bambu.A1Mini}

func (s *Service) capture(p *printer.Printer) ([]byte, error) {
	if slices.Contains(darkModels, bambu.FindModel(p.ModelCode())) && s.enabled(settings.P1SAutoOffLight) {
		s.light(p, true)
		defer s.light(p, false)
		select {
		case <-s.ctx.Done():
			return nil, s.ctx.Err()
		case <-time.After(lightDelay):
		}
	}
	return s.Camera.Capture(s.ctx, p)
}

func (s *Service) light(p *printer.Printer, on bool) {
	if err := s.devices.SetLight(p, on); err != nil {
		slog.Warn("自动开关灯失败", "deviceId", p.DeviceID, "on", on, "error", err)
	}
}
