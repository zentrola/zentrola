package modelcatalog

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	mgmt "github.com/zentrola/zentrola/internal/application/management"
	"github.com/zentrola/zentrola/internal/domain/catalog"
)

func customSource(endpoints ...mgmt.ProviderEndpoint) mgmt.ModelDiscoverySource {
	return mgmt.ModelDiscoverySource{ProviderCode: "provider-custom", Endpoints: endpoints}
}

func TestDiscoverStandardOpenAICatalogForCustomProvider(t *testing.T) {
	discoverer := NewDiscoverer(nil)
	discoverer.client.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.Method != http.MethodGet || request.URL.String() != "https://api.example.com/v1/models" ||
			request.Header.Get("Authorization") != "Bearer test-secret" {
			t.Fatalf("invalid standard discovery request: %s %s", request.Method, request.URL.String())
		}
		// 中转站的目录常缺少 object 与 owned_by，并混入无效编码，解码必须容忍而不是整体拒绝。
		body := `{"data":[{"id":"gpt-6.2-sol"},{"id":"claude-opus-5-5","owned_by":"anthropic"},{"id":"bad model\n"},{"id":"gpt-6.2-sol"}]}`
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})

	source := customSource(mgmt.ProviderEndpoint{ProtocolType: "OPENAI", BaseURL: "https://api.example.com/v1"})
	if !discoverer.Supports(source) {
		t.Fatal("custom provider with OpenAI endpoint should support model sync")
	}
	models, result := discoverer.Discover(context.Background(), source, []byte("test-secret"), nil)
	if !result.OK || result.Code != "OK" || len(models) != 2 {
		t.Fatalf("unexpected standard discovery: %+v %+v", models, result)
	}
	if models[0].Code != "claude-opus-5-5" || models[1].Code != "gpt-6.2-sol" || models[1].Name != "GPT-6.2-sol" {
		t.Fatalf("unexpected standard catalog models: %+v", models)
	}
}

func TestDiscoverStandardAnthropicCatalogWithoutOpenAIEndpoint(t *testing.T) {
	discoverer := NewDiscoverer(nil)
	discoverer.client.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.String() != "https://api.example.com/anthropic/v1/models?limit=1000" ||
			request.Header.Get("x-api-key") != "test-secret" || request.Header.Get("anthropic-version") != anthropicAPIVersion ||
			request.Header.Get("Authorization") != "" {
			t.Fatalf("invalid standard Anthropic request: %s %+v", request.URL.String(), request.Header)
		}
		// 兼容实现通常不返回 has_more，缺失时不得继续翻页。
		body := `{"data":[{"id":"claude-opus-5-5","display_name":"Claude Opus 5.5","capabilities":{"image_input":{"supported":true}}},` +
			`{"id":"claude-sonnet-4-5","lifecycle":"deprecated"}]}`
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})

	source := customSource(mgmt.ProviderEndpoint{ProtocolType: "ANTHROPIC", BaseURL: "https://api.example.com/anthropic"})
	models, result := discoverer.Discover(context.Background(), source, []byte("test-secret"), nil)
	if !result.OK || len(models) != 1 || models[0].Code != "claude-opus-5-5" || models[0].Name != "Claude Opus 5.5" {
		t.Fatalf("unexpected standard Anthropic discovery: %+v %+v", models, result)
	}
	if len(models[0].InputModalities) != 2 || models[0].InputModalities[1] != "IMAGE" {
		t.Fatalf("image capability was not carried over: %+v", models[0])
	}
}

func TestStandardCatalogPrefersOpenAIEndpoint(t *testing.T) {
	discoverer := NewDiscoverer(nil)
	discoverer.client.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if !strings.HasPrefix(request.URL.String(), "https://api.example.com/v1/models") {
			t.Fatalf("OpenAI endpoint should win over Anthropic: %s", request.URL.String())
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"data":[{"id":"glm-5"}]}`)), Header: make(http.Header)}, nil
	})

	models, result := discoverer.Discover(context.Background(), customSource(
		mgmt.ProviderEndpoint{ProtocolType: "ANTHROPIC", BaseURL: "https://api.example.com/anthropic"},
		mgmt.ProviderEndpoint{ProtocolType: "OPENAI", BaseURL: "https://api.example.com/v1"},
	), []byte("test-secret"), nil)
	if !result.OK || len(models) != 1 || models[0].Code != "glm-5" {
		t.Fatalf("unexpected discovery: %+v %+v", models, result)
	}
}

func TestStandardCatalogReadsPrivateEndpointThroughPrivateClient(t *testing.T) {
	discoverer := NewDiscoverer(nil)
	discoverer.client.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("private endpoint must not use the public client")
		return nil, nil
	})
	discoverer.privateClient.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.String() != "http://10.1.2.3:8000/v1/models" {
			t.Fatalf("invalid private catalog request: %s", request.URL.String())
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"data":[{"id":"qwen3-32b"}]}`)), Header: make(http.Header)}, nil
	})

	models, result := discoverer.Discover(context.Background(), customSource(mgmt.ProviderEndpoint{
		ProtocolType: "OPENAI", BaseURL: "http://10.1.2.3:8000/v1", NetworkScope: catalog.NetworkScopePrivate,
	}), []byte("test-secret"), nil)
	if !result.OK || len(models) != 1 || models[0].Code != "qwen3-32b" {
		t.Fatalf("unexpected private discovery: %+v %+v", models, result)
	}
}

