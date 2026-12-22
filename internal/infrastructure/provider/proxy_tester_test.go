package provider

import (
	"bytes"
	"context"
	"crypto/tls"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	mgmt "github.com/zentrola/zentrola/internal/application/management"
	"github.com/zentrola/zentrola/internal/domain/catalog"
)

func TestProxyTesterClassifiesResults(t *testing.T) {
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("Proxy-Authorization") != "" || r.Header.Get("X-Token") != "" {
			t.Error("credentials reached the provider")
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer upstream.Close()
	// tunnel 校验代理凭据后把 CONNECT 转到本地上游，目标域名由代理端解析。
	tunnel := func(w http.ResponseWriter, r *http.Request) {
		username, password, ok := parseProxyBasicAuth(r)
		if r.Method != http.MethodConnect || !ok || username != "user" || password != "pass" || r.Header.Get("X-Token") != "secret" {
			w.WriteHeader(http.StatusProxyAuthRequired)
			return
		}
		target, err := net.Dial("tcp", upstream.Listener.Addr().String())
		if err != nil {
			t.Error(err)
			return
		}
		defer target.Close()
		w.WriteHeader(http.StatusOK)
		client, buffered, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer client.Close()
		go func() { _, _ = io.Copy(target, buffered) }()
		_, _ = io.Copy(client, target)
	}
	status := func(code int) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }
	}
	closed := httptest.NewServer(status(http.StatusOK))
	closedURL := closed.URL
	closed.Close()

	tests := []struct {
		name       string
		handler    http.HandlerFunc
		proxyURL   string
		userinfo   string
		target     string
		scope      string
		wantOK     bool
		wantCode   string
		wantStatus int
	}{
		{name: "收到服务商 401 说明代理可用", handler: tunnel, userinfo: "user:pass@", target: "https://example.com/v1", wantOK: true, wantCode: "OK", wantStatus: 401},
		{name: "代理凭据错误", handler: tunnel, userinfo: "user:wrong@", target: "https://example.com/v1", wantCode: "PROXY_AUTH_REJECTED"},
		{name: "代理拒绝建立隧道", handler: status(http.StatusBadGateway), target: "https://example.com/v1", wantCode: "PROXY_TARGET_UNREACHABLE", wantStatus: 502},
		{name: "代理连接失败", proxyURL: closedURL, target: "https://example.com/v1", wantCode: "PROXY_SERVER_UNAVAILABLE"},
		{name: "SOCKS5 代理连接失败", proxyURL: strings.Replace(closedURL, "http://", "socks5://", 1), target: "https://example.com/v1", wantCode: "PROXY_SERVER_UNAVAILABLE"},
		{name: "明文目标的 407 只能推测", handler: status(http.StatusProxyAuthRequired), target: "http://model.internal/v1", scope: catalog.NetworkScopePrivate, wantCode: "PROXY_AUTH_SUSPECTED", wantStatus: 407},
		{name: "明文目标的网关错误按失败处理", handler: status(http.StatusBadGateway), target: "http://model.internal/v1", scope: catalog.NetworkScopePrivate, wantCode: "PROXY_TARGET_UNREACHABLE", wantStatus: 502},
		{name: "明文目标收到其他响应", handler: status(http.StatusNotFound), target: "http://model.internal/v1", scope: catalog.NetworkScopePrivate, wantOK: true, wantCode: "OK", wantStatus: 404},
		{name: "拒绝公网范围的本地地址", handler: tunnel, target: "https://localhost/v1", wantCode: "UPSTREAM_URL_REJECTED"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			proxyURL := test.proxyURL
			if test.handler != nil {
				server := httptest.NewServer(test.handler)
				defer server.Close()
				proxyURL = strings.Replace(server.URL, "://", "://"+test.userinfo, 1)
			}
			var logs bytes.Buffer
			tester := NewProxyTester(slog.New(slog.NewJSONHandler(&logs, nil)))
			tester.clients.Public.Transport.(*http.Transport).TLSClientConfig = &tls.Config{RootCAs: upstream.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs, MinVersion: tls.VersionTLS12}
			result := tester.TestProxy(context.Background(), mgmt.ProxyTestTarget{ProviderID: 81, BaseURL: test.target, NetworkScope: test.scope},
				&catalog.OutboundProxy{URL: proxyURL, Headers: map[string]string{"X-Token": "secret"}})
			if result.OK != test.wantOK || result.Code != test.wantCode || result.HTTPStatus != test.wantStatus {
				t.Fatalf("result = %+v; logs = %s", result, logs.String())
			}
			for _, secret := range []string{"user:", "wrong", "secret"} {
				if strings.Contains(logs.String(), secret) {
					t.Fatalf("proxy secret %q leaked: %s", secret, logs.String())
				}
			}
		})
	}
}

func TestProxyTesterReportsCancellationAndTimeout(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer server.Close()
	defer close(release)
	tester := NewProxyTester(slog.New(slog.DiscardHandler))
	tester.clients.Private.Transport.(*http.Transport).ResponseHeaderTimeout = 50 * time.Millisecond
	target := mgmt.ProxyTestTarget{BaseURL: "http://model.internal", NetworkScope: catalog.NetworkScopePrivate}
	proxy := &catalog.OutboundProxy{URL: server.URL}
	if result := tester.TestProxy(context.Background(), target, proxy); result.OK || result.Code != "PROXY_TARGET_TIMEOUT" {
		t.Fatalf("timeout result = %+v", result)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if result := tester.TestProxy(ctx, target, proxy); result.OK || result.Code != "REQUEST_CANCELLED" {
		t.Fatalf("cancelled result = %+v", result)
	}
}

func parseProxyBasicAuth(r *http.Request) (string, string, bool) {
	request := &http.Request{Header: http.Header{"Authorization": r.Header["Proxy-Authorization"]}}
	return request.BasicAuth()
}
