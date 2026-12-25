package settings

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
)

// DeviceFlag 是一项设备开关。
type DeviceFlag string

const (
	AutoSnapshot                DeviceFlag = "AUTO_SNAPSHOT"
	AutoReplenishSplitDeduction DeviceFlag = "AUTO_REPLENISH_SPLIT_DEDUCTION"
	AMSSlotAutoUnbind           DeviceFlag = "AMS_SLOT_AUTO_UNBIND"
	P1SAutoOffLight             DeviceFlag = "P1S_AUTO_OFF_LIGHT"
	MQTTAutoReconnect           DeviceFlag = "MQTT_AUTO_RECONNECT"
)

type flagItem struct {
	Key     DeviceFlag `json:"key"`
	Name    string     `json:"name"`
	Enabled *bool      `json:"enabled"`
}

const (
	deviceFlagsKey  = "device_settings"
	remoteConfigKey = "remote_config_urls"
)

// deviceFlags 返回所有设备开关，没有保存过的使用默认值。
func (s *Store) deviceFlags(ctx context.Context) ([]flagItem, error) {
	enabled, disabled := true, false
	flags := []flagItem{
		{AutoSnapshot, "自动保存快照", &enabled},
		{AutoReplenishSplitDeduction, "自动续料拆分扣重", &disabled},
		{AMSSlotAutoUnbind, "AMS 槽位自动解绑", &disabled},
		{P1SAutoOffLight, "P1S 开始打印时自动关灯", &disabled},
		{MQTTAutoReconnect, "MQTT 自动重连", &enabled},
	}
	saved, err := loadMap[*bool](ctx, s, deviceFlagsKey)
	for i, flag := range flags {
		if value, exists := saved[string(flag.Key)]; exists {
			flags[i].Enabled = value
		}
	}
	return flags, err
}

// Enabled 返回设备开关是否打开。
func (s *Store) Enabled(ctx context.Context, key DeviceFlag) (bool, error) {
	flags, err := s.deviceFlags(ctx)
	for _, flag := range flags {
		if flag.Key == key {
			return flag.Enabled != nil && *flag.Enabled, err
		}
	}
	return false, err
}

// loadMap 读取保存为 JSON 对象的配置。内容损坏时按没有配置处理。
func loadMap[V any](ctx context.Context, s *Store, key string) (map[string]V, error) {
	values := map[string]V{}
	text, err := s.Get(ctx, key)
	if err != nil || text == "" {
		return values, err
	}
	if err := json.Unmarshal([]byte(text), &values); err != nil || values == nil {
		slog.Warn("配置内容无法解析，按默认值处理", "key", key)
		return map[string]V{}, nil
	}
	return values, nil
}

func (s *Store) saveJSON(ctx context.Context, key string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return s.Set(ctx, key, string(data))
}

func (s *Store) registerDevice(router *api.Router, admin AdminChecker) {
	router.Handle("GET /api/device/device", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return s.deviceFlags(r.Context())
	})
	router.Handle("PUT /api/device/device", func(w http.ResponseWriter, r *http.Request) (any, error) {
		changes, err := api.Bind[map[string]*bool](w, r)
		if err != nil {
			return nil, err
		}
		if err := admin.RequireAdmin(r.Context()); err != nil {
			return nil, err
		}
		flags, err := s.deviceFlags(r.Context())
		if err != nil {
			return nil, err
		}
		saved := map[DeviceFlag]*bool{}
		for _, flag := range flags {
			saved[flag.Key] = flag.Enabled
			if value, exists := changes[string(flag.Key)]; exists {
				saved[flag.Key] = value
			}
		}
		return true, s.saveJSON(r.Context(), deviceFlagsKey, saved)
	})
	router.Handle("GET /api/device/remote-config", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return loadMap[*string](r.Context(), s, remoteConfigKey)
	})
	router.Handle("PUT /api/device/remote-config", func(w http.ResponseWriter, r *http.Request) (any, error) {
		changes, err := api.Bind[map[string]*string](w, r)
		if err != nil {
			return nil, err
		}
		if err := admin.RequireAdmin(r.Context()); err != nil {
			return nil, err
		}
		urls, err := loadMap[*string](r.Context(), s, remoteConfigKey)
		if err != nil {
			return nil, err
		}
		for key, value := range changes {
			urls[key] = value
		}
		return true, s.saveJSON(r.Context(), remoteConfigKey, urls)
	})
}
