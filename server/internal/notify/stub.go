// Package notify 临时占位，合并通知模块后删除本文件。
package notify

import (
	"fmt"

	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

type Message struct{ Text string }

func text(format string, args ...any) Message { return Message{fmt.Sprintf(format, args...)} }

func Paused(printerName string) Message   { return text("paused %s", printerName) }
func Finished(printerName string) Message { return text("finished %s", printerName) }
func SlotUnbound(printerName string, amsNo, slotNo int) Message {
	return text("unbound %s %d %d", printerName, amsNo, slotNo)
}
func SlotEmpty(printerName string, amsNo, slotNo int) Message {
	return text("empty %s %d %d", printerName, amsNo, slotNo)
}
func HumidityHigh(printerName string, amsNo int) Message {
	return text("humidity %s %d", printerName, amsNo)
}
func FilamentNotBound(printerName string, amsRef int) Message {
	return text("not bound %s %d", printerName, amsRef)
}
func FilamentNotFound(printerName string, spoolID types.ID) Message {
	return text("not found %s %d", printerName, spoolID)
}
func FilamentMismatch(printerName string, amsRef int, taskType string, spoolType *string, spoolName string) Message {
	return text("mismatch %s %d %s %s", printerName, amsRef, taskType, spoolName)
}
func FilamentInsufficient(printerName string, amsRef int, spoolName string, required, available float64) Message {
	return text("insufficient %s %d %s %v %v", printerName, amsRef, spoolName, required, available)
}
func Reconnected(succeeded, failed int) Message { return text("reconnected %d %d", succeeded, failed) }
