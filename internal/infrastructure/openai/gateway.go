// Package openai 实现 OpenAI 兼容协议的官方上游转发。
package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	gw "github.com/zentrola/zentrola/internal/application/gateway"
	"github.com/zentrola/zentrola/internal/domain/catalog"
	"github.com/zentrola/zentrola/internal/infrastructure/openaicodex"
	"github.com/zentrola/zentrola/internal/infrastructure/provider"
)

const codexSubscriptionBaseURL = "https://chatgpt.com/backend-api/codex"

type GatewayClient struct {
	client            *http.Client
	privateClient     *http.Client
	logger            *slog.Logger
	streamIdleTimeout time.Duration
}

func NewGatewayClient(headerTimeout time.Duration, loggers ...*slog.Logger) *GatewayClient {
	clients := provider.NewUpstreamClients(provider.UpstreamClientOptions{
		DialTimeout: 10 * time.Second, TLSHandshakeTimeout: 10 * time.Second, ResponseHeaderTimeout: headerTimeout,
		DisableCompression: true,
	})
	logger := slog.Default()
	if len(loggers) > 0 && loggers[0] != nil {
		logger = loggers[0]
	}
	return &GatewayClient{client: clients.Public, privateClient: clients.Private, logger: logger}
}

// UseStreamIdleTimeout 设置上游响应体的空闲读超时，必须在处理请求前调用；0 表示不限制。
func (c *GatewayClient) UseStreamIdleTimeout(timeout time.Duration) {
	c.streamIdleTimeout = max(timeout, 0)
}

