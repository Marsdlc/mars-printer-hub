package task

import (
	"bytes"
	"context"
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

	jsonv1 "encoding/json"

	"github.com/jmoiron/sqlx"

	"github.com/Marsdlc/mars-printer-hub/server/internal/bambu"
	"github.com/Marsdlc/mars-printer-hub/server/internal/cloud"
	"github.com/Marsdlc/mars-printer-hub/server/internal/notify"
	"github.com/Marsdlc/mars-printer-hub/server/internal/printer"
	"github.com/Marsdlc/mars-printer-hub/server/internal/record"
	"github.com/Marsdlc/mars-printer-hub/server/internal/settings"
	"github.com/Marsdlc/mars-printer-hub/server/internal/spool"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
	"github.com/Marsdlc/mars-printer-hub/server/internal/user"
)

const (
	// 拓竹云无法访问时，任务结束后最多重试这么久
	settleLifetime = 72 * time.Hour
	maxRetryDelay  = time.Hour
	maxCoverSize   = 20 << 20
)

// retryDelay 是第一次重试前的等待时间，之后每次加倍。
var retryDelay = 30 * time.Second

// lightDelay 是开灯后等待画面稳定的时间。
var lightDelay = 5 * time.Second

// endedData 是任务结束时保存下来的信息。结算可能因为拓竹云无法访问而推迟，不能使用届时的状态。
type endedData struct {
	Status *bambu.Status `json:"status"`
	// Usage 和 Slots 在第一次处理时填写。
	Usage *usage      `json:"usage,omitzero"`
	Slots []endedSlot `json:"slots,omitzero"`
}

type endedSlot struct {
	AMS     int      `json:"ams"`
	Slot    int      `json:"slot"`
	SpoolID types.ID `json:"spoolId"`
}

var (
	errToken   = errors.New("拓竹账号未登录或登录已过期")
	errNoCover = errors.New("任务没有封面")
)

// started 处理新任务开始。
func (s *Service) started(p *printer.Printer, e *event) error {
	settled, err := s.settleWaiting(p)
	if err != nil {
		return err
	}
	u, err := s.Users.Find(s.ctx, p.UserID)
	if err != nil {
		return err
	}
	previous, err := loadPrint(s.ctx, s.DB, p.DeviceID)
	if err != nil {
		return err
	}
	if settled {
		if err := s.settleStale(p, u, previous); err != nil {
			slog.Error("补做以前的任务失败", "deviceId", p.DeviceID, "error", err)
		}
	}
	if err := s.savePrint(s.ctx, s.DB, p.DeviceID, &usage{Started: &e.CreateTime}); err != nil {
		return err
	}
	fresh := time.Since(e.CreateTime.Time) < noticeLifetime
	if fresh && s.Intranet && bambu.FindModel(p.ModelCode()) == bambu.P1S && s.enabled(settings.P1SAutoOffLight) {
		s.light(p, false)
	}

	if !cloud.Authenticated(u) {
		return errToken
	}
	t, err := s.Cloud.LatestTask(s.ctx, u, p.DeviceID, time.Time{})
	if err != nil || t == nil {
		return err
	}
	if ended, _ := t.Ended(); ended {
		return nil // 不是从拓竹云发起的打印，这里查到的是以前的任务
	}
	slots, err := s.bindings(s.ctx, p)
	if err != nil {
		return err
	}
	status := s.devices.Status(p.DeviceID)
	if err := s.saveStart(s.ctx, p, t, status, slots); err != nil {
		return err
	}
	if fresh && s.Intranet {
		if err := s.checkFilaments(p, t, status, slots); err != nil {
			slog.Error("检查任务所需耗材失败", "deviceId", p.DeviceID, "error", err)
		}
	}
	return s.saveCover(p, t)
}

// settleWaiting 在新任务开始前，再试一次等待重试的任务。全部完成时返回 true。
func (s *Service) settleWaiting(p *printer.Printer) (bool, error) {
	var waiting []event
	if err := s.DB.SelectContext(s.ctx, &waiting, "SELECT "+eventColumns+" FROM printer_event WHERE device_id = ? AND next_time IS NOT NULL ORDER BY id", p.DeviceID); err != nil {
		return false, err
	}
	for _, e := range waiting {
		if err := s.handle(&e); err != nil {
			return false, err
		}
	}
	var left int
	err := s.DB.GetContext(s.ctx, &left, "SELECT COUNT(*) FROM printer_event WHERE device_id = ? AND next_time IS NOT NULL", p.DeviceID)
	return left == 0, err
}

