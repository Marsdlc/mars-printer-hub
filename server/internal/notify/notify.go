package notify

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
	"github.com/Marsdlc/mars-printer-hub/server/internal/settings"
)

const (
	templateSettingsKey = "notification_template_settings"
	defaultQueueSize    = 64
	defaultDrainTimeout = 5 * time.Second
)

// AdminIntranetChecker 要求当前用户是自部署模式下的管理员。
type AdminIntranetChecker interface {
	RequireAdminIntranet(ctx context.Context) error
}

// ConfigView 是返回给前端的渠道配置。
type ConfigView struct {
	Channel string `json:"channel"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	Sort    int    `json:"sort"`
	Config  any    `json:"config"`
}

// TemplateView 是通知模板开关状态。
type TemplateView struct {
	Key     Template `json:"key"`
	Name    string   `json:"name"`
	Enabled bool     `json:"enabled"`
}

type configRow struct {
	ID      int64  `db:"id"`
	Channel string `db:"channel"`
	Name    string `db:"name"`
	Config  string `db:"config"`
	Enabled bool   `db:"enabled"`
	Sort    int    `db:"sort"`
}

// Service 管理通知渠道配置与异步发送。
type Service struct {
	db          *database.DB
	settings    *settings.Store
	observeOnly bool
	httpClient  *http.Client
	// telegramBaseURL 允许测试替换 Telegram API 地址。
	telegramBaseURL string
	drainTimeout    time.Duration

	mu      sync.RWMutex
	senders []sender
	closed  bool
	queue   chan Message

	workerCtx    context.Context
	cancelWorker context.CancelFunc
	done         chan struct{}
}

// NewService 创建通知服务并启动后台发送协程。
func NewService(ctx context.Context, db *database.DB, store *settings.Store, observeOnly bool) *Service {
	workerCtx, cancel := context.WithCancel(context.Background())
	s := &Service{
		db:           db,
		settings:     store,
		observeOnly:  observeOnly,
		httpClient:   &http.Client{},
		drainTimeout: defaultDrainTimeout,
		queue:        make(chan Message, defaultQueueSize),
		workerCtx:    workerCtx,
		cancelWorker: cancel,
		done:         make(chan struct{}),
	}
	s.refresh(ctx)
	go s.run()
	return s
}

// Close 停止接收新通知，并最多等待几秒让队列中的通知发完。
func (s *Service) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	close(s.queue)
	s.mu.Unlock()

	timeout := s.drainTimeout
	if timeout <= 0 {
		timeout = defaultDrainTimeout
	}
	select {
	case <-s.done:
	case <-time.After(timeout):
		s.cancelWorker()
		<-s.done
	}
}

// Notify 将通知放入有上限的队列后立即返回，不阻塞调用方。
func (s *Service) Notify(m Message) {
	if s.observeOnly || strings.TrimSpace(m.Content) == "" {
		return
	}
	if m.CreateTime.IsZero() {
		m.CreateTime = time.Now()
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return
	}
	select {
	case s.queue <- m:
	default:
		slog.Warn("通知队列已满，丢弃通知", "template", m.Template)
	}
}

func (s *Service) run() {
	defer close(s.done)
	for m := range s.queue {
		if s.workerCtx.Err() != nil {
			return
		}
		if m.Template != "" && !s.isTemplateEnabled(s.workerCtx, m.Template) {
			continue
		}
		s.mu.RLock()
		current := s.senders
		s.mu.RUnlock()
		for _, ch := range current {
			if s.workerCtx.Err() != nil {
				return
			}
			// 单个渠道失败只记录日志，不影响后续渠道。
			dispatch(s.workerCtx, ch, m)
		}
	}
}

// Register 注册通知配置接口。
func (s *Service) Register(router *api.Router, admin AdminIntranetChecker) {
	router.Handle("GET /api/notification/config/list", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		if err := admin.RequireAdminIntranet(r.Context()); err != nil {
			return nil, err
		}
		return s.listConfigs(r.Context())
	})
	router.Handle("PUT /api/notification/config/sort", func(w http.ResponseWriter, r *http.Request) (any, error) {
		if err := admin.RequireAdminIntranet(r.Context()); err != nil {
			return nil, err
		}
		channels, err := api.Bind[[]string](w, r)
		if err != nil {
			return nil, err
		}
		if err := s.updateSort(r.Context(), channels); err != nil {
			return nil, err
		}
		s.refresh(r.Context())
		return true, nil
	})
	router.Handle("GET /api/notification/config/templates", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		if err := admin.RequireAdminIntranet(r.Context()); err != nil {
			return nil, err
		}
		return s.listTemplates(r.Context())
	})
	router.Handle("PUT /api/notification/config/templates", func(w http.ResponseWriter, r *http.Request) (any, error) {
		if err := admin.RequireAdminIntranet(r.Context()); err != nil {
			return nil, err
		}
		changes, err := api.Bind[map[string]*bool](w, r)
		if err != nil {
			return nil, err
		}
		return true, s.updateTemplates(r.Context(), changes)
	})
	router.Handle("PUT /api/notification/config/{channel}", func(w http.ResponseWriter, r *http.Request) (any, error) {
		if err := admin.RequireAdminIntranet(r.Context()); err != nil {
			return nil, err
		}
		raw, err := api.Bind[json.RawMessage](w, r)
		if err != nil {
			return nil, err
		}
		if err := s.updateConfig(r.Context(), r.PathValue("channel"), raw); err != nil {
			return nil, err
		}
		s.refresh(r.Context())
		return true, nil
	})
	router.Handle("PATCH /api/notification/config/{channel}/status", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		if err := admin.RequireAdminIntranet(r.Context()); err != nil {
			return nil, err
		}
		text := r.URL.Query().Get("enabled")
		if text == "" {
			return nil, api.StatusError(http.StatusBadRequest)
		}
		enabled, err := strconv.ParseBool(text)
		if err != nil {
			return nil, api.Fail(api.CodeParams, "参数格式不正确")
		}
		if err := s.setEnabled(r.Context(), r.PathValue("channel"), enabled); err != nil {
			return nil, err
		}
		s.refresh(r.Context())
		return true, nil
	})
	router.Handle("POST /api/notification/config/{channel}/test", func(w http.ResponseWriter, r *http.Request) (any, error) {
		if err := admin.RequireAdminIntranet(r.Context()); err != nil {
			return nil, err
		}
		raw, err := api.Bind[json.RawMessage](w, r)
		if err != nil {
			return nil, err
		}
		if s.observeOnly {
			return nil, api.Fail(api.CodeForbidden, "只读模式不发送通知")
		}
		return s.testConfig(r.Context(), r.PathValue("channel"), raw), nil
	})
}

func (s *Service) listConfigs(ctx context.Context) ([]ConfigView, error) {
	var rows []configRow
	if err := s.db.SelectContext(ctx, &rows, "SELECT id, channel, name, COALESCE(config, '') AS config, enabled, sort FROM sys_notification_config ORDER BY sort, id"); err != nil {
		return nil, err
	}
	views := make([]ConfigView, len(rows))
	for i, row := range rows {
		cfg, err := parseChannelConfig(row.Channel, row.Config)
		if err != nil {
			slog.Error("无法解析渠道配置", "channel", row.Channel)
			cfg = nil
		}
		views[i] = ConfigView{
			Channel: row.Channel,
			Name:    row.Name,
			Enabled: row.Enabled,
			Sort:    row.Sort,
			Config:  cfg,
		}
	}
	return views, nil
}

func (s *Service) findRow(ctx context.Context, channel string) (*configRow, error) {
	var row configRow
	err := s.db.GetContext(ctx, &row, "SELECT id, channel, name, COALESCE(config, '') AS config, enabled, sort FROM sys_notification_config WHERE channel = ?", channel)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, api.Fail(api.CodeNotFound, "Notification channel not found: "+channel)
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (s *Service) updateConfig(ctx context.Context, channel string, raw json.RawMessage) error {
	row, err := s.findRow(ctx, channel)
	if err != nil {
		return err
	}
	var normalized any
	if err := json.Unmarshal(raw, &normalized); err != nil {
		return api.Fail(api.CodeParams, "Failed to serialize config")
	}
	encoded, err := json.Marshal(normalized)
	if err != nil {
		return api.Fail(api.CodeParams, "Failed to serialize config")
	}
	_, err = s.db.ExecContext(ctx, "UPDATE sys_notification_config SET config = ? WHERE id = ?", string(encoded), row.ID)
	return err
}

func (s *Service) setEnabled(ctx context.Context, channel string, enabled bool) error {
	row, err := s.findRow(ctx, channel)
	if err != nil {
		return err
	}
	value := 0
	if enabled {
		value = 1
	}
	_, err = s.db.ExecContext(ctx, "UPDATE sys_notification_config SET enabled = ? WHERE id = ?", value, row.ID)
	return err
}

func (s *Service) updateSort(ctx context.Context, sortedChannels []string) error {
	if len(sortedChannels) == 0 {
		return nil
	}
	return s.db.InTx(ctx, func(tx *sqlx.Tx) error {
		for i, ch := range sortedChannels {
			if _, err := tx.ExecContext(ctx, "UPDATE sys_notification_config SET sort = ? WHERE channel = ?", (i+1)*10, ch); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Service) testConfig(ctx context.Context, channel string, raw json.RawMessage) Result {
	ch := s.buildSenderFromJSON(channel, string(raw))
	if ch == nil {
		return failureResult(channel, "未知渠道或无效配置")
	}
	msg := Message{
		Title:      "测试通知",
		Content:    "这是一条来自Mars Printer Hub的测试通知内容。",
		Type:       "info",
		Priority:   2,
		CreateTime: time.Now(),
	}
	return dispatch(ctx, ch, msg)
}

func (s *Service) refresh(ctx context.Context) {
	views, err := s.listConfigs(ctx)
	if err != nil {
		slog.Error("刷新通知配置失败", "error", err)
		return
	}
	active := make([]sender, 0, len(views))
	for _, view := range views {
		if !view.Enabled {
			continue
		}
		if ch := s.buildSender(view.Channel, view.Config); ch != nil && ch.available() {
			active = append(active, ch)
		}
	}
	s.mu.Lock()
	s.senders = active
	s.mu.Unlock()
}

func (s *Service) buildSenderFromJSON(channel, raw string) sender {
	cfg, err := parseChannelConfig(channel, raw)
	if err != nil || cfg == nil {
		return nil
	}
	return s.buildSender(channel, cfg)
}

func (s *Service) buildSender(channel string, cfg any) sender {
	switch channel {
	case "bark":
		c, ok := cfg.(*BarkConfig)
		if !ok || c == nil {
			return nil
		}
		return &barkSender{serverURL: strVal(c.ServerURL), deviceKey: strVal(c.DeviceKey), client: s.httpClient}
	case "feishu":
		c, ok := cfg.(*FeishuConfig)
		if !ok || c == nil {
			return nil
		}
		return &feishuSender{webhookURL: strVal(c.WebhookURL), secret: strVal(c.Secret), client: s.httpClient}
	case "telegram":
		c, ok := cfg.(*TelegramConfig)
		if !ok || c == nil {
			return nil
		}
		var host string
		var port int
		if c.Proxy != nil && c.Proxy.Enabled {
			host = strVal(c.Proxy.Host)
			if c.Proxy.Port != nil {
				port = *c.Proxy.Port
			}
		}
		return &telegramSender{
			baseURL:   s.telegramBaseURL,
			botToken:  strVal(c.BotToken),
			chatID:    strVal(c.ChatID),
			proxyHost: host,
			proxyPort: port,
			client:    s.httpClient,
		}
	case "gotify":
		c, ok := cfg.(*GotifyConfig)
		if !ok || c == nil {
			return nil
		}
		return &gotifySender{serverURL: strVal(c.ServerURL), appToken: strVal(c.AppToken), priority: c.Priority, client: s.httpClient}
	default:
		return nil
	}
}

func (s *Service) loadTemplateMap(ctx context.Context) (map[string]bool, error) {
	saved := map[string]bool{}
	raw, err := s.settings.Get(ctx, templateSettingsKey)
	if err != nil || strings.TrimSpace(raw) == "" {
		return saved, err
	}
	if err := json.Unmarshal([]byte(raw), &saved); err != nil || saved == nil {
		slog.Warn("通知模板配置无法解析，按默认值处理")
		return map[string]bool{}, nil
	}
	return saved, nil
}

func (s *Service) listTemplates(ctx context.Context) ([]TemplateView, error) {
	saved, err := s.loadTemplateMap(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]TemplateView, len(allTemplates))
	for i, spec := range allTemplates {
		enabled := true
		if v, exists := saved[string(spec.key)]; exists {
			enabled = v
		}
		items[i] = TemplateView{Key: spec.key, Name: spec.name, Enabled: enabled}
	}
	return items, nil
}

func (s *Service) isTemplateEnabled(ctx context.Context, tpl Template) bool {
	saved, err := s.loadTemplateMap(ctx)
	if err != nil {
		slog.Error("读取通知模板配置失败", "error", err)
		return true
	}
	if v, exists := saved[string(tpl)]; exists {
		return v
	}
	return true
}

func (s *Service) updateTemplates(ctx context.Context, changes map[string]*bool) error {
	saved, err := s.loadTemplateMap(ctx)
	if err != nil {
		return err
	}
	next := make(map[string]bool, len(allTemplates))
	for _, spec := range allTemplates {
		key := string(spec.key)
		enabled := true
		if v, exists := saved[key]; exists {
			enabled = v
		}
		if v, exists := changes[key]; exists && v != nil {
			enabled = *v
		}
		next[key] = enabled
	}
	encoded, err := json.Marshal(next)
	if err != nil {
		return err
	}
	return s.settings.Set(ctx, templateSettingsKey, string(encoded))
}
