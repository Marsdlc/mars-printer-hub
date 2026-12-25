package spool

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
)

type ConfigReader interface {
	Get(ctx context.Context, key string) (string, error)
}

// Scale 读取系统设置中的电子秤，不接受请求指定的地址或实体。
func Scale(settings ConfigReader, decrypt func(string) (string, error)) api.Handler {
	client := http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return func(_ http.ResponseWriter, r *http.Request) (any, error) {
		ctx := r.Context()
		var entity, base, key string
		for _, item := range []struct {
			key, message string
			dest         *string
		}{
			{"scale_entity_id", "Home Assistant 电子秤实体未配置", &entity},
			{"base_url", "Home Assistant 地址未配置", &base},
			{"api_key", "请在系统设置中填写 Home Assistant 令牌", &key},
		} {
			v, err := settings.Get(ctx, "home_assistant_"+item.key)
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(v) == "" || item.key == "api_key" && legacyKey(v) {
				return nil, api.Fail(api.CodeNotFound, item.message)
			}
			*item.dest = v
		}
		token, err := decrypt(key)
		if err != nil {
			return nil, api.Fail(api.CodeSystem, "读取 Home Assistant Key 失败")
		}
		failure := api.Fail(api.CodeSystem, "请求 Home Assistant 失败")
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/api/states/"+url.PathEscape(entity), nil)
		if err != nil {
			return nil, failure
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		res, err := client.Do(req)
		if err != nil {
			return nil, failure
		}
		defer res.Body.Close()
		if res.StatusCode < 200 || res.StatusCode >= 300 {
			return nil, api.Fail(api.CodeSystem, "获取 Home Assistant 实体状态失败")
		}
		var raw struct {
			EntityID   *string `json:"entity_id"`
			State      *string `json:"state"`
			Attributes struct {
				Unit *string `json:"unit_of_measurement"`
			} `json:"attributes"`
		}
		if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&raw); err != nil {
			return nil, failure
		}
		if raw.State != nil {
			if value, err := decimal.NewFromString(*raw.State); err == nil {
				*raw.State = value.StringFixed(2)
			}
		}
		return map[string]any{"entityId": raw.EntityID, "state": raw.State, "unit": raw.Attributes.Unit}, nil
	}
}

// 旧版十六进制密文需要用户重新填写令牌。
func legacyKey(v string) bool {
	if len(v)%32 != 0 {
		return false
	}
	_, err := hex.DecodeString(v)
	return err == nil
}
