package task

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/shopspring/decimal"

	"github.com/Marsdlc/mars-printer-hub/server/internal/bambu"
	"github.com/Marsdlc/mars-printer-hub/server/internal/cloud"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
	"github.com/Marsdlc/mars-printer-hub/server/internal/user"
)

const (
	// clockError 是本机与拓竹云之间允许的时间误差。
	clockError = 5 * time.Minute
	// 任务结束后，最多等拓竹云这么久来补全资料，之后按已有的资料处理
	patience = 10 * time.Minute
	// 拓竹云正常但一直没有对应的任务，而打印机也没有上报任务编号时，不再继续查找
	searchLifetime = 2 * time.Hour
	// 打印机报告已完成，但进度对不上，而拓竹云一直没有结果时，超过这个时间就按成功处理
	resultLifetime = 24 * time.Hour
	// maxPreparing 是从建立任务到开始打印最多需要的时间
	maxPreparing = 30 * time.Minute
)

var (
	errNoTask     = errors.New("拓竹云中还没有这个任务")
	errNotFound   = errors.New("拓竹云中没有找到这次打印的任务")
	errLocal      = errors.New("打印机报告这次打印不是从拓竹云发起的")
	errIncomplete = errors.New("拓竹云中的任务资料还不完整")
	errUndecided  = errors.New("拓竹云还没有更新任务的结果")
)

// current 返回正在打印的任务。tasks 中最近开始的在前。没有编号时只能认为是最近开始的那一个。
func (u *usage) current(tasks []*cloud.Task) *cloud.Task {
	for i, t := range tasks {
		if len(u.Job.IDs) > 0 && slices.Contains(u.Job.IDs, t.ID.V) || len(u.Job.IDs) == 0 && i == 0 && !u.Job.Local {
			if ended, _ := t.Ended(); ended || len(u.Job.IDs) == 0 && u.Started != nil && t.Started().After(u.Started.Add(clockError)) {
				return nil // 不是从拓竹云发起的打印，这里查到的是以前的任务
			}
			return t
		}
	}
	return nil
}

func byID(tasks []*cloud.Task, ids ...types.ID) *cloud.Task {
	if i := slices.IndexFunc(tasks, func(t *cloud.Task) bool { return slices.Contains(ids, t.ID.V) }); i >= 0 {
		return tasks[i]
	}
	return nil
}

// find 查找刚结束的打印对应的任务，没有时返回 nil。
//
// 打印机上报的编号最可靠，其次是开始打印时确认过的任务。都没有时只能按时间判断。
func (s *Service) find(ctx context.Context, u *user.User, e *event, d *endedData) (*cloud.Task, error) {
	var tasks []*cloud.Task
	first := func(matches func(t *cloud.Task) bool) (*cloud.Task, error) {
		for _, t := range tasks {
			if !matches(t) || slices.Contains(d.Usage.Previous, t.ID.V) {
				continue
			}
			// 已经结算过的是另一次打印
			if settled, err := s.settled(ctx, t); err != nil || !settled {
				return t, err
			}
		}
		return nil, nil
	}
	for _, limit := range []int{20, 100} {
		var err error
		if tasks, err = s.Cloud.Tasks(ctx, u, e.DeviceID, limit); err != nil {
			return nil, err
		}
		switch {
		case len(d.ids()) > 0:
			if t := byID(tasks, d.ids()...); t != nil {
				return t, nil
			}
			continue
		case d.local():
			continue
		case d.Usage.TaskID != 0:
			if t := byID(tasks, d.Usage.TaskID); t == nil {
				continue
			} else if d.fits(t, e.CreateTime.Time) {
				return t, nil
			}
			// 开始时猜错了，它在这次打印之前就已结束
		}
		if t, err := first(func(t *cloud.Task) bool { return d.fits(t, e.CreateTime.Time) }); err != nil || t != nil {
			return t, err
		}
	}
	if len(d.ids()) == 0 && !d.local() || time.Since(e.CreateTime.Time) < patience {
		return nil, nil
	}
	// 编号一直对不上，可能是固件的编号含义不同。一台打印机同时只能打印一个任务，开始和结束时间都吻合时可以确定
	t, err := first(func(t *cloud.Task) bool { return d.sameTime(t, e.CreateTime.Time) })
	if t != nil {
		slog.Warn("打印机上报的编号与拓竹云不符，按开始和结束时间确定任务", "deviceId", e.DeviceID, "taskId", t.ID.V, "printerJobIds", d.ids(), "local", d.local())
	}
	return t, err
}

// fits 判断任务的时间与这次打印不矛盾：在打印开始之前建立，在最后一次看到它正在打印之后结束。
func (d *endedData) fits(t *cloud.Task, end time.Time) bool {
	latestStart, earliestEnd := end, time.Time{}
	if d.Since != nil {
		earliestEnd = d.Since.Time
	}
	if started := d.Usage.Started; started != nil {
		if limit := started.Add(clockError); limit.Before(latestStart) {
			latestStart = limit
		}
		if started.After(earliestEnd) {
			earliestEnd = started.Time
		}
	}
	ended, taskEnd := t.Ended()
	return !t.Started().After(latestStart) && (!ended || taskEnd.IsZero() || !taskEnd.Before(earliestEnd.Add(-clockError)))
}

