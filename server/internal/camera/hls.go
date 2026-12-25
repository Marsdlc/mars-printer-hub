package camera

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
)

const (
	playlistName          = "stream.m3u8"
	segmentPattern        = "segment_%05d.ts"
	startupBufferSegments = 2
	// 直接封装只能在关键帧处切片，间隔超过这个值时打开慢、延迟大，改为转码
	maxCopySegment = 3 * time.Second
	// 直接封装时，连上视频源后最多等这么久
	copyTimeout = 5 * time.Second
	stopGrace   = 2 * time.Second
)

var (
	hlsDevicePattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	// ffmpeg 对输入画面的说明，例如 Stream #0:0: Video: h264 (High), yuv420p(progressive), 1680x1080
	videoPattern = regexp.MustCompile(`: Video: ([^\n]+)\n`)
	// 浏览器普遍能播放的画面：H.264，8 位 4:2:0
	playablePattern = regexp.MustCompile(`^h264\b.*\byuvj?420p\b`)
	hlsFilePattern  = regexp.MustCompile(`^(stream\.m3u8|segment_[0-9]+\.ts)$`)
)

type hlsStream struct {
	deviceID string
	dir      string
	// copying 表示不转码，只把画面重新封装成 HLS。
	copying bool
	// stopping 表示由本程序主动结束，不是 ffmpeg 出错退出。
	stopping   atomic.Bool
	input      inputInfo
	cmd        *exec.Cmd
	done       chan struct{}
	startedAt  time.Time
	lastAccess atomic.Int64
	viewers    int
}

func (st *hlsStream) touch() {
	st.lastAccess.Store(time.Now().UnixMilli())
}

func (st *hlsStream) alive() bool {
	select {
	case <-st.done:
		return false
	default:
		return true
	}
}

func (s *Service) printerRTSPURL(ip, accessCode string) string {
	return fmt.Sprintf("rtsps://%s:%s@%s/streaming/live/1",
		defaultUsername, accessCode, net.JoinHostPort(strings.TrimSpace(ip), strconv.Itoa(s.rtspPort)))
}

// inputInfo 从 ffmpeg 的输出中找出画面编码。输出里有带访问码的地址，只在内存中查找，不写日志。
type inputInfo struct {
	mu    sync.Mutex
	text  []byte
	video string
}

func (i *inputInfo) Write(data []byte) (int, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.video == "" && len(i.text) < 64<<10 {
		i.text = append(i.text, data...)
		if match := videoPattern.FindSubmatch(i.text); match != nil {
			i.video, i.text = string(match[1]), nil
		}
	}
	return len(data), nil
}

// Video 返回画面说明，还没有连上视频源时为空。
func (i *inputInfo) Video() string {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.video
}

// startAndWaitHLS 优先直接封装，不占用 CPU。画面不适合浏览器播放时改为转码，并记住这个选择。
func (s *Service) startAndWaitHLS(ctx context.Context, deviceID, sourceURL string) (string, error) {
	for {
		st, err := s.acquireHLS(deviceID, sourceURL)
		if err != nil {
			return "", api.Fail(api.CodeDeviceProtocol, "无法启动流媒体")
		}
		if s.waitForPlaylist(ctx, st) {
			st.touch()
			return "/hls/" + deviceID + "/" + playlistName, nil
		}
		if ctx.Err() == nil && s.switchToTranscode(st, sourceURL) {
			continue
		}
		failed := !st.alive() && st.input.Video() == ""
		s.releaseHLS(deviceID, false)
		if failed {
			slog.Error("ffmpeg 无法打开视频源", "deviceId", deviceID)
			return "", api.Fail(api.CodeDeviceProtocol, "无法启动流媒体")
		}
		return "", api.Fail(api.CodeOperation, noVideoMessage)
	}
}

