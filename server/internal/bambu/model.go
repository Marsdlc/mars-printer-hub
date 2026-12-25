package bambu

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

// Model 是打印机型号。
type Model struct {
	Name string
	// codes 是数据库和云端使用的型号代码，第一个是主代码。
	codes []string
}

// Code 返回主代码。
func (m *Model) Code() string { return m.codes[0] }

var (
	X1C    = &Model{"X1C", []string{"BL-P001"}}
	P1P    = &Model{"P1P", []string{"C11"}}
	P1S    = &Model{"P1S", []string{"C12"}}
	X1E    = &Model{"X1E", []string{"C13"}}
	A1Mini = &Model{"A1MINI", []string{"N1"}}
	A1     = &Model{"A1", []string{"N2S"}}
	A2L    = &Model{"A2L", []string{"N9"}}
	X2D    = &Model{"X2D", []string{"N6-V2"}}
	P2S    = &Model{"P2S", []string{"N7", "N7-V2"}}
	H2C    = &Model{"H2C", []string{"O1C2-V2"}}
	H2D    = &Model{"H2D", []string{"O1D", "O1D-V2"}}
	H2S    = &Model{"H2S", []string{"O1S"}}
	H3C    = &Model{"H3C", []string{"N10", "N10-V2", "H3C", "Bambu Lab H3C"}}
	P3C    = &Model{"P3C", []string{"N11", "N11-V2", "P3C", "Bambu Lab P3C"}}

	models = []*Model{X1C, P1P, P1S, X1E, A1Mini, A1, A2L, X2D, P2S, H2C, H2D, H2S, H3C, P3C}
)

// FindModel 按代码查找型号，未知时返回 nil。
func FindModel(code string) *Model {
	for _, model := range models {
		if slices.Contains(model.codes, code) {
			return model
		}
	}
	return nil
}

// 打印状态。
const (
	StateIdle    = "IDLE"
	StateSlicing = "SLICING"
	StatePrepare = "PREPARE"
	StateRunning = "RUNNING"
	StatePause   = "PAUSE"
	StateFinish  = "FINISH"
	StateFailed  = "FAILED"
)

// Printing 判断是否正在准备或打印，不包括暂停。
func (s *Status) Printing() bool {
	return s.GcodeState.Is(StateRunning) || s.GcodeState.Is(StatePrepare)
}

// Summary 返回一行文字说明。
func (s *Status) Summary() string {
	var text strings.Builder
	if s.GcodeState.OK {
		text.WriteString("状态: " + s.GcodeState.V)
	}
	if s.McPercent.OK {
		fmt.Fprintf(&text, ", 进度: %d%%", s.McPercent.V)
	}
	if s.McRemainingTime.OK {
		fmt.Fprintf(&text, ", 剩余: %d分钟", s.McRemainingTime.V)
	}
	if s.LayerNum.OK && s.TotalLayerNum.OK {
		fmt.Fprintf(&text, ", 层数: %d/%d", s.LayerNum.V, s.TotalLayerNum.V)
	}
	return text.String()
}

// IP 返回打印机的局域网地址，没有上报时为空。
func (s *Status) IP() string {
	if s.Net == nil || len(s.Net.Info) == 0 || s.Net.Info[0] == nil || s.Net.Info[0].IP.V == 0 {
		return ""
	}
	ip := uint32(s.Net.Info[0].IP.V)
	return fmt.Sprintf("%d.%d.%d.%d", byte(ip), byte(ip>>8), byte(ip>>16), byte(ip>>24))
}

// Light 返回指定灯的状态，没有上报时为 off。
func (s *Status) Light(node string) Opt[string] {
	for _, light := range s.LightsReport {
		if light != nil && light.Node.Is(node) {
			if light.Mode.OK {
				return light.Mode
			}
			break
		}
	}
	return Some("off")
}

// ChamberTemp 返回仓温，没有上报时为 0。
func (s *Status) ChamberTemp() int {
	if s.Device == nil || s.Device.Ctc == nil || s.Device.Ctc.Info == nil {
		return 0
	}
	return s.Device.Ctc.Info.Temp.V & 0xffff
}

// Nozzles 是喷嘴温度。双喷头机型同时有左右喷嘴，Temp 是正在使用的喷嘴。
type Nozzles struct {
	// Active 为 single、left 或 right。
	Active      Opt[string] `json:"activeNozzle"`
	Temp        Opt[int]    `json:"nozzleTemp"`
	Target      Opt[int]    `json:"targetNozzleTemp"`
	LeftTemp    Opt[int]    `json:"leftNozzleTemp"`
	LeftTarget  Opt[int]    `json:"leftTargetNozzleTemp"`
	RightTemp   Opt[int]    `json:"rightNozzleTemp"`
	RightTarget Opt[int]    `json:"rightTargetNozzleTemp"`
}

// Nozzles 返回喷嘴温度。料架机型只有一个工作喷嘴。
func (s *Status) Nozzles(toolRack bool) Nozzles {
	var nozzles Nozzles
	if s.fillExtruders(&nozzles, toolRack) {
		return nozzles
	}
	nozzles.Temp, nozzles.Target = round(s.NozzleTemper), round(s.NozzleTargetTemper)
	if nozzles.Temp.OK || nozzles.Target.OK {
		nozzles.Active = Some("single")
	}
	return nozzles
}

func (s *Status) fillExtruders(nozzles *Nozzles, toolRack bool) bool {
	const right, left = 0, 1
	if s.Device == nil || s.Device.Extruder == nil {
		return false
	}
	found := false
	for i, info := range s.Device.Extruder.Info {
		if info == nil || !info.Temp.OK {
			continue
		}
		if info.ID.OK {
			i = info.ID.V
		}
		current, target := Some(info.Temp.V&0xffff), Some(info.Temp.V>>16&0xffff)
		switch {
		case i == right && toolRack:
			nozzles.Active, nozzles.Temp, nozzles.Target = Some("single"), current, target
			return true
		case i == right:
			nozzles.RightTemp, nozzles.RightTarget = current, target
		case i == left:
			nozzles.LeftTemp, nozzles.LeftTarget = current, target
		}
		found = true
	}
	if !found || toolRack {
		return false
	}
	if s.Device.Extruder.State.V>>4&0xf == left {
		nozzles.Active, nozzles.Temp, nozzles.Target = Some("left"), nozzles.LeftTemp, nozzles.LeftTarget
	} else {
		nozzles.Active, nozzles.Temp, nozzles.Target = Some("right"), nozzles.RightTemp, nozzles.RightTarget
	}
	return true
}

func round(value Opt[float64]) Opt[int] {
	return Opt[int]{int(math.Floor(value.V + 0.5)), value.OK}
}
