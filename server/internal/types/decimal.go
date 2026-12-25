package types

import (
	"errors"
	"strconv"

	"github.com/shopspring/decimal"
)

// Decimal 是精确的小数，用于金额和重量，对应 Java 的 BigDecimal。JSON 输出为数字。
// 舍入使用 Round，规则是四舍五入（HALF_UP）。可以为空的字段使用 *Decimal。
type Decimal struct{ decimal.Decimal }

func (d Decimal) MarshalJSON() ([]byte, error) { return []byte(d.String()), nil }

// maxExponent 限制科学计数法，避免 1e999999999 这样的输入展开后占满内存。
const maxExponent = 64

func (d *Decimal) UnmarshalJSON(data []byte) error {
	var value decimal.Decimal
	if err := value.UnmarshalJSON(data); err != nil {
		return err
	}
	if value.Exponent() > maxExponent || value.Exponent() < -maxExponent {
		return errors.New("数字超出范围")
	}
	d.Decimal = value
	return nil
}

// Scan 从数据库读取。MySQL 的 FLOAT 列会以 float32 返回，要按 float32 的最短写法转换，
// 否则 123.45 会变成 123.44999694824219。
func (d *Decimal) Scan(source any) error {
	if value, ok := source.(float32); ok {
		source = strconv.FormatFloat(float64(value), 'f', -1, 32)
	}
	return d.Decimal.Scan(source)
}
