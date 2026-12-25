// Package camera 管理打印机直播流（RTSP 转 HLS、6000 端口 TLS MJPEG）与 WebP 截图。
package camera

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/bambu"
	"github.com/Marsdlc/mars-printer-hub/server/internal/config"
	"github.com/Marsdlc/mars-printer-hub/server/internal/printer"
	"github.com/Marsdlc/mars-printer-hub/server/internal/settings"
)

const (
	liveviewDisabledMessage = "打印机未开启局域网实时画面，请在打印机的网络设置中开启 LAN Only Liveview 后重试"
	noVideoMessage          = "摄像头已连接但暂无画面，请稍后重试；如果 Bambu Studio 或 Bambu Handy 正在查看实时画面，请先关闭"

	defaultImagePort = 6000
	defaultRTSPPort  = 322
	defaultUsername  = "bblp"

	defaultSegmentDuration = 1
	defaultPlaylistSize    = 3
	defaultStartupProbe    = 3 * time.Second
	defaultReadyTimeout    = 10 * time.Second
	defaultStallTimeout    = 8 * time.Second
	defaultIdleTimeout     = 15 * time.Second
	defaultCleanupDelay    = 2 * time.Second
	defaultWatchdogTick    = 2 * time.Second
	defaultFrameInterval   = 2 * time.Second
	defaultLightDelay      = 5 * time.Second
	defaultSwitchTimeout   = 6 * time.Second
	defaultSwitchPushAll   = 1500 * time.Millisecond
	defaultSwitchPoll      = 300 * time.Millisecond
)

// Dependencies 是摄像头模块依赖的其他能力。
type Dependencies struct {
	Config        config.Config
	Printers      *printer.Store
	Settings      *settings.Store
	Status        func(deviceID string) *bambu.Status
	Send          func(deviceID string, command any) error
	RequestStatus func(deviceID string) error
}

// StreamView 是返回给前端的统一流信息，字段与 Java 版 DeviceStreamVO 一致。
type StreamView struct {
	StreamType      string   `json:"streamType"`
	URL             string   `json:"url"`
	FPS             *float64 `json:"fps"`
	LatencyHint     string   `json:"latencyHint"`
	LiveviewCamera  *string  `json:"liveviewCamera"`
	LiveviewCameras []string `json:"liveviewCameras"`
}

// Service 管理直播流与截图。
type Service struct {
	deps Dependencies

	ffmpegPath      string
	hlsRoot         string
	imagePort       int
	rtspPort        int
	segmentDuration int
	playlistSize    int
	startupProbe    time.Duration
	readyTimeout    time.Duration
	stallTimeout    time.Duration
	idleTimeout     time.Duration
	cleanupDelay    time.Duration
	watchdogTick    time.Duration
	frameInterval   time.Duration
	lightDelay      time.Duration
	switchTimeout   time.Duration
	switchPushAll   time.Duration
	switchPoll      time.Duration

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	hlsMu       sync.Mutex
	hlsStreams  map[string]*hlsStream
	generations map[string]uint64

	mjpegMu       sync.Mutex
	mjpegHubs     map[string]*mjpegHub
	nextViewerSeq uint64
}

// NewService 创建摄像头服务并启动停流/空闲看门狗。
func NewService(ctx context.Context, deps Dependencies) *Service {
	svcCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	s := &Service{
		deps:            deps,
		ffmpegPath:      "ffmpeg",
		hlsRoot:         filepath.Join(os.TempDir(), "mars-printer-hub", "hls"),
		imagePort:       defaultImagePort,
		rtspPort:        defaultRTSPPort,
		segmentDuration: defaultSegmentDuration,
		playlistSize:    defaultPlaylistSize,
		startupProbe:    defaultStartupProbe,
		readyTimeout:    defaultReadyTimeout,
		stallTimeout:    defaultStallTimeout,
		idleTimeout:     defaultIdleTimeout,
		cleanupDelay:    defaultCleanupDelay,
		watchdogTick:    defaultWatchdogTick,
		frameInterval:   defaultFrameInterval,
		lightDelay:      defaultLightDelay,
		switchTimeout:   defaultSwitchTimeout,
		switchPushAll:   defaultSwitchPushAll,
		switchPoll:      defaultSwitchPoll,
		ctx:             svcCtx,
		cancel:          cancel,
		hlsStreams:      map[string]*hlsStream{},
		generations:     map[string]uint64{},
		mjpegHubs:       map[string]*mjpegHub{},
	}
	s.wg.Go(s.runWatchdog)
	return s
}

// Close 停止所有直播流并等待所有 ffmpeg 子进程和协程退出。
func (s *Service) Close() {
	s.cancel()

	// 停止所有 HLS 推流
	s.hlsMu.Lock()
	streams := make([]*hlsStream, 0, len(s.hlsStreams))
	for _, st := range s.hlsStreams {
		streams = append(streams, st)
	}
	s.hlsStreams = map[string]*hlsStream{}
	s.hlsMu.Unlock()
	for _, st := range streams {
		s.terminateStream(st)
		_ = os.RemoveAll(st.dir)
	}

	// 停止所有 MJPEG 共享流
	s.mjpegMu.Lock()
	hubs := make([]*mjpegHub, 0, len(s.mjpegHubs))
	for _, hub := range s.mjpegHubs {
		hubs = append(hubs, hub)
	}
	s.mjpegHubs = map[string]*mjpegHub{}
	s.mjpegMu.Unlock()
	for _, hub := range hubs {
		hub.closeAll()
	}

	s.wg.Wait()
}

