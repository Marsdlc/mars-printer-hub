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
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
)

const (
	playlistName          = "stream.m3u8"
	segmentPattern        = "segment_%05d.ts"
	startupBufferSegments = 2
)

var (
	hlsDevicePattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	hlsFilePattern   = regexp.MustCompile(`^(stream\.m3u8|segment_[0-9]+\.ts)$`)
)

type hlsStream struct {
	deviceID   string
	dir        string
	generation uint64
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

func (s *Service) startAndWaitHLS(ctx context.Context, deviceID, sourceURL string) (string, error) {
	st, err := s.acquireHLS(ctx, deviceID, sourceURL)
	if err != nil {
		return "", api.Fail(api.CodeDeviceProtocol, "无法启动流媒体")
	}
	minSegments := min(startupBufferSegments, max(s.playlistSize, 1))
	if !s.waitForReadyPlaylist(ctx, st, minSegments) {
		s.releaseHLS(deviceID, false)
		return "", api.Fail(api.CodeOperation, noVideoMessage)
	}
	st.touch()
	return "/hls/" + deviceID + "/" + playlistName, nil
}

// acquireHLS 复用已有推流或启动新的 ffmpeg 进程；多人观看同一台打印机共用一路。
func (s *Service) acquireHLS(ctx context.Context, deviceID, sourceURL string) (*hlsStream, error) {
	if err := validateStreamSource(sourceURL); err != nil {
		return nil, err
	}
	if !hlsDevicePattern.MatchString(deviceID) {
		return nil, errors.New("设备 ID 格式不正确")
	}

	s.hlsMu.Lock()
	if existing := s.hlsStreams[deviceID]; existing != nil && existing.alive() {
		existing.viewers++
		existing.touch()
		s.hlsMu.Unlock()
		return existing, nil
	}

	s.generations[deviceID]++
	gen := s.generations[deviceID]
	dir := filepath.Join(s.hlsRoot, deviceID)
	if err := prepareOutputDir(dir); err != nil {
		s.hlsMu.Unlock()
		slog.Error("无法创建 HLS 目录", "deviceId", deviceID)
		return nil, err
	}

	args := s.buildFFmpegHLSArgs(sourceURL, filepath.Join(dir, playlistName), filepath.Join(dir, segmentPattern))
	cmd := exec.Command(s.ffmpegPath, args...)
	cmd.Dir = dir
	cmd.Env = envWithoutProxy()
	// 丢弃标准输出和错误输出，避免 ffmpeg 回显带访问码的 RTSP 地址。
	cmd.Stdout = nil
	cmd.Stderr = nil
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	if err := cmd.Start(); err != nil {
		s.hlsMu.Unlock()
		slog.Error("启动 ffmpeg 失败", "deviceId", deviceID)
		s.scheduleCleanup(deviceID, dir, gen)
		return nil, err
	}

	st := &hlsStream{
		deviceID:   deviceID,
		dir:        dir,
		generation: gen,
		cmd:        cmd,
		done:       make(chan struct{}),
		startedAt:  time.Now(),
		viewers:    1,
	}
	st.touch()
	s.hlsStreams[deviceID] = st
	s.hlsMu.Unlock()

	s.wg.Go(func() {
		err := cmd.Wait()
		close(st.done)
		if err != nil {
			slog.Info("ffmpeg 进程结束", "deviceId", deviceID)
		}
		s.hlsMu.Lock()
		if s.hlsStreams[deviceID] == st {
			delete(s.hlsStreams, deviceID)
		}
		s.hlsMu.Unlock()
		s.scheduleCleanup(deviceID, dir, gen)
	})

	// 检查启动阶段是否立刻退出，同时若播放列表已提前就绪则无需空等。
	if !s.awaitStartup(ctx, st) {
		s.releaseHLS(deviceID, true)
		return nil, errors.New("ffmpeg 启动失败")
	}
	return st, nil
}

func (s *Service) awaitStartup(ctx context.Context, st *hlsStream) bool {
	playlist := filepath.Join(st.dir, playlistName)
	deadline := time.NewTimer(s.startupProbe)
	defer deadline.Stop()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-st.done:
			slog.Error("ffmpeg 在启动阶段退出", "deviceId", st.deviceID)
			return false
		case <-ctx.Done():
			return false
		case <-deadline.C:
			return st.alive()
		case <-ticker.C:
			if playlistHasSegments(playlist, 1) {
				return true
			}
		}
	}
}

