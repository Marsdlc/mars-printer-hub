package camera

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

const (
	mjpegBoundary     = "frame"
	mjpegContentType  = "multipart/x-mixed-replace; boundary=" + mjpegBoundary
	chamberTimeout    = 10 * time.Second
	maxJPEGBytes      = 10 << 20
	maxMJPEGConsecErr = 5
)

type mjpegViewer struct {
	id     uint64
	userID types.ID
	frames chan []byte
	stop   chan struct{}
	once   sync.Once
}

func (v *mjpegViewer) disconnect() {
	v.once.Do(func() { close(v.stop) })
}

type mjpegHub struct {
	service    *Service
	deviceID   string
	ip         string
	accessCode string

	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}

	mu        sync.Mutex
	viewers   map[uint64]*mjpegViewer
	lastFrame []byte
}

func (s *Service) handleStreamContent(w http.ResponseWriter, r *http.Request) (any, error) {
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
	if api.Blank(p.IPAddress) || api.Blank(p.AccessCode) {
		return nil, api.Fail(api.CodeDeviceProtocol, "打印机未配置局域网地址或访问码")
	}

	userID := api.UserID(r.Context())
	hub, viewer := s.joinMJPEG(p.DeviceID, *p.IPAddress, *p.AccessCode, userID)
	defer s.leaveMJPEG(hub, viewer.id)

	w.Header().Set("Content-Type", mjpegContentType)
	w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("Expires", "0")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Stream-Session-Id", fmt.Sprintf("%d_%s", userID, p.DeviceID))
	w.WriteHeader(http.StatusOK)

	flusher, _ := w.(http.Flusher)
	if flusher != nil {
		flusher.Flush()
	}

	for {
		select {
		case <-r.Context().Done():
			return api.Raw, nil
		case <-viewer.stop:
			return api.Raw, nil
		case <-hub.done:
			return api.Raw, nil
		case frame, ok := <-viewer.frames:
			if !ok {
				return api.Raw, nil
			}
			header := fmt.Sprintf("\r\n--%s\r\nContent-Type: image/jpeg\r\nContent-Length: %d\r\n\r\n",
				mjpegBoundary, len(frame))
			if _, err := io.WriteString(w, header); err != nil {
				return api.Raw, nil
			}
			if _, err := w.Write(frame); err != nil {
				return api.Raw, nil
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
	}
}

func (s *Service) joinMJPEG(deviceID, ip, accessCode string, userID types.ID) (*mjpegHub, *mjpegViewer) {
	s.mjpegMu.Lock()
	defer s.mjpegMu.Unlock()

	s.nextViewerSeq++
	viewer := &mjpegViewer{
		id:     s.nextViewerSeq,
		userID: userID,
		frames: make(chan []byte, 1),
		stop:   make(chan struct{}),
	}

	hub := s.mjpegHubs[deviceID]
	if hub == nil {
		hubCtx, cancel := context.WithCancel(s.ctx)
		hub = &mjpegHub{
			service:    s,
			deviceID:   deviceID,
			ip:         ip,
			accessCode: accessCode,
			ctx:        hubCtx,
			cancel:     cancel,
			done:       make(chan struct{}),
			viewers:    map[uint64]*mjpegViewer{},
		}
		s.mjpegHubs[deviceID] = hub
		s.wg.Go(hub.run)
	}

	hub.mu.Lock()
	hub.viewers[viewer.id] = viewer
	if len(hub.lastFrame) > 0 {
		viewer.frames <- hub.lastFrame
	}
	hub.mu.Unlock()
	return hub, viewer
}

func (s *Service) leaveMJPEG(hub *mjpegHub, viewerID uint64) {
	s.mjpegMu.Lock()
	hub.mu.Lock()
	delete(hub.viewers, viewerID)
	remaining := len(hub.viewers)
	hub.mu.Unlock()

	if remaining == 0 {
		if s.mjpegHubs[hub.deviceID] == hub {
			delete(s.mjpegHubs, hub.deviceID)
		}
		hub.cancel()
	}
	s.mjpegMu.Unlock()
}

func (s *Service) disconnectMJPEG(userID types.ID, deviceID string) {
	s.mjpegMu.Lock()
	hub := s.mjpegHubs[deviceID]
	s.mjpegMu.Unlock()
	if hub == nil {
		return
	}
	hub.mu.Lock()
	for _, v := range hub.viewers {
		if v.userID == userID {
			v.disconnect()
		}
	}
	hub.mu.Unlock()
}

func (h *mjpegHub) closeAll() {
	h.cancel()
	h.mu.Lock()
	for _, v := range h.viewers {
		v.disconnect()
	}
	h.mu.Unlock()
}

func (h *mjpegHub) broadcast(frame []byte) {
	h.mu.Lock()
	h.lastFrame = frame
	for _, v := range h.viewers {
		select {
		case v.frames <- frame:
		default:
			// 丢弃旧帧，保持最新画面，防止慢客户端阻塞其他观看者。
			select {
			case <-v.frames:
			default:
			}
			select {
			case v.frames <- frame:
			default:
			}
		}
	}
	h.mu.Unlock()
}

func (h *mjpegHub) run() {
	defer func() {
		close(h.done)
		h.service.mjpegMu.Lock()
		if h.service.mjpegHubs[h.deviceID] == h {
			delete(h.service.mjpegHubs, h.deviceID)
		}
		h.service.mjpegMu.Unlock()
	}()

	var conn net.Conn
	closeConn := func() {
		if conn != nil {
			_ = conn.Close()
			conn = nil
		}
	}
	defer closeConn()

	errorCount := 0
	for h.ctx.Err() == nil && errorCount < maxMJPEGConsecErr {
		if conn == nil {
			c, err := dialChamberTLS(h.ctx, h.ip, h.service.imagePort, h.accessCode)
			if err != nil {
				if h.ctx.Err() != nil {
					return
				}
				errorCount++
				slog.Warn("连接 6000 端口摄像头失败", "deviceId", h.deviceID, "errors", errorCount)
				if !sleepContext(h.ctx, time.Second) {
					return
				}
				continue
			}
			conn = c
		}

		frame, err := readJPEGFrameCtx(h.ctx, conn, chamberTimeout)
		if err != nil {
			closeConn()
			if h.ctx.Err() != nil {
				return
			}
			errorCount++
			slog.Warn("读取摄像头图像帧失败", "deviceId", h.deviceID, "errors", errorCount)
			if !sleepContext(h.ctx, time.Second) {
				return
			}
			continue
		}

		errorCount = 0
		h.broadcast(frame)

		if !sleepContext(h.ctx, h.service.frameInterval) {
			return
		}
	}
}

func sleepContext(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// fetchChamberJPEG 从打印机 6000 端口抓取单张 JPEG 图片。
func (s *Service) fetchChamberJPEG(ctx context.Context, ip, accessCode string) ([]byte, error) {
	conn, err := dialChamberTLS(ctx, ip, s.imagePort, accessCode)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	return readJPEGFrameCtx(ctx, conn, chamberTimeout)
}

func dialChamberTLS(ctx context.Context, ip string, port int, accessCode string) (net.Conn, error) {
	dialCtx, cancel := context.WithTimeout(ctx, chamberTimeout)
	defer cancel()

	addr := net.JoinHostPort(strings.TrimSpace(ip), strconv.Itoa(port))
	dialer := &tls.Dialer{
		NetDialer: &net.Dialer{Timeout: chamberTimeout},
		Config: &tls.Config{
			// 局域网打印机使用自签名证书，与 MQTT 局域网连接一致。
			InsecureSkipVerify: true,
			MinVersion:         tls.VersionTLS12,
		},
	}
	conn, err := dialer.DialContext(dialCtx, "tcp", addr)
	if err != nil {
		return nil, errors.New("连接摄像头端口失败")
	}
	if err := writeAuthPacket(conn, accessCode); err != nil {
		_ = conn.Close()
		return nil, errors.New("发送摄像头认证信息失败")
	}
	return conn, nil
}

func writeAuthPacket(conn net.Conn, accessCode string) error {
	var packet [80]byte
	binary.LittleEndian.PutUint32(packet[0:4], 0x40)
	binary.LittleEndian.PutUint32(packet[4:8], 0x3000)
	copy(packet[16:48], defaultUsername)
	copy(packet[48:80], accessCode)

	_ = conn.SetWriteDeadline(time.Now().Add(chamberTimeout))
	_, err := conn.Write(packet[:])
	return err
}

func readJPEGFrameCtx(ctx context.Context, conn net.Conn, timeout time.Duration) ([]byte, error) {
	// 客户端或服务取消时立刻关闭连接，解除阻塞读取。
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()

	_ = conn.SetReadDeadline(time.Now().Add(timeout))
	var header [16]byte
	if _, err := io.ReadFull(conn, header[:]); err != nil {
		return nil, errors.New("读取图像头失败")
	}
	size := int(binary.LittleEndian.Uint32(header[0:4]) & 0xFFFFFF)
	if size <= 0 || size > maxJPEGBytes {
		return nil, fmt.Errorf("无效的图像大小：%d", size)
	}
	data := make([]byte, size)
	if _, err := io.ReadFull(conn, data); err != nil {
		return nil, errors.New("图像数据接收不完整")
	}
	if !isValidJPEG(data) {
		return nil, errors.New("接收到的不是有效的 JPEG 图像")
	}
	return data, nil
}

func isValidJPEG(data []byte) bool {
	n := len(data)
	return n >= 4 && data[0] == 0xff && data[1] == 0xd8 && data[n-2] == 0xff && data[n-1] == 0xd9
}
