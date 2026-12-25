package bambu

import (
	"maps"
	"slices"
)

// Kind 是状态变化的类型。
type Kind int

const (
	// Changed 表示页面上显示的内容有变化。
	Changed Kind = iota + 1
	// LayoutChanged 表示识别出的料架或外挂料盘变了，需要补建槽位记录。
	LayoutChanged
	// Started 是准备 → 打印，Paused 是打印 → 暂停，Finished 是打印 → 完成。
	Started
	Paused
	Finished
	// Ended 表示任务结束，State 是 FINISH 或 FAILED，Percent 是结束时的进度。
	// 没有看到结束就发现打印机已在打印别的任务时，State 为空，Percent 是最后看到的进度，Status 是最后看到的状态。
	Ended
	// FirstLayer 表示开始打印第一层。
	FirstLayer
	// Milestone 表示进度到达截图点。
	Milestone
	// SlotEmptied 表示槽位里的料盘被取走。
	SlotEmptied
	// SlotInUse 每条消息都会产生，Tray 是正在使用的料盘，用来记录本次打印用过哪些槽位。
	SlotInUse
	// HumidityHigh 表示 AMS 湿度由正常变为过高。
	HumidityHigh
)

// Event 是一次状态变化，没有用到的字段为零值。
type Event struct {
	Kind    Kind
	Slot    Slot
	Percent Opt[int]
	State   string
	Tray    *Tray
	// 以下字段只用于 Started 和 Ended。Preparing 表示还没开始打印就结束，此时 Percent 可能是上一个任务的。
	Job       Job
	Status    *Status
	Preparing bool
}

const humidityThreshold = 20

var milestones = []int{10, 20, 30, 40, 50, 60, 70, 80, 90, 99}

// Apply 把一条消息合并到当前状态，返回新状态和变化。第一次收到消息时 current 为 nil。
func Apply(current, update *Status) (*Status, []Event) {
	next := update
	if current != nil {
		next = current.merge(update)
	}
	if next.AMS != nil {
		if ams := next.AMS.withPresence(); ams != next.AMS {
			copied := *next
			copied.AMS = ams
			next = &copied
		}
	}
	var events []Event
	sameRacks := maps.Equal(current.rackLayout(), next.rackLayout())
	if !sameRacks || !slices.Equal(current.ExternalIDs(), next.ExternalIDs()) {
		events = append(events, Event{Kind: LayoutChanged})
	}
	if current == nil {
		return next, append(events, Event{Kind: Changed})
	}
	events = append(events, printEvents(current, next)...)
	events = append(events, humidityEvents(current, next)...)
	if sameRacks && current.UsesToolRack("", "") == next.UsesToolRack("", "") {
		// 识别结果变化会改变槽位视图，但不代表真的卸料，此时不检查空槽
		events = append(events, emptiedEvents(current, next)...)
	}
	if slot, ok := next.ActiveSlot(); ok {
		if tray := next.Tray(slot); tray != nil {
			events = append(events, Event{Kind: SlotInUse, Slot: slot, Tray: tray})
		}
	}
	if current.McPercent.OK && next.McPercent.OK && slices.Contains(milestones, next.McPercent.V) && !slices.Contains(milestones, current.McPercent.V) {
		events = append(events, Event{Kind: Milestone, Percent: next.McPercent})
	}
	if visiblyChanged(current, next) {
		events = append(events, Event{Kind: Changed})
	}
	return next, events
}

func (s *Status) rackLayout() map[string]*Rack {
	layout := map[string]*Rack{}
	for _, unit := range s.Units() {
		if rack := s.Rack(unit); rack != nil && layout[unit.ID.V] == nil {
			layout[unit.ID.V] = rack
		}
	}
	return layout
}

// Resume 比较断开前后的状态，找出期间开始和结束的打印。
func Resume(last, next *Status) []Event { return printEvents(last, next) }

func printEvents(current, next *Status) (events []Event) {
	running := current.GcodeState.Is(StateRunning)
	if (running || current.GcodeState.Is(StatePause)) && current.Job().differs(next.Job()) {
		// 断线期间上一个任务已经结束，又开始了新任务
		events = append(events, Event{Kind: Ended, Percent: current.McPercent, Job: current.Job(), Status: current})
		if next.GcodeState.Is(StatePrepare) {
			return events
		}
		events = append(events, Event{Kind: Started, Job: next.Job()})
	}
	if current.GcodeState.Is(StatePrepare) && next.GcodeState.Is(StateRunning) {
		events = append(events, Event{Kind: Started, Job: next.Job()})
	}
	if running && next.GcodeState.Is(StatePause) {
		events = append(events, Event{Kind: Paused})
	}
	if running && next.GcodeState.Is(StateFinish) {
		events = append(events, Event{Kind: Finished})
	}
	if current.LayerNum.Is(0) && next.LayerNum.Is(1) {
		events = append(events, Event{Kind: FirstLayer})
	}
	if (current.Printing() || current.GcodeState.Is(StatePause)) && (next.GcodeState.Is(StateFinish) || next.GcodeState.Is(StateFailed)) {
		job := next.Job()
		if len(job.IDs) == 0 {
			job = current.Job() // 有的固件结束时会清空编号
		}
		events = append(events, Event{Kind: Ended, Percent: next.McPercent, State: next.GcodeState.V, Job: job, Preparing: current.GcodeState.Is(StatePrepare)})
	}
	return events
}

