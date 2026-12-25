package hms

import (
	"reflect"
	"testing"

	"github.com/Marsdlc/mars-printer-hub/server/internal/bambu"
)

func TestResolve(t *testing.T) {
	report := func(attr, code int64) *bambu.HMSError {
		return &bambu.HMSError{Attr: bambu.Some(attr), Code: bambu.Some(code)}
	}
	heater := report(0x03000200, 0x00010001)
	general := Error{"HMS_0300_0200_0001_0001", "喷嘴温控异常，加热器可能短路。", "fatal", "mc"}
	h2d := general
	h2d.Message = "右挤出机喷嘴温控异常，加热器可能短路。"
	for model, want := range map[string]Error{"O1D": h2d, "h2d": h2d, "C12": general, "": general, "未知": general} {
		got := Resolve([]*bambu.HMSError{nil, heater, report(0x03000200, 0x0001ffff), report(0, 1), {}}, model)
		if !reflect.DeepEqual(got, []Error{want}) {
			t.Errorf("%q: %+v", model, got)
		}
	}
	if got := Resolve(nil, "C12"); got == nil || len(got) != 0 {
		t.Error("没有错误时应返回空列表", got)
	}
}
