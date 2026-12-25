package task

import (
	"context"
	"errors"
	"slices"
	"time"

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
)

var (
	errNoTask     = errors.New("拓竹云中还没有这个任务")
	errNotFound   = errors.New("拓竹云中没有找到这次打印的任务")
	errIncomplete = errors.New("拓竹云中的任务资料还不完整")
	errUndecided  = errors.New("拓竹云还没有更新任务的结果")
)

// current 返回正在打印的任务。tasks 中最近开始的在前。
func (u *usage) current(tasks []*cloud.Task) *cloud.Task {
	for i, t := range tasks {
		ended, _ := t.Ended()
		if len(u.Job.IDs) > 0 && slices.Contains(u.Job.IDs, t.ID.V) || len(u.Job.IDs) == 0 && i == 0 {
			if ended {
				return nil // 不是从拓竹云发起的打印，这里查到的是以前的任务
			}
			return t
		}
	}
	return nil
}

// find 查找刚结束的打印对应的任务，没有时返回 nil。
func (s *Service) find(u *user.User, e *event, d *endedData) (t *cloud.Task, err error) {
	for _, limit := range []int{20, 100} {
		tasks, err := s.Cloud.Tasks(s.ctx, u, e.DeviceID, limit)
		if err != nil {
			return nil, err
		}
		if t = d.match(tasks, e.CreateTime.Time); t != nil {
			break
		}
	}
	return t, nil
}

// match 从 tasks 中选出这次打印对应的任务，最近开始的在前。
//
// 打印机上报的编号最可靠，其次是开始打印时确认过的任务。都没有时只能按时间判断。
func (d *endedData) match(tasks []*cloud.Task, end time.Time) *cloud.Task {
	byID := func(ids ...types.ID) *cloud.Task {
		if i := slices.IndexFunc(tasks, func(t *cloud.Task) bool { return slices.Contains(ids, t.ID.V) }); i >= 0 {
			return tasks[i]
		}
		return nil
	}
	if ids := d.ids(); len(ids) > 0 {
		if t := byID(ids...); t != nil || time.Since(end) < patience {
			return t
		}
		// 编号一直对不上，可能是固件的编号含义不同
	}
	if d.Usage.TaskID != 0 {
		return byID(d.Usage.TaskID)
	}
	tolerance := clockError
	if d.local() {
		tolerance = 0
	}
	// 任务应当在打印开始之前建立，在最后一次看到它正在打印之后结束
	latestStart, earliestEnd := end, time.Time{}
	if d.Since != nil {
		earliestEnd = d.Since.Add(-clockError)
	}
	if started := d.Usage.Started; started != nil {
		if limit := started.Add(clockError); limit.Before(latestStart) {
			latestStart = limit
		}
		if limit := started.Add(-tolerance); limit.After(earliestEnd) {
			earliestEnd = limit
		}
	}
	for _, t := range tasks {
		ended, taskEnd := t.Ended()
		if t.Started().After(latestStart) || ended && !taskEnd.IsZero() && taskEnd.Before(earliestEnd) || slices.Contains(d.Usage.Previous, t.ID.V) {
			continue
		}
		return t
	}
	return nil
}

func (d *endedData) ids() []types.ID {
	if len(d.Job.IDs) > 0 {
		return d.Job.IDs
	}
	return d.Usage.Job.IDs
}

// local 判断打印机明确报告了没有云端任务。
func (d *endedData) local() bool { return len(d.ids()) == 0 && (d.Job.Local || d.Usage.Job.Local) }

// identified 判断是否知道对应的任务编号。
func (d *endedData) identified() bool { return len(d.ids()) > 0 || d.Usage.TaskID != 0 }

// percent 返回按多少进度扣减，100 表示成功。
//
// 打印机的状态和进度有时不一致，例如重新连接后先收到“完成”，进度还是断线前的。此时以拓竹云的结果为准，
// 拓竹云还没有结果时返回 errUndecided，late 表示不再等待。
func (d *endedData) percent(t *cloud.Task, late bool) (int, error) {
	percent := min(max(d.Percent.V, 0), 100)
	succeeded, canceled := t.Status.Is(cloud.TaskSuccess), t.Status.Is(cloud.TaskCanceled)
	switch d.State {
	case bambu.StateFinish:
		switch {
		case succeeded, !d.Percent.OK, percent >= 99 && !canceled:
			return 100, nil
		case canceled, late:
			return percent, nil
		}
	case bambu.StateFailed:
		switch {
		case percent < 99, canceled:
			return percent, nil
		case succeeded:
			return 100, nil
		case late:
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

// complete 判断任务的耗材用量是否齐全。
func complete(t *cloud.Task) bool {
	usable := 0
	for _, f := range t.AMSDetailMapping {
		if !f.AMS.OK {
			continue
		}
		if !f.Weight.OK || f.Weight.V < 0 {
			return false
		}
		usable++
	}
	return usable > 0
}

// filaments 按槽位合并任务中的耗材。几种颜色可以使用同一个槽位，而使用记录每个槽位只有一条。
func filaments(t *cloud.Task) (merged []cloud.Filament) {
	for _, f := range t.AMSDetailMapping {
		if !f.AMS.OK {
			continue
		}
		if f.Weight.V < 0 {
			f.Weight = bambu.Opt[float64]{}
		}
		i := slices.IndexFunc(merged, func(m cloud.Filament) bool { return m.AMS == f.AMS })
		switch {
		case i < 0:
			merged = append(merged, f)
		case f.Weight.OK:
			merged[i].Weight = bambu.Some(merged[i].Weight.V + f.Weight.V)
		}
	}
	return merged
}

// settled 判断任务是否已经结算过，或者记录已被用户删除。
func (s *Service) settled(ctx context.Context, taskID types.ID) (bool, error) {
	var counts struct{ Total, Open int }
	err := s.DB.GetContext(ctx, &counts, `SELECT COUNT(*) AS total, COALESCE(SUM(CASE WHEN end_time IS NULL AND is_delete = 0 THEN 1 ELSE 0 END), 0) AS open
		FROM spool_used_records WHERE task_id = ?`, taskID)
	return counts.Total > 0 && counts.Open == 0, err
}