func (c *GatewayClient) CloseIdleConnections() {
	provider.UpstreamClients{Public: c.client, Private: c.privateClient}.CloseIdleConnections()
}
func (c *GatewayClient) Open(ctx context.Context, route gw.Route, input gw.Request, credential []byte) (*gw.Response, error) {
	base := route.BaseURL
	upstreamPath := "/chat/completions"
	requestCredential := string(credential)
	accountID := ""
	if route.AuthType == "SUBSCRIPTION" {
		if route.AuthAdapter != openaicodex.AdapterCode || input.Protocol != gw.OpenAIResponsesProtocol || input.Path != "/v1/responses" {
			return nil, gw.ErrRoute
		}
		body, err := codexSubscriptionResponsesBody(input.Body)
		if err != nil {
			return nil, err
		}
		input.Body = body
		accessToken, account, expiresAt, err := openaicodex.RequestCredential(credential)
		if err != nil || expiresAt != nil && !expiresAt.After(time.Now().Add(time.Minute)) {
			return nil, gw.ErrCredential
		}
		requestCredential, accountID = accessToken, account
		base, upstreamPath = codexSubscriptionBaseURL, "/responses"
		route.NetworkScope = catalog.NetworkScopePublic
	}
	baseURL, allowed := provider.BaseURLForScope(base, route.NetworkScope)
	if !allowed {
		return nil, gw.ErrRoute
	}
	if !gw.IsOpenAIProtocol(input.Protocol) ||
		(input.Path != "/v1/chat/completions" && input.Path != "/v1/responses" && input.Path != "/v1/images/generations" && input.Path != "/v1/embeddings" && input.Path != "/v1/rerank") || input.BetaQuery {
		return nil, gw.ErrInvalid
	}
	if !provider.ValidCredential(requestCredential) {
		return nil, gw.ErrCredential
	}
	if route.AuthType != "SUBSCRIPTION" && input.Protocol == gw.OpenAIResponsesProtocol {
		upstreamPath = "/responses"
	} else if route.AuthType != "SUBSCRIPTION" && input.Protocol == gw.OpenAIImagesProtocol {
		upstreamPath = "/images/generations"
	} else if route.AuthType != "SUBSCRIPTION" && input.Protocol == gw.OpenAIEmbeddingsProtocol {
		upstreamPath = "/embeddings"
	}
	target := baseURL + upstreamPath
	if route.AuthType != "SUBSCRIPTION" && input.Protocol == gw.OpenAIRerankProtocol {
		target = rerankURL(baseURL)
	}
	if input.Protocol == gw.OpenAIProtocol && googleOpenAIEndpoint(baseURL) {
		body, err := googleChatBody(input.Body)
		if err != nil {
			return nil, err
		}
		input.Body = body
	}
	// 请求使用独立的可取消 context，供响应体空闲超时时中断上游连接。
	requestCtx, cancel := context.WithCancel(ctx)
	req, err := http.NewRequestWithContext(requestCtx, http.MethodPost, target, bytes.NewReader(input.Body))
	if err != nil {
		cancel()
		return nil, gw.ErrInvalid
	}
	req.GetBody = nil
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Accept-Encoding", "identity")
	req.Header.Set("Authorization", "Bearer "+requestCredential)
	if accountID != "" {
		req.Header.Set("ChatGPT-Account-Id", accountID)
		req.Header.Set("Originator", "zentrola")
	}
	if input.RequestID != "" {
		req.Header.Set("X-Request-ID", input.RequestID)
	}
	// 客户端 Authorization / Cookie / Anthropic / SDK Header 均不复制到上游。
	baseClient := c.client
	if route.NetworkScope == catalog.NetworkScopePrivate {
		baseClient = c.privateClient
	}
	client, cleanup, err := provider.ClientWithProxyForScope(ctx, baseClient, route.Proxy, route.NetworkScope, provider.ProxyRequestLog{
		Logger: c.logger, Operation: "gateway_inference", ProviderID: route.ProviderID, ResourceID: route.ResourceID, Protocol: gw.OpenAIEndpoint,
	})
	if err != nil {
		cancel()
		return nil, gw.ErrProxy
	}
	logFields := provider.UpstreamRequestLog{RequestID: input.RequestID, ProviderID: route.ProviderID, ResourceID: route.ResourceID, Protocol: input.Protocol}
	instrumented, sentHeaders := provider.TracedClient(client)
	resp, err := instrumented.Do(req)
	if err != nil {
		requestHeaders := provider.HeadersForLog(req.Header)
		sentHeaders.Delete(gatewaySensitiveHeaders...)
		cleanup()
		cancel()
		failure := gatewayTransportFailure(provider.TransportErrorCode(ctx, err, route.Proxy != nil))
		if failure == gw.ErrCancelled {
			return nil, failure
		}
		provider.LogTransportFailure(ctx, c.logger, failure.Code, err, requestHeaders, logFields)
		return nil, failure
	}
	if provider.IsRedirect(resp.StatusCode) {
		requestHeaders := provider.HeadersForLog(req.Header)
		sentHeaders.Delete(gatewaySensitiveHeaders...)
		provider.LogRedirectRejected(ctx, c.logger, resp.StatusCode, resp.Header.Get("Location"), requestHeaders, logFields)
		resp.Body.Close()
		cleanup()
		cancel()
		return nil, gw.ErrUpstream
	}
	return &gw.Response{Status: resp.StatusCode, Headers: resp.Header, Body: provider.NewTrackedBody(resp.Body, provider.TrackedBodyOptions{
		SentHeaders: sentHeaders, SensitiveHeaders: gatewaySensitiveHeaders,
		IdleTimeout: c.streamIdleTimeout, IdleError: errStreamIdleTimeout, Cancel: cancel, Cleanup: cleanup,
	})}, nil
}

func googleOpenAIEndpoint(base string) bool {
	endpoint, err := url.Parse(base)
	return err == nil && strings.EqualFold(endpoint.Hostname(), "generativelanguage.googleapis.com") &&
		(endpoint.Path == "/v1beta/openai" || endpoint.Path == "/v1/openai")
}

// Google 的 OpenAI 兼容 Chat Completions 不接受 store 字段；仅移除明确禁用的存储请求。
func googleChatBody(body []byte) ([]byte, error) {
	var request map[string]json.RawMessage
	if err := json.Unmarshal(body, &request); err != nil || request == nil {
		return nil, gw.ErrInvalid
	}
	raw, exists := request["store"]
	if !exists {
		return body, nil
	}
	var store *bool
	if err := json.Unmarshal(raw, &store); err != nil || store != nil && *store {
		return nil, gw.ErrInvalid
	}
	delete(request, "store")
	encoded, err := json.Marshal(request)
	if err != nil {
		return nil, gw.ErrInvalid
	}
	return encoded, nil
}

