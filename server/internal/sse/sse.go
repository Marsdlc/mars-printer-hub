// Package sse 向浏览器推送实时消息。
package sse

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/Marsdlc/mars-printer-hub/server/internal/api"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

const (
	heartbeat = 25 * time.Second
	// 到时间后断开，浏览器会自动重连并重新验证登录状态
	maxDuration = 30 * time.Minute
	// 浏览器来不及接收时最多积压的消息数，超过后断开重连
	backlog = 64
	// 单次写入的最长时间，防止断网的浏览器一直占用连接
	writeTimeout = 10 * time.Second
)

type message struct {
	Type      string `json:"type"`
	Action    string `json:"action"`
	Data      any    `json:"data"`
	Timestamp int64  `json:"timestamp"`
}

// DeviceUpdate 通知页面重新读取打印机状态。
type DeviceUpdate struct {
	DeviceID  string  `json:"deviceId"`
	Status    *string `json:"status"`
	Timestamp int64   `json:"timestamp"`
}

// Hub 保存所有浏览器连接。
type Hub struct {
	mu      sync.Mutex
	clients map[*client]struct{}
	stop    <-chan struct{}
}

type client struct {
	userID types.ID
	queue  chan []byte
	// slow 在积压过多时关闭
	slow chan struct{}
	once sync.Once
}

// NewHub 创建推送中心，ctx 结束时断开所有连接，使服务能及时停止。
func NewHub(ctx context.Context) *Hub {
	return &Hub{clients: map[*client]struct{}{}, stop: ctx.Done()}
}

// Register 注册连接接口。
func (h *Hub) Register(router *api.Router) { router.Handle("GET /api/sse/connect", h.connect) }

func encode(kind, action string, data any) []byte {
	payload, err := json.Marshal(message{kind, action, data, time.Now().UnixMilli()})
	if err != nil {
		panic(err) // 只会发送本包定义的类型
	}
	return append(append([]byte("event:message\ndata:"), payload...), "\n\n"...)
}

func (h *Hub) connect(w http.ResponseWriter, r *http.Request) (any, error) {
	c := &client{userID: api.UserID(r.Context()), queue: make(chan []byte, backlog), slow: make(chan struct{})}
	h.mu.Lock()
	h.clients[c] = struct{}{}
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.clients, c)
		h.mu.Unlock()
	}()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no") // 防止 Nginx 攒够一批才转发
	controller := http.NewResponseController(w)
	write := func(data []byte) bool {
		controller.SetWriteDeadline(time.Now().Add(writeTimeout))
		_, err := w.Write(data)
		return err == nil && controller.Flush() == nil
	}
	ticker := time.NewTicker(heartbeat)
	defer ticker.Stop()
	expired := time.NewTimer(maxDuration)
	defer expired.Stop()
	for next := encode("system", "connected", "连接成功"); write(next); {
		select {
		case next = <-c.queue:
		case <-ticker.C:
			next = encode("system", "heartbeat", "ping")
		case <-r.Context().Done():
			return api.Raw, nil
		case <-c.slow:
			return api.Raw, nil
		case <-expired.C:
			return api.Raw, nil
		case <-h.stop:
			return api.Raw, nil
		}
	}
	return api.Raw, nil
}

// NotifyDevice 通知用户的所有页面，某台打印机的状态有变化。不会阻塞。
func (h *Hub) NotifyDevice(userID types.ID, deviceID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var data []byte
	for c := range h.clients {
		if c.userID != userID {
			continue
		}
		if data == nil {
			data = encode("notification", "device_update", DeviceUpdate{DeviceID: deviceID, Timestamp: time.Now().UnixMilli()})
		}
		select {
		case c.queue <- data:
		default:
			c.once.Do(func() { close(c.slow) })
		}
	}
}
