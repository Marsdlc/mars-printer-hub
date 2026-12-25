// Package hms 把打印机的 HMS 错误码转换成中文说明。
package hms

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"

	"github.com/Marsdlc/mars-printer-hub/server/internal/bambu"
)

// 错误码表约 600 KB。打印机很少报错，全部加载会多占几 MB 内存，所以只在遇到新错误码时扫描一次。
//
//go:embed hms_zh_cn.json
var table string

// Error 是页面上显示的错误。
type Error struct {
	Code     string `json:"code"`
	Message  string `json:"message"`
	Severity string `json:"severity"`
	Module   string `json:"module"`
}

// entry 是一条说明及其适用机型，没有机型表示通用。
type entry struct {
	message string
	models  []string
}

var (
	mu    sync.Mutex
	known = map[string][]entry{}
)

// Resolve 转换错误码，没有说明的错误码会被忽略。
func Resolve(errors []*bambu.HMSError, model string) []Error {
	name := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(model), " ", ""))
	if m := bambu.FindModel(model); m != nil {
		name = m.Name
	}
	resolved := []Error{}
	for _, e := range errors {
		if e == nil || e.Attr.V <= 0 || e.Code.V <= 0 {
			continue
		}
		attr, code := e.Attr.V, e.Code.V
		text := fmt.Sprintf("%04X_%04X_%04X_%04X", attr>>16, attr&0xffff, code>>16, code&0xffff)
		message := pick(lookup(strings.ReplaceAll(text, "_", "")), name)
		if message == "" {
			continue
		}
		resolved = append(resolved, Error{"HMS_" + text, message, severity(code >> 16), module(attr >> 24 & 0xff)})
	}
	return resolved
}

// pick 依次选择：适用该机型的说明、通用说明、第一条说明。
func pick(entries []entry, model string) string {
	entries = slices.DeleteFunc(slices.Clone(entries), func(e entry) bool { return strings.TrimSpace(e.message) == "" })
	if len(entries) == 0 {
		return ""
	}
	matches := func(name string) bool { return strings.EqualFold(name, model) }
	if i := slices.IndexFunc(entries, func(e entry) bool { return model != "" && slices.ContainsFunc(e.models, matches) }); i >= 0 {
		return entries[i].message
	}
	if i := slices.IndexFunc(entries, func(e entry) bool { return len(e.models) == 0 }); i >= 0 {
		return entries[i].message
	}
	return entries[0].message
}

func lookup(code string) []entry {
	mu.Lock()
	defer mu.Unlock()
	entries, ok := known[code]
	if !ok {
		var err error
		if entries, err = scan(code); err != nil {
			slog.Error("读取 HMS 错误码表失败", "error", err)
		}
		known[code] = entries
	}
	return entries
}

// scan 在错误码表中查找。同一错误码的多条说明按文件中的顺序返回。
func scan(code string) ([]entry, error) {
	// 错误码在文件中只作为键出现，直接定位可以避免解析整个文件
	_, rest, found := strings.Cut(table, `"`+code+`"`)
	if !found {
		return nil, nil
	}
	decoder := json.NewDecoder(strings.NewReader(strings.TrimLeft(rest, ": \t\r\n")))
	if _, err := decoder.Token(); err != nil {
		return nil, err
	}
	var entries []entry
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		message, _ := token.(string)
		var models []string
		if err := decoder.Decode(&models); err != nil {
			return nil, err
		}
		entries = append(entries, entry{message, models})
	}
	return entries, nil
}

func severity(level int64) string {
	switch level {
	case 1:
		return "fatal"
	case 2:
		return "serious"
	case 3:
		return "common"
	case 4:
		return "info"
	}
	return "unknown"
}

func module(id int64) string {
	switch id {
	case 0x05:
		return "mainboard"
	case 0x0c:
		return "xcam"
	case 0x07:
		return "ams"
	case 0x08:
		return "toolhead"
	case 0x03:
		return "mc"
	}
	return "unknown"
}
