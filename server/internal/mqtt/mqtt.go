// Package mqtt 维护到打印机和拓竹云的 MQTT 连接，只负责收发消息，不理解消息内容。
package mqtt

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net"
	"strconv"
	"sync"
	"time"

	paho "github.com/eclipse/paho.mqtt.golang"
)

// Kind 是连接方式，数值与接口中的 mqttConnectStatus 相同。
type Kind int

const (
	None Kind = iota
	LAN
	Cloud
)

const (
	defaultPort = 8883
	keepAlive   = 60 * time.Second
	sendTimeout = 10 * time.Second
	// 局域网设备关机时要尽快放弃，改用云端
	lanTimeout   = 10 * time.Second
	cloudTimeout = 30 * time.Second
)

var (
	ErrNotConnected = errors.New("打印机未连接")
	// ErrObserveOnly 表示只读模式拒绝发送控制指令。
	ErrObserveOnly = errors.New("只读模式不发送控制指令")
	errClosed      = errors.New("服务正在停止")
)

// Target 是要连接的打印机。
type Target struct {
	DeviceID           string
	Kind               Kind
	Host               string
	Username, Password string
}

// String 避免访问码和令牌随日志输出。
func (t Target) String() string { return fmt.Sprintf("Target(%s)", t.DeviceID) }

// GoString 与 String 相同，覆盖 %#v。
func (t Target) GoString() string { return t.String() }

// Client 管理所有连接，每台打印机最多一个。
type Client struct {
	// Port 为 0 时使用 8883，只有测试需要修改。
	Port int
	// ObserveOnly 为 true 时只请求状态，不发送任何控制指令。
	ObserveOnly bool
	// OnMessage 处理收到的消息。同一台打印机的消息按顺序逐条调用，处理完才会读取下一条。
	OnMessage func(deviceID string, payload []byte)
	// OnLost 在连接意外断开时调用，主动断开不调用。
	OnLost func(deviceID string, kind Kind)

	mu          sync.Mutex
	connections map[string]*connection
	closed      bool
}

type connection struct {
	client paho.Client
	kind   Kind
}

func init() {
	// 连接错误由调用方处理，其余内部日志没有帮助
	silent := log.New(io.Discard, "", 0)
	paho.ERROR, paho.CRITICAL, paho.WARN = silent, silent, silent
}

func reportTopic(deviceID string) string  { return "device/" + deviceID + "/report" }
func requestTopic(deviceID string) string { return "device/" + deviceID + "/request" }

// Connect 连接打印机、订阅状态并请求一次完整状态。成功后才替换旧连接，失败时旧连接不受影响。
func (c *Client) Connect(ctx context.Context, target Target) error {
	current := &connection{kind: target.Kind}
	timeout := cloudTimeout
	tlsConfig := &tls.Config{ServerName: target.Host}
	if target.Kind == LAN {
		timeout = lanTimeout
		// 打印机使用自签名证书。云端证书由公开机构签发，必须校验，否则令牌可能被截获
		tlsConfig.InsecureSkipVerify = true
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	port := c.Port
	if port == 0 {
		port = defaultPort
	}
	options := paho.NewClientOptions().
		AddBroker("ssl://" + net.JoinHostPort(target.Host, strconv.Itoa(port))).
		SetClientID(fmt.Sprintf("mars-printer-hub_%s_%d", target.DeviceID, time.Now().UnixMilli())).
		SetUsername(target.Username).
		SetPassword(target.Password).
		SetTLSConfig(tlsConfig).
		SetConnectTimeout(timeout).
		SetWriteTimeout(sendTimeout).
		SetKeepAlive(keepAlive).
		SetAutoReconnect(false). // 重连时要重新选择局域网或云端，由调用方处理
		SetConnectionLostHandler(func(_ paho.Client, _ error) { c.lost(target.DeviceID, current) })
	current.client = paho.NewClient(options)

	if err := wait(ctx, current.client.Connect()); err != nil {
		go current.client.Disconnect(0)
		return err
	}
	receive := func(_ paho.Client, message paho.Message) {
		if c.OnMessage != nil {
			c.OnMessage(target.DeviceID, message.Payload())
		}
	}
	if err := c.replace(target.DeviceID, current); err != nil {
		current.client.Disconnect(0)
		return err
	}
	err := wait(ctx, current.client.Subscribe(reportTopic(target.DeviceID), 0, receive))
	if err == nil {
		err = c.RequestStatus(target.DeviceID)
	}
	if err != nil {
		c.remove(target.DeviceID, current)
		current.client.Disconnect(0)
	}
	return err
}

// wait 等待操作完成。
func wait(ctx context.Context, token paho.Token) error {
	select {
	case <-token.Done():
		return token.Error()
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *Client) replace(deviceID string, next *connection) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return errClosed
	}
	if old := c.connections[deviceID]; old != nil {
		go old.client.Disconnect(100)
	}
	if c.connections == nil {
		c.connections = map[string]*connection{}
	}
	c.connections[deviceID] = next
	return nil
}

// remove 删除指定的连接，返回它是否仍是当前连接。
func (c *Client) remove(deviceID string, target *connection) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.connections[deviceID] != target {
		return false
	}
	delete(c.connections, deviceID)
	return true
}

func (c *Client) lost(deviceID string, target *connection) {
	if c.remove(deviceID, target) && c.OnLost != nil {
		c.OnLost(deviceID, target.kind)
	}
}

func (c *Client) current(deviceID string) *connection {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.connections[deviceID]
}

// Kind 返回当前连接方式，没有连接时为 None。
func (c *Client) Kind(deviceID string) Kind {
	if current := c.current(deviceID); current != nil && current.client.IsConnectionOpen() {
		return current.kind
	}
	return None
}

// Disconnect 断开打印机。
func (c *Client) Disconnect(deviceID string) {
	if current := c.current(deviceID); current != nil && c.remove(deviceID, current) {
		current.client.Disconnect(100)
	}
}

// Close 断开所有连接，之后不能再连接。
func (c *Client) Close() {
	c.mu.Lock()
	connections := c.connections
	c.connections, c.closed = nil, true
	c.mu.Unlock()
	var group sync.WaitGroup
	for _, current := range connections {
		group.Go(func() { current.client.Disconnect(100) })
	}
	group.Wait()
}

// RequestStatus 请求完整状态和版本信息，只读取，不改变打印机。
func (c *Client) RequestStatus(deviceID string) error {
	for _, command := range []string{
		`{"info":{"sequence_id":"0","command":"get_version"}}`,
		`{"pushing":{"sequence_id":"0","command":"pushall"}}`,
	} {
		if err := c.publish(deviceID, []byte(command)); err != nil {
			return err
		}
	}
	return nil
}

// Send 发送控制指令。
func (c *Client) Send(deviceID string, command any) error {
	if c.ObserveOnly {
		return ErrObserveOnly
	}
	payload, err := json.Marshal(command)
	if err != nil {
		return err
	}
	return c.publish(deviceID, payload)
}

func (c *Client) publish(deviceID string, payload []byte) error {
	current := c.current(deviceID)
	if current == nil || !current.client.IsConnectionOpen() {
		return ErrNotConnected
	}
	token := current.client.Publish(requestTopic(deviceID), 0, false, payload)
	if !token.WaitTimeout(sendTimeout) {
		slog.Warn("发送消息超时", "deviceId", deviceID)
		return context.DeadlineExceeded
	}
	return token.Error()
}
