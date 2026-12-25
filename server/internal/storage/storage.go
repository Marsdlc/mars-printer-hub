// Package storage 管理对象存储（COS、R2、RustFS）配置与文件上传。
package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/secret"
	"github.com/Marsdlc/mars-printer-hub/server/internal/settings"
)

const (
	configKey       = "object_storage"
	maxFileBytes    = 100 << 20
	maxRequestBytes = 120 << 20
	uploadTimeout   = 60 * time.Second
)

var (
	bucketPattern    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,254}$`)
	regionPattern    = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)
	accountIDPattern = regexp.MustCompile(`^[a-zA-Z0-9-]{1,64}$`)
)

// AdminIntranetChecker 要求当前用户是自部署模式下的管理员。
type AdminIntranetChecker interface {
	RequireAdminIntranet(ctx context.Context) error
}

// storedConfig 与 Java 版 ObjectStorageConfig 的 JSON 结构完全一致，整条加密保存。
type storedConfig struct {
	Enabled   bool   `json:"enabled"`
	Provider  string `json:"provider"`
	Bucket    string `json:"bucket"`
	Region    string `json:"region"`
	Endpoint  string `json:"endpoint"`
	AccountID string `json:"accountId"`
	PublicURL string `json:"publicUrl"`
	AccessKey string `json:"accessKey"`
	SecretKey string `json:"secretKey"`
}

func emptyConfig() storedConfig { return storedConfig{Provider: "COS"} }

// ConfigView 只返回非凭据字段，与 Java 版 ObjectStorageConfigVO 一致。
type ConfigView struct {
	Enabled               bool   `json:"enabled"`
	Provider              string `json:"provider"`
	Bucket                string `json:"bucket"`
	Region                string `json:"region"`
	Endpoint              string `json:"endpoint"`
	AccountID             string `json:"accountId"`
	PublicURL             string `json:"publicUrl"`
	CredentialsConfigured bool   `json:"credentialsConfigured"`
	LoadFailed            bool   `json:"loadFailed"`
}

func (c storedConfig) view(loadFailed bool) ConfigView {
	return ConfigView{
		Enabled:               c.Enabled,
		Provider:              c.Provider,
		Bucket:                c.Bucket,
		Region:                c.Region,
		Endpoint:              c.Endpoint,
		AccountID:             c.AccountID,
		PublicURL:             c.PublicURL,
		CredentialsConfigured: strings.TrimSpace(c.AccessKey) != "" && strings.TrimSpace(c.SecretKey) != "",
		LoadFailed:            loadFailed,
	}
}

type saveRequest struct {
	Enabled   *bool   `json:"enabled"`
	Provider  *string `json:"provider"`
	Bucket    *string `json:"bucket"`
	Region    *string `json:"region"`
	Endpoint  *string `json:"endpoint"`
	AccountID *string `json:"accountId"`
	PublicURL *string `json:"publicUrl"`
	AccessKey *string `json:"accessKey"`
	SecretKey *string `json:"secretKey"`
}

func (d *saveRequest) Validate() error {
	return api.NotNil(d.Enabled, "请选择是否启用对象存储")
}

// Store 提供对象存储配置和上传能力。
type Store struct {
	settings *settings.Store
	box      *secret.Box
	client   *http.Client
	// cosEndpoint 允许单元测试替换腾讯云 COS 地址。
	cosEndpoint func(bucket, region string) string

	mu         sync.RWMutex
	current    storedConfig
	loadFailed bool
}

// NewStore 创建对象存储服务并加载已有配置。
func NewStore(ctx context.Context, store *settings.Store, box *secret.Box) *Store {
	s := &Store{
		settings: store,
		box:      box,
		client:   &http.Client{},
		current:  emptyConfig(),
	}
	s.load(ctx)
	return s
}

func (s *Store) load(ctx context.Context) {
	raw, err := s.settings.Get(ctx, configKey)
	if err != nil {
		s.loadFailed = true
		slog.Error("读取对象存储配置失败，已暂停上传", "error", err)
		return
	}
	if strings.TrimSpace(raw) == "" {
		return
	}
	plaintext, err := s.box.Decrypt(raw)
	if err != nil {
		// 密钥丢失时保留数据库原密文，允许管理员恢复密钥或重新填写配置。
		s.mu.Lock()
		s.loadFailed = true
		s.mu.Unlock()
		slog.Warn("对象存储配置加载失败，已暂停上传，请检查配置密钥或重新配置")
		return
	}
	var saved storedConfig
	if err := json.Unmarshal([]byte(plaintext), &saved); err != nil {
		s.mu.Lock()
		s.loadFailed = true
		s.mu.Unlock()
		slog.Warn("对象存储配置解析失败，已暂停上传")
		return
	}
	s.mu.Lock()
	s.current = saved
	s.loadFailed = false
	s.mu.Unlock()
}

// Register 注册对象存储配置和上传接口。
func (s *Store) Register(router *api.Router, admin AdminIntranetChecker) {
	router.Handle("GET /api/sys/config/object-storage", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		if err := admin.RequireAdminIntranet(r.Context()); err != nil {
			return nil, err
		}
		return s.getInfo(), nil
	})
	router.Handle("PUT /api/sys/config/object-storage", func(w http.ResponseWriter, r *http.Request) (any, error) {
		body, err := api.Bind[saveRequest](w, r)
		if err != nil {
			return nil, err
		}
		if err := admin.RequireAdminIntranet(r.Context()); err != nil {
			return nil, err
		}
		return s.save(r.Context(), body)
	})
	router.Handle("POST /api/storage/upload", s.handleUpload)
}

func (s *Store) getInfo() ConfigView {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.view(s.loadFailed)
}

func (s *Store) save(ctx context.Context, req saveRequest) (ConfigView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	next, err := s.current.update(req)
	if err != nil {
		return ConfigView{}, err
	}
	data, err := json.Marshal(next)
	if err != nil {
		return ConfigView{}, api.Fail(api.CodeSystem, "对象存储配置序列化失败")
	}
	encrypted := s.box.Encrypt(string(data))
	if len(encrypted) > 1024 {
		return ConfigView{}, api.Fail(api.CodeParams, "配置过长，请缩短地址或检查凭据")
	}
	if err := s.settings.Set(ctx, configKey, encrypted); err != nil {
		return ConfigView{}, api.Fail(api.CodeOperation, "保存对象存储配置失败")
	}
	s.current = next
	s.loadFailed = false
	return s.current.view(false), nil
}

func (c storedConfig) update(req saveRequest) (storedConfig, error) {
	if !*req.Enabled {
		// 停用后保留原有完整配置，重新启用时无需重填凭据。
		next := c
		next.Enabled = false
		return next, nil
	}

	provider := clean(req.Provider)
	if provider != "COS" && provider != "R2" && provider != "RUSTFS" {
		return storedConfig{}, api.Fail(api.CodeParams, "请选择对象存储服务")
	}
	bucket := clean(req.Bucket)
	if !bucketPattern.MatchString(bucket) {
		return storedConfig{}, api.Fail(api.CodeParams, "请填写有效的存储桶名称")
	}
	region := ""
	if provider != "R2" {
		region = clean(req.Region)
		if provider == "RUSTFS" && region == "" {
			region = "us-east-1"
		}
		if !regionPattern.MatchString(region) {
			return storedConfig{}, api.Fail(api.CodeParams, "请填写有效的存储区域")
		}
	}
	publicURL, err := validateHTTPURL(req.PublicURL, "访问地址")
	if err != nil {
		return storedConfig{}, err
	}
	if provider == "COS" && publicURL == "" {
		return storedConfig{}, api.Fail(api.CodeParams, "请填写 COS 访问地址")
	}
	endpoint := ""
	if provider != "COS" {
		endpoint, err = validateHTTPURL(req.Endpoint, "服务端点")
		if err != nil {
			return storedConfig{}, err
		}
	}
	accountID := ""
	if provider == "R2" {
		accountID = clean(req.AccountID)
	}
	if provider == "RUSTFS" && endpoint == "" {
		return storedConfig{}, api.Fail(api.CodeParams, "请填写 RustFS 服务端点")
	}
	if provider == "R2" && endpoint == "" && accountID == "" {
		return storedConfig{}, api.Fail(api.CodeParams, "请填写 R2 账户 ID 或服务端点")
	}
	if accountID != "" && !accountIDPattern.MatchString(accountID) {
		return storedConfig{}, api.Fail(api.CodeParams, "R2 账户 ID 格式不正确")
	}

	accessKey := clean(req.AccessKey)
	secretKey := clean(req.SecretKey)
	// 禁止将已保存的凭据复用到另一个服务端点。
	if accessKey == "" && secretKey == "" &&
		c.Provider == provider && c.Region == region &&
		c.Endpoint == endpoint && c.AccountID == accountID && c.Bucket == bucket {
		accessKey = c.AccessKey
		secretKey = c.SecretKey
	}
	if accessKey == "" || secretKey == "" {
		return storedConfig{}, api.Fail(api.CodeParams, "请同时填写访问密钥 ID 和密钥")
	}
	return storedConfig{
		Enabled:   true,
		Provider:  provider,
		Bucket:    bucket,
		Region:    region,
		Endpoint:  endpoint,
		AccountID: accountID,
		PublicURL: publicURL,
		AccessKey: accessKey,
		SecretKey: secretKey,
	}, nil
}

func clean(v *string) string {
	if v == nil {
		return ""
	}
	return strings.TrimSpace(*v)
}

func validateHTTPURL(raw *string, label string) (string, error) {
	u := clean(raw)
	if u == "" {
		return "", nil
	}
	if len(utf16.Encode([]rune(u))) > 1024 {
		return "", api.Fail(api.CodeParams, label+"过长")
	}
	invalid := api.Fail(api.CodeParams, label+"应为不含账号、参数和片段的 HTTP 或 HTTPS 地址")
	if strings.ContainsAny(u, " \t\r\n?#") {
		return "", invalid
	}
	parsed, err := url.Parse(u)
	if err != nil {
		return "", invalid
	}
	scheme := strings.ToLower(parsed.Scheme)
	if (scheme != "http" && scheme != "https") || parsed.Hostname() == "" || parsed.User != nil {
		return "", invalid
	}
	if portStr := parsed.Port(); portStr != "" {
		port, err := strconv.Atoi(portStr)
		if err != nil || port <= 0 || port > 65535 {
			return "", invalid
		}
	}
	return strings.TrimRight(u, "/"), nil
}

// Available 返回对象存储是否已启用并可用。
func (s *Store) Available(_ context.Context) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.Enabled && !s.loadFailed
}

// Upload 上传对象并返回访问 URL。
func (s *Store) Upload(ctx context.Context, key string, body io.Reader, size int64, contentType string) (string, error) {
	s.mu.RLock()
	cfg := s.current
	failed := s.loadFailed
	s.mu.RUnlock()

	if !cfg.Enabled || failed {
		return "", errors.New("对象存储服务不可用")
	}
	if strings.TrimSpace(contentType) == "" {
		contentType = DetectContentType(key)
	}

	reqCtx := ctx
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		reqCtx, cancel = context.WithTimeout(ctx, uploadTimeout)
		defer cancel()
	}

	var err error
	if cfg.Provider == "COS" {
		err = s.putCOS(reqCtx, cfg, key, body, size, contentType)
	} else {
		err = s.putS3(reqCtx, cfg, key, body, size, contentType)
	}
	if err != nil {
		slog.Error("上传对象失败", "provider", cfg.Provider)
		return "", err
	}

	baseURL := cfg.PublicURL
	if baseURL == "" {
		baseURL = "/" + cfg.Bucket
	}
	return baseURL + "/" + encodePath(key), nil
}

func (s *Store) putS3(ctx context.Context, cfg storedConfig, key string, body io.Reader, size int64, contentType string) error {
	endpoint := cfg.Endpoint
	if endpoint == "" {
		endpoint = fmt.Sprintf("https://%s.r2.cloudflarestorage.com", cfg.AccountID)
	}
	region := cfg.Region
	if cfg.Provider == "R2" {
		region = "auto"
	}
	payloadHash, err := hashPayload(body)
	if err != nil {
		return err
	}

	trimmedKey := strings.TrimPrefix(key, "/")
	targetURL := strings.TrimRight(endpoint, "/") + "/" + cfg.Bucket + "/" + encodePath(trimmedKey)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, targetURL, body)
	if err != nil {
		return err
	}
	if size >= 0 {
		req.ContentLength = size
	}
	req.Header.Set("Content-Type", contentType)
	signS3(req, region, cfg.AccessKey, cfg.SecretKey, payloadHash, time.Now())

	resp, err := s.client.Do(req)
	if err != nil {
		return errors.New("上传请求失败")
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("对象存储返回异常状态码：%d", resp.StatusCode)
	}
	return nil
}

func (s *Store) putCOS(ctx context.Context, cfg storedConfig, key string, body io.Reader, size int64, contentType string) error {
	var base string
	if s.cosEndpoint != nil {
		base = strings.TrimRight(s.cosEndpoint(cfg.Bucket, cfg.Region), "/")
	} else {
		base = fmt.Sprintf("https://%s.cos.%s.myqcloud.com", cfg.Bucket, cfg.Region)
	}
	trimmedKey := strings.TrimPrefix(key, "/")
	targetURL := base + "/" + encodePath(trimmedKey)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, targetURL, body)
	if err != nil {
		return err
	}
	if size >= 0 {
		req.ContentLength = size
	}
	req.Header.Set("Content-Type", contentType)
	signCOS(req, "/"+trimmedKey, cfg.AccessKey, cfg.SecretKey, time.Now())

	resp, err := s.client.Do(req)
	if err != nil {
		return errors.New("上传请求失败")
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("COS 返回异常状态码：%d", resp.StatusCode)
	}
	return nil
}

func (s *Store) handleUpload(w http.ResponseWriter, r *http.Request) (any, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBytes)
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		return nil, api.Fail(api.CodeParams, "请选择要上传的文件")
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()

	file, header, err := r.FormFile("file")
	if err != nil {
		return nil, api.Fail(api.CodeParams, "请选择要上传的文件")
	}
	defer file.Close()

	if header.Size == 0 {
		return nil, api.Fail(api.CodeParams, "请选择要上传的文件")
	}
	if header.Size > maxFileBytes {
		return nil, api.Fail(api.CodeParams, "文件大小超出限制")
	}
	if !s.Available(r.Context()) {
		return nil, api.Fail(api.CodeSystem, "对象存储服务不可用")
	}

	key := buildObjectKey(header.Filename, time.Now().UnixMilli())
	uploadedURL, err := s.Upload(r.Context(), key, file, header.Size, DetectContentType(key))
	if err != nil || uploadedURL == "" {
		return nil, api.Fail(api.CodeSystem, "文件上传失败")
	}
	return uploadedURL, nil
}

func buildObjectKey(originalFilename string, nowMillis int64) string {
	ts := strconv.FormatInt(nowMillis, 10)
	if strings.TrimSpace(originalFilename) == "" {
		return ts
	}
	if lastDot := strings.LastIndex(originalFilename, "."); lastDot > 0 {
		return originalFilename[:lastDot] + "_" + ts + originalFilename[lastDot:]
	}
	return originalFilename + "_" + ts
}

// DetectContentType 按文件扩展名推断内容类型，与 Java 版 ObjectStorageContentTypeUtils 一致。
func DetectContentType(key string) string {
	if strings.TrimSpace(key) == "" {
		return "application/octet-stream"
	}
	lower := strings.ToLower(key)
	switch {
	case strings.HasSuffix(lower, ".png"):
		return "image/png"
	case strings.HasSuffix(lower, ".webp"):
		return "image/webp"
	case strings.HasSuffix(lower, ".jpg"), strings.HasSuffix(lower, ".jpeg"):
		return "image/jpeg"
	case strings.HasSuffix(lower, ".gif"):
		return "image/gif"
	default:
		return "application/octet-stream"
	}
}
