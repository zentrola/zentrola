package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/zentrola/zentrola/internal/domain/usage"
)

type embeddingStoreStub struct {
	failoverStore
	target   EmbeddingTarget
	err      error
	resolved int
}

func (s *embeddingStoreStub) ResolveEmbeddingRoutes(_ context.Context, modelID int64) (EmbeddingTarget, error) {
	s.resolved++
	if modelID != 7 {
		return EmbeddingTarget{}, ErrModelUnknown
	}
	return s.target, s.err
}

type usageRecorder struct {
	mu     sync.Mutex
	events []usage.Event
}

func (r *usageRecorder) Submit(event usage.Event) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, event)
	return nil
}

func embedRoutes(resources ...int64) []Route {
	routes := make([]Route, 0, len(resources))
	for _, resource := range resources {
		routes = append(routes, Route{
			ModelID: 7, ProviderID: 3, ProviderModelID: 5, ResourceID: resource,
			UpstreamModel: "upstream-embedding", EndpointProtocol: OpenAIEndpoint,
		})
	}
	return routes
}

func embeddingResponse(count, dimensions int, tokens string) string {
	items := make([]string, 0, count)
	// 故意倒序返回，验证按 index 重新排列。
	for index := count - 1; index >= 0; index-- {
		values := make([]string, dimensions)
		for i := range values {
			values[i] = strconv.Itoa(index) + ".5"
		}
		items = append(items, `{"object":"embedding","index":`+strconv.Itoa(index)+`,"embedding":[`+strings.Join(values, ",")+`]}`)
	}
	usagePart := ""
	if tokens != "" {
		usagePart = `,"usage":{"prompt_tokens":` + tokens + `,"total_tokens":` + tokens + `}`
	}
	return `{"object":"list","data":[` + strings.Join(items, ",") + `]` + usagePart + `}`
}