// settleStale 处理仍显示为正在打印的旧任务，例如结束时本程序没有运行。
func (s *Service) settleStale(p *printer.Printer, u *user.User, previous *usage) error {
	var taskIDs []int64
	if err := s.DB.SelectContext(s.ctx, &taskIDs, `SELECT DISTINCT task_id FROM spool_used_records
		WHERE device_id = ? AND user_id = ? AND status = ? AND task_id IS NOT NULL AND is_delete = 0 ORDER BY task_id`, p.DeviceID, p.UserID, record.StatusPrinting); err != nil || len(taskIDs) == 0 {
		return err
	}
	if !cloud.Authenticated(u) {
		return errToken
	}
	for _, id := range taskIDs {
		t, err := s.Cloud.TaskByID(s.ctx, u, id)
		if err != nil {
			return err
		}
		if t == nil {
			slog.Warn("拓竹云中已查不到旧任务，保持原状", "deviceId", p.DeviceID, "taskId", id)
			continue
		}
		ended, _ := t.Ended()
		if !ended {
			continue
		}
		percent := 0
		if t.Status.V == cloud.TaskSuccess {
			percent = 100
		}
		if err := s.settleTask(s.ctx, p, t, percent, previous); err != nil {
			return err
		}
		slog.Info("已补做旧任务", "deviceId", p.DeviceID, "taskId", id, "percent", percent)
	}
	return nil
}

// settleTask 用当前的状态和绑定关系结算一个以前的任务。
func (s *Service) settleTask(ctx context.Context, p *printer.Printer, t *cloud.Task, percent int, collected *usage) error {
	if !collected.covers(t) {
		collected = &usage{}
	}
	collected = new(*collected)
	if collected.Cover == nil {
		if url, err := s.uploadCover(ctx, t); err == nil {
			collected.Cover = &url
		} else if !errors.Is(err, errNoCover) {
			logCover(p, err)
		}
	}
	slots, err := s.bindings(ctx, p)
	if err != nil {
		return err
	}
	return s.settle(ctx, settlement{printer: p, task: t, percent: percent, status: s.devices.Status(p.DeviceID), usage: collected, slots: slots})
}