func (s *Service) waitForReadyPlaylist(ctx context.Context, st *hlsStream, minSegments int) bool {
	playlist := filepath.Join(st.dir, playlistName)
	required := max(minSegments, 1)
	deadline := time.NewTimer(s.readyTimeout)
	defer deadline.Stop()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()

	for {
		if playlistHasSegments(playlist, required) {
			return true
		}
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
		gen := s.generations[deviceID]
		s.hlsMu.Unlock()
		if hlsDevicePattern.MatchString(deviceID) {
			s.scheduleCleanup(deviceID, filepath.Join(s.hlsRoot, deviceID), gen)
		}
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
	s.scheduleCleanup(deviceID, st.dir, st.generation)
}

func (s *Service) terminateStream(st *hlsStream) {
	if !st.alive() {
		return
	}
	if st.cmd.Process != nil {
		// 优先终止整个进程组，防止子进程残留。
		_ = syscall.Kill(-st.cmd.Process.Pid, syscall.SIGTERM)
	}
	grace := max(s.cleanupDelay, 500*time.Millisecond)
	if grace > 2*time.Second {
		grace = 2 * time.Second
	}
	select {
	case <-st.done:
		return
	case <-time.After(grace):
	}
	if st.cmd.Process != nil {
		_ = syscall.Kill(-st.cmd.Process.Pid, syscall.SIGKILL)
	}
	<-st.done
}

func (s *Service) scheduleCleanup(deviceID, dir string, generation uint64) {
	clean := func() {
		s.hlsMu.Lock()
		currentGen := s.generations[deviceID]
		s.hlsMu.Unlock()
		if currentGen != generation {
			// 期间同一设备已重新启动推流，不能删掉新目录。
			return
		}
		_ = os.RemoveAll(dir)
	}
	if s.cleanupDelay <= 0 {
		clean()
		return
	}
	s.wg.Go(func() {
		select {
		case <-time.After(s.cleanupDelay):
			clean()
		case <-s.ctx.Done():
			clean()
		}
	})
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
		lastProgress := st.startedAt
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
		s.scheduleCleanup(st.deviceID, st.dir, st.generation)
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

func (s *Service) buildFFmpegHLSArgs(sourceURL, playlistPath, segmentPath string) []string {
	args := append([]string{"-y", "-fflags", "nobuffer", "-flags", "low_delay"}, inputArgs(sourceURL)...)
	args = append(args,
		"-an",
		"-fps_mode", "passthrough",
		"-flush_packets", "1",
		"-c:v", "libx264",
		"-preset", "veryfast",
		"-tune", "zerolatency",
		"-g", "30",
		"-keyint_min", "30",
		"-sc_threshold", "0",
		"-f", "hls",
		"-hls_time", strconv.Itoa(max(s.segmentDuration, 1)),
		"-hls_list_size", strconv.Itoa(max(s.playlistSize, 1)),
		"-hls_allow_cache", "0",
		"-hls_flags", "delete_segments+independent_segments+temp_file+omit_endlist",
		"-hls_init_time", "0",
		"-hls_segment_filename", segmentPath,
		playlistPath,
	)
	return args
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
	if st := s.hlsStreams[deviceID]; st != nil {
		st.touch()
	}
	s.hlsMu.Unlock()

	dir := filepath.Join(s.hlsRoot, deviceID)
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

func playlistHasSegments(playlist string, minimum int) bool {
	data, err := os.ReadFile(playlist)
	if err != nil || len(data) == 0 {
		return false
	}
	count := 0
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "#EXTINF:") {
			count++
			if count >= minimum {
				return true
			}
		}
	}
	return false
}
