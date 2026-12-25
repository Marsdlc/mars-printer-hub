// Package bambu 解析拓竹打印机的 MQTT 消息，把增量消息合并成完整状态，并找出其中的变化。
// 只做计算，不访问网络和数据库。合并规则与 Java 版逐条对照，见 testdata/bambu。
//
// 状态一旦生成就不再修改，合并总是返回新对象，因此可以不加锁地读取。
package bambu

import (
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"math"
	"slices"
)

// Status 是打印机上报的状态，只包含用得到的字段。
type Status struct {
	VersionInfo *VersionInfo `json:"versionInfo"`
	// McPercent 是打印进度。
	McPercent     Opt[int] `json:"mc_percent"`
	LayerNum      Opt[int] `json:"layer_num"`
	TotalLayerNum Opt[int] `json:"total_layer_num"`
	// McRemainingTime 是剩余分钟数。
	McRemainingTime Opt[int]    `json:"mc_remaining_time"`
	GcodeState      Opt[string] `json:"gcode_state"`
	// VtTray 是旧机型的外挂料盘，VirSlot 是新机型的外挂料盘和料架虚拟槽。
	VtTray       *Tray    `json:"vt_tray"`
	VirSlot      []*Tray  `json:"vir_slot"`
	AMS          *AMS     `json:"ams"`
	Net          *Network `json:"net"`
	LightsReport []*Light `json:"lights_report"`
	Ipcam        *Camera  `json:"ipcam"`
	// 风扇速度是 0-15 档。
	CoolingFanSpeed Opt[int] `json:"cooling_fan_speed"`
	BigFan1Speed    Opt[int] `json:"big_fan1_speed"`
	BigFan2Speed    Opt[int] `json:"big_fan2_speed"`
	Device          *Device  `json:"device"`
	BedTemper       Opt[int] `json:"bed_temper"`
	// 旧机型的喷嘴温度，新机型在 Device.Extruder 中。
	NozzleTemper       Opt[float64] `json:"nozzle_temper"`
	NozzleTargetTemper Opt[float64] `json:"nozzle_target_temper"`
	HMS                []*HMSError  `json:"hms"`
	// TaskID 和 SubtaskID 用来找到拓竹云中对应的任务，见 Job。只供程序内部使用，不出现在接口中。
	TaskID    Opt[string] `json:"task_id"`
	SubtaskID Opt[string] `json:"subtask_id"`
}

// Light 是一个灯的状态。
type Light struct {
	Node Opt[string] `json:"node"`
	Mode Opt[string] `json:"mode"`
}

// HMSError 是打印机上报的错误。
type HMSError struct {
	Attr Opt[int64] `json:"attr"`
	Code Opt[int64] `json:"code"`
}

// Network 是网络信息。Conf 在不同固件上类型不同，只保留原文。
type Network struct {
	Conf Raw                 `json:"conf"`
	Info []*NetworkInterface `json:"info"`
}

type NetworkInterface struct {
	IP   Opt[int64] `json:"ip"`
	Mask Opt[int64] `json:"mask"`
}

// Device 只包含喷嘴、仓温和风道。
type Device struct {
	Extruder *Extruder `json:"extruder"`
	Ctc      *Ctc      `json:"ctc"`
	Airduct  *Airduct  `json:"airduct"`
}

type Extruder struct {
	Info  []*ExtruderInfo `json:"info"`
	State Opt[int]        `json:"state"`
}

// ExtruderInfo 中 Temp 的低 16 位是当前温度，高 16 位是目标温度。
type ExtruderInfo struct {
	ID   Opt[int] `json:"id"`
	Snow Opt[int] `json:"snow"`
	Temp Opt[int] `json:"temp"`
}

type Ctc struct {
	Info  *CtcInfo `json:"info"`
	State Opt[int] `json:"state"`
}

type CtcInfo struct {
	Temp Opt[int] `json:"temp"`
}

type Airduct struct {
	Parts []*AirductPart `json:"parts"`
	State Opt[int]       `json:"state"`
}

type AirductPart struct {
	ID    Opt[int] `json:"id"`
	State Opt[int] `json:"state"`
}

var decodeOptions = jsonv2.JoinOptions(jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true))

func decode(data []byte, target any) error { return jsonv2.Unmarshal(data, target, decodeOptions) }

