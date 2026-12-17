package openai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	gw "github.com/zentrola/zentrola/internal/application/gateway"
	"github.com/zentrola/zentrola/internal/domain/catalog"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestNativeOpenAIForwarding(t *testing.T) {
	c := NewGatewayClient(time.Second)
	calls := 0
	var headers http.Header
	const body = `{"model":"deepseek-v4-flash","store":false,"tools":[{"function":{"parameters":{"const":9007199254740993}}}],"messages":[{"role":"tool","tool_call_id":"call_a","content":"answer"}]}`
	c.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		headers = r.Header
		if r.URL.String() != "https://api.deepseek.com/chat/completions" || r.Method != "POST" || r.GetBody != nil {
			t.Fatal("incorrect native URL or replay policy")
		}
		if r.Header.Get("Authorization") != "Bearer upstream-only" || r.Header.Get("x-api-key") != "" || r.Header.Get("Cookie") != "" || r.Header.Get("anthropic-version") != "" {
			t.Fatal("credential isolation failed")
		}
		data, _ := io.ReadAll(r.Body)
		if string(data) != body {
			t.Fatal("opaque tool content modified")
		}
		return &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": {"2"}}, Body: io.NopCloser(strings.NewReader(`{"error":{"message":"rate limited"}}`))}, nil
	})
	resp, err := c.Open(context.Background(), gw.Route{BaseURL: "https://api.deepseek.com/"}, gw.Request{Protocol: gw.OpenAIProtocol, Path: "/v1/chat/completions", Body: []byte(body), ProtocolHeaders: map[string][]string{"Cookie": {"private"}, "Authorization": {"Bearer virtual-key"}}}, []byte("upstream-only"))
	if err != nil || resp.Status != 429 || calls != 1 {
		t.Fatal("response changed or retried")
	}
	resp.Body.Close()
	if headers.Get("Authorization") != "" {
		t.Fatal("credential retained after Close")
	}
	for _, base := range []string{"http://api.deepseek.com", "https://127.0.0.1", "https://localhost", "https://api.deepseek.com@evil.test", "https://api.deepseek.com?x=1", "https://api.deepseek.com/path/../escape"} {
		if _, err := c.Open(context.Background(), gw.Route{BaseURL: base}, gw.Request{Protocol: gw.OpenAIProtocol, Path: "/v1/chat/completions"}, []byte("key")); !errors.Is(err, gw.ErrRoute) {
			t.Fatal("untrusted destination accepted")
		}
	}
	if calls != 1 {
		t.Fatal("rejected URL reached transport")
	}
}

