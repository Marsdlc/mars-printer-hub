package bambu

import (
	"encoding/json"
	"encoding/json/jsontext"
	"math/big"
	"slices"
	"strconv"
	"strings"
)

const (
	// TrayExternal 和 TrayNone 是外挂料盘的编号。255 在“当前槽位”中还表示没有使用任何槽位。
	TrayExternal = 254
	TrayNone     = 255

	firstVirtualRackSlot = 247
	lastVirtualRackSlot  = 253
	firstHT, lastHT      = 128, 136 // AMS HT 的设备编号
)

// AMS 是所有 AMS 的状态。
type AMS struct {
	Units []*Unit `json:"ams"`
	// TrayNow 是当前使用的料盘：254 为外挂料盘，255 为没有。
	TrayNow Opt[int]    `json:"tray_now"`
	TrayTar Opt[string] `json:"tray_tar"`
	// TrayExistBits 是十六进制位图，普通 AMS 的第 (编号*4+槽位) 位表示有料盘。
	// 不上报托盘 state 的固件（如 P1S）也会上报它。
	TrayExistBits Opt[string] `json:"tray_exist_bits"`
	PowerOnFlag   Opt[bool]   `json:"power_on_flag"`
}

// Unit 是一个 AMS、AMS HT 或料架。
type Unit struct {
	ID          Opt[string] `json:"id"`
	Humidity    Opt[string] `json:"humidity"`
	HumidityRaw Opt[int]    `json:"humidity_raw"`
	Temp        Opt[string] `json:"temp"`
	Trays       []*Tray     `json:"tray"`
	DrySetting  *DrySetting `json:"dry_setting"`
	// DryTime 是剩余烘干分钟数。
	DryTime  Opt[int] `json:"dry_time"`
	Info     Raw      `json:"info"`
	ZoneInfo []*Zone  `json:"zone_info"`
}

// Tray 是一个槽位。
type Tray struct {
	ID     Opt[string] `json:"id"`
	Remain Opt[int]    `json:"remain"`
	// InfoIdx 是拓竹的耗材编号，例如 GFA00。
	InfoIdx       Opt[string] `json:"tray_info_idx"`
	Type          Opt[string] `json:"tray_type"`
	Color         Opt[string] `json:"tray_color"`
	NozzleTempMax Opt[string] `json:"nozzle_temp_max"`
	NozzleTempMin Opt[string] `json:"nozzle_temp_min"`
	State         Opt[int]    `json:"state"`
	// Exists 由 tray_exist_bits 推算，缺失表示未知。
	Exists Opt[bool] `json:"exists"`

	// otherFields 表示除编号和 state 外，消息里还有这里没有列出的字段（如 k）。
	// 用来识别“只有编号”的卸料消息。
	otherFields bool
}

func (t *Tray) UnmarshalJSONFrom(decoder *jsontext.Decoder) error {
	type fields Tray
	raw, err := decoder.ReadValue()
	if err != nil {
		return err
	}
	*t = Tray{}
	if err := decode(raw, (*fields)(t)); err != nil {
		return err
	}
	if t.onlyID() {
		var members map[string]jsontext.Value
		if err := decode(raw, &members); err != nil {
			return err
		}
		for name := range members {
			t.otherFields = t.otherFields || !slices.Contains(trayFields, name)
		}
	}
	return nil
}

var trayFields = []string{"id", "remain", "tray_info_idx", "tray_type", "tray_color", "nozzle_temp_max", "nozzle_temp_min", "state", "exists"}

// Presence 是槽位里有没有料盘。
type Presence string

const (
	Empty   Presence = "EMPTY"
	Reading Presence = "READING"
	Loaded  Presence = "LOADED"
	Unknown Presence = "UNKNOWN"
)

func blank(value Opt[string]) bool { return strings.TrimSpace(value.V) == "" }

// Presence 判断有没有料盘，优先级：state、tray_exist_bits、耗材资料。
func (t *Tray) Presence() Presence {
	if t.State.OK && t.State.V >= 0 {
		state := t.State.V
		switch {
		case state&1 == 0:
			return Empty
		// 旧固件只有 0-3，3 表示已装载；新固件用 0x08 位表示稳定装载
		case state <= 3 && state == 3, state > 3 && state&8 != 0:
			return Loaded
		}
		return Reading
	}
	if t.Exists.OK {
		// 没有 RFID 的第三方耗材没有资料，但仍会报告在位
		if t.Exists.V {
			return Loaded
		}
		return Empty
	}
	if t.HasMaterial() {
		return Loaded
	}
	if t.InfoIdx.OK && blank(t.InfoIdx) {
		return Empty
	}
	return Unknown
}

