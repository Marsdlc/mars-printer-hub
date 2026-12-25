package api

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

// SpringPathID 对应由 Java 全局异常处理器返回系统错误的路径参数。
func SpringPathID(r *http.Request, name string) (types.ID, error) {
	id, err := PathID(r, name)
	if err != nil {
		return 0, errSystem
	}
	return id, nil
}

// Form 用于默认校验消息的分页查询 DTO。打印机接口的自定义提示由 QueryPage 处理。
type Form struct {
	url.Values
	Err error
}

// Number 解析可选的 Long 或 Integer，保留第一个转换错误。
func (f *Form) Number(key string, bits int) *int64 {
	text := strings.TrimSpace(f.Get(key))
	if text == "" {
		return nil
	}
	v, err := strconv.ParseInt(text, 10, bits)
	if err != nil && f.Err == nil {
		kind := "Integer"
		if bits == 64 {
			kind = "Long"
		}
		f.Err = Fail(CodeParams, fmt.Sprintf("Failed to convert property value of type 'java.lang.String' to required type 'java.lang.%s' for property '%s'; For input string: \"%s\"", kind, key, text))
	}
	return &v
}

func (f *Form) Paging() Paging {
	p := Paging{1, 10}
	for _, k := range []string{"current", "size"} {
		v := f.Number(k, 64)
		if v == nil {
			if f.Has(k) && f.Err == nil {
				f.Err = Fail(CodeParams, "不能为null")
			}
			continue
		}
		if k == "current" {
			p.Current = *v
		} else {
			p.Size = *v
		}
	}
	f.Err = Check(f.Err, when(p.Current < 1 || p.Size < 1, "最小不能小于1"), when(p.Size > 100, "最大不能超过100"))
	return p
}

// Sort 只允许按映射表内的列排序。
func (f *Form) Sort(columns map[string]string, fallback string) string {
	k := f.Get("sortField")
	if strings.TrimSpace(k) == "" {
		return fallback
	}
	col, ok := columns[k]
	if !ok {
		return "id"
	}
	if strings.EqualFold(f.Get("sortOrder"), "asc") {
		return col + " ASC, id"
	}
	return col + " DESC, id"
}