func TestGoogleOpenAIChatOmitsDisabledStore(t *testing.T) {
	for _, tt := range []struct {
		name      string
		base      string
		body      string
		unchanged bool
	}{
		{"v1beta false", "https://generativelanguage.googleapis.com/v1beta/openai", `{"model":"gemini-test","store":false,"messages":[{"role":"user","content":"store"}],"extra":{"store":true},"large":9007199254740993}`, false},
		{"v1 null", "https://generativelanguage.googleapis.com/v1/openai", `{"model":"gemini-test","store":null,"messages":[{"role":"user","content":"hi"}]}`, false},
		{"v1beta absent", "https://generativelanguage.googleapis.com/v1beta/openai", `{"model":"gemini-test","messages":[{"role":"user","content":"hi"}]}`, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client := NewGatewayClient(time.Second)
			client.client.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
				if request.URL.String() != tt.base+"/chat/completions" {
					t.Fatalf("unexpected Google endpoint: %s", request.URL)
				}
				body, err := io.ReadAll(request.Body)
				if err != nil {
					t.Fatal(err)
				}
				var payload map[string]json.RawMessage
				if err := json.Unmarshal(body, &payload); err != nil {
					t.Fatal(err)
				}
				if _, exists := payload["store"]; exists {
					t.Fatalf("unsupported store field reached Google: %s", body)
				}
				if tt.unchanged && string(body) != tt.body {
					t.Fatalf("Google request without store changed: %s", body)
				}
				if tt.name == "v1beta false" && (!bytes.Contains(body, []byte(`"extra":{"store":true}`)) ||
					!bytes.Contains(body, []byte("9007199254740993"))) {
					t.Fatalf("other request content changed: %s", body)
				}
				return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{}`))}, nil
			})
			response, err := client.Open(context.Background(), gw.Route{BaseURL: tt.base}, gw.Request{
				Protocol: gw.OpenAIProtocol, Path: "/v1/chat/completions", Body: []byte(tt.body),
			}, []byte("upstream-key"))
			if err != nil || response == nil || response.Status != http.StatusOK {
				t.Fatalf("Google request failed: response=%+v err=%v", response, err)
			}
			_ = response.Body.Close()
		})
	}
}

func TestGoogleOpenAIChatRejectsEnabledStore(t *testing.T) {
	for _, store := range []string{"true", `"false"`} {
		t.Run(store, func(t *testing.T) {
			client := NewGatewayClient(time.Second)
			client.client.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
				t.Fatal("unsupported store value reached Google")
				return nil, nil
			})
			_, err := client.Open(context.Background(), gw.Route{
				BaseURL: "https://generativelanguage.googleapis.com/v1beta/openai",
			}, gw.Request{
				Protocol: gw.OpenAIProtocol, Path: "/v1/chat/completions",
				Body: []byte(`{"model":"gemini-test","store":` + store + `,"messages":[{"role":"user","content":"hi"}]}`),
			}, []byte("upstream-key"))
			if !errors.Is(err, gw.ErrInvalid) {
				t.Fatalf("unsupported store value %s error=%v", store, err)
			}
		})
	}
}

func TestPrivateEndpointForwarding(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/v1/chat/completions" || request.Header.Get("Authorization") != "Bearer private-key" {
			t.Errorf("unexpected private endpoint request: path=%s headers=%v", request.URL.Path, request.Header)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"chatcmpl-private"}`))
	}))
	defer server.Close()

	client := NewGatewayClient(time.Second)
	response, err := client.Open(context.Background(), gw.Route{
		BaseURL: server.URL + "/v1", NetworkScope: catalog.NetworkScopePrivate,
	}, gw.Request{Protocol: gw.OpenAIProtocol, Path: "/v1/chat/completions", Body: []byte(`{"model":"private-model"}`)}, []byte("private-key"))
	if err != nil || response.Status != http.StatusOK {
		t.Fatalf("private endpoint forwarding failed: response=%+v err=%v", response, err)
	}
	_ = response.Body.Close()
}