// switchToTranscode 结束直接封装的推流并返回 true，调用方应重新启动。没有连上视频源时转码也没有用，返回 false。
func (s *Service) switchToTranscode(st *hlsStream, sourceURL string) bool {
	s.hlsMu.Lock()
	switch {
	case !st.copying:
		s.hlsMu.Unlock()
		return false
	case s.transcode[sourceURL]:
		// 另一个观看者已经切换
		s.hlsMu.Unlock()
		return true
	case st.input.Video() == "" || st.stopping.Load():
		s.hlsMu.Unlock()
		return false
	}
	s.transcode[sourceURL] = true
	if s.hlsStreams[st.deviceID] == st {
		delete(s.hlsStreams, st.deviceID)
	}
	s.hlsMu.Unlock()
	slog.Info("画面不能直接播放，改为转码", "deviceId", st.deviceID, "video", st.input.Video())
	s.terminateStream(st)
	return true
}

// acquireHLS 复用已有推流或启动新的 ffmpeg 进程；多人观看同一台打印机共用一路。
func (s *Service) acquireHLS(deviceID, sourceURL string) (*hlsStream, error) {
	if err := validateStreamSource(sourceURL); err != nil {
		return nil, err
	}
	if !hlsDevicePattern.MatchString(deviceID) {
		return nil, errors.New("设备 ID 格式不正确")
	}

	s.hlsMu.Lock()
	defer s.hlsMu.Unlock()
	if existing := s.hlsStreams[deviceID]; existing != nil && existing.alive() {
		existing.viewers++
		existing.touch()
		return existing, nil
	}

	// 每次推流用新目录，上一个 ffmpeg 还没有完全退出时也不会互相影响
	s.generation++
	dir := filepath.Join(s.hlsRoot, deviceID+"-"+strconv.FormatUint(s.generation, 10))
	if err := prepareOutputDir(dir); err != nil {
		slog.Error("无法创建 HLS 目录", "deviceId", deviceID)
		return nil, err
	}
	st := &hlsStream{
		deviceID:  deviceID,
		dir:       dir,
		copying:   !s.transcode[sourceURL],
		done:      make(chan struct{}),
		startedAt: time.Now(),
		viewers:   1,
	}
	cmd := exec.Command(s.ffmpegPath, s.buildFFmpegHLSArgs(sourceURL, dir, st.copying)...)
	cmd.Dir = dir
	cmd.Env = envWithoutProxy()
	cmd.Stderr = &st.input
	cmd.WaitDelay = stopGrace
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		slog.Error("启动 ffmpeg 失败", "deviceId", deviceID)
		_ = os.RemoveAll(dir)
		return nil, err
	}
	st.cmd = cmd
	st.touch()
	s.hlsStreams[deviceID] = st

	s.wg.Go(func() {
		err := cmd.Wait()
		close(st.done)
		if err != nil && !st.stopping.Load() {
			slog.Warn("ffmpeg 意外退出", "deviceId", deviceID)
		}
		s.hlsMu.Lock()
		if s.hlsStreams[deviceID] == st {
			delete(s.hlsStreams, deviceID)
		}
		s.hlsMu.Unlock()
		_ = os.RemoveAll(dir)
	})
	return st, nil
}

// waitForPlaylist 等待播放列表可用。直接封装时发现画面不适合浏览器播放，立刻返回 false。
func (s *Service) waitForPlaylist(ctx context.Context, st *hlsStream) bool {
	required := min(startupBufferSegments, max(s.playlistSize, 1))
	deadline := time.NewTimer(s.readyTimeout)
	defer deadline.Stop()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()

	var opened time.Time
	for {
		segments := playlistSegments(filepath.Join(st.dir, playlistName))
		if video := st.input.Video(); st.copying && video != "" {
			if opened.IsZero() {
				opened = time.Now()
			}
			if !playablePattern.MatchString(video) || len(segments) == 0 && time.Since(opened) > copyTimeout {
				return false
			}
		}
		if st.copying && slices.ContainsFunc(segments, func(d time.Duration) bool { return d > maxCopySegment }) {
			return false
		}
		if len(segments) >= required {
			return true
		}
		st.touch()
		select {
		case <-st.done:
			return false
		case <-ctx.Done():
			return false
		case <-deadline.C:
			slog.Warn("HLS 播放列表等待超时", "deviceId", st.deviceID)
			return false
		case <-ticker.C:
		}
	}
}

