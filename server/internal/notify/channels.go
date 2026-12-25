package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// BarkConfig 是 Bark 渠道的配置。
type BarkConfig struct {
	ServerURL *string `json:"serverUrl"`
	DeviceKey *string `json:"deviceKey"`
}

// FeishuConfig 是飞书渠道的配置。
type FeishuConfig struct {
	WebhookURL *string `json:"webhookUrl"`
	Secret     *string `json:"secret"`
}

// TelegramConfig 是 Telegram 渠道的配置。
type TelegramConfig struct {
	BotToken *string        `json:"botToken"`
	ChatID   *string        `json:"chatId"`
	Proxy    *TelegramProxy `json:"proxy"`
}

// TelegramProxy 是 Telegram 代理配置。
type TelegramProxy struct {
	Enabled bool    `json:"enabled"`
	Host    *string `json:"host"`
	Port    *int    `json:"port"`
}

// GotifyConfig 是 Gotify 渠道的配置。
type GotifyConfig struct {
	ServerURL *string `json:"serverUrl"`
	AppToken  *string `json:"appToken"`
	Priority  *int    `json:"priority"`
}

// Result 是通知发送结果，字段与 Java 版 NotificationResult 一致。
type Result struct {
	Success      bool    `json:"success"`
	MessageID    *string `json:"messageId"`
	Channel      string  `json:"channel"`
	ErrorMessage *string `json:"errorMessage"`
	SendTime     string  `json:"sendTime"`
	ResponseData any     `json:"responseData"`
}

func successResult(channel, messageID string) Result {
	return Result{
		Success:   true,
		MessageID: &messageID,
		Channel:   channel,
		SendTime:  localTime(time.Now()),
	}
}

func failureResult(channel, errMsg string) Result {
	return Result{
		Success:      false,
		Channel:      channel,
		ErrorMessage: &errMsg,
		SendTime:     localTime(time.Now()),
	}
}

func localTime(t time.Time) string {
	return t.In(time.Local).Format("2006-01-02T15:04:05.000")
}

func formatDateTime(t time.Time) string {
	return t.In(time.Local).Format("2006-01-02 15:04:05")
}

func strVal(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func strPtr(s string) *string { return &s }

func intPtr(v int) *int { return &v }

// parseChannelConfig 解析渠道配置 JSON，字段默认值与 Java 版 NotificationConfigDTO 一致。
func parseChannelConfig(channel, raw string) (any, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	switch channel {
	case "bark":
		cfg := BarkConfig{ServerURL: strPtr("https://api.day.app")}
		if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
			return nil, err
		}
		return &cfg, nil
	case "feishu":
		var cfg FeishuConfig
		if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
			return nil, err
		}
		return &cfg, nil
	case "telegram":
		cfg := TelegramConfig{Proxy: &TelegramProxy{}}
		if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
			return nil, err
		}
		return &cfg, nil
	case "gotify":
		cfg := GotifyConfig{Priority: intPtr(5)}
		if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
			return nil, err
		}
		return &cfg, nil
	default:
		return raw, nil
	}
}

type sender interface {
	channel() string
	available() bool
	send(ctx context.Context, m Message) Result
}

func preprocess(m Message) Message {
	if strings.TrimSpace(m.Title) == "" {
		m.Title = "系统通知"
	}
	if strings.TrimSpace(m.Type) == "" {
		m.Type = "info"
	}
	if m.Priority == 0 {
		m.Priority = 2
	}
	return m
}

func dispatch(ctx context.Context, s sender, m Message) Result {
	if strings.TrimSpace(m.Content) == "" {
		return failureResult(s.channel(), "消息验证失败")
	}
	m = preprocess(m)
	if !s.available() {
		return failureResult(s.channel(), "通知器不可用")
	}
	result := s.send(ctx, m)
	if result.Success {
		slog.Info("通知发送成功", "channel", s.channel())
	} else {
		slog.Warn("通知发送失败", "channel", s.channel())
	}
	return result
}

// validateHTTPURL 校验通知渠道请求地址为合法的 HTTP/HTTPS 地址。
func validateHTTPURL(raw string) error {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return errors.New("无效的请求地址")
	}
	scheme := strings.ToLower(parsed.Scheme)
	if (scheme != "http" && scheme != "https") || parsed.Host == "" {
		return errors.New("仅支持 HTTP 或 HTTPS 地址")
	}
	return nil
}

const (
	defaultHTTPTimeout  = 10 * time.Second
	telegramHTTPTimeout = 15 * time.Second
	maxResponseBytes    = 1 << 20
)

