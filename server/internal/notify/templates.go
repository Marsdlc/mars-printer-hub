// Package notify 管理通知渠道配置、模板开关和异步通知发送。
package notify

import (
	"fmt"
	"strconv"
	"time"

	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

// Template 是通知模板标识，取值与 Java 版 NotificationTemplateType 相同。
type Template string

const (
	TemplatePrintPaused                Template = "PRINT_PAUSED"
	TemplatePrintFinished              Template = "PRINT_FINISHED"
	TemplateAMSSlotUnbind              Template = "AMS_SLOT_UNBIND"
	TemplateAMSSlotEmpty               Template = "AMS_SLOT_EMPTY"
	TemplateAMSHumidityHigh            Template = "AMS_HUMIDITY_HIGH"
	TemplateFilamentNotBound           Template = "FILAMENT_NOT_BOUND"
	TemplateFilamentNotFound           Template = "FILAMENT_NOT_FOUND"
	TemplateFilamentTypeMismatch       Template = "FILAMENT_TYPE_MISMATCH"
	TemplateFilamentWeightInsufficient Template = "FILAMENT_WEIGHT_INSUFFICIENT"
	TemplateMQTTReconnect              Template = "MQTT_RECONNECT"
)

type templateSpec struct {
	key  Template
	name string
}

var allTemplates = []templateSpec{
	{TemplatePrintPaused, "打印暂停"},
	{TemplatePrintFinished, "打印完成"},
	{TemplateAMSSlotUnbind, "槽位自动解绑"},
	{TemplateAMSSlotEmpty, "槽位为空"},
	{TemplateAMSHumidityHigh, "湿度过高"},
	{TemplateFilamentNotBound, "未绑定耗材"},
	{TemplateFilamentNotFound, "耗材未找到"},
	{TemplateFilamentTypeMismatch, "耗材类型不匹配"},
	{TemplateFilamentWeightInsufficient, "耗材重量不足"},
	{TemplateMQTTReconnect, "MQTT 重连"},
}

// 通知优先级，与 Java 版 PrinterNotificationTemplate.Priority 一致。
const (
	PriorityLow    = 1
	PriorityMedium = 2
	PriorityHigh   = 3
)

// Message 是一条待发送的通知。
type Message struct {
	Template   Template
	Type       string
	Title      string
	Content    string
	Priority   int
	Source     string
	CreateTime time.Time
}

const defaultSource = "Mars Printer Hub"

func newTemplateMessage(template Template, kind, title, content string, priority int) Message {
	return Message{
		Template:   template,
		Type:       kind,
		Title:      title,
		Content:    content,
		Priority:   priority,
		Source:     defaultSource,
		CreateTime: time.Now(),
	}
}

// Paused 构造打印暂停通知。
func Paused(printerName string) Message {
	content := fmt.Sprintf("打印机：%s\n\n打印任务已暂停，请及时检查设备状态或继续打印。\n", printerName)
	return newTemplateMessage(TemplatePrintPaused, "warning", "⏸️ 打印暂停", content, PriorityMedium)
}

// Finished 构造打印完成通知。
func Finished(printerName string) Message {
	content := fmt.Sprintf("打印机：%s\n\n打印任务已完成，请及时取件并检查打印结果。\n", printerName)
	return newTemplateMessage(TemplatePrintFinished, "info", "✅ 打印完成", content, PriorityLow)
}

// SlotUnbound 构造 AMS 槽位自动解绑通知。
func SlotUnbound(printerName string, amsNo, slotNo int) Message {
	content := fmt.Sprintf("打印机：%s\nAMS：%s\n槽位序号： %d\n\n请检查 AMS 槽位，及时进行新耗材绑定！\n",
		printerName, amsName(amsNo), slotNo+1)
	return newTemplateMessage(TemplateAMSSlotUnbind, "warning", "⚠️ 槽位解绑", content, PriorityMedium)
}

// SlotEmpty 构造 AMS 槽位为空通知。
func SlotEmpty(printerName string, amsNo, slotNo int) Message {
	content := fmt.Sprintf("打印机：%s\nAMS：%s\n槽位序号： %d\n\n请检查 AMS 槽位，及时进行新耗材绑定！\n",
		printerName, amsName(amsNo), slotNo+1)
	return newTemplateMessage(TemplateAMSSlotEmpty, "warning", "⚠️ 槽位为空", content, PriorityMedium)
}

// HumidityHigh 构造 AMS 湿度过高通知。
func HumidityHigh(printerName string, amsNo int) Message {
	amsNoStr := "未知"
	if amsNo >= 0 && amsNo < 6 {
		amsNoStr = string(rune('A' + amsNo))
	}
	content := fmt.Sprintf("打印机：%s\nAMS编号：%s\n\n请检查 AMS 内部湿度，必要时更换干燥剂！\n", printerName, amsNoStr)
	return newTemplateMessage(TemplateAMSHumidityHigh, "warning", "⚠️ 湿度过高", content, PriorityMedium)
}

// FilamentNotBound 构造未绑定耗材通知。
func FilamentNotBound(printerName string, amsRef int) Message {
	content := fmt.Sprintf("打印机：%s\nAMS：%s\n槽位序号：%d\n\n请检查并绑定正确的耗材！\n",
		printerName, amsName(activeAMSNo(amsRef)), activeAMSSlotNo(amsRef)+1)
	return newTemplateMessage(TemplateFilamentNotBound, "warning", "📦 未绑定耗材", content, PriorityMedium)
}

// FilamentNotFound 构造耗材未找到通知。
func FilamentNotFound(printerName string, spoolID types.ID) Message {
	content := fmt.Sprintf("打印机：%s\n耗材id：%d\n\n请检查并绑定正确的耗材！\n", printerName, spoolID)
	return newTemplateMessage(TemplateFilamentNotFound, "warning", "📦 耗材未找到", content, PriorityMedium)
}

// FilamentMismatch 构造耗材类型不匹配通知。
func FilamentMismatch(printerName string, amsRef int, taskType string, spoolType *string, spoolName string) Message {
	actualType := "null"
	if spoolType != nil {
		actualType = *spoolType
	}
	content := fmt.Sprintf("打印机：%s\nAMS：%s\n槽位序号：%d\n\n任务需要：%s\n实际绑定：%s\n耗材名称：%s\n\n请检查并更换正确的耗材类型！\n",
		printerName, amsName(activeAMSNo(amsRef)), activeAMSSlotNo(amsRef)+1, taskType, actualType, spoolName)
	return newTemplateMessage(TemplateFilamentTypeMismatch, "warning", "⚠️ 耗材类型不匹配", content, PriorityMedium)
}

// FilamentInsufficient 构造耗材重量不足通知。
func FilamentInsufficient(printerName string, amsRef int, spoolName string, required, available float64) Message {
	shortfall := required - available
	content := fmt.Sprintf("打印机：%s\nAMS：%s\n槽位序号：%d\n耗材名称：%s\n\n需要重量：%.2fg\n可用重量：%.2fg\n缺少重量：%.2fg\n\n请及时补充或更换耗材！\n",
		printerName, amsName(activeAMSNo(amsRef)), activeAMSSlotNo(amsRef)+1, spoolName, required, available, shortfall)
	return newTemplateMessage(TemplateFilamentWeightInsufficient, "warning", "📦 耗材重量不足", content, PriorityMedium)
}

// Reconnected 构造 MQTT 重连结果通知。两个计数都为 0 时返回空消息，Notify 会忽略。
func Reconnected(succeeded, failed int) Message {
	if succeeded == 0 && failed == 0 {
		return Message{Template: TemplateMQTTReconnect}
	}
	var title, content string
	switch {
	case failed == 0:
		title = "✅ MQTT 重连成功"
		content = fmt.Sprintf("成功重连 %d 台设备\n\n所有断开的设备已恢复连接。\n", succeeded)
	case succeeded == 0:
		title = "❌ MQTT 重连失败"
		content = fmt.Sprintf("%d 台设备重连失败\n\n请检查网络连接或设备状态。\n", failed)
	default:
		title = "⚠️ MQTT 重连部分成功"
		content = fmt.Sprintf("成功重连：%d 台设备\n重连失败：%d 台设备\n\n请检查失败设备的状态。\n", succeeded, failed)
	}
	return newTemplateMessage(TemplateMQTTReconnect, "info", title, content, PriorityLow)
}

const (
	trayExternal = 254
	trayNone     = 255
)

func activeAMSNo(trayNow int) int {
	if trayNow == trayNone || trayNow == trayExternal {
		return trayNow
	}
	return trayNow >> 2
}

func activeAMSSlotNo(trayNow int) int {
	if trayNow == trayNone || trayNow == trayExternal {
		return trayNow
	}
	return trayNow & 0x3
}

func amsName(no int) string {
	switch {
	case no == trayExternal:
		return "外挂料盘"
	case no == trayNone:
		return "外挂料盘"
	case no >= 0 && no <= 3:
		return "AMS " + string(rune('A'+no))
	case no >= 128 && no <= 136:
		return "HT " + string(rune('A'+no-128))
	}
	return "AMS " + strconv.Itoa(no)
}
