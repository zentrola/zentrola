package provider

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"sync/atomic"
	"time"

	mgmt "github.com/zentrola/zentrola/internal/application/management"
	"github.com/zentrola/zentrola/internal/domain/catalog"
)

// 代理测试专用的结果码，区分代理本身与代理之后的故障。
const (
	proxyTestConnectRejected   = "PROXY_CONNECT_REJECTED"
	proxyTestTargetUnreachable = "PROXY_TARGET_UNREACHABLE"
	proxyTestTargetTimeout     = "PROXY_TARGET_TIMEOUT"
	proxyTestAuthSuspected     = "PROXY_AUTH_SUSPECTED"
)

// ProxyTester 经代理访问指定网址，验证代理是否可用。请求不携带服务商凭据。
type ProxyTester struct {
	clients UpstreamClients
	logger  *slog.Logger
}

func NewProxyTester(logger *slog.Logger) *ProxyTester {
	return &ProxyTester{
		// 整体超时大于连接代理的 10 秒超时，连不上代理时能得到明确的代理故障而不是笼统的超时。
		clients: NewUpstreamClients(UpstreamClientOptions{
			DialTimeout: 5 * time.Second, TLSHandshakeTimeout: 10 * time.Second, ResponseHeaderTimeout: 10 * time.Second, Timeout: 20 * time.Second,
		}),
		logger: logger,
	}
}

// TestProxy 每次使用独立的 Transport：未保存的配置不进入共享缓存，也不会复用旧连接而跳过代理认证。
func (t *ProxyTester) TestProxy(ctx context.Context, target mgmt.ProxyTestTarget, proxy *catalog.OutboundProxy) (result mgmt.ProxyTestResult) {
	started := time.Now()
	defer func() { result.LatencyMS = time.Since(started).Milliseconds() }()
	base, allowed := BaseURLForScope(target.TargetURL, target.NetworkScope)
	if !allowed {
		result.Code = "UPSTREAM_URL_REJECTED"
		return
	}
	proxyURL, err := parseProxyURL(proxy)
	if err != nil || proxyURL == nil {
		result.Code = "PROXY_CONFIGURATION_UNRECOVERABLE"
		return
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, base, nil)
	if err != nil {
		result.Code = "UPSTREAM_URL_REJECTED"
		return
	}
	details := ProxyRequestLog{Logger: t.logger, Operation: "provider_proxy_test", ProviderID: target.ProviderID}
	logProxyRequest(ctx, slog.LevelInfo, proxyURL, proxy.Headers, details)

	client := *t.clients.ForScope(target.NetworkScope)
	baseTransport := client.Transport.(*http.Transport).Clone()
	// 连接在独立的 goroutine 中建立，超时返回后回调仍可能执行，因此用原子变量传递状态码。
	var connectStatus atomic.Int64
	baseTransport.OnProxyConnectResponse = func(_ context.Context, _ *url.URL, _ *http.Request, response *http.Response) error {
		if response.StatusCode != http.StatusOK {
			connectStatus.Store(int64(response.StatusCode))
		}
		return nil
	}
	wrapped, transport := newProxyTransport(baseTransport, proxyURL, proxy.Headers, normalizedNetworkScope(target.NetworkScope))
	defer transport.CloseIdleConnections()
	client.Transport = wrapped

	response, err := client.Do(request)
	if err != nil {
		result.Code = proxyTestErrorCode(ctx, err)
		// 代理明确返回了拒绝状态码，多为账号参数、套餐或访问规则的限制，与网络不通分开提示。
		if status := int(connectStatus.Load()); status != 0 && result.Code == proxyTestTargetUnreachable {
			result.Code, result.HTTPStatus = proxyTestConnectRejected, status
		}
		LogTransportFailure(ctx, proxyLogger(details), result.Code, err, request.Header, UpstreamRequestLog{ProviderID: target.ProviderID})
		return
	}
	defer response.Body.Close()
	result.HTTPStatus = response.StatusCode
	// HTTP 代理转发明文请求时不建立隧道，407 与网关错误无法区分来自代理还是目标网站，按失败提示。
	if request.URL.Scheme == "http" && !catalog.SOCKSProxyScheme(proxyURL.Scheme) {
		switch response.StatusCode {
		case http.StatusProxyAuthRequired:
			result.Code = proxyTestAuthSuspected
			return
		case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
			result.Code = proxyTestTargetUnreachable
			return
		}
	}
	result.OK = true
	result.Code = "OK"
	return
}

func proxyTestErrorCode(ctx context.Context, err error) string {
	if errors.Is(ctx.Err(), context.Canceled) {
		return TransportCancelled
	}
	if errors.Is(err, ErrProxyAuthentication) {
		return TransportProxyAuth
	}
	// net/http 用 proxyconnect 标记连接代理本身（含 HTTPS 代理的 TLS 握手）时的错误。
	var operation *net.OpError
	if errors.As(err, &operation) && operation.Op == "proxyconnect" {
		return TransportProxyServer
	}
	if IsTimeout(ctx, err) {
		return proxyTestTargetTimeout
	}
	return proxyTestTargetUnreachable
}