// HasMaterial 判断有没有耗材资料。
func (t *Tray) HasMaterial() bool {
	return !blank(t.InfoIdx) || !blank(t.Type) && !strings.EqualFold(t.Type.V, "Empty")
}

// SameMaterial 判断两个槽位的耗材资料是否相同。
func (t *Tray) SameMaterial(other *Tray) bool {
	return t.InfoIdx == other.InfoIdx && t.Type == other.Type && t.Color == other.Color
}

// onlyID 判断消息里除编号和 state 外没有别的内容。
func (t *Tray) onlyID() bool {
	return t.ID.OK && *t == Tray{ID: t.ID, State: t.State}
}

func (t *Tray) merge(update *Tray) *Tray {
	if update.onlyID() && !update.State.OK {
		// 不上报 state 的固件（如 A1 mini + BMCU）用只有编号的消息表示已卸料
		return &Tray{ID: t.ID.or(update.ID), State: Some(0)}
	}
	merged := &Tray{ID: t.ID.or(update.ID), State: t.State.or(update.State), Exists: t.Exists.or(update.Exists)}
	if update.Presence() == Empty {
		// 只有确认是空槽才清除旧耗材信息，字段缺失只是增量更新
		merged.State, merged.InfoIdx = update.State, update.InfoIdx
		return merged
	}
	if !update.State.OK && t.Presence() == Empty && (update.HasMaterial() || update.InfoIdx.OK) {
		// 空槽之后收到不带 state 的耗材资料，改由在位位图或资料判断
		merged.State = Opt[int]{}
	}
	merged.Remain = t.Remain.or(update.Remain)
	merged.InfoIdx = t.InfoIdx.or(update.InfoIdx)
	merged.Type = t.Type.or(update.Type)
	merged.Color = t.Color.or(update.Color)
	merged.NozzleTempMax = t.NozzleTempMax.or(update.NozzleTempMax)
	merged.NozzleTempMin = t.NozzleTempMin.or(update.NozzleTempMin)
	return merged
}

// mergeVirtual 合并 vir_slot。只有编号和 state 的消息表示槽位已清空，旧资料必须丢弃。
func (t *Tray) mergeVirtual(update *Tray) *Tray {
	if update.onlyID() {
		return &Tray{ID: update.ID, State: Some(update.State.V)}
	}
	merged := t.merge(update)
	if !update.State.OK && update.HasMaterial() && t.Presence() != Loaded {
		// 清空后重新装料但没带 state 时，不能沿用清空时的 state
		merged.State = Opt[int]{}
	}
	return merged
}

func (a *AMS) merge(update *AMS) *AMS {
	return &AMS{
		Units:         mergeByID(a.Units, update.Units, func(u *Unit) Opt[string] { return u.ID }, (*Unit).merge),
		TrayNow:       a.TrayNow.or(update.TrayNow),
		TrayTar:       a.TrayTar.or(update.TrayTar),
		TrayExistBits: a.TrayExistBits.or(update.TrayExistBits),
		PowerOnFlag:   a.PowerOnFlag.or(update.PowerOnFlag),
	}
}

func (u *Unit) merge(update *Unit) *Unit {
	return &Unit{
		ID:          u.ID.or(update.ID),
		Humidity:    u.Humidity.or(update.Humidity),
		HumidityRaw: u.HumidityRaw.or(update.HumidityRaw),
		Temp:        u.Temp.or(update.Temp),
		Trays:       mergeByID(u.Trays, update.Trays, func(t *Tray) Opt[string] { return t.ID }, (*Tray).merge),
		DrySetting:  mergePointer(u.DrySetting, update.DrySetting, (*DrySetting).merge),
		DryTime:     u.DryTime.or(update.DryTime),
		Info:        u.Info.or(update.Info),
		ZoneInfo:    mergeByID(u.ZoneInfo, update.ZoneInfo, func(z *Zone) Opt[int] { return z.ID }, (*Zone).merge),
	}
}

