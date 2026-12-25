package device

import (
	"context"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/bambu"
	"github.com/Marsdlc/mars-printer-hub/server/internal/hms"
	"github.com/Marsdlc/mars-printer-hub/server/internal/homeassistant"
	"github.com/Marsdlc/mars-printer-hub/server/internal/printer"
	"github.com/Marsdlc/mars-printer-hub/server/internal/spool"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

type simpleView struct {
	ID       types.ID `json:"id"`
	Name     string   `json:"name"`
	Model    *string  `json:"model"`
	DeviceID string   `json:"deviceId"`
	Sort     *int     `json:"sort"`
}

// completeView 是设备页面需要的全部信息。没有收到过状态时，大部分字段为 null。
type completeView struct {
	// DeviceWritesSupported 表示是否允许控制打印机。料架机型的指令还没有在真机上验证。
	DeviceWritesSupported bool                 `json:"deviceWritesSupported"`
	Status                *statusView          `json:"status"`
	AMSList               []*amsView           `json:"amsList"`
	MQTTConnectStatus     *int                 `json:"mqttConnectStatus"`
	Power                 *homeassistant.State `json:"power"`
	ChamberLight          *string              `json:"chamberLight"`
	ChamberLight2         *string              `json:"chamberLight2"`
	WorkLight             *string              `json:"workLight"`
	Fans                  *bambu.Fans          `json:"fans"`
	BedTemp               *int                 `json:"bedTemp"`
	ChamberTemp           int                  `json:"chamberTemp"`
	bambu.Nozzles
	HMSErrors      []hms.Error    `json:"hmsErrors"`
	LayerNum       bambu.Opt[int] `json:"layerNum"`
	TotalLayerNum  bambu.Opt[int] `json:"totalLayerNum"`
	LastUpdateTime int64          `json:"lastUpdateTime"`
}

type statusView struct {
	Name          string            `json:"name"`
	DeviceID      string            `json:"deviceId"`
	Model         *string           `json:"model"`
	PrintStatus   bambu.Opt[string] `json:"printStatus"`
	PrintProgress bambu.Opt[int]    `json:"printProgress"`
	TaskImage     *string           `json:"taskImage"`
	RemainingTime bambu.Opt[int]    `json:"remainingTime"`
}

type amsView struct {
	ID       types.ID      `json:"id"`
	No       int           `json:"amsNo"`
	Name     string        `json:"amsName"`
	Model    *string       `json:"amsModel"`
	Zones    []*bambu.Zone `json:"zones"`
	TrayNow  int           `json:"trayNow"`
	Slots    []slotView    `json:"slots"`
	Humidity *string       `json:"humidity"`
	// 以下两个实体 ID 来自用户设置。
	HumidityEntityID    *string           `json:"humidityEntityId"`
	Temperature         *string           `json:"temperature"`
	TemperatureEntityID *string           `json:"temperatureEntityId"`
	DrySetting          *bambu.DrySetting `json:"drySetting"`
	DryTime             bambu.Opt[int]    `json:"dryTime"`
}

type slotView struct {
	Presence    bambu.Presence    `json:"presence"`
	ID          *types.ID         `json:"id"`
	AMSID       types.ID          `json:"amsId"`
	TrayInfoIdx bambu.Opt[string] `json:"trayInfoIdx"`
	SlotNo      int               `json:"slotNo"`
	TrayType    bambu.Opt[string] `json:"trayType"`
	// TrayColor 的格式是 #RRGGBB。
	TrayColor *string      `json:"trayColor"`
	SpoolID   *types.ID    `json:"spoolId"`
	Spool     *spool.Spool `json:"spool"`
}

func (s *Service) complete(ctx context.Context, p *printer.Printer) (*completeView, error) {
	status := s.Status(p.DeviceID)
	view := &completeView{
		DeviceWritesSupported: !status.UsesToolRack(p.ModelCode(), p.DeviceID),
		Power:                 s.readEntity(ctx, p.PowerEntityID),
		LastUpdateTime:        time.Now().UnixMilli(),
	}
	if status != nil {
		view.ChamberTemp = status.ChamberTemp()
	}
	if measured := s.readEntity(ctx, p.ChamberTempEntityID); measured != nil {
		if value, err := strconv.ParseFloat(strings.TrimSpace(measured.State), 64); err == nil {
			view.ChamberTemp = int(math.Floor(value + 0.5))
		}
	}
	if status == nil {
		return view, nil
	}
	var err error
	if view.AMSList, err = s.amsList(ctx, p, status); err != nil {
		return nil, err
	}
	model := p.ModelName()
	if reported := status.ReportedModel(); bambu.FindModel(p.ModelCode()) == nil && reported != nil {
		model = &reported.Name
	}
	view.Status = &statusView{Name: p.Name, DeviceID: p.DeviceID, Model: model, PrintStatus: status.GcodeState,
		PrintProgress: status.McPercent, RemainingTime: status.McRemainingTime}
	if view.Status.TaskImage, err = s.tasks.Cover(ctx, p.DeviceID, status.Printing()); err != nil {
		return nil, err
	}
	kind, fans := int(s.mqtt.Kind(p.DeviceID)), status.Fans()
	view.MQTTConnectStatus, view.Fans, view.BedTemp = &kind, &fans, &status.BedTemper.V
	view.ChamberLight, view.ChamberLight2, view.WorkLight = light(status, chamberLight), light(status, chamberLight2), light(status, workLight)
	view.Nozzles = status.Nozzles(!view.DeviceWritesSupported)
	view.HMSErrors = hms.Resolve(status.HMS, p.ModelCode())
	view.LayerNum, view.TotalLayerNum = status.LayerNum, status.TotalLayerNum
	return view, nil
}

// 灯的编号。
const (
	chamberLight  = "chamber_light"
	chamberLight2 = "chamber_light2"
	workLight     = "work_light"
)

func light(status *bambu.Status, node string) *string {
	mode := status.Light(node).V
	return &mode
}

// readEntity 读取 Home Assistant 实体。没有配置或读取失败时返回 nil，不影响页面其他内容。
func (s *Service) readEntity(ctx context.Context, id *string) *homeassistant.State {
	if s.entity == nil || api.Blank(id) {
		return nil
	}
	state, err := s.entity(ctx, *id)
	if err != nil {
		slog.Warn("读取 Home Assistant 实体失败", "error", err)
		return nil
	}
	return state
}

// amsList 把打印机上报的槽位与数据库中绑定的耗材合在一起。数据库里没有记录的 AMS 不显示，需要先同步打印机。
func (s *Service) amsList(ctx context.Context, p *printer.Printer, status *bambu.Status) ([]*amsView, error) {
	saved, err := s.printers.AMSList(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	byNo := map[int]*printer.AMS{}
	var spoolIDs []types.ID
	for _, ams := range saved {
		byNo[ams.No] = ams
		for _, slot := range ams.Slots {
			if slot.SpoolID != nil {
				spoolIDs = append(spoolIDs, *slot.SpoolID)
			}
		}
	}
	spools, err := spool.Find(ctx, s.db, spoolIDs)
	if err != nil {
		return nil, err
	}
	active, hasActive := status.ActiveSlot()
	views := []*amsView{}
	add := func(no int, name string, unit *bambu.Unit, trays []*bambu.Tray) {
		ams := byNo[no]
		if ams == nil {
			return
		}
		view := &amsView{ID: ams.ID, No: no, Name: name, TrayNow: bambu.TrayNone, Slots: []slotView{},
			HumidityEntityID: ams.HumidityEntityID, TemperatureEntityID: ams.TemperatureEntityID}
		if hasActive && active.AMS == no {
			view.TrayNow = active.No
		}
		if unit != nil {
			view.DrySetting, view.DryTime = unit.DrySetting, unit.DryTime
			if unit.Temp.OK {
				view.Temperature = &unit.Temp.V
			}
			if unit.HumidityRaw.OK {
				humidity := strconv.Itoa(unit.HumidityRaw.V)
				view.Humidity = &humidity
			}
			if rack := status.Rack(unit); rack != nil {
				view.Name, view.Model, view.Zones = rack.Name, &rack.Name, unit.ZoneInfo
			}
		}
		if state := s.readEntity(ctx, ams.TemperatureEntityID); state != nil && strings.TrimSpace(state.State) != "" {
			view.Temperature = &state.State
		}
		if state := s.readEntity(ctx, ams.HumidityEntityID); state != nil && strings.TrimSpace(state.State) != "" {
			view.Humidity = &state.State
		}
		for _, tray := range trays {
			view.Slots = append(view.Slots, newSlotView(ams, tray, spools))
		}
		views = append(views, view)
	}

	for _, unit := range status.Units() {
		add(unit.No(), amsName(unit.No(), false), unit, status.Trays(unit))
	}
	external := status.External(status.UsesToolRack(p.ModelCode(), p.DeviceID))
	hasExternal := false
	for _, tray := range external {
		add(tray.No(), amsName(tray.No(), len(external) == 2), nil, []*bambu.Tray{tray})
		hasExternal = hasExternal || tray.No() == bambu.TrayExternal && byNo[bambu.TrayExternal] != nil
	}
	if status.VtTray != nil && status.VtTray.ID.OK && !hasExternal {
		add(status.VtTray.No(), amsName(status.VtTray.No(), false), nil, []*bambu.Tray{status.VtTray})
	}
	return views, nil
}

func newSlotView(ams *printer.AMS, tray *bambu.Tray, spools map[types.ID]*spool.Spool) slotView {
	view := slotView{Presence: tray.Presence(), AMSID: ams.ID, TrayInfoIdx: tray.InfoIdx, SlotNo: tray.No(), TrayType: tray.Type}
	if len(tray.Color.V) >= 6 {
		color := "#" + tray.Color.V[:6]
		view.TrayColor = &color
	}
	if slot := ams.Slot(view.SlotNo); slot != nil {
		view.ID = &slot.ID
		// 绑定的耗材已被删除时，按没有绑定显示
		if slot.SpoolID != nil && spools[*slot.SpoolID] != nil {
			view.SpoolID, view.Spool = slot.SpoolID, spools[*slot.SpoolID]
		}
	}
	return view
}

// amsName 返回显示名称。both 表示同时有左右两个外挂料盘。
func amsName(no int, both bool) string {
	switch {
	case no == bambu.TrayExternal && both:
		return "外挂料盘（左）"
	case no == bambu.TrayNone && both:
		return "外挂料盘（右）"
	case no == bambu.TrayExternal, no == bambu.TrayNone:
		return "外挂料盘"
	case no <= 3:
		return "AMS " + string(rune('A'+no))
	case no >= 128 && no <= 136:
		return "HT " + string(rune('A'+no-128))
	}
	return "AMS " + strconv.Itoa(no)
}
