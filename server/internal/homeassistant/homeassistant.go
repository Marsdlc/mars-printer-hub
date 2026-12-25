// Package homeassistant 管理 Home Assistant 配置并读取实体状态。
package homeassistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/printer"
	"github.com/Marsdlc/mars-printer-hub/server/internal/secret"
	"github.com/Marsdlc/mars-printer-hub/server/internal/settings"
)

const (
	keyBaseURL       = "home_assistant_base_url"
	keyAPIKey        = "home_assistant_api_key"
	keyScaleEntityID = "home_assistant_scale_entity_id"

	connectTimeout   = 5 * time.Second
	responseTimeout  = 10 * time.Second
	maxResponseBytes = 2 << 20
)

var legacyHexPattern = regexp.MustCompile(`^[0-9a-fA-F]+$`)

// State 是 Home Assistant 实体的状态，字段与 Java 版 HomeAssistantEntityStateVO 一致。
type State struct {
	EntityID string  `json:"entityId"`
	State    string  `json:"state"`
	Unit     *string `json:"unit"`
}

// ConfigView 是返回给前端的配置状态，令牌已脱敏。
type ConfigView struct {
	BaseURL       *string `json:"baseUrl"`
	APIKey        *string `json:"apiKey"`
	ScaleEntityID *string `json:"scaleEntityId"`
}

// AdminChecker 要求当前用户是管理员。
type AdminChecker interface {
	RequireAdmin(ctx context.Context) error
}

// Service 提供 Home Assistant 配置管理与实体查询。
type Service struct {
	settings *settings.Store
	box      *secret.Box
	printers *printer.Store
	client   *http.Client
}

// NewService 创建 Home Assistant 服务。
func NewService(store *settings.Store, box *secret.Box, printers *printer.Store) *Service {
	transport := &http.Transport{
		DialContext: (&net.Dialer{Timeout: connectTimeout}).DialContext,
	}
	return &Service{
		settings: store,
		box:      box,
		printers: printers,
		client: &http.Client{Transport: transport, Timeout: responseTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}
}

type configSaveRequest struct {
	BaseURL       *string `json:"baseUrl"`
	APIKey        *string `json:"apiKey"`
	ScaleEntityID *string `json:"scaleEntityId"`
}

func (d *configSaveRequest) Validate() error {
	return api.NotBlank(d.BaseURL, "Home Assistant 地址不能为空")
}

// Register 注册 Home Assistant 配置、实体调试和打印机功率接口。
func (s *Service) Register(router *api.Router, admin AdminChecker) {
	router.Handle("GET /api/sys/config/home-assistant", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		if err := admin.RequireAdmin(r.Context()); err != nil {
			return nil, err
		}
		return s.configInfo(r.Context())
	})
	router.Handle("PUT /api/sys/config/home-assistant", func(w http.ResponseWriter, r *http.Request) (any, error) {
		body, err := api.Bind[configSaveRequest](w, r)
		if err != nil {
			return nil, err
		}
		if err := admin.RequireAdmin(r.Context()); err != nil {
			return nil, err
		}
		return true, s.saveConfig(r.Context(), body)
	})
	router.Handle("GET /api/device/home-assistant/entity", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		if !r.URL.Query().Has("entityId") {
			return nil, api.StatusError(http.StatusBadRequest)
		}
		entityID := r.URL.Query().Get("entityId")
		if strings.TrimSpace(entityID) == "" {
			return nil, api.Fail(api.CodeParams, "实体 ID 不能为空")
		}
		return s.Entity(r.Context(), entityID)
	})
	router.Handle("GET /api/device/power/printer", s.printerPower)
}

func (s *Service) printerPower(_ http.ResponseWriter, r *http.Request) (any, error) {
	printerID, err := api.QueryID(r, "printerId")
	if err != nil {
		return nil, err
	}
	p, err := s.printers.Owned(r.Context(), printerID)
	var denied *api.Error
	if errors.As(err, &denied) {
		return nil, api.Fail(api.CodeNotFound, "打印机不存在")
	}
	if err != nil {
		return nil, err
	}
	if api.Blank(p.PowerEntityID) {
		return nil, nil
	}
	state, err := s.Entity(r.Context(), *p.PowerEntityID)
	if err != nil {
		slog.Warn("获取打印机功率信息失败", "printerId", p.ID)
		return nil, nil
	}
	return state, nil
}

func (s *Service) saveConfig(ctx context.Context, req configSaveRequest) error {
	baseURL := strings.TrimRight(strings.TrimSpace(*req.BaseURL), "/")
	if err := s.settings.Set(ctx, keyBaseURL, baseURL); err != nil {
		return err
	}
	if !api.Blank(req.APIKey) {
		if err := s.settings.Set(ctx, keyAPIKey, s.box.Encrypt(*req.APIKey)); err != nil {
			return err
		}
	}
	scale := ""
	if req.ScaleEntityID != nil {
		scale = strings.TrimSpace(*req.ScaleEntityID)
	}
	if scale == "" {
		return s.settings.Delete(ctx, keyScaleEntityID)
	}
	return s.settings.Set(ctx, keyScaleEntityID, scale)
}