func TestResponsesForwarding(t *testing.T) {
	c := NewGatewayClient(time.Second)
	const body = `{"model":"system-model","input":"hello","store":true,"stream":false}`
	c.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://api.example.com/v1/responses" {
			t.Fatalf("unexpected Responses URL: %s", r.URL)
		}
		data, _ := io.ReadAll(r.Body)
		if string(data) != body {
			t.Fatalf("API key Responses request was changed: %s", data)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"id":"resp_1"}`))}, nil
	})
	response, err := c.Open(context.Background(), gw.Route{BaseURL: "https://api.example.com/v1"}, gw.Request{
		Protocol: gw.OpenAIResponsesProtocol,
		Path:     "/v1/responses",
		Body:     []byte(body),
	}, []byte("upstream-only"))
	if err != nil || response.Status != 200 {
		t.Fatalf("Responses forwarding failed: response=%+v err=%v", response, err)
	}
	response.Body.Close()
}

func TestImageGenerationForwarding(t *testing.T) {
	c := NewGatewayClient(time.Second)
	const body = `{"model":"gpt-image","prompt":"draw an otter","stream":true,"partial_images":2}`
	c.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://api.example.com/v1/images/generations" || r.Method != http.MethodPost {
			t.Fatalf("unexpected Images URL: %s", r.URL)
		}
		if r.Header.Get("Authorization") != "Bearer upstream-only" || r.Header.Get("Accept") != "application/json, text/event-stream" {
			t.Fatalf("unexpected Images headers: %+v", r.Header)
		}
		data, _ := io.ReadAll(r.Body)
		if string(data) != body {
			t.Fatalf("Images request changed: %s", data)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"text/event-stream"}},
			Body:       io.NopCloser(strings.NewReader("event: image_generation.completed\ndata: {\"type\":\"image_generation.completed\",\"b64_json\":\"aW1hZ2U=\"}\n\n")),
		}, nil
	})
	response, err := c.Open(context.Background(), gw.Route{BaseURL: "https://api.example.com/v1"}, gw.Request{
		Protocol: gw.OpenAIImagesProtocol,
		Path:     "/v1/images/generations",
		Body:     []byte(body),
	}, []byte("upstream-only"))
	if err != nil || response.Status != http.StatusOK {
		t.Fatalf("Images forwarding failed: response=%+v err=%v", response, err)
	}
	data, readErr := io.ReadAll(response.Body)
	response.Body.Close()
	if readErr != nil || !strings.Contains(string(data), `"b64_json":"aW1hZ2U="`) {
		t.Fatalf("Images response changed: %s, %v", data, readErr)
	}
}

func TestImageGenerationRejectsSubscriptionCredential(t *testing.T) {
	c := NewGatewayClient(time.Second)
	_, err := c.Open(context.Background(), gw.Route{AuthType: "SUBSCRIPTION", AuthAdapter: "OPENAI_CODEX"}, gw.Request{
		Protocol: gw.OpenAIImagesProtocol,
		Path:     "/v1/images/generations",
		Body:     []byte(`{"model":"gpt-image","prompt":"draw an otter"}`),
	}, []byte("subscription"))
	if !errors.Is(err, gw.ErrRoute) {
		t.Fatalf("Images accepted a subscription credential: %v", err)
	}
}

func TestEmbeddingsForwarding(t *testing.T) {
	c := NewGatewayClient(time.Second)
	const body = `{"model":"text-embedding-v4","input":["第一段","second"],"dimensions":1024}`
	c.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://api.example.com/v1/embeddings" || r.Method != http.MethodPost {
			t.Fatalf("unexpected Embeddings URL: %s", r.URL)
		}
		if r.Header.Get("Authorization") != "Bearer upstream-only" {
			t.Fatalf("unexpected Embeddings headers: %+v", r.Header)
		}
		data, _ := io.ReadAll(r.Body)
		if string(data) != body {
			t.Fatalf("Embeddings request changed: %s", data)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"object":"list","data":[],"usage":{"prompt_tokens":3,"total_tokens":3}}`)),
		}, nil
	})
	response, err := c.Open(context.Background(), gw.Route{BaseURL: "https://api.example.com/v1"}, gw.Request{
		Protocol: gw.OpenAIEmbeddingsProtocol,
		Path:     "/v1/embeddings",
		Body:     []byte(body),
	}, []byte("upstream-only"))
	if err != nil || response.Status != http.StatusOK {
		t.Fatalf("Embeddings forwarding failed: response=%+v err=%v", response, err)
	}
	response.Body.Close()
	if _, err := c.Open(context.Background(), gw.Route{AuthType: "SUBSCRIPTION", AuthAdapter: "OPENAI_CODEX"}, gw.Request{
		Protocol: gw.OpenAIEmbeddingsProtocol, Path: "/v1/embeddings", Body: []byte(body),
	}, []byte("subscription")); !errors.Is(err, gw.ErrRoute) {
		t.Fatalf("Embeddings accepted a subscription credential: %v", err)
	}
}

