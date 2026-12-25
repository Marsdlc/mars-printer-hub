// Package types 是数据库和 JSON 共用的字段类型，读写格式与 Java 版一致。
package types

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const maxSafeInteger = 1<<53 - 1

// ID 对应 Java 的 Long。超出 JavaScript 安全整数范围时输出为字符串，读取时两种写法都接受。
type ID int64

func (id ID) MarshalJSON() ([]byte, error) {
	text := strconv.FormatInt(int64(id), 10)
	if id > maxSafeInteger || id < -maxSafeInteger {
		return []byte(`"` + text + `"`), nil
	}
	return []byte(text), nil
}

func (id *ID) UnmarshalJSON(data []byte) error {
	text := strings.Trim(string(data), `"`)
	if text == "null" {
		return nil
	}
	value, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return fmt.Errorf("不是有效的 ID：%w", err)
	}
	*id = ID(value)
	return nil
}

const (
	dbTimeLayout   = "2006-01-02 15:04:05.000"
	jsonTimeLayout = "2006-01-02T15:04:05.000+00:00"
)

// dbLocation 是数据库中时间文本所用的时区，默认是系统时区。
var dbLocation = time.Local

// SetDBLocation 设置数据库时间的时区，只能在启动时调用。
func SetDBLocation(location *time.Location) { dbLocation = location }

// Time 是精确到毫秒的时间。数据库里存本地时间，JSON 里输出 UTC。
// 可以为空的字段使用 *Time。
type Time struct{ time.Time }

// Now 返回当前时间。
func Now() Time { return Time{time.Now().Truncate(time.Millisecond)} }

// Value 写入数据库。固定三位毫秒，SQLite 才能按文本比较大小。
func (t Time) Value() (driver.Value, error) {
	return t.In(dbLocation).Format(dbTimeLayout), nil
}

// Scan 从数据库读取。SQLite 驱动会把 DATETIME 列解析成 UTC 时间，这里只取钟面值，按数据库时区重新解释。
func (t *Time) Scan(source any) error {
	switch value := source.(type) {
	case time.Time:
		t.Time = time.Date(value.Year(), value.Month(), value.Day(), value.Hour(), value.Minute(), value.Second(), value.Nanosecond(), dbLocation)
		return nil
	case string:
		return t.parse(value)
	case []byte:
		return t.parse(string(value))
	default:
		return fmt.Errorf("无法读取时间：%T", source)
	}
}

func (t *Time) parse(text string) error {
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02T15:04:05", "2006-01-02"} {
		// 解析时允许秒后面带小数
		if parsed, err := time.ParseInLocation(layout, text, dbLocation); err == nil {
			t.Time = parsed
			return nil
		}
	}
	return fmt.Errorf("无法识别的时间：%q", text)
}

func (t Time) MarshalJSON() ([]byte, error) {
	return json.Marshal(t.UTC().Format(jsonTimeLayout))
}

// UnmarshalJSON 接受 Jackson 默认支持的写法：毫秒时间戳和 ISO 8601。没有时区的时间按 UTC 处理。
func (t *Time) UnmarshalJSON(data []byte) error {
	text := strings.Trim(string(data), `"`)
	if text == "null" {
		return nil
	}
	if millis, err := strconv.ParseInt(text, 10, 64); err == nil {
		t.Time = time.UnixMilli(millis)
		return nil
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05Z0700", "2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02"} {
		if parsed, err := time.Parse(layout, text); err == nil {
			t.Time = parsed
			return nil
		}
	}
	return fmt.Errorf("无法识别的时间：%q", text)
}