func TestStandardCatalogRejectsUnusableSources(t *testing.T) {
	for _, tt := range []struct {
		name   string
		source mgmt.ModelDiscoverySource
	}{
		{"没有协议地址", customSource()},
		{"未知协议", customSource(mgmt.ProviderEndpoint{ProtocolType: "GEMINI", BaseURL: "https://api.example.com/v1"})},
		{"公网地址未使用 HTTPS", customSource(mgmt.ProviderEndpoint{ProtocolType: "OPENAI", BaseURL: "http://api.example.com/v1"})},
		{"公网地址指向内网", customSource(mgmt.ProviderEndpoint{ProtocolType: "OPENAI", BaseURL: "https://10.1.2.3/v1"})},
	} {
		discoverer := NewDiscoverer(nil)
		discoverer.client.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
			t.Fatalf("%s: unusable source reached transport", tt.name)
			return nil, nil
		})
		if discoverer.Supports(tt.source) || discoverer.SupportsCredential(tt.source) {
			t.Fatalf("%s: unusable source reported as supported", tt.name)
		}
		if models, result := discoverer.Discover(context.Background(), tt.source, []byte("test-secret"), nil); result.OK ||
			result.Code != "MODEL_CATALOG_UNSUPPORTED" || models != nil {
			t.Fatalf("%s: unusable source accepted: %+v %+v", tt.name, models, result)
		}
	}
}

func TestStandardCatalogRejectsSubscriptionCredential(t *testing.T) {
	discoverer := NewDiscoverer(nil)
	discoverer.client.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("subscription credential reached transport")
		return nil, nil
	})
	source := customSource(mgmt.ProviderEndpoint{ProtocolType: "OPENAI", BaseURL: "https://api.example.com/v1"})
	source.AuthType, source.AuthAdapter = mgmt.AuthTypeSubscription, mgmt.AuthAdapterClaudeCode
	if discoverer.SupportsCredential(source) {
		t.Fatal("standard catalog should not accept subscription credentials")
	}
	if _, result := discoverer.Discover(context.Background(), source, []byte("test-secret"), nil); result.OK ||
		result.Code != "MODEL_CATALOG_UNSUPPORTED" {
		t.Fatalf("subscription credential accepted: %+v", result)
	}
}

// 没有实现模型目录接口的服务商返回 404 或 405，要与上游故障区分开，提示改用手工配置映射。
func TestStandardCatalogReportsMissingCatalogEndpoint(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusMethodNotAllowed} {
		discoverer := NewDiscoverer(nil)
		discoverer.client.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(`{"error":"not found"}`)), Header: make(http.Header)}, nil
		})
		models, result := discoverer.Discover(context.Background(), customSource(
			mgmt.ProviderEndpoint{ProtocolType: "OPENAI", BaseURL: "https://api.example.com/v1"},
		), []byte("test-secret"), nil)
		if result.OK || result.Code != "MODEL_CATALOG_NOT_FOUND" || result.HTTPStatus != status || models != nil {
			t.Fatalf("missing catalog endpoint not reported for %d: %+v %+v", status, models, result)
		}
	}
}

func TestStandardCatalogRejectsInvalidResponse(t *testing.T) {
	for _, body := range []string{`{}`, `{"data":{}}`, `not json`} {
		discoverer := NewDiscoverer(nil)
		discoverer.client.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
		})
		models, result := discoverer.Discover(context.Background(), customSource(
			mgmt.ProviderEndpoint{ProtocolType: "OPENAI", BaseURL: "https://api.example.com/v1"},
		), []byte("test-secret"), nil)
		if result.OK || result.Code != "UPSTREAM_INVALID_RESPONSE" || models != nil {
			t.Fatalf("invalid catalog accepted: %q %+v %+v", body, models, result)
		}
	}
}