// sameTime 判断任务与这次打印同时开始、同时结束。任务建立后，打印机还要准备一段时间才开始打印。
func (d *endedData) sameTime(t *cloud.Task, end time.Time) bool {
	ended, taskEnd := t.Ended()
	if !ended || d.Usage.Started == nil {
		return false
	}
	preparing := d.Usage.Started.Sub(t.Started())
	return preparing > -clockError && preparing < maxPreparing && taskEnd.Sub(end).Abs() < clockError
}

func (d *endedData) ids() []types.ID {
	if len(d.Job.IDs) > 0 {
		return d.Job.IDs
	}
	return d.Usage.Job.IDs
}

// local 判断打印机明确报告了没有云端任务。
func (d *endedData) local() bool { return len(d.ids()) == 0 && (d.Job.Local || d.Usage.Job.Local) }

// percent 返回按多少进度扣减，100 表示成功。
//
// 打印机的状态和进度有时不一致，例如重新连接后先收到“完成”，进度还是断线前的。此时以拓竹云的结果为准，
// 拓竹云还没有结果时返回 errUndecided。age 是任务结束后过去的时间。
func (d *endedData) percent(t *cloud.Task, age time.Duration) (int, error) {
	percent := min(max(d.Percent.V, 0), 100)
	succeeded, canceled := t.Status.Is(cloud.TaskSuccess), t.Status.Is(cloud.TaskCanceled)
	switch d.State {
	case bambu.StateFinish:
		switch {
		case canceled:
			return percent, nil
		case succeeded, percent >= 99, age > resultLifetime:
			return 100, nil
		}
	case bambu.StateFailed:
		switch {
		case d.Percent.OK && percent < 99, canceled:
			return percent, nil
		case succeeded:
			return 100, nil
		case age > patience:
			return percent, nil
		}
	default:
		// 没有看到结束，只知道最后一次看到的进度
		switch {
		case succeeded:
			return 100, nil
		case canceled:
			return percent, nil
		}
	}
	return 0, errUndecided
}

// filament 是任务在一个槽位使用的耗材。
type filament struct {
	Ref  int
	Type bambu.Opt[string]
	// Weight 在拓竹云还没有给出完整的用量时为 nil。
	Weight *decimal.Decimal
}

// filaments 按槽位合并任务中的耗材。几种颜色可以使用同一个槽位，而使用记录每个槽位只有一条。
func filaments(t *cloud.Task) (merged []filament) {
	for _, f := range t.AMSDetailMapping {
		if !f.AMS.OK {
			continue
		}
		var weight *decimal.Decimal
		if f.Weight.OK && f.Weight.V >= 0 {
			weight = new(decimal.NewFromFloat(f.Weight.V))
		}
		i := slices.IndexFunc(merged, func(m filament) bool { return m.Ref == f.AMS.V })
		switch {
		case i < 0:
			merged = append(merged, filament{f.AMS.V, f.FilamentType, weight})
		case weight == nil || merged[i].Weight == nil:
			merged[i].Weight = nil
		default:
			merged[i].Weight = new(merged[i].Weight.Add(*weight))
		}
	}
	return merged
}

// complete 判断任务的耗材用量是否齐全。
func complete(t *cloud.Task) bool {
	return len(t.AMSDetailMapping) > 0 && !slices.ContainsFunc(t.AMSDetailMapping, func(f cloud.Filament) bool {
		return !f.AMS.OK || !f.Weight.OK || f.Weight.V < 0
	})
}

// ready 判断可以结算。资料不完整时先等一段时间，之后只结算有用量的耗材，其余的留到资料补齐。
func ready(t *cloud.Task, end time.Time) bool {
	return complete(t) || time.Since(end) > patience && slices.ContainsFunc(filaments(t), func(f filament) bool { return f.Weight != nil })
}

// settled 判断任务的所有耗材都已结算，或者记录已被用户删除。资料不完整时，还可能有没列出的耗材，返回 false。
func (s *Service) settled(ctx context.Context, t *cloud.Task) (bool, error) {
	if !complete(t) {
		return false, nil
	}
	open, err := s.open(ctx, t)
	return err == nil && !open, err
}

// open 判断任务中还有可以结算的耗材。
func (s *Service) open(ctx context.Context, t *cloud.Task) (bool, error) {
	var refs []int
	err := s.DB.SelectContext(ctx, &refs, "SELECT ams_ref FROM spool_used_records WHERE task_id = ? AND ams_ref IS NOT NULL AND (end_time IS NOT NULL OR is_delete = 1)", t.ID.V)
	return slices.ContainsFunc(filaments(t), func(f filament) bool { return f.Weight != nil && !slices.Contains(refs, f.Ref) }), err
}