// withPresence 把 tray_exist_bits 写到各槽位，没有变化时返回自身。
func (a *AMS) withPresence() *AMS {
	bits, ok := new(big.Int).SetString(strings.TrimSpace(a.TrayExistBits.V), 16)
	if !ok || strings.Contains(a.TrayExistBits.V, "_") {
		return a
	}
	var units []*Unit
	for i, unit := range a.Units {
		if updated := unit.withPresence(bits); updated != unit {
			if units == nil {
				units = slices.Clone(a.Units)
			}
			units[i] = updated
		}
	}
	if units == nil {
		return a
	}
	copied := *a
	copied.Units = units
	return &copied
}

// withPresence 只处理编号 0-3 的普通 AMS。AMS HT 有独立编号，料架的位布局未知。
func (u *Unit) withPresence(bits *big.Int) *Unit {
	if u == nil {
		return u
	}
	unitID, ok := deviceID(u.ID)
	if !ok || unitID >= 4 || rackFromInfo(u.Info) != nil {
		return u
	}
	var trays []*Tray
	for i, tray := range u.Trays {
		if tray == nil {
			continue
		}
		slot, ok := deviceID(tray.ID)
		if !ok || slot >= 4 {
			continue
		}
		if exists := Some(twosComplementBit(bits, unitID*4+slot)); exists != tray.Exists {
			if trays == nil {
				trays = slices.Clone(u.Trays)
			}
			copied := *tray
			copied.Exists = exists
			trays[i] = &copied
		}
	}
	if trays == nil {
		return u
	}
	copied := *u
	copied.Trays = trays
	return &copied
}

// twosComplementBit 与 Java 的 BigInteger.testBit 一致，负数按补码处理。
func twosComplementBit(value *big.Int, bit int) bool {
	if value.Sign() >= 0 {
		return value.Bit(bit) == 1
	}
	return new(big.Int).Not(value).Bit(bit) == 0
}

// deviceID 解析 0-255 的编号。
func deviceID(value Opt[string]) (int, bool) {
	number, err := strconv.Atoi(value.V)
	return number, value.OK && err == nil && number >= 0 && number <= 255
}

// Rack 是料架型号。
type Rack struct {
	Name  string
	Slots int
	// moduleName 是版本信息中的模块名。
	moduleName string
	// taskBase 是云端任务中该料架的起始槽位编号，与料架上报的编号无关。
	taskBase int
}

var (
	AMS3H = &Rack{"AMS 3H", 9, "n10a", 28}
	AMS3P = &Rack{"AMS 3P", 7, "n11a", 37}
	racks = []*Rack{AMS3H, AMS3P}
)

// rackFromInfo 从 info 的低 4 位识别料架。info 是十六进制文本，个别固件是数字。
func rackFromInfo(info Raw) *Rack {
	if info == "" {
		return nil
	}
	var bits uint64
	if info[0] == '"' {
		var text string
		if json.Unmarshal([]byte(info), &text) != nil {
			return nil
		}
		value, err := strconv.ParseUint(text, 16, 64)
		if err != nil {
			return nil
		}
		bits = value
	} else {
		value, err := strconv.ParseFloat(string(info), 64)
		if err != nil {
			return nil
		}
		bits = uint64(int64(value))
	}
	switch bits & 0xf {
	case 6:
		return AMS3H
	case 7:
		return AMS3P
	}
	return nil
}

// Slot 是设备上的槽位。外挂料盘的 AMS 编号是 254 或 255。
type Slot struct {
	AMS int `json:"ams"`
	No  int `json:"no"`
}

// Units 返回编号有效的 AMS。
func (s *Status) Units() []*Unit {
	if s == nil || s.AMS == nil {
		return nil
	}
	units := make([]*Unit, 0, len(s.AMS.Units))
	for _, unit := range s.AMS.Units {
		if unit != nil {
			if _, ok := deviceID(unit.ID); ok {
				units = append(units, unit)
			}
		}
	}
	return units
}

// No 返回 AMS 编号，只能用于 Units 返回的对象。
func (u *Unit) No() int { number, _ := deviceID(u.ID); return number }

// No 返回槽位编号，只能用于 Trays 和 External 返回的对象。
func (t *Tray) No() int { number, _ := deviceID(t.ID); return number }