// releaseHLS 减少观看者计数；没有观看者或强制停止时立刻结束 ffmpeg。
func (s *Service) releaseHLS(deviceID string, force bool) {
	s.hlsMu.Lock()
	st := s.hlsStreams[deviceID]
	if st == nil {
		s.hlsMu.Unlock()
		return
	}
	if !force {
		st.viewers--
		if st.viewers > 0 {
			s.hlsMu.Unlock()
			return
		}
	}
	delete(s.hlsStreams, deviceID)
	s.hlsMu.Unlock()

	s.terminateStream(st)
}

func (s *Service) terminateStream(st *hlsStream) {
	st.stopping.Store(true)
	if !st.alive() {
		return
	}
	// 终止整个进程组，防止子进程残留。
	_ = syscall.Kill(-st.cmd.Process.Pid, syscall.SIGTERM)
	select {
	case <-st.done:
		return
	case <-time.After(stopGrace):
	}
	_ = syscall.Kill(-st.cmd.Process.Pid, syscall.SIGKILL)
	<-st.done
}

func (s *Service) runWatchdog() {
	ticker := time.NewTicker(s.watchdogTick)
	defer ticker.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
			s.checkStalledAndIdleStreams()
		}
	}
}

func (s *Service) checkStalledAndIdleStreams() {
	now := time.Now()
	stallLimit := max(s.stallTimeout, 3*time.Second)

	s.hlsMu.Lock()
	var stale []*hlsStream
	for deviceID, st := range s.hlsStreams {
		if !st.alive() {
			delete(s.hlsStreams, deviceID)
			continue
		}
		// 还没有画面时可能在等第一个关键帧，由 waitForPlaylist 限制时间
		lastProgress := st.startedAt.Add(max(s.readyTimeout-stallLimit, 0))
		if info, err := os.Stat(filepath.Join(st.dir, playlistName)); err == nil && info.ModTime().After(lastProgress) {
			lastProgress = info.ModTime()
		}
		if now.Sub(lastProgress) > stallLimit {
			slog.Warn("HLS 播放列表长时间未更新，结束 ffmpeg", "deviceId", deviceID)
			delete(s.hlsStreams, deviceID)
			stale = append(stale, st)
			continue
		}
		lastSeen := time.UnixMilli(st.lastAccess.Load())
		if s.idleTimeout > 0 && now.Sub(lastSeen) > s.idleTimeout {
			slog.Info("HLS 长时间无观看者访问，结束 ffmpeg", "deviceId", deviceID)
			delete(s.hlsStreams, deviceID)
			stale = append(stale, st)
		}
	}
	s.hlsMu.Unlock()

	for _, st := range stale {
		s.terminateStream(st)
	}
}

func (s *Service) isHLSRunning(deviceID string) bool {
	s.hlsMu.Lock()
	defer s.hlsMu.Unlock()
	st := s.hlsStreams[deviceID]
	return st != nil && st.alive()
}

// inputArgs 返回打开视频源的参数。
func inputArgs(sourceURL string) []string {
	lower := strings.ToLower(sourceURL)
	switch {
	case strings.HasPrefix(lower, "rtsps://"):
		// 打印机使用自签名证书，而 ffmpeg 9 起默认校验证书
		return []string{"-rtsp_transport", "tcp", "-tls_verify", "0", "-i", sourceURL}
	case strings.HasPrefix(lower, "rtsp://"):
		return []string{"-rtsp_transport", "tcp", "-i", sourceURL}
	}
	return []string{"-i", sourceURL}
}