// Register 注册直播流与 HLS 文件接口。
func (s *Service) Register(router *api.Router) {
	router.Handle("GET /api/device/stream", s.handleStreamInfo)
	router.Handle("GET /api/device/stream/content", s.handleStreamContent)
	router.Handle("POST /api/device/stream/disconnect/{deviceId}", s.handleDisconnect)
	router.Handle("POST /api/device/stream/camera/{deviceId}", s.handleSwitchCamera)
	router.Handle("GET /api/hls/{deviceId}/{file}", s.handleHLSFile)
}

func (s *Service) currentStatus(deviceID string) *bambu.Status {
	if s.deps.Status == nil {
		return nil
	}
	return s.deps.Status(deviceID)
}

func (s *Service) ownedPrinter(ctx context.Context, deviceID string) (*printer.Printer, error) {
	p, err := s.deps.Printers.ByDeviceID(ctx, deviceID)
	switch {
	case err != nil:
		return nil, err
	case p == nil:
		return nil, api.Fail(api.CodeNotFound, "打印机不存在")
	case p.UserID != api.UserID(ctx):
		return nil, api.Fail(api.CodeNoAuth, "无操作权限")
	}
	return p, nil
}

func (s *Service) handleStreamInfo(_ http.ResponseWriter, r *http.Request) (any, error) {
	if !r.URL.Query().Has("deviceId") {
		return nil, api.StatusError(http.StatusBadRequest)
	}
	deviceID := r.URL.Query().Get("deviceId")
	if strings.TrimSpace(deviceID) == "" {
		return nil, api.Fail(api.CodeParams, "设备 ID 不能为空")
	}
	if !s.deps.Config.Intranet {
		return nil, api.Fail(api.CodeSystem, "该功能仅内网部署可用")
	}
	p, err := s.ownedPrinter(r.Context(), deviceID)
	if err != nil {
		return nil, err
	}

	// 自定义 RTSP 摄像头优先走 HLS
	if !api.Blank(p.CustomCameraRTSPURL) {
		url, err := s.startAndWaitHLS(r.Context(), p.DeviceID, strings.TrimSpace(*p.CustomCameraRTSPURL))
		if err != nil {
			return nil, err
		}
		return StreamView{
			StreamType:  "hls",
			URL:         url,
			LatencyHint: "low",
		}, nil
	}

	if preferMJPEG(p.ModelCode()) {
		fps := 0.5
		return StreamView{
			StreamType:  "mjpeg",
			URL:         "/device/stream/content?deviceId=" + p.DeviceID,
			FPS:         &fps,
			LatencyHint: "medium",
		}, nil
	}

	var ipcam *bambu.Camera
	if st := s.currentStatus(p.DeviceID); st != nil {
		ipcam = st.Ipcam
	}
	if ipcam != nil && ipcam.Disabled() {
		return nil, api.Fail(api.CodeOperation, liveviewDisabledMessage)
	}
	if api.Blank(p.IPAddress) || api.Blank(p.AccessCode) {
		return nil, api.Fail(api.CodeDeviceProtocol, "无法启动流媒体")
	}

	hlsURL, err := s.startAndWaitHLS(r.Context(), p.DeviceID, s.printerRTSPURL(*p.IPAddress, *p.AccessCode))
	if err != nil {
		return nil, err
	}
	view := StreamView{
		StreamType:  "hls",
		URL:         hlsURL,
		LatencyHint: "low",
	}
	if ipcam != nil {
		if cur := ipcam.Current(); cur != "" {
			view.LiveviewCamera = &cur
		}
		view.LiveviewCameras = ipcam.Options()
	}
	return view, nil
}

func (s *Service) handleDisconnect(_ http.ResponseWriter, r *http.Request) (any, error) {
	deviceID := r.PathValue("deviceId")
	if strings.TrimSpace(deviceID) == "" {
		return nil, api.Fail(api.CodeParams, "设备 ID 不能为空")
	}
	if !s.deps.Config.Intranet {
		return nil, api.Fail(api.CodeSystem, "该功能仅内网部署可用")
	}
	p, err := s.ownedPrinter(r.Context(), deviceID)
	if err != nil {
		return nil, err
	}

	streamType := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("type")))
	if streamType == "" {
		streamType = "auto"
	}
	userID := api.UserID(r.Context())
	switch streamType {
	case "hls":
		s.releaseHLS(p.DeviceID, false)
		return true, nil
	case "mjpeg":
		s.disconnectMJPEG(userID, p.DeviceID)
		return true, nil
	case "all":
		s.disconnectMJPEG(userID, p.DeviceID)
		s.releaseHLS(p.DeviceID, false)
		return true, nil
	case "auto":
		if api.Blank(p.CustomCameraRTSPURL) && preferMJPEG(p.ModelCode()) {
			s.disconnectMJPEG(userID, p.DeviceID)
		} else {
			s.releaseHLS(p.DeviceID, false)
		}
		return true, nil
	default:
		return false, nil
	}
}