func doPost(ctx context.Context, client *http.Client, targetURL, contentType string, headers map[string]string, payload []byte) (int, []byte, error) {
	if err := validateHTTPURL(targetURL); err != nil {
		return 0, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(payload))
	if err != nil {
		return 0, nil, errors.New("构造请求失败")
	}
	req.Header.Set("Content-Type", contentType)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, errors.New("网络请求失败")
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return resp.StatusCode, nil, errors.New("读取响应失败")
	}
	return resp.StatusCode, body, nil
}

// ==================== Bark ====================

type barkSender struct {
	serverURL string
	deviceKey string
	client    *http.Client
}

func (b *barkSender) channel() string { return "bark" }

func (b *barkSender) available() bool {
	return strings.TrimSpace(b.serverURL) != "" && strings.TrimSpace(b.deviceKey) != ""
}

func (b *barkSender) send(ctx context.Context, m Message) Result {
	base := b.serverURL
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}
	targetURL := base + b.deviceKey

	body := map[string]any{
		"title": m.Title,
		"body":  m.Content,
	}
	if sound := barkSound(m.Type); sound != "" {
		body["sound"] = sound
	}
	if icon := barkIcon(m.Type); icon != "" {
		body["icon"] = icon
	}
	if strings.TrimSpace(m.Source) != "" {
		body["group"] = m.Source
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return failureResult("bark", "发送异常: 序列化失败")
	}

	reqCtx, cancel := context.WithTimeout(ctx, defaultHTTPTimeout)
	defer cancel()
	status, respBody, err := doPost(reqCtx, b.client, targetURL, "application/json", nil, payload)
	if err != nil {
		return failureResult("bark", "发送异常: "+err.Error())
	}
	if status < 200 || status >= 300 {
		slog.Warn("[Bark] HTTP 请求失败", "status", status)
		return failureResult("bark", fmt.Sprintf("HTTP 请求失败: %d %s", status, string(respBody)))
	}
	var parsed struct {
		Code    *int   `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return failureResult("bark", "发送异常: 响应解析失败")
	}
	if parsed.Code != nil && *parsed.Code == 200 {
		return successResult("bark", fmt.Sprintf("bark_%d", time.Now().UnixMilli()))
	}
	msg := parsed.Message
	if msg == "" {
		msg = "未知错误"
	}
	return failureResult("bark", "Bark API 错误: "+msg)
}

func barkSound(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "success":
		return "birdsong"
	case "warning":
		return "alarm"
	case "error":
		return "multiwayinvitation"
	default:
		return "default"
	}
}

func barkIcon(kind string) string {
	if strings.TrimSpace(kind) == "" {
		return ""
	}
	switch strings.ToLower(kind) {
	case "success":
		return "https://raw.githubusercontent.com/Tarikul-Islam-Anik/Animated-Fluent-Emojis/master/Emojis/Symbols/Check%20Mark%20Button.png"
	case "warning":
		return "https://raw.githubusercontent.com/Tarikul-Islam-Anik/Animated-Fluent-Emojis/master/Emojis/Symbols/Warning.png"
	case "error":
		return "https://raw.githubusercontent.com/Tarikul-Islam-Anik/Animated-Fluent-Emojis/master/Emojis/Symbols/Cross%20Mark.png"
	default:
		return "https://raw.githubusercontent.com/Tarikul-Islam-Anik/Animated-Fluent-Emojis/master/Emojis/Symbols/Information.png"
	}
}

// ==================== Feishu ====================

type feishuSender struct {
	webhookURL string
	secret     string
	client     *http.Client
}

func (f *feishuSender) channel() string { return "feishu" }

func (f *feishuSender) available() bool { return strings.TrimSpace(f.webhookURL) != "" }

func (f *feishuSender) send(ctx context.Context, m Message) Result {
	body := map[string]any{
		"msg_type": "text",
		"content":  map[string]string{"text": formatFeishuMessage(m)},
	}
	if strings.TrimSpace(f.secret) != "" {
		ts := time.Now().Unix()
		body["timestamp"] = strconv.FormatInt(ts, 10)
		body["sign"] = feishuSign(ts, f.secret)
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return failureResult("feishu", "发送异常: 序列化失败")
	}

	reqCtx, cancel := context.WithTimeout(ctx, defaultHTTPTimeout)
	defer cancel()
	status, respBody, err := doPost(reqCtx, f.client, f.webhookURL, "application/json; charset=utf-8", nil, payload)
	if err != nil {
		return failureResult("feishu", "发送异常: "+err.Error())
	}
	if status < 200 || status >= 300 {
		return failureResult("feishu", fmt.Sprintf("HTTP 请求失败: %d %s", status, string(respBody)))
	}
	if strings.TrimSpace(string(respBody)) == "" {
		return successResult("feishu", fmt.Sprintf("feishu_%d", time.Now().UnixMilli()))
	}
	var parsed struct {
		StatusCode    *int   `json:"StatusCode"`
		Code          *int   `json:"code"`
		MsgID         string `json:"msg_id"`
		StatusMessage string `json:"StatusMessage"`
		Msg           string `json:"msg"`
	}
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return failureResult("feishu", "发送异常: 响应解析失败")
	}
	code := -1
	if parsed.StatusCode != nil {
		code = *parsed.StatusCode
	} else if parsed.Code != nil {
		code = *parsed.Code
	}
	if code == 0 {
		msgID := parsed.MsgID
		if strings.TrimSpace(msgID) == "" {
			msgID = fmt.Sprintf("feishu_%d", time.Now().UnixMilli())
		}
		return successResult("feishu", msgID)
	}
	apiMsg := parsed.StatusMessage
	if apiMsg == "" {
		apiMsg = parsed.Msg
	}
	if apiMsg == "" {
		apiMsg = "未知错误"
	}
	slog.Warn("[Feishu] API 错误", "code", code)
	return failureResult("feishu", fmt.Sprintf("Feishu API 错误: %s (code=%d)", apiMsg, code))
}

// feishuSign 按飞书自定义机器人文档计算签名：以 "timestamp\nsecret" 为 HMAC-SHA256 密钥对空消息签名。
func feishuSign(timestamp int64, secret string) string {
	stringToSign := fmt.Sprintf("%d\n%s", timestamp, secret)
	mac := hmac.New(sha256.New, []byte(stringToSign))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func formatFeishuMessage(m Message) string {
	var b strings.Builder
	title := m.Title
	if strings.TrimSpace(title) == "" {
		title = "系统通知"
	}
	b.WriteString(feishuIcon(m.Type))
	b.WriteByte(' ')
	b.WriteString(title)
	if strings.TrimSpace(m.Content) != "" {
		b.WriteByte('\n')
		b.WriteString(m.Content)
	}
	if strings.TrimSpace(m.Source) != "" {
		b.WriteString("\n来源: ")
		b.WriteString(m.Source)
	}
	if !m.CreateTime.IsZero() {
		b.WriteString("\n时间: ")
		b.WriteString(formatDateTime(m.CreateTime))
	}
	if m.Priority >= 3 {
		b.WriteString("\n优先级: ")
		if m.Priority >= 4 {
			b.WriteString("紧急")
		} else {
			b.WriteString("高")
		}
	}
	return b.String()
}

func feishuIcon(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "success":
		return "\u2705"
	case "warning":
		return "\u26A0\uFE0F"
	case "error":
		return "\u274C"
	default:
		return "\u2139\uFE0F"
	}
}

// ==================== Telegram ====================

type telegramSender struct {
	baseURL   string
	botToken  string
	chatID    string
	proxyHost string
	proxyPort int
	client    *http.Client
}

func (t *telegramSender) channel() string { return "telegram" }

func (t *telegramSender) available() bool {
	return strings.TrimSpace(t.botToken) != "" && strings.TrimSpace(t.chatID) != ""
}

func (t *telegramSender) send(ctx context.Context, m Message) Result {
	base := t.baseURL
	if base == "" {
		base = "https://api.telegram.org"
	}
	base = strings.TrimRight(base, "/")
	targetURL := base + "/" + strings.TrimSpace(t.botToken) + "/sendMessage"

	body := map[string]any{
		"chat_id":                  t.chatID,
		"text":                     formatTelegramMessage(m),
		"parse_mode":               "Markdown",
		"disable_web_page_preview": true,
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return failureResult("telegram", "发送异常: 序列化失败")
	}

	client := t.client
	if strings.TrimSpace(t.proxyHost) != "" && t.proxyPort > 0 {
		proxyURL := &url.URL{
			Scheme: "http",
			Host:   fmt.Sprintf("%s:%d", strings.TrimSpace(t.proxyHost), t.proxyPort),
		}
		var baseTransport *http.Transport
		if tr, ok := client.Transport.(*http.Transport); ok && tr != nil {
			baseTransport = tr.Clone()
		} else {
			baseTransport = http.DefaultTransport.(*http.Transport).Clone()
		}
		baseTransport.Proxy = http.ProxyURL(proxyURL)
		client = &http.Client{Transport: baseTransport}
	}

	reqCtx, cancel := context.WithTimeout(ctx, telegramHTTPTimeout)
	defer cancel()
	status, respBody, err := doPost(reqCtx, client, targetURL, "application/json", nil, payload)
	if err != nil {
		return failureResult("telegram", "发送异常: "+err.Error())
	}
	if status < 200 || status >= 300 {
		return failureResult("telegram", fmt.Sprintf("HTTP请求失败: %d %s", status, string(respBody)))
	}
	var parsed struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
		Result      *struct {
			MessageID any `json:"message_id"`
		} `json:"result"`
	}
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return failureResult("telegram", "发送异常: 响应解析失败")
	}
	if parsed.OK {
		msgID := ""
		if parsed.Result != nil && parsed.Result.MessageID != nil {
			msgID = fmt.Sprint(parsed.Result.MessageID)
		}
		return successResult("telegram", "telegram_"+msgID)
	}
	desc := parsed.Description
	if desc == "" {
		desc = "未知错误"
	}
	return failureResult("telegram", "Telegram API错误: "+desc)
}

func formatTelegramMessage(m Message) string {
	var b strings.Builder
	b.WriteString(telegramIcon(m.Type))
	b.WriteString(" *")
	b.WriteString(escapeMarkdown(m.Title))
	b.WriteString("*\n\n")
	b.WriteString(escapeMarkdown(m.Content))
	if strings.TrimSpace(m.Source) != "" {
		b.WriteString("\n\n📍 *来源:* ")
		b.WriteString(escapeMarkdown(m.Source))
	}
	if !m.CreateTime.IsZero() {
		b.WriteString("\n⏰ *时间:* `")
		b.WriteString(formatDateTime(m.CreateTime))
		b.WriteByte('`')
	}
	if m.Priority >= 3 {
		b.WriteString("\n\n🔥 *高优先级消息*")
	}
	return b.String()
}