// Rack 返回料架型号，普通 AMS 返回 nil。
func (s *Status) Rack(unit *Unit) *Rack {
	if rack := rackFromInfo(unit.Info); rack != nil {
		return rack
	}
	for _, module := range s.modules() {
		for _, rack := range racks {
			if module.matches(rack, unit.ID) {
				return rack
			}
		}
	}
	return nil
}

func (s *Status) modules() []*Module {
	if s == nil || s.VersionInfo == nil {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(s.VersionInfo.Modules), func(m *Module) bool { return m == nil })
}

// ReportedModel 返回打印机在版本信息中自报的料架机型，其他机型返回 nil。
func (s *Status) ReportedModel() *Model {
	for _, module := range s.modules() {
		if model := FindModel(module.ProductName.V); model == H3C || model == P3C {
			return model
		}
	}
	return nil
}

// UsesToolRack 判断是不是料架机型。这类机型不能发送控制指令。
func (s *Status) UsesToolRack(model, deviceID string) bool {
	if resolved := FindModel(model); resolved == H3C || resolved == P3C ||
		strings.HasPrefix(deviceID, "32X") || strings.HasPrefix(deviceID, "331") {
		return true
	}
	return s.ReportedModel() != nil || slices.ContainsFunc(s.Units(), func(u *Unit) bool { return s.Rack(u) != nil })
}

// Trays 返回 AMS 的槽位。料架总是返回全部槽位，并叠加虚拟槽中的外挂耗材。
func (s *Status) Trays(unit *Unit) []*Tray {
	rack := s.Rack(unit)
	if rack == nil {
		return slices.DeleteFunc(slices.Clone(unit.Trays), func(t *Tray) bool {
			if t == nil {
				return true
			}
			_, ok := deviceID(t.ID)
			return !ok
		})
	}
	trays := make([]*Tray, rack.Slots)
	for slot := range trays {
		physical := findTray(unit.Trays, slot)
		var virtual *Tray
		if id := TrayNone - slot; isVirtualRackSlot(id) {
			virtual = findTray(s.VirSlot, id)
		}
		switch {
		case virtual != nil && virtual.Presence() == Loaded && unit == s.rackForSlot(slot) &&
			(physical == nil || physical.Presence() == Empty || physical.Presence() == Unknown):
			overlay := *virtual
			overlay.ID = Some(strconv.Itoa(slot))
			trays[slot] = &overlay
		case physical != nil:
			trays[slot] = physical
		default:
			trays[slot] = &Tray{ID: Some(strconv.Itoa(slot))}
		}
	}
	return trays
}

func findTray(trays []*Tray, slot int) *Tray {
	for _, tray := range trays {
		if tray != nil {
			if number, ok := deviceID(tray.ID); ok && number == slot {
				return tray
			}
		}
	}
	return nil
}

func isVirtualRackSlot(id int) bool { return id >= firstVirtualRackSlot && id <= lastVirtualRackSlot }

// onlyRack 返回唯一符合条件的料架，没有或有多个时返回 nil。
func (s *Status) onlyRack(match func(*Rack) bool) *Unit {
	var found *Unit
	for _, unit := range s.Units() {
		if rack := s.Rack(unit); rack != nil && match(rack) {
			if found != nil {
				return nil
			}
			found = unit
		}
	}
	return found
}

func (s *Status) rackForSlot(slot int) *Unit {
	return s.onlyRack(func(rack *Rack) bool { return slot < rack.Slots })
}

// External 返回 vir_slot 中需要显示的外挂料盘。料架机型只在 254 有料或正在使用时显示它。
func (s *Status) External(toolRack bool) []*Tray {
	var trays []*Tray
	for _, tray := range s.VirSlot {
		if tray == nil {
			continue
		}
		id, ok := deviceID(tray.ID)
		if !ok {
			continue
		}
		if toolRack && id != TrayNone {
			active, ok := s.ActiveSlot()
			if id != TrayExternal || !tray.HasMaterial() && !(ok && active.AMS == TrayExternal) {
				continue
			}
		}
		trays = append(trays, tray)
	}
	return trays
}

// ExternalIDs 返回 vir_slot 中出现过的外挂料盘编号，不论是否有料，从小到大排列。
func (s *Status) ExternalIDs() []int {
	var ids []int
	if s == nil {
		return ids
	}
	for _, id := range []int{TrayExternal, TrayNone} {
		if findTray(s.VirSlot, id) != nil {
			ids = append(ids, id)
		}
	}
	return ids
}

