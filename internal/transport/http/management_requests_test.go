package http

import (
	"reflect"
	"testing"

	mgmt "github.com/zentrola/zentrola/internal/application/management"
)

func TestModelRequestRoundTrip(t *testing.T) {
	publisherID := int64(17)
	dimensions, maxInputTokens := int32(1024), int32(8192)
	input := mgmt.ModelInput{
		Code: "model-code", Name: "模型", PublisherProviderID: &publisherID,
		Type: "EMBEDDING", InputModalities: []string{"TEXT", "IMAGE"}, Remark: "备注",
		EmbeddingDimensions: &dimensions, SupportsCustomDimensions: true, MaxInputTokens: &maxInputTokens,
	}
	if got := NewModelRequest(input).modelInput(); !reflect.DeepEqual(got, input) {
		t.Fatalf("round trip changed model input:\ngot  %+v\nwant %+v", got, input)
	}
}

func TestModelProviderPriorityRequestRequiresUTCSnapshot(t *testing.T) {
	request := ModelProviderPriorityRequest{}
	request.Mappings = []ModelProviderPriorityItemRequest{{ID: 11, Priority: 1, UpdatedAt: "2026-10-13T03:20:00Z"}}
	if !request.Valid() || request.inputs()[0].UpdatedAt.IsZero() {
		t.Fatal("valid UTC snapshot rejected")
	}
	for _, invalid := range []string{"2026-10-13T11:20:00+08:00", "2026-10-13T03:20:00", "invalid"} {
		request.Mappings[0].UpdatedAt = invalid
		if request.Valid() {
			t.Fatalf("invalid timestamp accepted: %s", invalid)
		}
	}
	request.Mappings[0].UpdatedAt = "2026-10-13T03:20:00Z"
	request.Mappings[0].Priority = 101
	if request.Valid() {
		t.Fatal("out-of-range priority accepted")
	}
}

func TestProviderRequestRoundTripPreservesOptionalCollections(t *testing.T) {
	tests := []struct {
		name  string
		input mgmt.ProviderInput
	}{
		{name: "nil collections", input: mgmt.ProviderInput{Name: "服务商"}},
		{name: "empty collections", input: mgmt.ProviderInput{
			Name: "服务商", Endpoints: []mgmt.ProviderEndpoint{},
			ProxyHeaders: []mgmt.ProviderProxyHeaderInput{}, Mappings: []mgmt.ProviderMappingInput{},
		}},
		{name: "all fields", input: mgmt.ProviderInput{
			Name: "服务商", Website: "https://example.com", ProxyEnabled: true,
			ProxyURL:     "http://127.0.0.1:8080",
			Endpoints:    []mgmt.ProviderEndpoint{{ProtocolType: "OPENAI", BaseURL: "https://api.example.com/v1", NetworkScope: "PRIVATE"}},
			ProxyHeaders: []mgmt.ProviderProxyHeaderInput{{Key: "X-Proxy-Key", Value: "secret"}},
			Mappings:     []mgmt.ProviderMappingInput{{ModelID: 19, UpstreamModelCode: "upstream", Priority: 250}},
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := NewProviderRequest(test.input).providerInput()
			if !reflect.DeepEqual(got, test.input) {
				t.Fatalf("round trip changed provider input:\ngot  %#v\nwant %#v", got, test.input)
			}
		})
	}
}

func TestProviderProxyTestRequestValidation(t *testing.T) {
	valid := ProviderProxyTestRequest{
		ProviderID: " 81 ", TargetURL: " https://api.example.com/v1 ", ProxyURL: " http://******:new@proxy.example.com:8080 ",
		ProxyHeaders: []ProviderProxyHeaderRequest{{Key: " X-Token "}},
	}
	valid.Normalize()
	input, ok := valid.input()
	want := mgmt.ProviderProxyTestInput{
		ProviderID: 81, TargetURL: "https://api.example.com/v1", NetworkScope: "PUBLIC",
		ProxyURL: "http://******:new@proxy.example.com:8080", ProxyHeaders: []mgmt.ProviderProxyHeaderInput{{Key: "X-Token"}},
	}
	if !ok || !valid.Valid() || !reflect.DeepEqual(input, want) {
		t.Fatalf("unexpected proxy test input: %+v, %v", input, ok)
	}
	for name, change := range map[string]func(*ProviderProxyTestRequest){
		"服务商 ID 无效":        func(r *ProviderProxyTestRequest) { r.ProviderID = "-1" },
		"公网地址使用 HTTP":      func(r *ProviderProxyTestRequest) { r.TargetURL = "http://api.example.com" },
		"网络范围未知":           func(r *ProviderProxyTestRequest) { r.NetworkScope = "OTHER" },
		"代理协议不支持":          func(r *ProviderProxyTestRequest) { r.ProxyURL = "ftp://proxy.example.com" },
		"SOCKS5 携带 Header": func(r *ProviderProxyTestRequest) { r.ProxyURL = "socks5://proxy.example.com:1080" },
	} {
		t.Run(name, func(t *testing.T) {
			request := valid
			change(&request)
			if request.Valid() {
				t.Fatal("invalid proxy test request accepted")
			}
		})
	}
	request := valid
	request.ProviderID = ""
	if !request.Valid() {
		t.Fatal("request for a new provider rejected")
	}
}