func telegramIcon(kind string) string {
	if strings.TrimSpace(kind) == "" {
		return "ℹ️"
	}
	switch strings.ToLower(kind) {
	case "info":
		return "ℹ️"
	case "success":
		return "✅"
	case "warning":
		return "⚠️"
	case "error":
		return "❌"
	default:
		return "📢"
	}
}

var markdownReplacer = strings.NewReplacer(
	"*", `\*`,
	"_", `\_`,
	"`", "\\`",
	"[", `\[`,
	"]", `\]`,
	"(", `\(`,
	")", `\)`,
)

func escapeMarkdown(text string) string {
	if strings.TrimSpace(text) == "" {
		return ""
	}
	return markdownReplacer.Replace(text)
}

// ==================== Gotify ====================

type gotifySender struct {
	serverURL string
	appToken  string
	priority  *int
	client    *http.Client
}

func (g *gotifySender) channel() string { return "gotify" }

func (g *gotifySender) available() bool {
	return strings.TrimSpace(g.serverURL) != "" && strings.TrimSpace(g.appToken) != ""
}

func (g *gotifySender) send(ctx context.Context, m Message) Result {
	base := g.serverURL
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}
	targetURL := base + "message"

	body := map[string]any{
		"title":    m.Title,
		"message":  m.Content,
		"priority": g.resolvePriority(m),
		"extras": map[string]any{
			"client::display": map[string]string{"contentType": "text/markdown"},
		},
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return failureResult("gotify", "发送异常: 序列化失败")
	}

	reqCtx, cancel := context.WithTimeout(ctx, defaultHTTPTimeout)
	defer cancel()
	status, respBody, err := doPost(reqCtx, g.client, targetURL, "application/json", map[string]string{
		"X-Gotify-Key": g.appToken,
	}, payload)
	if err != nil {
		return failureResult("gotify", "发送异常: "+err.Error())
	}
	if status < 200 || status >= 300 {
		slog.Warn("[Gotify] HTTP 请求失败", "status", status)
		return failureResult("gotify", fmt.Sprintf("HTTP 请求失败: %d %s", status, string(respBody)))
	}
	var parsed map[string]any
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return failureResult("gotify", "发送异常: 响应解析失败")
	}
	if id, ok := parsed["id"]; ok {
		return successResult("gotify", fmt.Sprintf("gotify_%v", id))
	}
	errStr, _ := parsed["error"].(string)
	if errStr == "" {
		errStr = "未知错误"
	}
	errDesc, _ := parsed["errorDescription"].(string)
	msg := errStr
	if strings.TrimSpace(errDesc) != "" {
		msg = errStr + ": " + errDesc
	}
	slog.Warn("[Gotify] API 错误")
	return failureResult("gotify", "Gotify API 错误: "+msg)
}

func (g *gotifySender) resolvePriority(m Message) int {
	if m.Priority > 0 {
		return m.Priority
	}
	base := 5
	if g.priority != nil {
		base = *g.priority
	}
	switch strings.ToLower(strings.TrimSpace(m.Type)) {
	case "error":
		return min(base+3, 10)
	case "warning":
		return min(base+1, 9)
	default:
		return base
	}
}
