package bambu

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

type recordedCase struct {
	Name     string
	Messages []string
	Steps    []struct {
		Events []string
		Status json.RawMessage
		View   map[string]any
	}
	TaskSlots map[string]string
}

// TestSameAsJava 用 Java 版录制的结果检查每条消息合并后的状态、产生的事件和槽位判断。
func TestSameAsJava(t *testing.T) {
	file, err := os.Open("../../testdata/bambu/recorded.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	reader, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	var cases []recordedCase
	if err := json.NewDecoder(reader).Decode(&cases); err != nil {
		t.Fatal(err)
	}
	messages := 0
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			var status *Status
			var current Print
			for i, message := range c.Messages {
				messages++
				var events, prints []Event
				if update, err := Parse([]byte(message)); err == nil && update != nil {
					status, events = Apply(status, update)
					current, prints = current.Observe(update, status)
				}
				want := c.Steps[i]
				fail := func(what string, want, got any) {
					t.Fatalf("第 %d 条 %s\n%s应为 %v\n实际 %v", i+1, message, what, want, got)
				}
				// Go 版还能发现错过的开始和结束，因此只要求包含 Java 版的事件。Java 版每条消息都会上报使用的槽位，已由下面的状态覆盖
				var others []string
				observed := strings.Join(describe(prints), " ")
				for _, event := range want.Events {
					switch kind, _, _ := strings.Cut(event, " "); kind {
					case "used":
					case "start", "pause", "finish", "completed":
						if !strings.Contains(observed, kind) {
							fail("打印事件", event, observed)
						}
					default:
						others = append(others, event)
					}
				}
				if got := describe(events); !slices.Equal(got, others) {
					fail("事件", others, got)
				}
				if string(want.Status) == "null" {
					if status != nil {
						fail("状态", nil, status)
					}
					continue
				}
				encoded, err := json.Marshal(status)
				if err != nil {
					t.Fatal(err)
				}
				if a, b := normalize(t, want.Status), normalize(t, encoded); !reflect.DeepEqual(a, b) {
					fail("状态", difference("", a, b), "")
				}
				if a, b := normalize(t, mustJSON(want.View)), normalize(t, mustJSON(view(status))); !reflect.DeepEqual(a, b) {
					fail("解读", difference("", a, b), "")
				}
				// 状态要保存到数据库，读回来必须完全一样
				restored, err := Load(encoded)
				if err != nil || !bytes.Equal(mustJSON(restored), encoded) {
					fail("读回的状态", string(encoded), string(mustJSON(restored)))
				}
			}
			for model, want := range c.TaskSlots {
				var slots []string
				for ref := -1; ref <= 256; ref++ {
					if slot, ok := status.TaskSlot(model, ref); ok {
						slots = append(slots, fmt.Sprintf("%d=%s", ref, slotText(slot, true)))
					}
				}
				if got := strings.Join(slots, " "); got != want {
					t.Errorf("%s 任务槽位应为 %s\n实际 %s", model, want, got)
				}
			}
		})
	}
	t.Logf("%d 组，%d 条消息", len(cases), messages)
}

func describe(events []Event) []string {
	result := []string{}
	for _, e := range events {
		switch e.Kind {
		case Changed:
			result = append(result, "notify")
		case LayoutChanged:
			result = append(result, "syncRackAms")
		case Started:
			result = append(result, "start")
		case Paused:
			result = append(result, "pause")
		case Finished:
			result = append(result, "finish")
		case FirstLayer:
			result = append(result, "first-layer")
		case Ended:
			result = append(result, "completed")
		case Milestone:
			result = append(result, fmt.Sprint("progress ", e.Percent.V))
		case SlotEmptied:
			result = append(result, "unbind "+slotText(e.Slot, true), "empty "+slotText(e.Slot, true))
		case HumidityHigh:
			result = append(result, fmt.Sprint("humid ", e.Slot.AMS))
		}
	}
	return result
}

func slotText(slot Slot, ok bool) string {
	if !ok {
		return ""
	}
	return fmt.Sprintf("%d/%d", slot.AMS, slot.No)
}

func view(s *Status) map[string]any {
	text := func(value string) any {
		if value == "" {
			return nil
		}
		return value
	}
	trays := func(trays []*Tray) []string {
		result := []string{}
		for _, tray := range trays {
			kind := "null"
			if tray.Type.OK {
				kind = tray.Type.V
			}
			result = append(result, fmt.Sprintf("%s %s %s", tray.ID.V, tray.Presence(), kind))
		}
		return result
	}
	units := []any{}
	for _, unit := range s.Units() {
		var rack any
		if model := s.Rack(unit); model != nil {
			rack = strings.ReplaceAll(model.Name, " ", "_")
		}
		units = append(units, map[string]any{"id": unit.ID.V, "rack": rack, "trays": trays(s.Trays(unit))})
	}
	var model any
	if reported := s.ReportedModel(); reported != nil {
		model = reported.Name
	}
	ids := s.ExternalIDs()
	if ids == nil {
		ids = []int{}
	}
	result := map[string]any{
		"toolRack": s.UsesToolRack("", ""), "reportedModel": model, "activeSlot": text(slotText(s.ActiveSlot())), "ip": s.IP(),
		"summary": s.Summary(), "nozzle": s.Nozzles(s.UsesToolRack("", "")), "units": units,
		"external": trays(s.External(false)), "externalToolRack": trays(s.External(true)), "externalIds": ids,
	}
	if s.Ipcam != nil {
		current := s.Ipcam.Current()
		if current == "" {
			current = "null"
		}
		result["camera"] = fmt.Sprintf("%s [%s] %t", current, strings.Join(s.Ipcam.Options(), ", "), s.Ipcam.Disabled())
	}
	return result
}

func mustJSON(value any) []byte {
	data, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return data
}

func normalize(t *testing.T, data []byte) any {
	t.Helper()
	var value any
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatal(err)
	}
	if view, ok := value.(map[string]any); ok && view["ip"] == nil {
		if _, exists := view["ip"]; exists {
			view["ip"] = "" // Java 版把 0.0.0.0 返回为 null，含义相同
		}
	}
	return value
}

// difference 只列出不同的字段。
func difference(path string, a, b any) string {
	if reflect.DeepEqual(a, b) {
		return ""
	}
	if x, ok := a.(map[string]any); ok {
		if y, ok := b.(map[string]any); ok {
			var text strings.Builder
			for key := range x {
				text.WriteString(difference(path+"."+key, x[key], y[key]))
			}
			for key := range y {
				if _, exists := x[key]; !exists {
					text.WriteString(path + "." + key + " 多余\n")
				}
			}
			return text.String()
		}
	}
	return fmt.Sprintf("%s: Java %s / Go %s\n", path, mustJSON(a), mustJSON(b))
}