func TestRerankForwardingUsesConfiguredProviderBase(t *testing.T) {
	client := NewGatewayClient(time.Second)
	client.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://api.example.com/v2/rerank" || r.Header.Get("Authorization") != "Bearer rerank-key" {
			t.Fatalf("unexpected rerank request: %s %s", r.URL, r.Header.Get("Authorization"))
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"results":[]}`))}, nil
	})
	response, err := client.Open(context.Background(), gw.Route{BaseURL: "https://api.example.com/v2", EndpointProtocol: gw.OpenAIEndpoint},
		gw.Request{Protocol: gw.OpenAIRerankProtocol, Path: "/v1/rerank", Body: []byte(`{"model":"rerank"}`)}, []byte("rerank-key"))
	if err != nil || response.Status != http.StatusOK {
		t.Fatalf("rerank response = %+v, %v", response, err)
	}
	_ = response.Body.Close()
}

func TestRerankURL(t *testing.T) {
	tests := map[string]string{
		"https://api.example.com/v1":                                    "https://api.example.com/v1/rerank",
		"https://api.example.com/v1/":                                   "https://api.example.com/v1/rerank",
		"https://dashscope.aliyuncs.com/compatible-mode/v1":             "https://dashscope.aliyuncs.com/compatible-api/v1/reranks",
		"https://ws-1.cn-beijing.maas.aliyuncs.com/compatible-mode/v1/": "https://ws-1.cn-beijing.maas.aliyuncs.com/compatible-api/v1/reranks",
		// 只匹配路径末尾，其他位置出现同名片段时仍按通用协议拼接。
		"https://proxy.example.com/compatible-mode/v1/extra": "https://proxy.example.com/compatible-mode/v1/extra/rerank",
	}
	for base, want := range tests {
		if got := rerankURL(base); got != want {
			t.Errorf("rerankURL(%q) = %q, want %q", base, got, want)
		}
	}
}

func TestRerankForwardingUsesQwenRerankEndpoint(t *testing.T) {
	client := NewGatewayClient(time.Second)
	client.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://dashscope.aliyuncs.com/compatible-api/v1/reranks" {
			t.Fatalf("unexpected rerank URL: %s", r.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"results":[]}`))}, nil
	})
	response, err := client.Open(context.Background(), gw.Route{BaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1", EndpointProtocol: gw.OpenAIEndpoint},
		gw.Request{Protocol: gw.OpenAIRerankProtocol, Path: "/v1/rerank", Body: []byte(`{"model":"qwen3-rerank"}`)}, []byte("rerank-key"))
	if err != nil || response.Status != http.StatusOK {
		t.Fatalf("rerank response = %+v, %v", response, err)
	}
	_ = response.Body.Close()
}

func codexTestCredential() []byte {
	payload := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"exp":%d}`, time.Now().UTC().Add(time.Hour).Unix())))
	return []byte(fmt.Sprintf(`{"auth_mode":"chatgpt","tokens":{"id_token":"id","access_token":"x.%s.x","refresh_token":"refresh","account_id":"account-1"}}`, payload))
}

func TestCodexSubscriptionResponsesForwarding(t *testing.T) {
	c := NewGatewayClient(time.Second)
	var headers http.Header
	c.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		headers = r.Header
		if r.URL.String() != "https://chatgpt.com/backend-api/codex/responses" || r.Method != http.MethodPost {
			t.Fatalf("unexpected subscription URL: %s", r.URL)
		}
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer x.") || strings.Contains(r.Header.Get("Authorization"), "refresh") || r.Header.Get("ChatGPT-Account-Id") != "account-1" || r.Header.Get("Originator") != "zentrola" {
			t.Fatalf("unexpected subscription headers: %+v", r.Header)
		}
		var request struct {
			Input []struct {
				Type    string `json:"type"`
				Role    string `json:"role"`
				Content []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"content"`
			} `json:"input"`
			Store  *bool           `json:"store"`
			Stream bool            `json:"stream"`
			Future json.RawMessage `json:"future"`
		}
		data, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(data, &request); err != nil {
			t.Fatalf("invalid subscription request: %s: %v", data, err)
		}
		if !request.Stream || request.Store == nil || *request.Store || string(request.Future) != "9007199254740993" ||
			len(request.Input) != 1 || request.Input[0].Type != "message" || request.Input[0].Role != "user" ||
			len(request.Input[0].Content) != 1 || request.Input[0].Content[0].Type != "input_text" || request.Input[0].Content[0].Text != "draw an otter" {
			t.Fatalf("subscription request was not normalized: %s", data)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader("event: response.completed\ndata: {}\n\n"))}, nil
	})
	auth := codexTestCredential()
	response, err := c.Open(context.Background(), gw.Route{AuthType: "SUBSCRIPTION", AuthAdapter: "OPENAI_CODEX"}, gw.Request{
		Protocol: gw.OpenAIResponsesProtocol, Path: "/v1/responses", Body: []byte(`{"model":"system-model","input":"draw an otter","store":true,"stream":true,"future":9007199254740993}`),
	}, auth)
	clear(auth)
	if err != nil || response.Status != 200 {
		t.Fatalf("subscription forwarding failed: response=%+v err=%v", response, err)
	}
	response.Body.Close()
	if headers.Get("Authorization") != "" || headers.Get("ChatGPT-Account-Id") != "" {
		t.Fatal("subscription credential retained after Close")
	}
}