func (s *Service) handleSwitchCamera(_ http.ResponseWriter, r *http.Request) (any, error) {
	deviceID := r.PathValue("deviceId")
	if strings.TrimSpace(deviceID) == "" {
		return nil, api.Fail(api.CodeParams, "设备 ID 不能为空")
	}
	if !r.URL.Query().Has("camera") {
		return nil, api.StatusError(http.StatusBadRequest)
	}
	cam := r.URL.Query().Get("camera")
	if strings.TrimSpace(cam) == "" {
		return nil, api.Fail(api.CodeParams, "摄像头不能为空")
	}
	if !s.deps.Config.Intranet {
		return nil, api.Fail(api.CodeSystem, "该功能仅内网部署可用")
	}
	p, err := s.ownedPrinter(r.Context(), deviceID)
	if err != nil {
		return nil, err
	}

	st := s.currentStatus(p.DeviceID)
	// H3C、P3C 等料架机型禁止发送任何控制指令，包括切换摄像头。
	if st.UsesToolRack(p.ModelCode(), p.DeviceID) {
		return nil, api.Fail(api.CodeForbidden, "该机型的设备写入待真机验证")
	}
	if !api.Blank(p.CustomCameraRTSPURL) {
		return nil, api.Fail(api.CodeOperation, "已配置自定义摄像头地址，无法切换打印机摄像头")
	}

	var ipcam *bambu.Camera
	if st != nil {
		ipcam = st.Ipcam
	}
	if ipcam == nil || len(ipcam.Options()) <= 1 {
		return nil, api.Fail(api.CodeOperation, "该打印机没有可切换的摄像头")
	}
	if ipcam.Disabled() {
		return nil, api.Fail(api.CodeOperation, liveviewDisabledMessage)
	}
	cameraID, ok := cameraNameToID(cam)
	if !ok || !slices.Contains(ipcam.SupportLiveviewCams, cameraID) {
		return nil, api.Fail(api.CodeParams, "该打印机没有这个摄像头")
	}
	if ipcam.CurrentLiveview.Is(cameraID) {
		return cam, nil
	}
	if s.deps.Send == nil {
		return nil, api.Fail(api.CodeDeviceProtocol, "发送消息失败")
	}

	command := map[string]any{
		"camera": map[string]any{
			"sequence_id": "0",
			"command":     "change_liveview_cam_idx",
			"camera_id":   cameraID,
			"peer_name":   "studio",
			"version":     1,
		},
	}
	if err := s.deps.Send(p.DeviceID, command); err != nil {
		return nil, err
	}
	if !s.waitForCamera(r.Context(), p.DeviceID, cameraID) {
		return nil, api.Fail(api.CodeOperation, "打印机未确认切换摄像头，请稍后重试")
	}
	// 切换后 RTSP 会话不再送帧，强制结束旧推流让前端重新拉流。
	s.releaseHLS(p.DeviceID, true)
	return cam, nil
}

func (s *Service) waitForCamera(ctx context.Context, deviceID string, cameraID int) bool {
	start := time.Now()
	pushAllSent := false
	for time.Since(start) < s.switchTimeout {
		if st := s.currentStatus(deviceID); st != nil && st.Ipcam != nil && st.Ipcam.CurrentLiveview.Is(cameraID) {
			return true
		}
		if !pushAllSent && time.Since(start) >= s.switchPushAll {
			pushAllSent = true
			if s.deps.RequestStatus != nil {
				if err := s.deps.RequestStatus(deviceID); err != nil {
					slog.Warn("切换摄像头后请求全量状态失败", "deviceId", deviceID)
				}
			}
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(s.switchPoll):
		}
	}
	slog.Warn("切换摄像头超时未确认", "deviceId", deviceID, "cameraId", cameraID)
	return false
}

func cameraNameToID(name string) (int, bool) {
	switch name {
	case "main":
		return 4, true
	case "birdseye":
		return 5, true
	default:
		return 0, false
	}
}

func preferMJPEG(modelCode string) bool {
	m := bambu.FindModel(modelCode)
	return m == bambu.A1 || m == bambu.A1Mini || m == bambu.P1P || m == bambu.P1S
}

var proxyEnvKeys = []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy"}

func envWithoutProxy() []string {
	raw := os.Environ()
	filtered := make([]string, 0, len(raw))
	for _, entry := range raw {
		key, _, _ := strings.Cut(entry, "=")
		if slices.Contains(proxyEnvKeys, key) {
			continue
		}
		filtered = append(filtered, entry)
	}
	return filtered
}

var errInvalidStreamURL = errors.New("无效的视频流地址")

func validateStreamSource(source string) error {
	if strings.TrimSpace(source) == "" || strings.HasPrefix(source, "-") || strings.ContainsRune(source, 0) {
		return errInvalidStreamURL
	}
	return nil
}