func (s *Service) configInfo(ctx context.Context) (ConfigView, error) {
	baseURL, err := s.plain(ctx, keyBaseURL)
	if err != nil {
		return ConfigView{}, err
	}
	encryptedKey, err := s.plain(ctx, keyAPIKey)
	if err != nil {
		return ConfigView{}, err
	}
	scaleEntityID, err := s.plain(ctx, keyScaleEntityID)
	if err != nil {
		return ConfigView{}, err
	}
	var masked *string
	if encryptedKey != nil && !isLegacyCiphertext(*encryptedKey) {
		raw, err := s.box.Decrypt(*encryptedKey)
		if err != nil {
			slog.Error("解密 Home Assistant Key 失败")
			return ConfigView{}, api.Fail(api.CodeSystem, "读取 Home Assistant Key 失败")
		}
		masked = maskSecret(raw, 4, 4)
	}
	return ConfigView{BaseURL: baseURL, APIKey: masked, ScaleEntityID: scaleEntityID}, nil
}

func (s *Service) plain(ctx context.Context, key string) (*string, error) {
	value, err := s.settings.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(value) == "" {
		return nil, nil
	}
	return &value, nil
}

// Scale 读取系统设置中的电子秤，不接受请求指定的实体。
func (s *Service) Scale(_ http.ResponseWriter, r *http.Request) (any, error) {
	entityID, err := s.plain(r.Context(), keyScaleEntityID)
	if err != nil {
		return nil, err
	}
	if entityID == nil {
		return nil, api.Fail(api.CodeNotFound, "Home Assistant 电子秤实体未配置")
	}
	return s.Entity(r.Context(), *entityID)
}

// Entity 读取指定 Home Assistant 实体的状态。
func (s *Service) Entity(ctx context.Context, entityID string) (*State, error) {
	if strings.TrimSpace(entityID) == "" {
		return nil, api.Fail(api.CodeParams, "实体 ID 不能为空")
	}
	baseURL, err := s.plain(ctx, keyBaseURL)
	if err != nil {
		return nil, err
	}
	if baseURL == nil {
		return nil, api.Fail(api.CodeNotFound, "Home Assistant 地址未配置")
	}
	encryptedKey, err := s.plain(ctx, keyAPIKey)
	if err != nil {
		return nil, err
	}
	if encryptedKey == nil || isLegacyCiphertext(*encryptedKey) {
		return nil, api.Fail(api.CodeNotFound, "请在系统设置中填写 Home Assistant 令牌")
	}
	apiKey, err := s.box.Decrypt(*encryptedKey)
	if err != nil {
		slog.Error("解密 Home Assistant Key 失败")
		return nil, api.Fail(api.CodeSystem, "读取 Home Assistant Key 失败")
	}

	// 任何登录用户都能查询，实体 ID 不能改变请求的路径
	if entityID == "." || entityID == ".." {
		return nil, api.Fail(api.CodeParams, "实体 ID 格式不正确")
	}
	targetURL := *baseURL + "/api/states/" + url.PathEscape(entityID)
	parsed, err := url.Parse(targetURL)
	if err != nil || (strings.ToLower(parsed.Scheme) != "http" && strings.ToLower(parsed.Scheme) != "https") || parsed.Host == "" {
		return nil, api.Fail(api.CodeSystem, "请求 Home Assistant 失败")
	}

	reqCtx, cancel := context.WithTimeout(ctx, responseTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, api.Fail(api.CodeSystem, "请求 Home Assistant 失败")
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := s.client.Do(req)
	if err != nil {
		slog.Error("请求 Home Assistant 实体状态异常")
		return nil, api.Fail(api.CodeSystem, "请求 Home Assistant 失败")
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		slog.Error("读取 Home Assistant 响应失败")
		return nil, api.Fail(api.CodeSystem, "请求 Home Assistant 失败")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		slog.Warn("获取 Home Assistant 实体状态失败", "statusCode", resp.StatusCode)
		return nil, api.Fail(api.CodeSystem, "获取 Home Assistant 实体状态失败")
	}

	var raw struct {
		EntityID   string         `json:"entity_id"`
		State      string         `json:"state"`
		Attributes map[string]any `json:"attributes"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		slog.Error("解析 Home Assistant 实体状态失败")
		return nil, api.Fail(api.CodeSystem, "请求 Home Assistant 失败")
	}

	var unit *string
	if raw.Attributes != nil {
		if v, ok := raw.Attributes["unit_of_measurement"]; ok && v != nil {
			text := fmt.Sprint(v)
			unit = &text
		}
	}
	return &State{
		EntityID: raw.EntityID,
		State:    normalizeState(raw.State),
		Unit:     unit,
	}, nil
}

func normalizeState(state string) string {
	d, err := decimal.NewFromString(state)
	if err != nil {
		return state
	}
	return d.Round(2).StringFixed(2)
}

func isLegacyCiphertext(value string) bool {
	return len(value) > 0 && len(value)%32 == 0 && legacyHexPattern.MatchString(value)
}

func maskSecret(content string, prefixLen, suffixLen int) *string {
	if strings.TrimSpace(content) == "" {
		return nil
	}
	runes := []rune(content)
	if len(runes) <= prefixLen+suffixLen {
		masked := strings.Repeat("*", len(runes))
		return &masked
	}
	masked := string(runes[:prefixLen]) + strings.Repeat("*", len(runes)-prefixLen-suffixLen) + string(runes[len(runes)-suffixLen:])
	return &masked
}
