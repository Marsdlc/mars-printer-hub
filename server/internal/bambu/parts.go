package bambu

import (
	"encoding/json"
	"encoding/json/jsontext"
	"slices"
	"strings"
)

// 本文件中的类型在接口里用驼峰命名，打印机消息里用下划线命名，读取时两种都接受。

// DrySetting 是烘干设置。
type DrySetting struct {
	Duration    Opt[int]    `json:"dryDuration"`
	Filament    Opt[string] `json:"dryFilament"`
	Temperature Opt[int]    `json:"dryTemperature"`
}

func (d *DrySetting) UnmarshalJSONFrom(decoder *jsontext.Decoder) error {
	type fields DrySetting
	var value struct {
		fields
		Duration    Opt[int]    `json:"dry_duration"`
		Filament    Opt[string] `json:"dry_filament"`
		Temperature Opt[int]    `json:"dry_temperature"`
	}
	if err := unmarshalNext(decoder, &value); err != nil {
		return err
	}
	*d = *(*DrySetting)(&value.fields).merge(&DrySetting{value.Duration, value.Filament, value.Temperature})
	return nil
}

func (d *DrySetting) merge(update *DrySetting) *DrySetting {
	return &DrySetting{d.Duration.or(update.Duration), d.Filament.or(update.Filament), d.Temperature.or(update.Temperature)}
}

// Zone 是料架的一个独立烘干分区。
type Zone struct {
	ID          Opt[int]    `json:"zoneId"`
	Slots       []Opt[int]  `json:"zoneSlots"`
	Temp        Opt[string] `json:"temp"`
	HumidityRaw Opt[int]    `json:"humidityRaw"`
	DryTime     Opt[int]    `json:"dryTime"`
	DrySetting  *DrySetting `json:"drySetting"`
}

func (z *Zone) UnmarshalJSONFrom(decoder *jsontext.Decoder) error {
	type fields Zone
	var value struct {
		fields
		ID          Opt[int]    `json:"zone_id"`
		Slots       []Opt[int]  `json:"zone_slots"`
		HumidityRaw Opt[int]    `json:"humidity_raw"`
		DryTime     Opt[int]    `json:"dry_time"`
		DrySetting  *DrySetting `json:"dry_setting"`
	}
	if err := unmarshalNext(decoder, &value); err != nil {
		return err
	}
	zone := (*Zone)(&value.fields)
	id := zone.ID.or(value.ID)
	*z = *zone.merge(&Zone{Slots: value.Slots, HumidityRaw: value.HumidityRaw, DryTime: value.DryTime, DrySetting: value.DrySetting})
	z.ID = id
	return nil
}

func (z *Zone) merge(update *Zone) *Zone {
	slots := z.Slots
	if update.Slots != nil {
		slots = update.Slots
	}
	return &Zone{z.ID, slots, z.Temp.or(update.Temp), z.HumidityRaw.or(update.HumidityRaw), z.DryTime.or(update.DryTime),
		mergePointer(z.DrySetting, update.DrySetting, (*DrySetting).merge)}
}

func (z *Zone) equal(other *Zone) bool {
	return z.ID == other.ID && (z.Slots == nil) == (other.Slots == nil) && slices.Equal(z.Slots, other.Slots) && z.Temp == other.Temp &&
		z.HumidityRaw == other.HumidityRaw && z.DryTime == other.DryTime && equalPointer(z.DrySetting, other.DrySetting)
}

// VersionInfo 是打印机各模块的版本信息，用来识别料架机型。
type VersionInfo struct {
	Modules []*Module `json:"modules"`
}

type Module struct {
	Name        Opt[string] `json:"name"`
	ID          Opt[string] `json:"id"`
	ProductName Opt[string] `json:"productName"`
}

func (m *Module) UnmarshalJSONFrom(decoder *jsontext.Decoder) error {
	type fields Module
	var value struct {
		fields
		ProductName Opt[string] `json:"product_name"`
	}
	if err := unmarshalNext(decoder, &value); err != nil {
		return err
	}
	*m = Module(value.fields)
	m.ProductName = m.ProductName.or(value.ProductName)
	return nil
}

