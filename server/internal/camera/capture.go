package camera

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/bambu"
	"github.com/Marsdlc/mars-printer-hub/server/internal/printer"
	"github.com/Marsdlc/mars-printer-hub/server/internal/settings"
)

const (
	rtspCaptureTimeout = 15 * time.Second
	webpConvertTimeout = 20 * time.Second
)

// Capture 抓取打印机实时画面并转换为 WebP 图片。
func (s *Service) Capture(ctx context.Context, p *printer.Printer) ([]byte, error) {
	if p == nil {
		return nil, errors.New("打印机不能为空")
	}
	if !api.Blank(p.CustomCameraRTSPURL) {
		return s.captureRTSPWebP(ctx, strings.TrimSpace(*p.CustomCameraRTSPURL))
	}
	if api.Blank(p.IPAddress) || api.Blank(p.AccessCode) {
		return nil, errors.New("打印机未配置局域网地址或访问码")
	}

	st := s.currentStatus(p.DeviceID)
	toolRack := st.UsesToolRack(p.ModelCode(), p.DeviceID)
	if usesRTSPForCapture(p.ModelCode(), toolRack) {
		return s.captureRTSPWebP(ctx, s.printerRTSPURL(*p.IPAddress, *p.AccessCode))
	}

	// P1/A1 等 6000 端口机型：开启“自动开关灯”且非只读、非料架机型时先开灯、拍完再关灯。
	autoLight := false
	if !s.deps.Config.ObserveOnly && !toolRack && s.deps.Settings != nil && s.deps.Send != nil {
		if enabled, err := s.deps.Settings.Enabled(ctx, settings.P1SAutoOffLight); err == nil && enabled {
			autoLight = true
		}
	}
	if autoLight {
		if err := s.setChamberLight(p.DeviceID, "on"); err != nil {
			slog.Warn("截图前开灯失败", "deviceId", p.DeviceID)
		}
		defer func() {
			if err := s.setChamberLight(p.DeviceID, "off"); err != nil {
				slog.Warn("截图后关灯失败", "deviceId", p.DeviceID)
			}
		}()
		if !sleepContext(ctx, s.lightDelay) {
			return nil, ctx.Err()
		}
	}

	jpegData, err := s.fetchChamberJPEG(ctx, *p.IPAddress, *p.AccessCode)
	if err != nil {
		return nil, err
	}
	return s.encodeWebP(ctx, jpegData, ".jpg")
}

func usesRTSPForCapture(modelCode string, toolRack bool) bool {
	if toolRack {
		return true
	}
	m := bambu.FindModel(modelCode)
	return m == bambu.P2S || m == bambu.X1C || m == bambu.X1E || m == bambu.X2D ||
		m == bambu.H2D || m == bambu.H2C || m == bambu.H2S || m == bambu.H3C || m == bambu.P3C
}

func (s *Service) setChamberLight(deviceID, mode string) error {
	return s.deps.Send(deviceID, map[string]any{
		"system": map[string]any{
			"sequence_id":   "0",
			"command":       "ledctrl",
			"led_node":      "chamber_light",
			"led_mode":      mode,
			"led_on_time":   500,
			"led_off_time":  500,
			"loop_times":    0,
			"interval_time": 0,
		},
	})
}

func (s *Service) captureRTSPWebP(ctx context.Context, sourceURL string) ([]byte, error) {
	if err := validateStreamSource(sourceURL); err != nil {
		return nil, err
	}
	tmpDir, err := os.MkdirTemp("", "mph-capture-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	pngPath := filepath.Join(tmpDir, "frame.png")
	args := []string{"-y"}
	lower := strings.ToLower(sourceURL)
	if strings.HasPrefix(lower, "rtsp://") || strings.HasPrefix(lower, "rtsps://") {
		args = append(args, "-rtsp_transport", "tcp")
	}
	args = append(args, "-i", sourceURL, "-frames:v", "1", "-vcodec", "png", pngPath)

	capCtx, cancel := context.WithTimeout(ctx, rtspCaptureTimeout)
	defer cancel()
	if err := runProcessGroup(capCtx, s.ffmpegPath, args); err != nil {
		return nil, errors.New("抓取视频帧失败")
	}
	pngBytes, err := os.ReadFile(pngPath)
	if err != nil || len(pngBytes) == 0 {
		return nil, errors.New("未生成有效截图")
	}
	return s.encodeWebP(ctx, pngBytes, ".png")
}

func (s *Service) encodeWebP(ctx context.Context, input []byte, ext string) ([]byte, error) {
	if len(input) == 0 {
		return nil, errors.New("输入图片为空")
	}
	tmpDir, err := os.MkdirTemp("", "mph-webp-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	inPath := filepath.Join(tmpDir, "input"+ext)
	outPath := filepath.Join(tmpDir, "output.webp")
	if err := os.WriteFile(inPath, input, 0o600); err != nil {
		return nil, err
	}

	convCtx, cancel := context.WithTimeout(ctx, webpConvertTimeout)
	defer cancel()

	// 优先使用 ffmpeg 的 libwebp 编码器；若本机开发环境的 ffmpeg 未编译 libwebp，回退到 cwebp。
	err = runProcessGroup(convCtx, s.ffmpegPath, []string{"-y", "-i", inPath, "-c:v", "libwebp", outPath})
	if err != nil {
		if cwebpPath, lookupErr := exec.LookPath("cwebp"); lookupErr == nil {
			err = runProcessGroup(convCtx, cwebpPath, []string{"-quiet", inPath, "-o", outPath})
		}
	}
	if err != nil {
		return nil, errors.New("转换为 WebP 失败")
	}

	out, err := os.ReadFile(outPath)
	if err != nil || !isValidWebP(out) {
		return nil, errors.New("生成的 WebP 图片无效")
	}
	return out, nil
}

func isValidWebP(data []byte) bool {
	return len(data) >= 12 && string(data[0:4]) == "RIFF" && string(data[8:12]) == "WEBP"
}

// runProcessGroup 在独立进程组中执行命令，超时或取消时彻底终止进程组并回收。
func runProcessGroup(ctx context.Context, binary string, args []string) error {
	cmd := exec.Command(binary, args...)
	cmd.Env = envWithoutProxy()
	cmd.Stdout = nil
	cmd.Stderr = nil
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		if cmd.Process != nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		<-done
		return ctx.Err()
	}
}