func jsonResponse(status int, body string) *Response {
	return &Response{Status: status, Headers: map[string][]string{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}
}

func newEmbedService(t *testing.T, target EmbeddingTarget, upstream Upstream) (*Service, *embeddingStoreStub, *usageRecorder) {
	t.Helper()
	store := &embeddingStoreStub{target: target}
	recorder := &usageRecorder{}
	return New(store, failoverCipher{}, upstream, WithUsageSubmitter(recorder)), store, recorder
}

func TestEmbedSendsUpstreamRequestAndOrdersVectors(t *testing.T) {
	var body map[string]any
	upstream := upstreamFunc(func(_ context.Context, route Route, request Request, credential []byte) (*Response, error) {
		if request.Protocol != OpenAIEmbeddingsProtocol || request.Path != "/v1/embeddings" || string(credential) != "secret" {
			t.Fatalf("unexpected upstream request: %+v", request)
		}
		if err := json.Unmarshal(request.Body, &body); err != nil {
			t.Fatal(err)
		}
		return jsonResponse(http.StatusOK, embeddingResponse(2, 3, "9")), nil
	})
	target := EmbeddingTarget{SystemPrincipalID: 99, ModelCode: "kb-embedding", EmbeddingDimensions: 1024, SupportsCustomDimensions: true, Routes: embedRoutes(11)}
	service, _, recorder := newEmbedService(t, target, upstream)
	result, err := service.Embed(context.Background(), EmbedRequest{ModelID: 7, Inputs: []string{"第一段", "second"}, Dimensions: 3, KnowledgeBaseID: 88})
	if err != nil {
		t.Fatal(err)
	}
	if body["model"] != "upstream-embedding" || body["encoding_format"] != "float" || body["dimensions"] != float64(3) {
		t.Fatalf("upstream body = %+v", body)
	}
	if len(result.Vectors) != 2 || result.Vectors[0][0] != 0.5 || result.Vectors[1][2] != 1.5 || result.InputTokens == nil || *result.InputTokens != 9 {
		t.Fatalf("result = %+v", result)
	}
	if len(recorder.events) != 1 {
		t.Fatalf("usage events = %d", len(recorder.events))
	}
	event := recorder.events[0]
	if event.Scene != usage.SceneKnowledgeBase || event.KnowledgeBaseID != 88 || event.PrincipalID != 99 || event.AccessKeyID != 0 ||
		event.ClientProtocol != OpenAIEmbeddingsProtocol || event.Status != usage.Success || !strings.HasPrefix(event.RequestID, "kb_") {
		t.Fatalf("usage event = %+v", event)
	}
	if a := event.Attempt; a == nil || a.Status != usage.Success || *a.InputTokens != 9 || *a.OutputTokens != 0 || *a.CachedInputTokens != 0 || a.ResourceID != 11 {
		t.Fatalf("usage attempt = %+v", event.Attempt)
	}
}

func TestEmbedFixedDimensionsOmitsParameter(t *testing.T) {
	var body map[string]any
	upstream := upstreamFunc(func(_ context.Context, _ Route, request Request, _ []byte) (*Response, error) {
		_ = json.Unmarshal(request.Body, &body)
		return jsonResponse(http.StatusOK, embeddingResponse(1, 4, "1")), nil
	})
	target := EmbeddingTarget{SystemPrincipalID: 99, ModelCode: "bge-m3", EmbeddingDimensions: 4, Routes: embedRoutes(11)}
	service, _, _ := newEmbedService(t, target, upstream)
	if _, err := service.Embed(context.Background(), EmbedRequest{ModelID: 7, Inputs: []string{"x"}, Dimensions: 4, KnowledgeBaseID: 88}); err != nil {
		t.Fatal(err)
	}
	if _, present := body["dimensions"]; present {
		t.Fatalf("fixed-dimension model received dimensions: %+v", body)
	}
	if _, err := service.Embed(context.Background(), EmbedRequest{ModelID: 7, Inputs: []string{"x"}, Dimensions: 3, KnowledgeBaseID: 88}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("custom dimensions on fixed model error = %v", err)
	}
}

func TestEmbedRejectsInvalidRequestBeforeResolving(t *testing.T) {
	target := EmbeddingTarget{SystemPrincipalID: 99, ModelCode: "m", EmbeddingDimensions: 8, SupportsCustomDimensions: true, Routes: embedRoutes(11)}
	upstream := upstreamFunc(func(context.Context, Route, Request, []byte) (*Response, error) {
		t.Fatal("invalid request reached upstream")
		return nil, nil
	})
	service, store, _ := newEmbedService(t, target, upstream)
	tooMany := make([]string, MaxEmbedInputs+1)
	for i := range tooMany {
		tooMany[i] = "x"
	}
	for name, request := range map[string]EmbedRequest{
		"no model":          {Inputs: []string{"x"}, Dimensions: 8, KnowledgeBaseID: 1},
		"no knowledge base": {ModelID: 7, Inputs: []string{"x"}, Dimensions: 8},
		"no inputs":         {ModelID: 7, Dimensions: 8, KnowledgeBaseID: 1},
		"blank input":       {ModelID: 7, Inputs: []string{" \n"}, Dimensions: 8, KnowledgeBaseID: 1},
		"too many inputs":   {ModelID: 7, Inputs: tooMany, Dimensions: 8, KnowledgeBaseID: 1},
		"zero dimensions":   {ModelID: 7, Inputs: []string{"x"}, KnowledgeBaseID: 1},
		"too many dims":     {ModelID: 7, Inputs: []string{"x"}, Dimensions: 2001, KnowledgeBaseID: 1},
	} {
		if _, err := service.Embed(context.Background(), request); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: error = %v", name, err)
		}
	}
	if store.resolved != 0 {
		t.Fatal("invalid request resolved routes")
	}
	// 超过模型默认维度在解析后拒绝。
	if _, err := service.Embed(context.Background(), EmbedRequest{ModelID: 7, Inputs: []string{"x"}, Dimensions: 9, KnowledgeBaseID: 1}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("dimensions above model default error = %v", err)
	}
}

func TestEmbedRejectsMismatchedVectors(t *testing.T) {
	for name, response := range map[string]string{
		"too few vectors": embeddingResponse(1, 3, "5"),
		"wrong dimension": embeddingResponse(2, 4, "5"),
		"duplicate index": `{"object":"list","data":[{"index":0,"embedding":[1,2,3]},{"index":0,"embedding":[1,2,3]}],"usage":{"prompt_tokens":5}}`,
		"missing index":   `{"object":"list","data":[{"embedding":[1,2,3]},{"index":1,"embedding":[1,2,3]}],"usage":{"prompt_tokens":5}}`,
		"wrong object":    `{"object":"embedding","data":[],"usage":{"prompt_tokens":5}}`,
		"not json":        `data: {"object":"list"}`,
		"overflow value":  `{"object":"list","data":[{"index":0,"embedding":[1e40,2,3]},{"index":1,"embedding":[1,2,3]}],"usage":{"prompt_tokens":5}}`,
	} {
		t.Run(name, func(t *testing.T) {
			upstream := upstreamFunc(func(context.Context, Route, Request, []byte) (*Response, error) {
				return jsonResponse(http.StatusOK, response), nil
			})
			target := EmbeddingTarget{SystemPrincipalID: 99, ModelCode: "m", EmbeddingDimensions: 8, SupportsCustomDimensions: true, Routes: embedRoutes(11)}
			service, _, recorder := newEmbedService(t, target, upstream)
			_, err := service.Embed(context.Background(), EmbedRequest{ModelID: 7, Inputs: []string{"a", "b"}, Dimensions: 3, KnowledgeBaseID: 88})
			if !errors.Is(err, ErrEmbedInvalidResponse) {
				t.Fatalf("error = %v", err)
			}
			if len(recorder.events) != 1 || recorder.events[0].Status != usage.Failed || recorder.events[0].Attempt.ErrorType != ErrEmbedInvalidResponse.Code {
				t.Fatalf("usage = %+v", recorder.events)
			}
		})
	}
}

