package bambu

import (
	"encoding/json"
	"reflect"
	"slices"
	"strconv"

	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

// Job 标识打印机正在执行的任务。
type Job struct {
	// IDs 中有一个与拓竹云的任务 ID 相同。新固件两个编号一样，旧固件不同。
	IDs []types.ID `json:"ids,omitzero"`
	// Local 表示打印机明确报告没有云端任务，例如从 SD 卡或局域网发起的打印。
	Local bool `json:"local,omitzero"`
}

// Same 判断是同一个任务。任一方没有编号时无法判断，返回 false。
func (j Job) Same(other Job) bool {
	return slices.ContainsFunc(j.IDs, func(id types.ID) bool { return slices.Contains(other.IDs, id) })
}

// maxPreviousIDs 是记住多少个以前的任务编号。
const maxPreviousIDs = 8

// Print 跟踪一台打印机最近的一次打印，找出开始、结束和更换任务。
//
// 它与页面显示的状态分开保存：刷新连接、状态过期或重启之后，仍能发现期间结束或换过的任务。零值表示还没有收到过打印状态。
type Print struct {
	// State 是最后上报的 gcode_state，无法识别的内容会被忽略。
	State string `json:"state"`
	// Started 表示已经开始打印，准备阶段为 false。
	Started bool `json:"started,omitzero"`
	// TaskID 和 SubtaskID 是这次打印上报的编号。
	TaskID    Opt[string] `json:"taskId,omitzero"`
	SubtaskID Opt[string] `json:"subtaskId,omitzero"`
	// Previous 是以前的打印用过的编号。新的打印开始后，打印机可能过一会儿才更新编号，在此之前上报的还是旧的。
	Previous []types.ID `json:"previous,omitzero"`
	// Percent 是这次打印最后看到的进度。准备阶段上报的是上一次打印的进度，不使用。
	Percent Opt[int] `json:"percent,omitzero"`
	// InUse 是最后一次产生 SlotInUse 时的槽位。
	InUse *UsedTray `json:"inUse,omitzero"`
	// Status 是最后一次包含槽位资料的状态。
	Status *Status `json:"status,omitzero"`
}

// UsedTray 是正在使用的槽位和其中的料盘。
type UsedTray struct {
	Slot Slot  `json:"slot"`
	Tray *Tray `json:"tray"`
}

// printing 判断已经开始打印，active 还包括准备阶段。
func printing(state string) bool { return state == StateRunning || state == StatePause }
func active(state string) bool {
	return printing(state) || state == StatePrepare || state == StateSlicing
}

func jobID(field Opt[string]) (types.ID, bool) {
	id, err := strconv.ParseInt(field.V, 10, 64)
	return types.ID(id), field.OK && err == nil && id >= 0
}

// Job 返回这次打印的任务编号。打印机还没有上报时为零值。
func (p *Print) Job() (job Job) {
	zeros := 0
	for _, field := range []Opt[string]{p.TaskID, p.SubtaskID} {
		switch id, ok := jobID(field); {
		case !ok:
		case id == 0:
			zeros++
		case !slices.Contains(job.IDs, id):
			job.IDs = append(job.IDs, id)
		}
	}
	job.Local = zeros == 2
	return job
}

// Observe 处理一条消息，返回新的信息和变化。update 是消息内容，status 是合并后的状态。
func (p Print) Observe(update, status *Status) (Print, []Event) {
	var events []Event
	before := p
	switch state := update.GcodeState.V; state {
	case StateIdle, StateFinish, StateFailed, StatePrepare, StateSlicing, StateRunning, StatePause:
		p.State = state
	}
	emit := func(event Event) { events = append(events, event) }
	end := func(state string) {
		emit(Event{Kind: Ended, State: state, Percent: p.Percent, Job: p.Job(), Status: p.Status, Preparing: !p.Started})
	}

	switch {
	case before.State == "" && active(p.State):
		// 第一次看到就已在打印，不知道什么时候开始的
		p.learn(update)
		p.Started = printing(p.State)
	case !active(before.State) && active(p.State):
		p.begin(update)
	case active(before.State) && p.State == StateIdle:
		if p.Started {
			end("") // 没有看到结果
			p.close()
		}
		p.learn(update)
		return p, events
	case active(before.State) && p.replaced(update):
		if p.Started {
			end("")
		}
		p.close()
		p.begin(update)
	default:
		p.learn(update)
	}
	if before.State != "" && !p.Started && (printing(p.State) || active(before.State) && events != nil && !active(p.State)) {
		p.Started = true
		emit(Event{Kind: Started, Job: p.Job()})
		before.State = StateRunning // 换过任务，不与上一个任务的状态比较
	} else if before.Started && p.Started && !slices.Equal(before.Job().IDs, p.Job().IDs) {
		emit(Event{Kind: Identified, Job: p.Job()})
	}
	if p.Started && update.McPercent.OK && (active(p.State) || !p.Percent.OK || update.McPercent.V > p.Percent.V) {
		p.Percent = update.McPercent // 结束时可能已清零，不能比之前看到的少
	}
	if status.hasSlots() {
		p.Status = status
	}
	if p.Started {
		if used := p.use(status); used != nil {
			emit(*used)
		}
	}
	switch {
	case before.State == StateRunning && p.State == StatePause:
		emit(Event{Kind: Paused})
	case active(before.State) && !active(p.State):
		if before.State == StateRunning && p.State == StateFinish {
			emit(Event{Kind: Finished})
		}
		end(p.State)
		p.close()
	case before.State == "" && !active(p.State):
		p.close() // 上报的是以前的任务
	}
	return p, events
}

// begin 开始一次新的打印。空闲时可能已经收到新的编号，要保留；但编号为 0 只说明当时没有任务。
func (p *Print) begin(update *Status) {
	for _, field := range []*Opt[string]{&p.TaskID, &p.SubtaskID} {
		if id, ok := jobID(*field); !ok || id == 0 {
			*field = Opt[string]{}
		}
	}
	p.learn(update)
}

// close 结束这次打印，记住它的编号。
func (p *Print) close() {
	for _, id := range p.Job().IDs {
		if !slices.Contains(p.Previous, id) {
			p.Previous = append(slices.Clone(p.Previous), id)
		}
	}
	p.Previous = p.Previous[max(0, len(p.Previous)-maxPreviousIDs):]
	p.Started, p.TaskID, p.SubtaskID, p.Percent, p.InUse = false, Opt[string]{}, Opt[string]{}, Opt[int]{}, nil
}

// learn 记下消息中的编号。以前用过的编号，以及结束前后清空为 0 的编号都不使用。
func (p *Print) learn(update *Status) {
	for _, field := range []struct {
		known    *Opt[string]
		reported Opt[string]
	}{{&p.TaskID, update.TaskID}, {&p.SubtaskID, update.SubtaskID}} {
		reported, ok := jobID(field.reported)
		if known, _ := jobID(*field.known); ok && !slices.Contains(p.Previous, reported) && (reported != 0 || known == 0) {
			*field.known = field.reported
		}
	}
}

// replaced 判断打印机已经在执行另一个任务，也就是错过了上一个任务的结束。
func (p *Print) replaced(update *Status) bool {
	job := p.Job()
	fresh, zeros, same := false, 0, false
	for _, field := range [][2]Opt[string]{{p.TaskID, update.TaskID}, {p.SubtaskID, update.SubtaskID}} {
		known, _ := jobID(field[0])
		switch reported, ok := jobID(field[1]); {
		case !ok || slices.Contains(p.Previous, reported):
		case reported == 0:
			zeros++
		case slices.Contains(job.IDs, reported):
			same = true
		case known != 0 || job.Local && p.Started:
			fresh = true
		}
	}
	return fresh || p.Started && !same && (p.State == StatePrepare || p.State == StateSlicing) ||
		// 有的固件结束时会清空编号，进度也倒退才是从云端任务换成了本地打印
		zeros == 2 && len(job.IDs) > 0 && p.Percent.OK && update.McPercent.OK && update.McPercent.V < p.Percent.V && active(p.State)
}

// use 在换了槽位或料盘时返回 SlotInUse。
func (p *Print) use(status *Status) *Event {
	if p.InUse != nil {
		if tray := status.Tray(p.InUse.Slot); tray != nil && tray.Presence() == Empty {
			p.InUse = nil // 料盘已取走，之后即使装入同样的耗材也是另一卷
		}
	}
	slot, ok := status.ActiveSlot()
	if !ok {
		return nil
	}
	tray := status.Tray(slot)
	if tray == nil || tray.Presence() == Empty || p.InUse != nil && p.InUse.Slot == slot && p.InUse.Tray.SameMaterial(tray) {
		return nil
	}
	p.InUse = &UsedTray{slot, tray}
	return &Event{Kind: SlotInUse, Slot: slot, Tray: tray}
}

func (s *Status) hasSlots() bool {
	return s != nil && (s.AMS != nil && len(s.AMS.Units) > 0 || len(s.VirSlot) > 0 || s.VtTray != nil)
}

// Changed 判断除 Status 外有没有变化。
func (p Print) Changed(other Print) bool {
	p.Status, other.Status = nil, nil
	return !reflect.DeepEqual(p, other)
}

// Save 返回用于保存的内容，由 LoadPrint 读取。current 是另外保存的状态，与 Status 相同时不重复保存。
func (p Print) Save(current *Status) ([]byte, error) {
	if p.Status == current {
		p.Status = nil
	}
	return json.Marshal(p)
}

// LoadPrint 读取由 Save 保存的内容。以前的版本没有保存，此时 data 为空，由 current 推断。
func LoadPrint(data []byte, current *Status) (Print, error) {
	var p Print
	if len(data) == 0 {
		p, _ = p.Observe(current, current)
		return p, nil
	}
	err := decode(data, &p)
	if p.Status == nil {
		p.Status = current
	}
	return p, err
}
