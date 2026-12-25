package camera

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/bambu"
	"github.com/Marsdlc/mars-printer-hub/server/internal/config"
	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
	"github.com/Marsdlc/mars-printer-hub/server/internal/printer"
	"github.com/Marsdlc/mars-printer-hub/server/internal/settings"
	"github.com/Marsdlc/mars-printer-hub/server/internal/testdb"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

type stubAuth struct{ id types.ID }

func (a stubAuth) Authenticate(*http.Request) (types.ID, error) { return a.id, nil }

func makeTestJPEG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := range 16 {
		for x := range 16 {
			img.Set(x, y, color.RGBA{R: 200, G: 100, B: 50, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

type fakeChamberServer struct {
	listener   net.Listener
	port       int
	activeConn atomic.Int32
	totalConn  atomic.Int32
	accessCode string
	jpegData   []byte
	wg         sync.WaitGroup
}

func startFakeChamberServer(t *testing.T, accessCode string, jpegData []byte) *fakeChamberServer {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	if err != nil {
		t.Fatal(err)
	}
	fc := &fakeChamberServer{
		listener:   ln,
		port:       ln.Addr().(*net.TCPAddr).Port,
		accessCode: accessCode,
		jpegData:   jpegData,
	}
	fc.wg.Go(fc.serve)
	t.Cleanup(func() {
		_ = ln.Close()
		fc.wg.Wait()
	})
	return fc
}

func (f *fakeChamberServer) serve() {
	for {
		conn, err := f.listener.Accept()
		if err != nil {
			return
		}
		f.totalConn.Add(1)
		f.activeConn.Add(1)
		f.wg.Go(func() {
			defer func() {
				_ = conn.Close()
				f.activeConn.Add(-1)
			}()
			var auth [80]byte
			if _, err := io.ReadFull(conn, auth[:]); err != nil {
				return
			}
			gotCode := strings.TrimRight(string(auth[48:80]), "\x00")
			if gotCode != f.accessCode {
				return
			}
			var header [16]byte
			binary.LittleEndian.PutUint32(header[0:4], uint32(len(f.jpegData)))
			for {
				if _, err := conn.Write(header[:]); err != nil {
					return
				}
				if _, err := conn.Write(f.jpegData); err != nil {
					return
				}
				// 等待客户端断开或下一次读取
				time.Sleep(30 * time.Millisecond)
			}
		})
	}
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !cond(); time.Sleep(15 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("等待超时：" + what)
		}
	}
}

func TestMJPEGSharedAndImmediateRelease(t *testing.T) {
	testdb.EachMigrated(t, func(t *testing.T, db *database.DB) {
		jpegBytes := makeTestJPEG(t)
		chamber := startFakeChamberServer(t, "12345678", jpegBytes)

		if _, err := db.Exec(`INSERT INTO printers (id, user_id, name, device_id, model, access_code, ip_address) VALUES (1, 1, 'P1S', 'DEV_P1S', 'C12', '12345678', '127.0.0.1')`); err != nil {
			t.Fatal(err)
		}

		svc := NewService(t.Context(), Dependencies{
			Config:   config.Config{Intranet: true},
			Printers: printer.NewStore(db),
		})
		svc.imagePort = chamber.port
		svc.frameInterval = 50 * time.Millisecond
		defer svc.Close()

		router := api.NewRouter(stubAuth{id: 1}, nil, http.NotFoundHandler())
		svc.Register(router)
		server := httptest.NewServer(router)
		defer server.Close()

		openViewer := func() (context.CancelFunc, *http.Response) {
			ctx, cancel := context.WithCancel(t.Context())
			req, _ := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/api/device/stream/content?deviceId=DEV_P1S", nil)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			// 读到第一帧的边界，确认画面正在推送
			br := bufio.NewReader(resp.Body)
			for {
				line, err := br.ReadString('\n')
				if err != nil {
					t.Fatal("未收到 MJPEG 帧：", err)
				}
				if strings.Contains(line, "--frame") {
					break
				}
			}
			return cancel, resp
		}

		// 两个观看者同时连接，只应建立 1 条到打印机的 6000 端口连接
		cancel1, resp1 := openViewer()
		cancel2, resp2 := openViewer()
		if chamber.totalConn.Load() != 1 || chamber.activeConn.Load() != 1 {
			t.Fatalf("多人观看应共用一条连接：total=%d active=%d", chamber.totalConn.Load(), chamber.activeConn.Load())
		}

		// 第一个观看者断开后，连接应保持给第二个观看者
		cancel1()
		resp1.Body.Close()
		time.Sleep(100 * time.Millisecond)
		if chamber.activeConn.Load() != 1 {
			t.Fatalf("还有观看者时不应断开连接：active=%d", chamber.activeConn.Load())
		}

		// 第二个观看者也断开后，6000 端口连接必须立刻释放
		cancel2()
		resp2.Body.Close()
		eventually(t, "释放 6000 端口连接", func() bool { return chamber.activeConn.Load() == 0 })
	})
}

func TestCaptureWebPBothTypesAndObserveOnly(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("本机未安装 ffmpeg")
	}
	testdb.EachMigrated(t, func(t *testing.T, db *database.DB) {
		jpegBytes := makeTestJPEG(t)
		chamber := startFakeChamberServer(t, "secret99", jpegBytes)

		var lightCommands []string
		sendFn := func(_ string, cmd any) error {
			data, _ := json.Marshal(cmd)
			lightCommands = append(lightCommands, string(data))
			return nil
		}

		store := settings.NewStore(db)
		_ = store.Set(t.Context(), "device_settings", `{"P1S_AUTO_OFF_LIGHT":true}`)

		svc := NewService(t.Context(), Dependencies{
			Config:   config.Config{Intranet: true, ObserveOnly: false},
			Printers: printer.NewStore(db),
			Settings: store,
			Send:     sendFn,
		})
		svc.imagePort = chamber.port
		svc.lightDelay = 10 * time.Millisecond
		defer svc.Close()

		ip, code, p1sModel := "127.0.0.1", "secret99", "C12"
		webp, err := svc.Capture(t.Context(), &printer.Printer{
			DeviceID: "DEV_P1S", Model: &p1sModel, IPAddress: &ip, AccessCode: &code,
		})
		if err != nil {
			t.Fatal(err)
		}
		if !isValidWebP(webp) {
			t.Fatalf("返回的不是有效 WebP，长度=%d", len(webp))
		}
		if len(lightCommands) != 2 || !strings.Contains(lightCommands[0], `"on"`) || !strings.Contains(lightCommands[1], `"off"`) {
			t.Fatalf("P1S 自动开关灯指令不符：%v", lightCommands)
		}

		// 只读模式：仍可截图，但不能发送开/关灯指令
		lightCommands = nil
		svc.deps.Config.ObserveOnly = true
		webp, err = svc.Capture(t.Context(), &printer.Printer{
			DeviceID: "DEV_P1S", Model: &p1sModel, IPAddress: &ip, AccessCode: &code,
		})
		if err != nil || !isValidWebP(webp) {
			t.Fatalf("只读模式截图失败：%v", err)
		}
		if len(lightCommands) != 0 {
			t.Fatalf("只读模式不应发送灯光指令：%v", lightCommands)
		}

		// 使用 ffmpeg 本地测试视频作为自定义源测试 RTSP/ffmpeg 路径
		sampleVideo := filepath.Join(t.TempDir(), "sample.mp4")
		if err := exec.Command("ffmpeg", "-y", "-f", "lavfi", "-i", "testsrc=duration=1:size=64x64:rate=10",
			"-c:v", "libx264", "-pix_fmt", "yuv420p", sampleVideo).Run(); err != nil {
			t.Fatal("生成测试视频失败：", err)
		}
		h2dModel := "O1D"
		webp2, err := svc.Capture(t.Context(), &printer.Printer{
			DeviceID: "DEV_H2D", Model: &h2dModel, CustomCameraRTSPURL: &sampleVideo,
		})
		if err != nil || !isValidWebP(webp2) {
			t.Fatalf("RTSP/ffmpeg 路径截图失败：%v", err)
		}
	})
}

func TestHLSSharedViewerLifecycleAndNoLeaks(t *testing.T) {
	realFFmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("本机未安装 ffmpeg")
	}
	testdb.EachMigrated(t, func(t *testing.T, db *database.DB) {
		// 用真实 ffmpeg 生成 30fps 测试视频，并通过包装脚本以实时速率循环喂入，模拟持续 RTSP 流
		sampleVideo := filepath.Join(t.TempDir(), "live.mp4")
		if err := exec.Command(realFFmpeg, "-y", "-f", "lavfi", "-i", "testsrc=duration=3:size=64x64:rate=30",
			"-c:v", "libx264", "-pix_fmt", "yuv420p", sampleVideo).Run(); err != nil {
			t.Fatal("生成测试视频失败：", err)
		}
		wrapper := filepath.Join(t.TempDir(), "ffmpeg-live.sh")
		script := "#!/bin/sh\nargs=\"\"\nfor a in \"$@\"; do\n  if [ \"$a\" = \"-i\" ]; then\n    set -- \"$@\"\n  fi\ndone\n" +
			"exec \"" + realFFmpeg + "\" -re -stream_loop -1 \"$@\"\n"
		// -re 和 -stream_loop 需位于 -i 之前，这里把它们插在参数列表最前面（在 -y 之前同样合法）
		if err := os.WriteFile(wrapper, []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}

		if _, err := db.Exec(`INSERT INTO printers (id, user_id, name, device_id, model, custom_camera_rtsp_url) VALUES (1, 1, 'H2D', 'DEV_HLS', 'O1D', ?)`, sampleVideo); err != nil {
			t.Fatal(err)
		}

		svc := NewService(t.Context(), Dependencies{
			Config:   config.Config{Intranet: true},
			Printers: printer.NewStore(db),
		})
		svc.ffmpegPath = wrapper
		svc.hlsRoot = filepath.Join(t.TempDir(), "hls")
		svc.startupProbe = 500 * time.Millisecond
		svc.cleanupDelay = 100 * time.Millisecond
		svc.idleTimeout = 30 * time.Second
		defer svc.Close()

		router := api.NewRouter(stubAuth{id: 1}, nil, http.NotFoundHandler())
		svc.Register(router)

		// 两个观看者依次请求流信息，应共用同一个 ffmpeg 进程
		rec1 := httptest.NewRecorder()
		router.ServeHTTP(rec1, httptest.NewRequest(http.MethodGet, "/api/device/stream?deviceId=DEV_HLS", nil))
		var r1 struct {
			Code int        `json:"code"`
			Data StreamView `json:"data"`
		}
		if err := json.Unmarshal(rec1.Body.Bytes(), &r1); err != nil || r1.Code != 0 || r1.Data.StreamType != "hls" {
			t.Fatalf("首次获取 HLS 失败：%s", rec1.Body.String())
		}

		svc.hlsMu.Lock()
		pid1 := svc.hlsStreams["DEV_HLS"].cmd.Process.Pid
		svc.hlsMu.Unlock()

		rec2 := httptest.NewRecorder()
		router.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/api/device/stream?deviceId=DEV_HLS", nil))
		svc.hlsMu.Lock()
		pid2 := svc.hlsStreams["DEV_HLS"].cmd.Process.Pid
		viewers := svc.hlsStreams["DEV_HLS"].viewers
		svc.hlsMu.Unlock()
		if pid1 != pid2 || viewers != 2 {
			t.Fatalf("多人观看应共用同一 ffmpeg：pid1=%d pid2=%d viewers=%d", pid1, pid2, viewers)
		}

		// 读取 HLS 播放列表
		m3u8Rec := httptest.NewRecorder()
		router.ServeHTTP(m3u8Rec, httptest.NewRequest(http.MethodGet, "/api"+r1.Data.URL, nil))
		if m3u8Rec.Code != http.StatusOK || !strings.Contains(m3u8Rec.Body.String(), "#EXTM3U") {
			t.Fatalf("读取 m3u8 失败：code=%d body=%s", m3u8Rec.Code, m3u8Rec.Body.String())
		}

		// 非法路径返回 404
		badRec := httptest.NewRecorder()
		router.ServeHTTP(badRec, httptest.NewRequest(http.MethodGet, "/api/hls/DEV_HLS/secret.txt", nil))
		if badRec.Code != http.StatusNotFound {
			t.Fatalf("非法 HLS 文件应返回 404，实际 %d", badRec.Code)
		}

		// 第一个观看者断开，ffmpeg 仍在运行
		disc1 := httptest.NewRecorder()
		router.ServeHTTP(disc1, httptest.NewRequest(http.MethodPost, "/api/device/stream/disconnect/DEV_HLS?type=hls", nil))
		if !svc.isHLSRunning("DEV_HLS") {
			t.Fatal("仍有观看者时不应停止 ffmpeg")
		}

		// 第二个观看者断开，ffmpeg 立刻停止且目录被清理
		disc2 := httptest.NewRecorder()
		router.ServeHTTP(disc2, httptest.NewRequest(http.MethodPost, "/api/device/stream/disconnect/DEV_HLS?type=hls", nil))
		if svc.isHLSRunning("DEV_HLS") {
			t.Fatal("所有观看者断开后应立即停止 ffmpeg")
		}
		eventually(t, "清理 HLS 目录", func() bool {
			_, err := os.Stat(filepath.Join(svc.hlsRoot, "DEV_HLS"))
			return os.IsNotExist(err)
		})
	})
}

func TestHLSIdleAndStallWatchdog(t *testing.T) {
	fakeFFmpeg := filepath.Join(t.TempDir(), "fake-ffmpeg.sh")
	if err := os.WriteFile(fakeFFmpeg, []byte("#!/bin/sh\nexec sleep 60\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	svc := NewService(t.Context(), Dependencies{Config: config.Config{Intranet: true}})
	svc.ffmpegPath = fakeFFmpeg
	svc.hlsRoot = filepath.Join(t.TempDir(), "hls")
	svc.startupProbe = 100 * time.Millisecond
	svc.cleanupDelay = 100 * time.Millisecond
	svc.idleTimeout = 200 * time.Millisecond
	svc.stallTimeout = 3 * time.Second
	defer svc.Close()

	if _, err := svc.acquireHLS(t.Context(), "WATCHDOG1", "rtsps://127.0.0.1:322/streaming/live/1"); err != nil {
		t.Fatal(err)
	}
	if !svc.isHLSRunning("WATCHDOG1") {
		t.Fatal("流应正在运行")
	}
	// 超过空闲超时无访问后，看门狗必须停止 ffmpeg
	time.Sleep(250 * time.Millisecond)
	svc.checkStalledAndIdleStreams()
	if svc.isHLSRunning("WATCHDOG1") {
		t.Fatal("无观看者空闲超时后应停止 ffmpeg")
	}
}

func TestSwitchCameraToolRackAndConfirmation(t *testing.T) {
	testdb.EachMigrated(t, func(t *testing.T, db *database.DB) {
		if _, err := db.Exec(`INSERT INTO printers (id, user_id, name, device_id, model) VALUES (1, 1, 'H2D', 'DEV_H2D', 'O1D'), (2, 1, 'H3C', 'DEV_H3C', 'N10')`); err != nil {
			t.Fatal(err)
		}

		var mu sync.Mutex
		currentCam := 4
		var sent []string

		svc := NewService(t.Context(), Dependencies{
			Config:   config.Config{Intranet: true},
			Printers: printer.NewStore(db),
			Status: func(deviceID string) *bambu.Status {
				mu.Lock()
				defer mu.Unlock()
				return &bambu.Status{
					Ipcam: &bambu.Camera{
						CurrentLiveview:     bambu.Some(currentCam),
						SupportLiveviewCams: []int{4, 5},
						RTSPURL:             bambu.Some("rtsps://127.0.0.1:322/streaming/live/1"),
					},
				}
			},
			Send: func(deviceID string, cmd any) error {
				data, _ := json.Marshal(cmd)
				mu.Lock()
				sent = append(sent, string(data))
				currentCam = 5
				mu.Unlock()
				return nil
			},
		})
		svc.switchPoll = 20 * time.Millisecond
		defer svc.Close()

		router := api.NewRouter(stubAuth{id: 1}, nil, http.NotFoundHandler())
		svc.Register(router)

		// H3C 料架机型必须被拒绝且不发送指令
		recH3C := httptest.NewRecorder()
		router.ServeHTTP(recH3C, httptest.NewRequest(http.MethodPost, "/api/device/stream/camera/DEV_H3C?camera=birdseye", nil))
		var respH3C struct {
			Code int `json:"code"`
		}
		_ = json.Unmarshal(recH3C.Body.Bytes(), &respH3C)
		if respH3C.Code != api.CodeForbidden || len(sent) != 0 {
			t.Fatalf("H3C 不应允许切换摄像头：code=%d sent=%v", respH3C.Code, sent)
		}

		// H2D 正常切换并确认
		recH2D := httptest.NewRecorder()
		router.ServeHTTP(recH2D, httptest.NewRequest(http.MethodPost, "/api/device/stream/camera/DEV_H2D?camera=birdseye", nil))
		var respH2D struct {
			Code int    `json:"code"`
			Data string `json:"data"`
		}
		_ = json.Unmarshal(recH2D.Body.Bytes(), &respH2D)
		if respH2D.Code != 0 || respH2D.Data != "birdseye" || len(sent) != 1 || !strings.Contains(sent[0], `"change_liveview_cam_idx"`) {
			t.Fatalf("H2D 切换摄像头失败：resp=%+v sent=%v", respH2D, sent)
		}
	})
}