func TestEmbedRetriesCredentialsAndClassifiesUpstreamErrors(t *testing.T) {
	calls := map[int64]int{}
	upstream := upstreamFunc(func(_ context.Context, route Route, _ Request, _ []byte) (*Response, error) {
		calls[route.ResourceID]++
		if route.ResourceID == 11 {
			return jsonResponse(http.StatusServiceUnavailable, `{"error":{"message":"busy"}}`), nil
		}
		return jsonResponse(http.StatusOK, embeddingResponse(1, 2, "3")), nil
	})
	target := EmbeddingTarget{SystemPrincipalID: 99, ModelCode: "m", EmbeddingDimensions: 2, Routes: embedRoutes(11, 12)}
	service, _, recorder := newEmbedService(t, target, upstream)
	if _, err := service.Embed(context.Background(), EmbedRequest{ModelID: 7, Inputs: []string{"x"}, Dimensions: 2, KnowledgeBaseID: 88}); err != nil {
		t.Fatal(err)
	}
	if calls[11] != 1 || calls[12] != 1 {
		t.Fatalf("credential retry calls = %+v", calls)
	}
	event := recorder.events[0]
	if len(event.Attempts) != 1 || event.Attempts[0].Status != usage.Failed || event.Attempt == nil || event.Attempt.AttemptNo != 2 {
		t.Fatalf("attempt history = %+v / %+v", event.Attempts, event.Attempt)
	}

	rejected := upstreamFunc(func(context.Context, Route, Request, []byte) (*Response, error) {
		return jsonResponse(http.StatusBadRequest, `{"error":{"message":"input too long"}}`), nil
	})
	service, _, recorder = newEmbedService(t, EmbeddingTarget{SystemPrincipalID: 99, ModelCode: "m", EmbeddingDimensions: 2, Routes: embedRoutes(11)}, rejected)
	if _, err := service.Embed(context.Background(), EmbedRequest{ModelID: 7, Inputs: []string{"x"}, Dimensions: 2, KnowledgeBaseID: 88}); !errors.Is(err, ErrEmbedRejected) {
		t.Fatalf("4xx error = %v", err)
	}
	if recorder.events[0].Attempt == nil || recorder.events[0].Attempt.ErrorType != "UPSTREAM_HTTP_400" {
		t.Fatalf("rejected usage = %+v", recorder.events[0])
	}

	// 凭证、额度或模型不存在类的 4xx 不是输入问题，拆分输入也无济于事，不能报告为拒绝输入。
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusTooManyRequests} {
		denied := upstreamFunc(func(context.Context, Route, Request, []byte) (*Response, error) {
			return jsonResponse(status, `{"error":{"message":"denied"}}`), nil
		})
		service, _, _ = newEmbedService(t, EmbeddingTarget{SystemPrincipalID: 99, ModelCode: "m", EmbeddingDimensions: 2, Routes: embedRoutes(11)}, denied)
		if _, err := service.Embed(context.Background(), EmbedRequest{ModelID: 7, Inputs: []string{"x"}, Dimensions: 2, KnowledgeBaseID: 88}); err == nil || errors.Is(err, ErrEmbedRejected) {
			t.Fatalf("status %d error = %v; want a non-rejection failure", status, err)
		}
	}
}

func TestEmbedPropagatesResolveErrors(t *testing.T) {
	service, store, recorder := newEmbedService(t, EmbeddingTarget{}, upstreamFunc(func(context.Context, Route, Request, []byte) (*Response, error) {
		t.Fatal("unexpected upstream call")
		return nil, nil
	}))
	store.err = ErrModelType
	if _, err := service.Embed(context.Background(), EmbedRequest{ModelID: 7, Inputs: []string{"x"}, Dimensions: 2, KnowledgeBaseID: 88}); !errors.Is(err, ErrModelType) {
		t.Fatalf("error = %v", err)
	}
	plain := New(&failoverStore{}, failoverCipher{}, nil)
	if _, err := plain.Embed(context.Background(), EmbedRequest{ModelID: 7, Inputs: []string{"x"}, Dimensions: 2, KnowledgeBaseID: 88}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("store without embedding support error = %v", err)
	}
	if len(recorder.events) != 0 {
		t.Fatal("usage recorded without an upstream attempt")
	}
}
