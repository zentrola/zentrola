package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/pprof"
	"time"
)

// pprofReadHeaderTimeout 与主服务一致，防慢速请求头。
const pprofReadHeaderTimeout = 5 * time.Second

// pprofIdleTimeout 覆盖 go tool pprof 连续抓取多份 profile 时的连接复用。
const pprofIdleTimeout = 120 * time.Second

// startPprof 在独立监听地址上提供 net/http/pprof 调试端点，返回带期限的关闭函数。
// addr 为空表示不启用，此时返回的关闭函数什么也不做。
//
// 这些端点会暴露堆内存内容、goroutine 栈和命令行参数，其中可能含 Key、Token 等凭据，
// 因此它不挂在主 HTTP 端口上，且 config 校验只接受回环地址；生产环境按需临时开启。
//
// 用法（PPROF_ADDR=127.0.0.1:6060）：
//
//	go tool pprof http://127.0.0.1:6060/debug/pprof/profile?seconds=30  # CPU
//	go tool pprof http://127.0.0.1:6060/debug/pprof/heap                # 堆
//	curl -o trace.out http://127.0.0.1:6060/debug/pprof/trace?seconds=5 # 执行轨迹
func startPprof(addr string, logger *slog.Logger) (func(context.Context), error) {
	if addr == "" {
		return func(context.Context) {}, nil
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, errors.New("cannot listen on PPROF_ADDR; port may already be in use")
	}
	mux := http.NewServeMux()
	// Index 负责分发 heap、goroutine、allocs 等运行时命名 profile，其余四个是独立处理器。
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
	server := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: pprofReadHeaderTimeout,
		IdleTimeout:       pprofIdleTimeout,
		// 不设 WriteTimeout：CPU profile 与 trace 要按 seconds 参数持续采样，写超时会截断结果。
		ErrorLog: slog.NewLogLogger(logger.Handler(), slog.LevelError),
	}
	served := make(chan struct{})
	go func() {
		defer close(served)
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("pprof server stopped", "error", err)
		}
	}()
	// 用 Warn 记录：开着调试端点属于需要留意的运行状态，不应淹没在 Info 里。
	logger.Warn("pprof debug endpoints enabled", "address", listener.Addr().String())
	return func(ctx context.Context) {
		if err := server.Shutdown(ctx); err != nil {
			_ = server.Close()
		}
		// Serve 在返回前才关闭监听器，而它跑在上面的 goroutine 里：不等它退出就返回，
		// 调用方以为端口已释放，实际可能还占着。
		select {
		case <-served:
		case <-ctx.Done():
		}
	}, nil
}
