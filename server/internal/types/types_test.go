package types

import (
	"encoding/json"
	"testing"
	"time"
)

func TestIDMatchesJavaSerializer(t *testing.T) {
	for id, want := range map[ID]string{
		1: "1", -5: "-5",
		9007199254740991:  "9007199254740991",
		9007199254740992:  `"9007199254740992"`,
		-9007199254740992: `"-9007199254740992"`,
	} {
		got, _ := json.Marshal(id)
		if string(got) != want {
			t.Errorf("%d 输出为 %s，应为 %s", id, got, want)
		}
		var back ID
		if err := json.Unmarshal(got, &back); err != nil || back != id {
			t.Errorf("%s 读回为 %d %v", got, back, err)
		}
	}
	var id ID
	if json.Unmarshal([]byte(`"abc"`), &id) == nil {
		t.Error("非数字应当报错")
	}
}

func TestTimeStoresLocalAndPrintsUTC(t *testing.T) {
	previous := dbLocation
	defer SetDBLocation(previous)
	SetDBLocation(time.FixedZone("CST", 8*3600))
	want := time.Date(2026, 12, 25, 7, 9, 52, 90_000_000, time.UTC)
	// 驱动把钟面时间误当成 UTC 返回，或直接返回文本，结果必须相同
	for _, source := range []any{
		time.Date(2026, 12, 25, 15, 9, 52, 90_000_000, time.UTC), "2026-12-25 15:09:52.090", []byte("2026-12-25 15:09:52.09"),
	} {
		var got Time
		if err := got.Scan(source); err != nil || !got.Equal(want) {
			t.Errorf("%v 读取为 %v %v", source, got, err)
		}
	}
	if stored, _ := (Time{want}).Value(); stored != "2026-12-25 15:09:52.090" {
		t.Errorf("写入 %v", stored)
	}
	if text, _ := json.Marshal(Time{want}); string(text) != `"2026-12-25T07:09:52.090+00:00"` {
		t.Errorf("JSON %s", text)
	}
	for _, text := range []string{`1798182592090`, `"2026-12-25T07:09:52.090Z"`, `"2026-12-25T15:09:52.090+08:00"`, `"2026-12-25T07:09:52.090+0000"`} {
		var got Time
		if err := json.Unmarshal([]byte(text), &got); err != nil || !got.Equal(want) {
			t.Errorf("%s 读取为 %v %v", text, got.UTC(), err)
		}
	}
}