func TestCodexSubscriptionChatOutputOptions(t *testing.T) {
	c := NewGatewayClient(time.Second)
	c.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		var body map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if r.URL.Path != "/backend-api/codex/responses" || string(body["reasoning"]) != `{"effort":"low"}` ||
			string(body["text"]) != `{"format":{"type":"json_object"}}` || string(body["stream"]) != "true" ||
			body["reasoning_effort"] != nil || body["response_format"] != nil {
			t.Fatalf("unexpected Responses request: %s %s", r.URL.Path, body)
		}
		const sse = `event: response.completed
data: {"response":{"id":"resp_test","output":[{"type":"message","content":[{"type":"output_text","text":"{\"ok\":true}"}]}]}}

`
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}},
			Body: io.NopCloser(strings.NewReader(sse))}, nil
	})
	response, err := gw.NewCompatibleUpstream(nil, c).Open(t.Context(), gw.Route{AuthType: "SUBSCRIPTION", AuthAdapter: "OPENAI_CODEX"}, gw.Request{
		Protocol: gw.OpenAIProtocol, Path: "/v1/chat/completions", Body: []byte(`{"model":"gpt-6-luna","messages":[{"role":"user","content":"Reply in JSON"}],"reasoning_effort":"low","response_format":{"type":"json_object"}}`),
	}, codexTestCredential())
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil || !bytes.Contains(data, []byte(`"content":"{\"ok\":true}"`)) {
		t.Fatalf("unexpected Chat response: %s, %v", data, err)
	}
}

func TestCodexSubscriptionResponsesRequiresStreaming(t *testing.T) {
	c := NewGatewayClient(time.Second)
	calls := 0
	c.client.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		calls++
		return nil, errors.New("unexpected transport call")
	})
	for _, body := range []string{
		`{"model":"system-model","input":"hello"}`,
		`{"model":"system-model","input":"hello","stream":false}`,
		`{"model":"system-model","input":null,"stream":true}`,
	} {
		_, err := c.Open(context.Background(), gw.Route{AuthType: "SUBSCRIPTION", AuthAdapter: "OPENAI_CODEX"}, gw.Request{
			Protocol: gw.OpenAIResponsesProtocol, Path: "/v1/responses", Body: []byte(body),
		}, []byte("unused"))
		if !errors.Is(err, gw.ErrInvalid) {
			t.Fatalf("unsupported subscription request accepted: body=%s err=%v", body, err)
		}
	}
	if calls != 0 {
		t.Fatalf("invalid subscription request reached transport %d times", calls)
	}
}

func TestRedirectAndTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		if string(data) == "slow" {
			<-r.Context().Done()
			return
		}
		w.Header().Set("Location", "https://example.invalid/leak")
		w.WriteHeader(307)
	}))
	defer server.Close()
	target, _ := url.Parse(server.URL)
	c := NewGatewayClient(30 * time.Millisecond)
	defer c.CloseIdleConnections()
	transport := c.client.Transport.(*http.Transport).Clone()
	transport.DialContext = (&net.Dialer{Timeout: time.Second}).DialContext
	c.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		copy := r.Clone(r.Context())
		copy.URL.Scheme = target.Scheme
		copy.URL.Host = target.Host
		return transport.RoundTrip(copy)
	})
	for _, tc := range []struct {
		body string
		err  error
	}{{"redirect", gw.ErrUpstream}, {"slow", gw.ErrTimeout}} {
		_, err := c.Open(context.Background(), gw.Route{BaseURL: "https://api.deepseek.com"}, gw.Request{Protocol: gw.OpenAIProtocol, Path: "/v1/chat/completions", Body: []byte(tc.body)}, []byte("key"))
		if !errors.Is(err, tc.err) {
			t.Fatal("timeout/redirect policy incorrect")
		}
	}
}

