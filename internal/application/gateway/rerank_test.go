package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	appsec "github.com/zentrola/zentrola/internal/application/security"
	"github.com/zentrola/zentrola/internal/domain/usage"
)

type rerankStoreStub struct {
	failoverStore
	target RerankTarget
}

func (s *rerankStoreStub) ResolveRerankRoutes(_ context.Context, modelID int64) (RerankTarget, error) {
	if modelID != 7 {
		return RerankTarget{}, ErrModelUnknown
	}
	return s.target, nil
}

func TestRerankRoutesToProviderAndRecordsUsage(t *testing.T) {
	store := &rerankStoreStub{target: RerankTarget{
		SystemPrincipalID: 99, ModelCode: "logical-rerank", Routes: []Route{{
			ModelID: 7, ProviderID: 3, ProviderModelID: 5, ResourceID: 11,
			UpstreamModel: "provider-rerank", EndpointProtocol: OpenAIEndpoint,
		}},
	}}
	recorder := &usageRecorder{}
	upstream := upstreamFunc(func(_ context.Context, _ Route, request Request, _ []byte) (*Response, error) {
		if request.Protocol != OpenAIRerankProtocol || request.Path != "/v1/rerank" {
			t.Fatalf("route = %s %s", request.Protocol, request.Path)
		}
		var body struct {
			Model     string   `json:"model"`
			Query     string   `json:"query"`
			Documents []string `json:"documents"`
			TopN      int      `json:"top_n"`
		}
		if err := json.Unmarshal(request.Body, &body); err != nil {
			t.Fatal(err)
		}
		if body.Model != "provider-rerank" || body.Query != "问题" || body.TopN != 2 || len(body.Documents) != 2 {
			t.Fatalf("request body = %+v", body)
		}
		return jsonResponse(http.StatusOK, `{"results":[{"index":1,"relevance_score":0.9},{"index":0,"relevance_score":0.2}],"usage":{"total_tokens":12}}`), nil
	})
	service := New(store, failoverCipher{}, upstream, WithUsageSubmitter(recorder))
	items, err := service.Rerank(context.Background(), RerankRequest{ModelID: 7, KnowledgeBaseID: 88, Query: "问题", Documents: []string{"甲", "乙"}})
	if err != nil || len(items) != 2 || items[0].Index != 1 || items[0].Score != 0.9 {
		t.Fatalf("rerank = %+v, %v", items, err)
	}
	if len(recorder.events) != 1 || recorder.events[0].ClientProtocol != OpenAIRerankProtocol || recorder.events[0].Status != usage.Success ||
		recorder.events[0].KnowledgeBaseID != 88 || recorder.events[0].Attempt == nil ||
		recorder.events[0].Attempt.InputTokens == nil || *recorder.events[0].Attempt.InputTokens != 12 {
		t.Fatalf("usage = %+v", recorder.events)
	}
}

func TestDecodeRerankRejectsInvalidResults(t *testing.T) {
	for name, body := range map[string]string{
		"missing":       `{"results":[{"index":0,"relevance_score":0.5}]}`,
		"duplicate":     `{"results":[{"index":0,"relevance_score":0.5},{"index":0,"relevance_score":0.4}]}`,
		"missing score": `{"results":[{"index":0,"relevance_score":0.5},{"index":1}]}`,
		"out of range":  `{"results":[{"index":0,"relevance_score":0.5},{"index":2,"relevance_score":0.4}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, err := decodeRerank([]byte(body), 2); !errors.Is(err, ErrUpstream) {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestForwardRejectsRerankProtocol(t *testing.T) {
	called := false
	upstream := upstreamFunc(func(context.Context, Route, Request, []byte) (*Response, error) {
		called = true
		return nil, errors.New("unexpected upstream call")
	})
	service := New(&rerankStoreStub{}, failoverCipher{}, upstream)
	// 重排序没有对外接口，任何路径都不能经 Forward 转发。
	for _, path := range []string{"/v1/rerank", "/v1/chat/completions"} {
		_, err := service.Forward(context.Background(), appsec.PrincipalIdentity{ID: 1, AccessKeyID: 2}, Request{
			Protocol: OpenAIRerankProtocol, Path: path, Body: []byte(`{"model":"logical-rerank","query":"q","documents":["a"]}`),
		})
		if !errors.Is(err, ErrInvalid) || called {
			t.Fatalf("path %s: err = %v, upstream called = %v", path, err, called)
		}
	}
}