// Tray 返回指定槽位，不存在时返回 nil。
func (s *Status) Tray(slot Slot) *Tray {
	if slot.AMS == TrayExternal || slot.AMS == TrayNone {
		if virtual := findTray(s.VirSlot, slot.AMS); virtual != nil || slot.AMS == TrayNone {
			return virtual
		}
		return s.VtTray
	}
	for _, unit := range s.Units() {
		if unit.No() == slot.AMS {
			return findTray(s.Trays(unit), slot.No)
		}
	}
	return nil
}

// ActiveSlot 返回正在使用的槽位。
func (s *Status) ActiveSlot() (Slot, bool) {
	if s == nil {
		return Slot{}, false
	}
	if s.Device != nil && s.Device.Extruder != nil && s.Device.Extruder.Info != nil {
		extruder := s.Device.Extruder
		active := extruder.State.V >> 4 & 0xf
		i := slices.IndexFunc(extruder.Info, func(e *ExtruderInfo) bool { return e != nil && e.ID.Is(active) })
		if i < 0 && active < len(extruder.Info) && extruder.Info[active] != nil && !extruder.Info[active].ID.OK {
			i = active
		}
		if i >= 0 && extruder.Info[i].Snow.OK {
			return s.decodeSnow(extruder.Info[i].Snow.V)
		}
	}
	if s.AMS == nil || !s.AMS.TrayNow.OK {
		return Slot{}, false
	}
	switch now := s.AMS.TrayNow.V; {
	case now < 0:
		return Slot{}, false
	case now < 16:
		return Slot{now >> 2, now & 3}, true
	case now == TrayExternal, now >= firstHT && now <= lastHT:
		return Slot{now, 0}, true
	}
	return Slot{}, false
}

// decodeSnow 解析新机型的当前槽位：高 8 位是 AMS 编号，低 8 位是槽位。
func (s *Status) decodeSnow(snow int) (Slot, bool) {
	if snow < 0 || snow >= 0xffff || snow == 0xff {
		return Slot{}, false
	}
	amsNo, slotNo := snow>>8, snow&0xff
	switch {
	case amsNo >= TrayExternal:
		return Slot{amsNo, 0}, slotNo == 0
	case isVirtualRackSlot(amsNo):
		slot := TrayNone - amsNo
		unit := s.rackForSlot(slot)
		if slotNo != 0 || unit == nil {
			return Slot{}, false
		}
		return Slot{unit.No(), slot}, true
	}
	for _, unit := range s.Units() {
		if unit.No() == amsNo {
			if rack := s.Rack(unit); rack != nil && slotNo >= rack.Slots {
				return Slot{}, false
			}
			break
		}
	}
	return Slot{amsNo, slotNo}, true
}

// TaskSlot 把云端任务中的槽位编号换算成设备上的槽位。无法确定时返回 false，此时不能扣料。
//
//	0-15     普通 AMS，每个 4 槽
//	16-24    AMS HT，对应设备编号 128 起
//	28-36    AMS 3H 的 9 个槽位
//	37-43    AMS 3P 的 7 个槽位
//	128-136  AMS HT 的设备编号
//	254/255  外挂料盘
func (s *Status) TaskSlot(model string, ref int) (Slot, bool) {
	switch {
	case ref < 0:
		return Slot{}, false
	case ref < 16:
		return Slot{ref >> 2, ref & 3}, true
	case ref <= 24:
		return Slot{ref - 16 + firstHT, 0}, true
	case ref >= firstHT && ref <= lastHT:
		return Slot{ref, 0}, true
	case ref == TrayExternal || ref == TrayNone:
		if m := FindModel(model); m == P1S || m == A1 || m == A1Mini {
			ref = TrayExternal // 这些机型只有一个外挂料盘，任务里可能写成 255
		}
		return Slot{ref, ref}, true
	}
	for _, rack := range racks {
		if ref >= rack.taskBase && ref < rack.taskBase+rack.Slots {
			unit := s.onlyRack(func(r *Rack) bool { return r == rack })
			if unit == nil {
				return Slot{}, false
			}
			return Slot{unit.No(), ref - rack.taskBase}, true
		}
	}
	return Slot{}, false
}
