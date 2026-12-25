package settings

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/shopspring/decimal"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/config"
	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

// UserConfig 是 user_config 中保存的个人偏好和打印成本参数。
type UserConfig struct {
	PowerWatt                *types.Decimal `json:"powerWatt"`
	ElectricityPricePerKwh   *types.Decimal `json:"electricityPricePerKwh"`
	DepreciationPerHour      *types.Decimal `json:"depreciationPerHour"`
	LaborCostPerHour         *types.Decimal `json:"laborCostPerHour"`
	PageSize                 *types.ID      `json:"pageSize"`
	SpoolDefaultStatus       *string        `json:"spoolDefaultStatus"`
	SpoolRecordDefaultStatus *string        `json:"spoolRecordDefaultStatus"`
	OrderDefaultStatus       *string        `json:"orderDefaultStatus"`
	DesktopTheme             *string        `json:"desktopTheme"`
	MobileTheme              *string        `json:"mobileTheme"`
	Font                     *string        `json:"font"`
	DesktopLayout            *string        `json:"desktopLayout"`
	WebBackgroundURL         *string        `json:"webBackgroundUrl"`
	MobileBackgroundURL      *string        `json:"mobileBackgroundUrl"`
	CornerStyle              *string        `json:"cornerStyle"`
}

// Decimal 输出普通十进制文本，限制科学计数法展开时的内存开销。
func (c *UserConfig) checkAmounts() error {
	const maxExponent = 2 << 20
	for _, d := range []*types.Decimal{c.PowerWatt, c.ElectricityPricePerKwh, c.DepreciationPerHour, c.LaborCostPerHour} {
		if d != nil && (d.Exponent() > maxExponent || d.Exponent() < -maxExponent) {
			return api.Fail(api.CodeParams, "配置序列化失败")
		}
	}
	return nil
}

func (c *UserConfig) Validate() error {
	if c.PageSize != nil {
		if *c.PageSize < 1 {
			return api.Fail(api.CodeParams, "分页大小最小为1")
		}
		if *c.PageSize > 100 {
			return api.Fail(api.CodeParams, "分页大小最大为100")
		}
	}
	return c.checkAmounts()
}

// 补齐旧版本缺失的字段，保留显式填写的零值。
func (c *UserConfig) defaults() bool {
	changed := false
	amount := func(field **types.Decimal, n int64, exp int32) {
		if *field == nil {
			*field = &types.Decimal{Decimal: decimal.New(n, exp)}
			changed = true
		}
	}
	amount(&c.PowerWatt, 300, 0)
	amount(&c.ElectricityPricePerKwh, 5, -1)
	amount(&c.DepreciationPerHour, 0, 0)
	amount(&c.LaborCostPerHour, 0, 0)
	if c.PageSize == nil {
		c.PageSize = new(types.ID(10))
		changed = true
	}
	fallback := func(field **string, value string) {
		if *field == nil || (value != "" && api.Blank(*field)) {
			*field = &value
			changed = true
		}
	}
	fallback(&c.SpoolDefaultStatus, "1")
	fallback(&c.SpoolRecordDefaultStatus, "all")
	fallback(&c.OrderDefaultStatus, "1")
	fallback(&c.DesktopTheme, "system")
	fallback(&c.MobileTheme, "system")
	fallback(&c.Font, "system")
	fallback(&c.DesktopLayout, "centered")
	fallback(&c.WebBackgroundURL, "")
	fallback(&c.MobileBackgroundURL, "")
	fallback(&c.CornerStyle, "rounded")
	return changed
}

// UserConfig 按所属用户读取配置。初始化和修复不能覆盖同时提交的新配置。
func (s *Store) UserConfig(ctx context.Context, userID types.ID) (UserConfig, error) {
	var c UserConfig
	var raw string
	err := s.db.GetContext(ctx, &raw, "SELECT config_json FROM user_config WHERE user_id = ?", userID)
	missing := errors.Is(err, sql.ErrNoRows)
	if err != nil && !missing {
		return c, err
	}
	if json.Unmarshal([]byte(raw), &c) != nil {
		c = UserConfig{}
	}
	if err := c.checkAmounts(); err != nil {
		return c, err
	}
	if !c.defaults() {
		return c, nil
	}
	data, err := json.Marshal(c)
	if err != nil {
		return c, err
	}
	if missing {
		_, err = s.db.ExecContext(ctx, "INSERT INTO user_config (user_id, config_json) VALUES (?, ?)", userID, string(data))
		if database.IsDuplicate(err) {
			err = nil
		}
	} else {
		query := "UPDATE user_config SET config_json = ?, update_time = ? WHERE user_id = ? AND config_json = ?"
		if s.db.Type == config.MySQL {
			// MySQL 比较 JSON 列和字符串时不会自动把参数解析成 JSON 对象。
			query = "UPDATE user_config SET config_json = ?, update_time = ? WHERE user_id = ? AND config_json = CAST(? AS JSON)"
		}
		_, err = s.db.ExecContext(ctx, query, string(data), types.Now(), userID, raw)
	}
	return c, err
}

func (s *Store) registerUser(router *api.Router) {
	router.Handle("GET /api/user/config/current", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return s.UserConfig(r.Context(), api.UserID(r.Context()))
	})
	router.Handle("PUT /api/user/config/current", func(w http.ResponseWriter, r *http.Request) (any, error) {
		body, err := api.BindRequired[UserConfig](w, r)
		if err != nil {
			return nil, err
		}
		data, err := json.Marshal(body)
		if err != nil {
			return nil, api.Fail(api.CodeParams, "配置序列化失败")
		}
		query := "INSERT INTO user_config (user_id, config_json) VALUES (?, ?) ON CONFLICT (user_id) DO UPDATE SET config_json = excluded.config_json, update_time = ?"
		if s.db.Type == config.MySQL {
			query = "INSERT INTO user_config (user_id, config_json) VALUES (?, ?) ON DUPLICATE KEY UPDATE config_json = VALUES(config_json), update_time = ?"
		}
		_, err = s.db.ExecContext(r.Context(), query, api.UserID(r.Context()), string(data), types.Now())
		return true, err
	})
}