// gatewaySensitiveHeaders 是响应结束后需从已发送请求中清除的凭据 Header。
var gatewaySensitiveHeaders = []string{"Authorization", "ChatGPT-Account-Id"}

// errStreamIdleTimeout 同时满足 errors.Is(err, gw.ErrTimeout) 与 errors.Is(err, context.DeadlineExceeded)，
// 供上层把响应体空闲超时归类为上游超时。
var errStreamIdleTimeout = fmt.Errorf("%w: %w", provider.ErrStreamIdleTimeout, gw.ErrTimeout)

// gatewayTransportFailure 把传输错误分类码映射为网关失败类型。
func gatewayTransportFailure(code string) *gw.Failure {
	switch code {
	case provider.TransportCancelled:
		return gw.ErrCancelled
	case provider.TransportProxyAuth:
		return gw.ErrProxyAuth
	case provider.TransportProxyServer:
		return gw.ErrProxyServer
	case provider.TransportTimeout:
		return gw.ErrTimeout
	default:
		return gw.ErrUpstream
	}
}

// codexSubscriptionResponsesBody 收紧 ChatGPT Codex 订阅端点的请求形态。
// 该端点只提供 SSE；网关不把流式事件重新聚合成非流式 Responses JSON。
func codexSubscriptionResponsesBody(body []byte) ([]byte, error) {
	var request map[string]json.RawMessage
	if err := json.Unmarshal(body, &request); err != nil {
		return nil, gw.ErrInvalid
	}
	var stream bool
	if raw, ok := request["stream"]; !ok || json.Unmarshal(raw, &stream) != nil || !stream {
		return nil, gw.ErrInvalid
	}
	request["stream"] = json.RawMessage("true")
	request["store"] = json.RawMessage("false")

	if raw, ok := request["input"]; ok {
		trimmed := bytes.TrimSpace(raw)
		switch {
		case len(trimmed) > 0 && trimmed[0] == '"':
			var text string
			if err := json.Unmarshal(trimmed, &text); err != nil {
				return nil, gw.ErrInvalid
			}
			messages := []codexInputMessage{{
				Type: "message",
				Role: "user",
				Content: []codexInputContent{{
					Type: "input_text",
					Text: text,
				}},
			}}
			encoded, err := json.Marshal(messages)
			if err != nil {
				return nil, gw.ErrInvalid
			}
			request["input"] = encoded
		case len(trimmed) == 0 || trimmed[0] != '[':
			return nil, gw.ErrInvalid
		}
	}
	encoded, err := json.Marshal(request)
	if err != nil {
		return nil, gw.ErrInvalid
	}
	return encoded, nil
}

type codexInputMessage struct {
	Type    string              `json:"type"`
	Role    string              `json:"role"`
	Content []codexInputContent `json:"content"`
}

type codexInputContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// 通义千问（DashScope）的 OpenAI 兼容地址以 /compatible-mode/v1 结尾，但这个路径下没有 /rerank；
// 兼容协议的重排序接口在同一域名的 /compatible-api/v1/reranks，请求与响应格式与常见 /rerank 协议相同。
const (
	qwenCompatibleModeSuffix = "/compatible-mode/v1"
	qwenRerankPath           = "/compatible-api/v1/reranks"
)

// rerankURL 返回重排序请求的上游地址：千问兼容地址改用其重排序接口，其他服务商为 Base URL + /rerank。
func rerankURL(baseURL string) string {
	trimmed := strings.TrimRight(baseURL, "/")
	if prefix, ok := strings.CutSuffix(trimmed, qwenCompatibleModeSuffix); ok {
		return prefix + qwenRerankPath
	}
	return trimmed + "/rerank"
}
