package bambu

import (
	"fmt"
	"strings"
	"testing"
)

// TestPrint 检查一连串消息产生的开始、结束等事件。“重置”表示页面状态被清除，“重启”表示保存后重新读取。
func TestPrint(t *testing.T) {
	const (
		tray   = `"ams":{"tray_now":"%s","ams":[{"id":"0","tray":[{"id":"0","state":%d,"tray_type":"PLA"},{"id":"1","state":3,"tray_type":"PLA"}]}]}`
		first  = `"gcode_state":"RUNNING","mc_percent":42,"task_id":"101","subtask_id":"101"`
		second = `"gcode_state":"RUNNING","mc_percent":1,"task_id":"102","subtask_id":"102"`
		local  = `"gcode_state":"RUNNING","mc_percent":1,"task_id":"0","subtask_id":"0"`
		finish = `"gcode_state":"FINISH","mc_percent":100`
	)
	slot := func(now string, state int) string { return fmt.Sprintf(tray, now, state) }
	for _, test := range []struct{ name, messages, want string }{
		{"正常", `"gcode_state":"FINISH","task_id":"101","mc_percent":100|"gcode_state":"PREPARE","task_id":"102","subtask_id":"202"|"gcode_state":"RUNNING"|"mc_percent":30|` + finish,
			"开始[102 202] 完成 结束FINISH:100[102 202]"},
		{"暂停后取消", first + `|"gcode_state":"PAUSE"|"gcode_state":"FAILED"`, "暂停 结束FAILED:42[101]"},
		{"准备时取消", `"gcode_state":"IDLE"|"gcode_state":"PREPARE","mc_percent":100|"gcode_state":"FAILED"`, "准备中结束FAILED:?[]"},
		{"没有准备阶段", finish + "|" + second, "开始[102]"},
		{"编号晚到", `"gcode_state":"FINISH","task_id":"101","subtask_id":"101"|"gcode_state":"PREPARE"|"gcode_state":"RUNNING"|"task_id":"101"|"task_id":"102","subtask_id":"102"|` + finish,
			"开始[] 编号[102] 完成 结束FINISH:100[102]"},
		{"编号在开始之前更新", `"gcode_state":"FINISH","task_id":"101"|"task_id":"102"|"gcode_state":"PREPARE"|"gcode_state":"RUNNING"`, "开始[102]"},
		{"错过结束", first + "|" + second, "结束:42[101] 开始[102]"},
		{"错过结束，编号分两次更新", first + `|"task_id":"102","mc_percent":1|"subtask_id":"102"`, "结束:42[101] 开始[102]"},
		{"错过结束，旧固件的编号分两次更新", `"gcode_state":"RUNNING","mc_percent":42,"task_id":"101","subtask_id":"201"|"task_id":"102","mc_percent":1|"subtask_id":"202"`,
			"结束:42[101 201] 开始[102] 编号[102 202]"},
		{"错过结束，下一个也已结束", first + `|"gcode_state":"FAILED","mc_percent":7,"task_id":"102"`, "结束:42[101] 开始[102] 结束FAILED:7[102]"},
		{"错过结束，下一个正在准备", first + `|"gcode_state":"PREPARE","mc_percent":42|"gcode_state":"RUNNING","mc_percent":0`, "结束:42[101] 开始[]"},
		{"准备时短暂空闲", `"gcode_state":"PREPARE","task_id":"101"|"gcode_state":"IDLE"|"gcode_state":"RUNNING"`, "开始[101]"},
		{"错过结束，已经空闲", first + `|"gcode_state":"IDLE","mc_percent":0`, "结束:42[101]"},
		{"同一个任务重新准备", first + `|"gcode_state":"PREPARE","task_id":"101"|"gcode_state":"RUNNING"`, ""},
		{"云端换成本地", first + "|" + local, "结束:42[101] 开始本地"},
		{"本地换成云端", local + "|" + second, "结束:1本地 开始[102]"},
		{"打印途中清空编号", first + `|"task_id":"0","subtask_id":"0","mc_percent":43|` + finish, "完成 结束FINISH:100[101]"},
		{"只有一个编号为 0", `"gcode_state":"RUNNING","mc_percent":1,"task_id":"0"|` + finish, "完成 结束FINISH:100[]"},
		{"空闲时编号为 0 不代表下一次是本地打印", `"gcode_state":"IDLE","task_id":"0","subtask_id":"0"|"gcode_state":"RUNNING"`, "开始[]"},
		{"刷新后只收到结果", first + `|重置|"gcode_state":"FAILED"`, "结束FAILED:42[101]"},
		{"结束时进度清零", first + `|"gcode_state":"FAILED","mc_percent":0`, "结束FAILED:42[101]"},
		{"开始时进度还是上一次的", `"gcode_state":"FINISH","mc_percent":100|"gcode_state":"RUNNING","mc_percent":100|"mc_percent":0|"mc_percent":30|"gcode_state":"FAILED"`, "开始[] 结束FAILED:30[]"},
		{"刷新后先收到槽位再重启", first + "|重置|" + slot("0", 3) + `|"bed_temper":60|重启|` + finish, "槽位0 完成 结束FINISH:100[101]"},
		{"换槽位与结束在同一条消息", first + "," + slot("0", 3) + `|"mc_percent":50|重置|` + finish + "," + slot("1", 3), "槽位0 槽位1 完成 结束FINISH:100[101]"},
		{"同一槽位补同样的耗材", first + "," + slot("0", 3) + "|" + slot("255", 0) + "|" + slot("0", 3), "槽位0 槽位0"},
		{"空闲时进退料", finish + "," + slot("0", 3) + "|" + slot("1", 3) + "|" + second, "开始[102] 槽位1"},
		{"无法识别的状态", first + `|"gcode_state":"OFFLINE"|` + finish, "完成 结束FINISH:100[101]"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var status *Status
			var current Print
			var got []string
			for message := range strings.SplitSeq(test.messages, "|") {
				switch message {
				case "重置":
					status = nil
					continue
				case "重启":
					data, err := current.Save(status)
					if err != nil {
						t.Fatal(err)
					}
					if current, err = LoadPrint(data, status); err != nil {
						t.Fatal(err)
					}
					continue
				}
				update, err := Parse([]byte(`{"print":{` + message + `}}`))
				if err != nil {
					t.Fatal(err)
				}
				status, _ = Apply(status, update)
				var events []Event
				current, events = current.Observe(update, status)
				for _, e := range events {
					got = append(got, printText(e))
				}
			}
			if text := strings.Join(got, " "); text != test.want {
				t.Fatalf("得到 %s\n应为 %s", text, test.want)
			}
		})
	}
}

func printText(e Event) string {
	job := fmt.Sprint(e.Job.IDs)
	if e.Job.Local {
		job = "本地"
	}
	switch e.Kind {
	case Started:
		return "开始" + job
	case Identified:
		return "编号" + job
	case Paused:
		return "暂停"
	case Finished:
		return "完成"
	case SlotInUse:
		return fmt.Sprint("槽位", e.Slot.No)
	}
	percent, prefix := "?", ""
	if e.Percent.OK {
		percent = fmt.Sprint(e.Percent.V)
	}
	if e.Preparing {
		prefix = "准备中"
	}
	return prefix + "结束" + e.State + ":" + percent + job
}
