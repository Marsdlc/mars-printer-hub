// server 是 Mars Printer Hub 的后端程序。
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // 镜像里没有时区数据时，TZ 变量仍然有效

	"github.com/Marsdlc/mars-printer-hub/server/internal/app"
	"github.com/Marsdlc/mars-printer-hub/server/internal/config"
	"github.com/Marsdlc/mars-printer-hub/server/internal/startup"
)

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, nil)))
	if err := run(); err != nil {
		var failure *startup.Error
		if errors.As(err, &failure) {
			fmt.Fprintf(os.Stderr, "\n应用启动已停止：%s\n处理办法：%s\n", failure, failure.Action)
		} else {
			fmt.Fprintf(os.Stderr, "\n应用异常退出：%v\n", err)
		}
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	c, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	if len(c.Ignored) > 0 {
		slog.Info("以下环境变量已不再使用，可以删除：" + strings.Join(c.Ignored, "、"))
	}
	a, err := app.New(ctx, c)
	if err != nil {
		return err
	}
	defer a.Close()
	slog.Info("存储：" + a.Storage)

	address := net.JoinHostPort(c.Address, strconv.Itoa(c.Port))
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return startup.Fail("无法监听 "+address, "请检查端口是否被占用，或用 SERVER_PORT 改为其他端口。", err)
	}
	// 不设置 WriteTimeout：SSE 和文件下载会持续很久
	server := &http.Server{Handler: a, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	failed := make(chan error, 1)
	go func() { failed <- server.Serve(listener) }()
	slog.Info("服务已启动", "address", listener.Addr().String())

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	slog.Info("正在停止服务")
	shutdown, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdown); err != nil {
		return server.Close()
	}
	return nil
}