// ended 结算刚结束的任务。返回错误时稍后重试。
func (s *Service) ended(e *event, data *eventData) error {
	if data.Ended == nil {
		return deleteEvent(s.ctx, s.DB, e.ID)
	}
	p, err := s.Printers.ByDeviceID(s.ctx, e.DeviceID)
	if err != nil {
		return err
	}
	if p == nil {
		return deleteEvent(s.ctx, s.DB, e.ID)
	}
	if data.Ended.Usage == nil {
		if err := s.collect(p, e, data); err != nil {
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
	var before time.Time
	if time.Since(e.CreateTime.Time) > time.Minute {
		before = e.CreateTime.Add(time.Minute) // 隔了一段时间才结算，最新的可能已经是下一个任务
	}
	t, err := s.Cloud.LatestTask(s.ctx, u, p.DeviceID, before)
	if err != nil {
		return err
	}
	collected := data.Ended.Usage
	if t == nil || len(t.AMSDetailMapping) == 0 || collected.startedAfter(t) {
		slog.Info("拓竹云中没有这次打印的任务，不扣减耗材", "deviceId", p.DeviceID)
		return deleteEvent(s.ctx, s.DB, e.ID)
	}
	percent := data.Percent
	if percent == 99 && !t.Status.Is(cloud.TaskCanceled) {
		percent = 100
	}
	slots := bindings{}
	for _, slot := range data.Ended.Slots {
		slots[boundSlot{slot.AMS, slot.Slot}] = slot.SpoolID
	}
	if err := s.settle(s.ctx, settlement{printer: p, task: t, percent: percent, status: data.Ended.Status, usage: collected, slots: slots, eventID: e.ID}); err != nil {
		return err
	}
	slog.Info("任务已结算", "deviceId", p.DeviceID, "taskId", t.ID.V, "percent", percent)
	s.refreshPage(p)
	return nil
}

// collect 把本次打印收集到的信息和槽位绑定移到事件中，后面的打印不会影响它。封面留在原处，设备页面还要显示。
func (s *Service) collect(p *printer.Printer, e *event, data *eventData) error {
	collected, err := loadPrint(s.ctx, s.DB, p.DeviceID)
	if err != nil {
		return err
	}
	slots, err := s.bindings(s.ctx, p)
	if err != nil {
		return err
	}
	data.Ended.Usage = collected
	for slot, spoolID := range slots {
		data.Ended.Slots = append(data.Ended.Slots, endedSlot{slot.AMS, slot.Slot, spoolID})
	}
	content, err := jsonv1.Marshal(data)
	if err != nil {
		return err
	}
	return s.DB.InTx(s.ctx, func(tx *sqlx.Tx) error {
		if _, err := tx.ExecContext(s.ctx, "UPDATE printer_event SET data = ? WHERE id = ?", string(content), e.ID); err != nil {
			return err
		}
		return s.savePrint(s.ctx, tx, p.DeviceID, &usage{Cover: collected.Cover, Started: collected.Started})
	})
}

// retry 安排下一次重试。
func (s *Service) retry(e *event, cause error) error {
	if time.Since(e.CreateTime.Time) > settleLifetime {
		slog.Error("多次重试后仍无法结算任务，已放弃。可在设备的任务列表中手动处理", "deviceId", e.DeviceID, "error", cause)
		return deleteEvent(s.ctx, s.DB, e.ID)
	}
	delay := min(retryDelay<<min(e.Attempts, 10), maxRetryDelay)
	slog.Warn("暂时无法结算任务，稍后重试", "deviceId", e.DeviceID, "after", delay.String(), "error", cause)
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
	for _, filament := range t.AMSDetailMapping {
		ref := filament.AMS.V
		if !filament.AMS.OK || !filament.FilamentType.OK || !filament.Weight.OK {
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
		if selected.MaterialType == nil || *selected.MaterialType != filament.FilamentType.V {
			s.Notify(notify.FilamentMismatch(p.Name, ref, filament.FilamentType.V, selected.MaterialType, selected.Name))
		}
		if available := selected.RemainingWeight.InexactFloat64(); selected.NetWeight != nil && filament.Weight.V > available {
			s.Notify(notify.FilamentInsufficient(p.Name, ref, selected.Name, filament.Weight.V, available))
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
		if err := insertEvent(ctx, s.DB, deviceID, kindCover, eventData{}); err != nil {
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

// refreshCover 重新获取当前任务的封面。replace 为 false 时，已有封面就不再获取。
func (s *Service) refreshCover(p *printer.Printer, replace bool) error {
	current, err := loadPrint(s.ctx, s.DB, p.DeviceID)
	if err != nil || current.Cover != nil && !replace {
		return err
	}
	u, err := s.Users.Find(s.ctx, p.UserID)
	if err != nil {
		return err
	}
	if !cloud.Authenticated(u) {
		return errToken
	}
	t, err := s.Cloud.LatestTask(s.ctx, u, p.DeviceID, time.Time{})
	if err != nil || t == nil {
		return err
	}
	return s.saveCover(p, t)
}

func (s *Service) saveCover(p *printer.Printer, t *cloud.Task) error {
	url, err := s.uploadCover(s.ctx, t)
	if errors.Is(err, errNoCover) {
		return nil
	}
	if err != nil {
		logCover(p, err)
		return nil
	}
	if err := s.changePrint(p.DeviceID, func(u *usage) { u.Cover = &url }); err != nil {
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
	return s.Storage.Upload(ctx, timestamp()+"_taskCover.png", bytes.NewReader(data), int64(len(data)), "image/png")
}

func timestamp() string { return strings.ReplaceAll(time.Now().Format("20060102150405.000"), ".", "") }

// snapshot 在打印到指定进度时保存一张截图。
func (s *Service) snapshot(p *printer.Printer, percent int) error {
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
	return s.changePrint(p.DeviceID, func(u *usage) {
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
