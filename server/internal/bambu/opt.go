package bambu

import (
	"encoding/json"
	"encoding/json/jsontext"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

// Opt 是可能缺失的字段。打印机的增量消息里，“没有这个字段”表示沿用旧值，与“值是 0”不同。
type Opt[T comparable] struct {
	V  T
	OK bool
}

// Some 创建有值的字段。
func Some[T comparable](value T) Opt[T] { return Opt[T]{value, true} }

// or 用新值覆盖旧值，新值缺失时保留旧值。
func (o Opt[T]) or(update Opt[T]) Opt[T] {
	if update.OK {
		return update
	}
	return o
}

// Is 判断字段存在并且等于 value。
func (o Opt[T]) Is(value T) bool { return o.OK && o.V == value }

func (o Opt[T]) MarshalJSON() ([]byte, error) {
	if !o.OK {
		return []byte("null"), nil
	}
	return json.Marshal(o.V)
}

// UnmarshalJSONFrom 兼容不同固件的写法：数字可能写成文本，文本也可能写成数字。
// 规则与 Java 版使用的 Jackson 相同，空文本的数字视为缺失，无法识别时整条消息作废。
func (o *Opt[T]) UnmarshalJSONFrom(decoder *jsontext.Decoder) error {
	token, err := decoder.ReadToken()
	if err != nil {
		return err
	}
	*o = Opt[T]{}
	kind := token.Kind()
	if kind == 'n' {
		return nil
	}
	text := token.String()
	invalid := fmt.Errorf("字段类型不符，应为 %T", o.V)
	if kind == '{' || kind == '[' {
		return invalid
	}
	if target, ok := any(&o.V).(*string); ok {
		if kind == '0' && strings.ContainsAny(text, ".eE") {
			// 与 Java 的 double 转文本一致：至少保留一位小数
			number, _ := strconv.ParseFloat(text, 64)
			text = strconv.FormatFloat(number, 'f', -1, 64)
			if !strings.Contains(text, ".") {
				text += ".0"
			}
		}
		*target, o.OK = text, true
		return nil
	}
	if kind == '"' {
		if text = strings.TrimSpace(text); text == "" || text == "null" {
			return nil
		}
	}
	switch target := any(&o.V).(type) {
	case *bool:
		switch {
		case kind == '0' && !strings.ContainsAny(text, ".eE"):
			*target = strings.Trim(text, "-0") != ""
		case text == "true" || text == "True" || text == "TRUE":
			*target = true
		case text == "false" || text == "False" || text == "FALSE":
		default:
			return invalid
		}
	case *float64:
		if kind == 't' || kind == 'f' {
			return invalid
		}
		if *target, err = strconv.ParseFloat(text, 64); err != nil || math.IsInf(*target, 0) || math.IsNaN(*target) {
			return invalid
		}
	case *int:
		number, ok := integer(kind, text)
		if !ok || number != int64(int32(number)) {
			return invalid
		}
		*target = int(number)
	case *int64:
		number, ok := integer(kind, text)
		if !ok {
			return invalid
		}
		*target = number
	case *types.ID:
		number, ok := integer(kind, text)
		if !ok {
			return invalid
		}
		*target = types.ID(number)
	default:
		return invalid
	}
	o.OK = true
	return nil
}

// integer 接受整数、写成文本的整数，以及带小数的数字（舍去小数部分）。
func integer(kind jsontext.Kind, text string) (int64, bool) {
	if kind == 't' || kind == 'f' {
		return 0, false
	}
	if number, err := strconv.ParseInt(text, 10, 64); err == nil {
		return number, true
	}
	number, err := strconv.ParseFloat(text, 64)
	if kind == '"' || err != nil || math.Abs(number) >= 1<<63 {
		return 0, false
	}
	return int64(number), true
}

// Raw 保存不需要解析的 JSON 原文，空文本表示缺失。
type Raw string

func (r Raw) MarshalJSON() ([]byte, error) {
	if r == "" {
		return []byte("null"), nil
	}
	return []byte(r), nil
}

func (r *Raw) UnmarshalJSONFrom(decoder *jsontext.Decoder) error {
	value, err := decoder.ReadValue()
	if err != nil {
		return err
	}
	*r = ""
	if value.Kind() != 'n' {
		if err := value.Compact(); err != nil {
			return err
		}
		*r = Raw(value)
	}
	return nil
}

func (r Raw) or(update Raw) Raw {
	if update != "" {
		return update
	}
	return r
}