func (s *Service) buildFFmpegHLSArgs(sourceURL, dir string, copying bool) []string {
	args := append([]string{"-y", "-nostats", "-fflags", "nobuffer", "-flags", "low_delay"}, inputArgs(sourceURL)...)
	args = append(args, "-an", "-flush_packets", "1")
	segment := float64(max(s.segmentDuration, 1))
	if copying {
		// 打印机的关键帧间隔可能略小于 1 秒，按整秒切片会错过，要多等一个间隔
		segment -= 0.1
		args = append(args, "-c:v", "copy")
	} else {
		args = append(args,
			"-fps_mode", "passthrough",
			"-c:v", "libx264",
			"-pix_fmt", "yuv420p",
			"-preset", "veryfast",
			"-tune", "zerolatency",
			"-g", "30",
			"-keyint_min", "30",
			"-sc_threshold", "0",
		)
	}
	return append(args,
		"-f", "hls",
		"-hls_time", strconv.FormatFloat(segment, 'f', -1, 64),
		"-hls_list_size", strconv.Itoa(max(s.playlistSize, 1)),
		"-hls_allow_cache", "0",
		"-hls_flags", "delete_segments+independent_segments+temp_file+omit_endlist",
		"-hls_init_time", "0",
		"-hls_segment_filename", filepath.Join(dir, segmentPattern),
		filepath.Join(dir, playlistName),
	)
}

func (s *Service) handleHLSFile(w http.ResponseWriter, r *http.Request) (any, error) {
	deviceID := r.PathValue("deviceId")
	file := r.PathValue("file")
	if !hlsDevicePattern.MatchString(deviceID) || !hlsFilePattern.MatchString(file) {
		return nil, api.StatusError(http.StatusNotFound)
	}
	if _, err := s.printers.OwnedDevice(r.Context(), deviceID); err != nil {
		var business *api.Error
		if errors.As(err, &business) && (business.Code == api.CodeNoAuth || business.Code == api.CodeNotFound) {
			w.WriteHeader(http.StatusNotFound)
			return api.Raw, nil
		}
		return nil, err
	}

	// 刷新活跃观看时间，避免空闲看门狗误停正在播放的流。
	s.hlsMu.Lock()
	st := s.hlsStreams[deviceID]
	s.hlsMu.Unlock()
	if st == nil {
		w.WriteHeader(http.StatusNotFound)
		return api.Raw, nil
	}
	st.touch()

	dir := st.dir
	dirInfo, err := os.Lstat(dir)
	if err != nil || dirInfo.Mode()&os.ModeSymlink != 0 || !dirInfo.IsDir() {
		w.WriteHeader(http.StatusNotFound)
		return api.Raw, nil
	}
	fullPath := filepath.Join(dir, file)
	fileInfo, err := os.Lstat(fullPath)
	if err != nil || !fileInfo.Mode().IsRegular() {
		w.WriteHeader(http.StatusNotFound)
		return api.Raw, nil
	}
	f, err := os.Open(fullPath)
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		return api.Raw, nil
	}
	defer f.Close()

	contentType := "video/mp2t"
	if strings.HasSuffix(file, ".m3u8") {
		contentType = "application/vnd.apple.mpegurl"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Length", strconv.FormatInt(fileInfo.Size(), 10))
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, f)
	return api.Raw, nil
}

func prepareOutputDir(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		_ = os.RemoveAll(filepath.Join(dir, entry.Name()))
	}
	return nil
}

// playlistSegments 返回播放列表中每个切片的时长。
func playlistSegments(playlist string) (segments []time.Duration) {
	data, _ := os.ReadFile(playlist)
	for line := range strings.Lines(string(data)) {
		if text, ok := strings.CutPrefix(line, "#EXTINF:"); ok {
			text, _, _ = strings.Cut(text, ",")
			seconds, _ := strconv.ParseFloat(text, 64)
			segments = append(segments, time.Duration(seconds*float64(time.Second)))
		}
	}
	return segments
}