// Parse 解析一条 MQTT 消息。消息中没有需要的内容时返回 nil。
func Parse(payload []byte) (*Status, error) {
	if payload = jsontext.Value(payload); jsontext.Value(payload).Kind() != '{' {
		return nil, decode(payload, new(jsontext.Value))
	}
	var message struct {
		Print *Status        `json:"print"`
		Info  jsontext.Value `json:"info"`
	}
	if err := decode(payload, &message); err != nil {
		return nil, err
	}
	status := message.Print
	if message.Info.Kind() == '{' {
		var info struct {
			Module jsontext.Value `json:"module"`
		}
		if err := decode(message.Info, &info); err != nil {
			return nil, err
		}
		if info.Module.Kind() == '[' {
			var version VersionInfo
			if err := decode(info.Module, &version.Modules); err != nil {
				return nil, err
			}
			if len(version.Modules) > 0 {
				if status == nil {
					status = &Status{}
				}
				status.VersionInfo = &version
			}
		}
	}
	if status == nil || status.empty() && !status.TaskID.OK && !status.SubtaskID.OK {
		return nil, nil
	}
	return status, nil
}

// Save 返回用于保存的内容，由 Load 读取。
func (s *Status) Save() ([]byte, error) {
	type fields Status
	return json.Marshal((*fields)(s))
}

// Load 读取由 Save 保存的状态。
func Load(data []byte) (*Status, error) {
	var status *Status
	err := decode(data, &status)
	return status, err
}

func (s *Status) empty() bool {
	return s.VersionInfo == nil && !s.McPercent.OK && !s.LayerNum.OK && !s.TotalLayerNum.OK && !s.McRemainingTime.OK &&
		!s.GcodeState.OK && s.VtTray == nil && s.VirSlot == nil && s.AMS == nil && s.Net == nil && s.LightsReport == nil &&
		s.Ipcam == nil && !s.CoolingFanSpeed.OK && !s.BigFan1Speed.OK && !s.BigFan2Speed.OK && s.Device == nil &&
		!s.BedTemper.OK && !s.NozzleTemper.OK && !s.NozzleTargetTemper.OK && s.HMS == nil
}

// MarshalJSON 的格式与 Java 版接口相同，附带换算后的风扇百分比。
func (s *Status) MarshalJSON() ([]byte, error) {
	type fields Status
	return json.Marshal(struct {
		*fields
		Fans
		Empty bool `json:"empty"`
		// 覆盖 fields 中的同名字段，不输出
		TaskID    *string `json:"task_id,omitempty"`
		SubtaskID *string `json:"subtask_id,omitempty"`
	}{fields: (*fields)(s), Fans: s.Fans(), Empty: s.empty()})
}

func (s *Status) merge(update *Status) *Status {
	merged := &Status{
		VersionInfo:        s.VersionInfo.merge(update.VersionInfo),
		McPercent:          s.McPercent.or(update.McPercent),
		LayerNum:           s.LayerNum.or(update.LayerNum),
		TotalLayerNum:      s.TotalLayerNum.or(update.TotalLayerNum),
		McRemainingTime:    s.McRemainingTime.or(update.McRemainingTime),
		GcodeState:         s.GcodeState.or(update.GcodeState),
		VtTray:             mergePointer(s.VtTray, update.VtTray, (*Tray).merge),
		AMS:                mergePointer(s.AMS, update.AMS, (*AMS).merge),
		Net:                mergePointer(s.Net, update.Net, (*Network).merge),
		LightsReport:       replaceList(s.LightsReport, update.LightsReport),
		Ipcam:              mergePointer(s.Ipcam, update.Ipcam, (*Camera).merge),
		CoolingFanSpeed:    s.CoolingFanSpeed.or(update.CoolingFanSpeed),
		BigFan1Speed:       s.BigFan1Speed.or(update.BigFan1Speed),
		BigFan2Speed:       s.BigFan2Speed.or(update.BigFan2Speed),
		Device:             mergePointer(s.Device, update.Device, (*Device).merge),
		BedTemper:          s.BedTemper.or(update.BedTemper),
		NozzleTemper:       s.NozzleTemper.or(update.NozzleTemper),
		NozzleTargetTemper: s.NozzleTargetTemper.or(update.NozzleTargetTemper),
		HMS:                replaceList(s.HMS, update.HMS),
		TaskID:             s.TaskID.or(update.TaskID),
		SubtaskID:          s.SubtaskID.or(update.SubtaskID),
	}
	if update.VirSlot != nil && len(update.VirSlot) == 0 && !s.UsesToolRack("", "") && !update.UsesToolRack("", "") {
		// 普通机型用空列表表示没有外挂料盘；料架机型的空列表只表示没有变化
		merged.VirSlot = update.VirSlot
	} else {
		merged.VirSlot = mergeByID(s.VirSlot, update.VirSlot, func(t *Tray) Opt[string] { return t.ID }, (*Tray).mergeVirtual)
	}
	return merged
}

// mergePointer 只在两边都有值时合并。
func mergePointer[T any](current, update *T, merge func(*T, *T) *T) *T {
	switch {
	case update == nil:
		return current
	case current == nil:
		return update
	}
	return merge(current, update)
}