func TestGatewayTransportDiagnosticsRedactSecrets(t *testing.T) {
	for _, environment := range []string{"dev", "test", "prod"} {
		t.Run(environment, func(t *testing.T) {
			var logs bytes.Buffer
			client := NewGatewayClient(time.Second, slog.New(slog.NewJSONHandler(&logs, nil)))
			client.client.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
				return nil, errors.New("transport failed with credential=network-secret")
			})
			_, err := client.Open(context.Background(), gw.Route{
				BaseURL: "https://api.example.com/v1", ProviderID: 11, ResourceID: 22,
			}, gw.Request{
				Protocol: gw.OpenAIResponsesProtocol, Path: "/v1/responses", RequestID: "req_diagnostic",
			}, []byte("provider-secret"))
			if !errors.Is(err, gw.ErrUpstream) {
				t.Fatalf("unexpected error: %v", err)
			}
			output := logs.String()
			for _, expected := range []string{"provider upstream request failed", "req_diagnostic", `"provider_id":11`, `"resource_id":22`} {
				if !strings.Contains(output, expected) {
					t.Fatalf("missing diagnostic %q: %s", expected, output)
				}
			}
			if strings.Contains(output, "network-secret") || strings.Contains(output, "provider-secret") ||
				!strings.Contains(output, `"redacted":true`) || !strings.Contains(output, "******") {
				t.Fatalf("gateway diagnostic exposed a secret: %s", output)
			}
		})
	}
}

func TestGatewayReportsProxyAuthenticationRejection(t *testing.T) {
	proxyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusProxyAuthRequired)
	}))
	defer proxyServer.Close()
	proxyURL := strings.Replace(proxyServer.URL, "://", "://user:wrong-password@", 1)
	var logs bytes.Buffer
	client := NewGatewayClient(time.Second, slog.New(slog.NewJSONHandler(&logs, nil)))
	defer client.CloseIdleConnections()
	_, err := client.Open(context.Background(), gw.Route{
		BaseURL: "https://api.example.com", ProviderID: 11, ResourceID: 22,
		Proxy: &catalog.OutboundProxy{URL: proxyURL},
	}, gw.Request{Protocol: gw.OpenAIProtocol, Path: "/v1/chat/completions", RequestID: "req_proxy_auth"}, []byte("provider-secret"))
	if !errors.Is(err, gw.ErrProxyAuth) {
		t.Fatalf("proxy authentication rejection was not reported: %v", err)
	}
	output := logs.String()
	if !strings.Contains(output, `"error_code":"PROXY_AUTH_REJECTED"`) ||
		!strings.Contains(output, `"failure_kind":"proxy_auth"`) ||
		strings.Contains(output, "wrong-password") || strings.Contains(output, "provider-secret") {
		t.Fatalf("unsafe or incomplete proxy diagnostic: %s", output)
	}
}

func TestStreamIdleTimeout(t *testing.T) {
	c := NewGatewayClient(time.Second)
	c.UseStreamIdleTimeout(50 * time.Millisecond)
	var requestCtx context.Context
	c.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		requestCtx = r.Context()
		reader, writer := io.Pipe()
		go func() { _, _ = writer.Write([]byte("data: {}\n\n")) }()
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: reader}, nil
	})
	resp, err := c.Open(context.Background(), gw.Route{BaseURL: "https://api.deepseek.com"}, gw.Request{Protocol: gw.OpenAIProtocol, Path: "/v1/chat/completions", Body: []byte(`{}`)}, []byte("key"))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if string(data) != "data: {}\n\n" || !errors.Is(err, gw.ErrTimeout) || !errors.Is(err, context.DeadlineExceeded) || requestCtx.Err() == nil {
		t.Fatalf("data=%q err=%v ctx=%v", data, err, requestCtx.Err())
	}
}
