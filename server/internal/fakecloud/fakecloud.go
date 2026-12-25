// Package fakecloud 是测试用的拓竹云，按路径返回预先设置的内容。
package fakecloud

import (
	"crypto/tls"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
)

// Cloud 是假的拓竹云。
type Cloud struct {
	URL    string
	server *httptest.Server

	mu        sync.Mutex
	responses map[string]Response
}

// Response 是一个路径的响应。Status 为 0 时是 200。
type Response struct {
	Status int             `json:"status"`
	Body   json.RawMessage `json:"body"`
}

// Start 启动假拓竹云。address 为空时监听随机端口；certificate 不为 nil 时使用 HTTPS。
func Start(address string, certificate *tls.Certificate) (*Cloud, error) {
	c := &Cloud{responses: map[string]Response{}}
	c.server = httptest.NewUnstartedServer(c)
	if address != "" {
		listener, err := net.Listen("tcp", address)
		if err != nil {
			return nil, err
		}
		c.server.Listener.Close()
		c.server.Listener = listener
	}
	if certificate == nil {
		c.server.Start()
	} else {
		c.server.TLS = &tls.Config{Certificates: []tls.Certificate{*certificate}}
		c.server.StartTLS()
	}
	c.URL = c.server.URL
	return c, nil
}

func (c *Cloud) Close() { c.server.Close() }

// Set 设置各路径的响应，没有提到的路径不变。
func (c *Cloud) Set(responses map[string]Response) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for path, response := range responses {
		c.responses[path] = response
	}
}

func (c *Cloud) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	response, ok := c.responses[r.URL.Path]
	c.mu.Unlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if response.Status != 0 {
		w.WriteHeader(response.Status)
	}
	w.Write(response.Body)
}