func replaceList[T any](current, update []*T) []*T {
	if update != nil {
		return update
	}
	return current
}

// mergeByID 按编号合并列表，保留原有顺序，新编号加在最后。没有编号的项会被丢弃。
func mergeByID[T any, K comparable](current, update []*T, id func(*T) Opt[K], merge func(*T, *T) *T) []*T {
	if update == nil {
		return current
	}
	merged := make([]*T, 0, max(len(current), len(update)))
	for _, list := range [][]*T{current, update} {
		for _, item := range list {
			if item == nil || !id(item).OK {
				continue
			}
			if i := slices.IndexFunc(merged, func(other *T) bool { return id(other) == id(item) }); i >= 0 {
				merged[i] = merge(merged[i], item)
			} else {
				merged = append(merged, item)
			}
		}
	}
	return merged
}

// mergeByIndex 按位置合并没有编号的列表。
func mergeByIndex[T any](current, update []*T, merge func(*T, *T) *T) []*T {
	if current == nil && update == nil {
		return nil
	}
	at := func(list []*T, i int) *T {
		if i < len(list) {
			return list[i]
		}
		return nil
	}
	merged := make([]*T, 0, max(len(current), len(update)))
	for i := range max(len(current), len(update)) {
		if item := mergePointer(at(current, i), at(update, i), merge); item != nil {
			merged = append(merged, item)
		}
	}
	return merged
}

func (n *Network) merge(update *Network) *Network {
	return &Network{n.Conf.or(update.Conf), mergeByIndex(n.Info, update.Info, func(a, b *NetworkInterface) *NetworkInterface {
		return &NetworkInterface{a.IP.or(b.IP), a.Mask.or(b.Mask)}
	})}
}

func (d *Device) merge(update *Device) *Device {
	return &Device{
		mergePointer(d.Extruder, update.Extruder, (*Extruder).merge),
		mergePointer(d.Ctc, update.Ctc, func(a, b *Ctc) *Ctc {
			return &Ctc{mergePointer(a.Info, b.Info, func(x, y *CtcInfo) *CtcInfo { return &CtcInfo{x.Temp.or(y.Temp)} }), a.State.or(b.State)}
		}),
		mergePointer(d.Airduct, update.Airduct, func(a, b *Airduct) *Airduct {
			return &Airduct{mergeByIndex(a.Parts, b.Parts, func(x, y *AirductPart) *AirductPart {
				return &AirductPart{x.ID.or(y.ID), x.State.or(y.State)}
			}), a.State.or(b.State)}
		}),
	}
}

func (e *Extruder) merge(update *Extruder) *Extruder {
	info := e.Info
	mergeInfo := func(a, b *ExtruderInfo) *ExtruderInfo {
		return &ExtruderInfo{a.ID.or(b.ID), a.Snow.or(b.Snow), a.Temp.or(b.Temp)}
	}
	missingID := func(i *ExtruderInfo) bool { return i == nil || !i.ID.OK }
	switch {
	case update.Info == nil:
	case e.Info == nil:
		info = update.Info
	case !slices.ContainsFunc(e.Info, missingID) && !slices.ContainsFunc(update.Info, missingID):
		info = mergeByID(e.Info, update.Info, func(i *ExtruderInfo) Opt[int] { return i.ID }, mergeInfo)
	default:
		info = mergeByIndex(e.Info, update.Info, mergeInfo)
	}
	return &Extruder{info, e.State.or(update.State)}
}

// Fans 是换算成百分比的风扇速度。
type Fans struct {
	Cooling      Opt[int] `json:"coolingFanSpeedPercentage"`
	Aux          Opt[int] `json:"auxFanSpeedPercentage"`
	Chamber      Opt[int] `json:"chamberFanSpeedPercentage"`
	SecondaryAux Opt[int] `json:"secondaryAuxFanSpeedPercentage"`
}

const secondaryAuxFanID = 160

// Fans 换算风扇速度。副辅助风扇上报的已经是百分比。
func (s *Status) Fans() Fans {
	fans := Fans{fanPercent(s.CoolingFanSpeed), fanPercent(s.BigFan1Speed), fanPercent(s.BigFan2Speed), Opt[int]{}}
	if s.Device != nil && s.Device.Airduct != nil {
		for _, part := range s.Device.Airduct.Parts {
			if part != nil && part.ID.Is(secondaryAuxFanID) {
				fans.SecondaryAux = part.State
				break
			}
		}
	}
	return fans
}

// fanPercent 把 0-15 档换算成 10 的倍数，与打印机屏幕显示一致。
func fanPercent(speed Opt[int]) Opt[int] {
	if !speed.OK {
		return speed
	}
	percent := math.Ceil(float64(max(speed.V, 0)) / 15 * 100)
	return Some(min(100, int(math.Ceil(percent/10))*10))
}
