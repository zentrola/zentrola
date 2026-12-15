package main

import (
	"io"
	"log/slog"
	"net"
	"net/http"
	"testing"
	"time"
)

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// freeLoopbackAddr 返回一个刚释放的回环地址，供随后绑定使用。
func freeLoopbackAddr(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("cannot reserve a loopback port: %v", err)
	}
	addr := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatalf("cannot release the reserved port: %v", err)
	}
	return addr
}

func TestStartPprofDisabled(t *testing.T) {
	stop, err := startPprof("", discardLogger())
	if err != nil {
		t.Fatalf("disabled pprof must not fail: %v", err)
	}
	if stop == nil {
		t.Fatal("disabled pprof must return a usable stop function")
	}
	// 未启用时关闭函数也必须可以安全调用。
	stop(t.Context())
}

func TestStartPprofServesProfiles(t *testing.T) {
	addr := freeLoopbackAddr(t)
	stop, err := startPprof(addr, discardLogger())
	if err != nil {
		t.Fatalf("startPprof: %v", err)
	}
	defer stop(t.Context())

	client := &http.Client{Timeout: 5 * time.Second}
	for _, path := range []string{"/debug/pprof/", "/debug/pprof/heap?debug=1", "/debug/pprof/goroutine?debug=1", "/debug/pprof/cmdline"} {
		request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+addr+path, nil)
		if err != nil {
			t.Fatalf("%s request: %v", path, err)
		}
		response, err := client.Do(request)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		body, err := io.ReadAll(response.Body)
		if closeErr := response.Body.Close(); closeErr != nil {
			t.Fatalf("%s close: %v", path, closeErr)
		}
		if err != nil {
			t.Fatalf("%s read: %v", path, err)
		}
		if response.StatusCode != http.StatusOK {
			t.Fatalf("%s status = %d, want 200", path, response.StatusCode)
		}
		if len(body) == 0 {
			t.Fatalf("%s returned an empty body", path)
		}
	}
}

func TestStartPprofStopReleasesPort(t *testing.T) {
	addr := freeLoopbackAddr(t)
	stop, err := startPprof(addr, discardLogger())
	if err != nil {
		t.Fatalf("startPprof: %v", err)
	}
	stop(t.Context())
	// 停止后不应再响应请求。
	client := &http.Client{Timeout: 2 * time.Second}
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+addr+"/debug/pprof/", nil)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if response, err := client.Do(request); err == nil {
		if closeErr := response.Body.Close(); closeErr != nil {
			t.Errorf("cannot close the response body: %v", closeErr)
		}
		t.Fatal("pprof server is still serving after stop")
	}
	// stop 返回时监听器必须已经关闭：Serve 在它自己的 goroutine 里才关监听器，
	// 不等它退出就返回会让端口仍被占用。
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatalf("port %s was not released after stop: %v", addr, err)
	}
	if err := listener.Close(); err != nil {
		t.Fatalf("cannot close the probe listener: %v", err)
	}
}

func TestStartPprofRejectsBusyPort(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("cannot occupy a loopback port: %v", err)
	}
	defer func() {
		if err := listener.Close(); err != nil {
			t.Errorf("cannot close the occupied listener: %v", err)
		}
	}()
	if _, err := startPprof(listener.Addr().String(), discardLogger()); err == nil {
		t.Fatal("startPprof must fail when the port is already in use")
	}
}
