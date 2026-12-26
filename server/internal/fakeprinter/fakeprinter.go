// Package fakeprinter 模拟打印机的 MQTT 服务，只供测试和录制使用。
package fakeprinter

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"io"
	"log/slog"
	"math/big"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	mqtt "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/listeners"
	"github.com/mochi-mqtt/server/v2/packets"
)

// AccessCode 是假打印机接受的访问码。
const AccessCode = "12345678"

// Printers 是一组共用地址的假打印机，证书是自签名的，与真实打印机相同。
type Printers struct {
	Port   int
	server *mqtt.Server
	// refuse 为 true 时拒绝所有新连接
	refuse atomic.Bool

	mu       sync.Mutex
	requests map[string][]json.RawMessage
	// replies 是收到 pushall 时回复的消息
	replies map[string][]byte
}

// Start 开始监听，address 的端口为 0 时自动选择。
func Start(address string) (*Printers, error) {
	certificate, err := selfSigned()
	if err != nil {
		return nil, err
	}
	listener, err := tls.Listen("tcp", address, &tls.Config{Certificates: []tls.Certificate{certificate}})
	if err != nil {
		return nil, err
	}
	p := &Printers{Port: listener.Addr().(*net.TCPAddr).Port, requests: map[string][]json.RawMessage{}, replies: map[string][]byte{}}
	p.server = mqtt.New(&mqtt.Options{InlineClient: true, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err := p.server.AddHook(&hook{printers: p}, nil); err != nil {
		return nil, err
	}
	if err := p.server.AddListener(listeners.NewNet("printers", listener)); err != nil {
		return nil, err
	}
	return p, p.server.Serve()
}

// Close 停止监听并断开所有连接。
func (p *Printers) Close() { p.server.Close() }

// Publish 以打印机的身份发送一条消息。
func (p *Printers) Publish(deviceID string, payload []byte) error {
	return p.server.Publish("device/"+deviceID+"/report", payload, false, 0)
}

// Subscribed 返回是否已有客户端订阅了这台打印机的消息，在此之前发布的消息不会送达。
func (p *Printers) Subscribed(deviceID string) bool {
	return len(p.server.Topics.Subscribers("device/"+deviceID+"/report").Subscriptions) > 0
}

// Reply 设置收到完整状态请求时的回复。
func (p *Printers) Reply(deviceID string, payload []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.replies[deviceID] = payload
}

// Commands 返回打印机收到的控制指令，不包括只读取状态的请求。
func (p *Printers) Commands(deviceID string) []json.RawMessage {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]json.RawMessage{}, p.requests[deviceID]...)
}

// Refuse 设置是否拒绝新连接，模拟打印机关机。
func (p *Printers) Refuse(refuse bool) { p.refuse.Store(refuse) }

// Drop 断开所有连接，模拟网络中断。
func (p *Printers) Drop() {
	for _, client := range p.server.Clients.GetAll() {
		if !client.Net.Inline {
			client.Stop(io.EOF)
		}
	}
}

// Connected 返回当前连接数。
func (p *Printers) Connected() int {
	count := 0
	for _, client := range p.server.Clients.GetAll() {
		if !client.Net.Inline && !client.Closed() {
			count++
		}
	}
	return count
}

type hook struct {
	mqtt.HookBase
	printers *Printers
}

func (*hook) ID() string { return "printers" }

func (*hook) Provides(b byte) bool {
	return b == mqtt.OnConnectAuthenticate || b == mqtt.OnACLCheck || b == mqtt.OnPublished
}

func (h *hook) OnConnectAuthenticate(_ *mqtt.Client, packet packets.Packet) bool {
	return !h.printers.refuse.Load() && string(packet.Connect.Username) == "bblp" && string(packet.Connect.Password) == AccessCode
}

func (*hook) OnACLCheck(*mqtt.Client, string, bool) bool { return true }

func (h *hook) OnPublished(_ *mqtt.Client, packet packets.Packet) {
	deviceID, ok := strings.CutSuffix(strings.TrimPrefix(packet.TopicName, "device/"), "/request")
	if !ok {
		return
	}
	p := h.printers
	p.mu.Lock()
	reply := p.replies[deviceID]
	payload := string(packet.Payload)
	statusRequest := strings.Contains(payload, "pushall")
	if !statusRequest && !strings.Contains(payload, "get_version") {
		p.requests[deviceID] = append(p.requests[deviceID], json.RawMessage(payload))
	}
	p.mu.Unlock()
	if statusRequest && reply != nil {
		// 不能在回调中直接发布
		go p.Publish(deviceID, reply)
	}
}

func selfSigned() (tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "MOCK"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour), IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, err
}