func humidityEvents(current, next *Status) (events []Event) {
	previous := map[string]int{}
	for _, unit := range current.Units() {
		if _, exists := previous[unit.ID.V]; !exists && unit.HumidityRaw.OK {
			previous[unit.ID.V] = unit.HumidityRaw.V
		}
	}
	for _, unit := range next.Units() {
		if old, ok := previous[unit.ID.V]; ok && old < humidityThreshold && unit.HumidityRaw.V > humidityThreshold {
			events = append(events, Event{Kind: HumidityHigh, Slot: Slot{AMS: unit.No()}})
		}
	}
	return events
}

func emptiedEvents(current, next *Status) (events []Event) {
	units := next.Units()
	for _, unit := range current.Units() {
		i := slices.IndexFunc(units, func(u *Unit) bool { return u.ID == unit.ID })
		if i < 0 {
			continue
		}
		trays := next.Trays(units[i])
		for _, old := range current.Trays(unit) {
			if presence := old.Presence(); presence != Loaded && !(presence == Reading && old.HasMaterial()) {
				continue
			}
			j := slices.IndexFunc(trays, func(t *Tray) bool { return t.ID == old.ID })
			if j >= 0 && trays[j].Presence() == Empty {
				events = append(events, Event{Kind: SlotEmptied, Slot: Slot{unit.No(), old.No()}})
			}
		}
	}
	return events
}

// visiblyChanged 判断页面需不需要刷新。温湿度变化太频繁，不单独触发刷新。
func visiblyChanged(a, b *Status) bool {
	if a.McPercent != b.McPercent || a.GcodeState != b.GcodeState || a.LayerNum != b.LayerNum || a.TotalLayerNum != b.TotalLayerNum ||
		a.McRemainingTime != b.McRemainingTime || a.Fans() != b.Fans() || !equalList(a.LightsReport, b.LightsReport) {
		return true
	}
	if len(a.HMS)+len(b.HMS) > 0 && !equalList(a.HMS, b.HMS) {
		return true
	}
	slotA, okA := a.ActiveSlot()
	slotB, okB := b.ActiveSlot()
	return slotA != slotB || okA != okB || SlotsChanged(a, b) || versionChanged(a.VersionInfo, b.VersionInfo)
}

func versionChanged(a, b *VersionInfo) bool {
	return a != b && (a == nil || b == nil || !equalList(a.Modules, b.Modules))
}

func amsChanged(a, b *AMS) bool {
	if a == b {
		return false
	}
	return a == nil || b == nil || a.TrayNow != b.TrayNow || a.TrayTar != b.TrayTar || a.PowerOnFlag != b.PowerOnFlag ||
		listChanged(a.Units, b.Units, unitChanged)
}

func unitChanged(a, b *Unit) bool {
	if a == b {
		return false
	}
	return a == nil || b == nil || a.ID != b.ID || a.Info != b.Info || !equalPointer(a.DrySetting, b.DrySetting) || a.DryTime != b.DryTime ||
		listChanged(a.ZoneInfo, b.ZoneInfo, func(x, y *Zone) bool { return x != y && (x == nil || y == nil || !x.equal(y)) }) ||
		traysChanged(a.Trays, b.Trays)
}

func traysChanged(a, b []*Tray) bool { return listChanged(a, b, trayChanged) }

func trayChanged(a, b *Tray) bool {
	if a == b {
		return false
	}
	return a == nil || b == nil || a.ID != b.ID || a.Remain != b.Remain || a.InfoIdx != b.InfoIdx || a.Type != b.Type || a.Color != b.Color ||
		a.Presence() != b.Presence()
}

// listChanged 把“没有列表”和“空列表”视为不同。
func listChanged[T any](a, b []*T, changed func(a, b *T) bool) bool {
	return (a == nil) != (b == nil) || !slices.EqualFunc(a, b, func(x, y *T) bool { return !changed(x, y) })
}

func equalList[T comparable](a, b []*T) bool {
	return !listChanged(a, b, func(x, y *T) bool { return !equalPointer(x, y) })
}

func equalPointer[T comparable](a, b *T) bool { return a == b || a != nil && b != nil && *a == *b }

// SlotsChanged 判断任何槽位的料盘是否有变化。
func SlotsChanged(a, b *Status) bool {
	return amsChanged(a.AMS, b.AMS) || traysChanged(a.VirSlot, b.VirSlot) || trayChanged(a.VtTray, b.VtTray)
}