func (m *Module) matches(rack *Rack, unitID Opt[string]) bool {
	name, id, _ := strings.Cut(m.Name.V, "/")
	if m.ID.OK {
		id = m.ID.V
	}
	return strings.EqualFold(name, rack.moduleName) && unitID.Is(id)
}

func (m *Module) identity() Opt[string] {
	if m.Name.OK && m.ID.OK {
		return Some(m.Name.V + "#" + m.ID.V)
	}
	return m.Name
}

// merge 按模块合并。回复可能只包含部分模块，不能整体覆盖，否则会丢失已识别的机型和料架。
func (v *VersionInfo) merge(update *VersionInfo) *VersionInfo {
	switch {
	case v == nil:
		return update
	case update == nil || update.Modules == nil:
		return v
	case v.Modules == nil:
		return update
	}
	return &VersionInfo{mergeByID(v.Modules, update.Modules, (*Module).identity, func(a, b *Module) *Module {
		return &Module{a.Name.or(b.Name), a.ID.or(b.ID), a.ProductName.or(b.ProductName)}
	})}
}

// Camera 是摄像头信息，只解析与实时画面有关的字段。
// 打印机只有一路 RTSP，CurrentLiveview 决定这一路推哪个摄像头。
type Camera struct {
	CurrentLiveview     Opt[int]    `json:"current_liveview"`
	SupportLiveviewCams []int       `json:"support_liveview_cams"`
	RTSPURL             Opt[string] `json:"rtsp_url"`
}

// UnmarshalJSONFrom 忽略类型不对的摄像头编号，避免整条状态消息作废。
func (c *Camera) UnmarshalJSONFrom(decoder *jsontext.Decoder) error {
	var value struct {
		CurrentLiveview     jsontext.Value `json:"current_liveview"`
		SupportLiveviewCams jsontext.Value `json:"support_liveview_cams"`
		RTSPURL             Opt[string]    `json:"rtsp_url"`
	}
	if err := unmarshalNext(decoder, &value); err != nil {
		return err
	}
	*c = Camera{RTSPURL: value.RTSPURL}
	var id int
	if value.CurrentLiveview.Kind() == '0' && json.Unmarshal(value.CurrentLiveview, &id) == nil {
		c.CurrentLiveview = Some(id)
	}
	if value.SupportLiveviewCams.Kind() == '[' {
		var items []json.RawMessage
		if err := json.Unmarshal(value.SupportLiveviewCams, &items); err != nil {
			return err
		}
		c.SupportLiveviewCams = []int{}
		for _, item := range items {
			if item[0] != 'n' && json.Unmarshal(item, &id) == nil {
				c.SupportLiveviewCams = append(c.SupportLiveviewCams, id)
			}
		}
	}
	return nil
}

func (c *Camera) merge(update *Camera) *Camera {
	merged := &Camera{c.CurrentLiveview.or(update.CurrentLiveview), c.SupportLiveviewCams, c.RTSPURL.or(update.RTSPURL)}
	if update.SupportLiveviewCams != nil {
		merged.SupportLiveviewCams = update.SupportLiveviewCams
	}
	return merged
}

// liveviewCameras 是已知摄像头，编号来自 Bambu Studio 的 LiveviewCameraType。
var liveviewCameras = []struct {
	id   int
	name string
}{{4, "main"}, {5, "birdseye"}}

// Current 返回正在推流的摄像头名称，未知时为空。
func (c *Camera) Current() string {
	for _, camera := range liveviewCameras {
		if c.CurrentLiveview.Is(camera.id) {
			return camera.name
		}
	}
	return ""
}

// Options 返回可以切换的摄像头名称。
func (c *Camera) Options() []string {
	names := []string{}
	for _, camera := range liveviewCameras {
		if slices.Contains(c.SupportLiveviewCams, camera.id) {
			names = append(names, camera.name)
		}
	}
	return names
}

// Disabled 判断用户是否在打印机上关闭了局域网实时画面。
func (c *Camera) Disabled() bool { return c.RTSPURL.Is("disable") }

// unmarshalNext 读取下一个值，沿用 decoder 的选项。
func unmarshalNext(decoder *jsontext.Decoder, target any) error {
	raw, err := decoder.ReadValue()
	if err != nil {
		return err
	}
	return decode(raw, target)
}
