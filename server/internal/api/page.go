package api

import (
	"net/http"
	"strconv"
)

// Paging 是分页参数。
type Paging struct{ Current, Size int64 }

// Offset 返回跳过的行数。
func (p Paging) Offset() int64 { return (p.Current - 1) * p.Size }

// QueryPage 读取分页参数 current 和 size，默认第 1 页、每页 10 条，每页最多 100 条。
func QueryPage(r *http.Request) (Paging, error) {
	paging := Paging{1, 10}
	query := r.URL.Query()
	for name, target := range map[string]*int64{"current": &paging.Current, "size": &paging.Size} {
		if !query.Has(name) {
			continue
		}
		value, err := strconv.ParseInt(query.Get(name), 10, 64)
		if err != nil {
			return paging, errFormat
		}
		*target = value
	}
	return paging, Check(
		when(paging.Current < 1, "当前页数最小为1"),
		when(paging.Size < 1, "每页大小最小为1"),
		when(paging.Size > 100, "每页大小最大为100"),
	)
}

// Page 是分页结果，字段与 MyBatis-Plus 的 Page 相同。
type Page[T any] struct {
	Records []T   `json:"records"`
	Total   int64 `json:"total"`
	Size    int64 `json:"size"`
	Current int64 `json:"current"`
	Pages   int64 `json:"pages"`
}

// NewPage 创建分页结果，records 不能为 nil。
func NewPage[T any](paging Paging, total int64, records []T) Page[T] {
	return Page[T]{records, total, paging.Size, paging.Current, (total + paging.Size - 1) / paging.Size}
}
