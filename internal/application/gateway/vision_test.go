package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/zentrola/zentrola/internal/domain/usage"
)

type visionStoreStub struct {
	failoverStore
	target VisionTarget
}

func (s *visionStoreStub) ResolveVisionRoutes(_ context.Context, modelID int64) (VisionTarget, error) {
	if modelID != 7 {
		return VisionTarget{}, ErrModelUnknown
	}
	return s.target, nil
}

func visionService(t *testing.T, status int, response string, check func(map[string]any)) (*Service, *usageRecorder) {
	t.Helper()
	store := &visionStoreStub{target: VisionTarget{
		SystemPrincipalID: 99, ModelCode: "logical-vision", Routes: []Route{{
			ModelID: 7, ProviderID: 3, ProviderModelID: 5, ResourceID: 11,
			UpstreamModel: "provider-vision", EndpointProtocol: OpenAIEndpoint,
		}},
	}}
	recorder := &usageRecorder{}
	upstream := upstreamFunc(func(_ context.Context, _ Route, request Request, _ []byte) (*Response, error) {
		if request.Protocol != OpenAIProtocol || request.Path != "/v1/chat/completions" {
			t.Fatalf("route = %s %s", request.Protocol, request.Path)
		}
		var body map[string]any
		if err := json.Unmarshal(request.Body, &body); err != nil {
			t.Fatal(err)
		}
		if check != nil {
			check(body)
		}
		return jsonResponse(status, response), nil
	})
	return New(store, failoverCipher{}, upstream, WithUsageSubmitter(recorder)), recorder
}

func visionRequest() VisionRequest {
	return VisionRequest{ModelID: 7, KnowledgeBaseID: 88, System: "只转写", Text: "转写这一页", Image: []byte("png"),
		MediaType: "image/png", MaxOutputTokens: 4096}
}

func TestVisionSendsImageAndRecordsUsage(t *testing.T) {
	service, recorder := visionService(t, http.StatusOK,
		`{"choices":[{"message":{"role":"assistant","content":"第一行"},"finish_reason":"stop"}],`+
			`"usage":{"prompt_tokens":1200,"completion_tokens":30,"prompt_tokens_details":{"cached_tokens":100}}}`,
		func(body map[string]any) {
			if body["model"] != "provider-vision" || body["stream"] != false || body["max_completion_tokens"] != float64(4096) {
				t.Fatalf("body = %v", body)
			}
			if _, ok := body["temperature"]; ok {
				t.Fatal("temperature must not be sent")
			}
			messages := body["messages"].([]any)
			user := messages[1].(map[string]any)["content"].([]any)
			image := user[1].(map[string]any)["image_url"].(map[string]any)["url"].(string)
			if len(messages) != 2 || messages[0].(map[string]any)["content"] != "只转写" || image != "data:image/png;base64,cG5n" {
				t.Fatalf("messages = %v", messages)
			}
		})
	result, err := service.Vision(context.Background(), visionRequest())
	if err != nil || result.Text != "第一行" || result.Truncated || *result.InputTokens != 1200 || *result.OutputTokens != 30 {
		t.Fatalf("vision = %+v, %v", result, err)
	}
	event := recorder.events
	if len(event) != 1 || event[0].ClientProtocol != OpenAIProtocol || event[0].Status != usage.Success || event[0].KnowledgeBaseID != 88 ||
		event[0].PrincipalID != 99 || event[0].Attempt == nil || *event[0].Attempt.InputTokens != 1200 ||
		*event[0].Attempt.OutputTokens != 30 || *event[0].Attempt.CachedInputTokens != 100 {
		t.Fatalf("usage = %+v", event)
	}
}

func TestVisionReportsTruncationAndRejection(t *testing.T) {
	service, _ := visionService(t, http.StatusOK,
		`{"choices":[{"message":{"content":[{"type":"text","text":"半"},{"type":"text","text":"页"}]},"finish_reason":"length"}]}`, nil)
	result, err := service.Vision(context.Background(), visionRequest())
	if err != nil || result.Text != "半页" || !result.Truncated || result.InputTokens != nil {
		t.Fatalf("truncated = %+v, %v", result, err)
	}
	rejected, recorder := visionService(t, http.StatusBadRequest, `{"error":{"message":"image too large"}}`, nil)
	if _, err := rejected.Vision(context.Background(), visionRequest()); !errors.Is(err, ErrVisionRejected) {
		t.Fatalf("rejected error = %v", err)
	}
	if len(recorder.events) != 1 || recorder.events[0].Status != usage.Failed {
		t.Fatalf("rejected usage = %+v", recorder.events)
	}
}

func TestVisionValidatesRequest(t *testing.T) {
	service, _ := visionService(t, http.StatusOK, `{}`, func(map[string]any) { t.Fatal("upstream must not be called") })
	for name, mutate := range map[string]func(*VisionRequest){
		"model":      func(r *VisionRequest) { r.ModelID = 0 },
		"base":       func(r *VisionRequest) { r.KnowledgeBaseID = 0 },
		"text":       func(r *VisionRequest) { r.Text = " " },
		"image":      func(r *VisionRequest) { r.Image = nil },
		"media type": func(r *VisionRequest) { r.MediaType = "image/gif" },
		"too large":  func(r *VisionRequest) { r.Image = []byte(strings.Repeat("x", MaxVisionImageBytes+1)) },
		"max tokens": func(r *VisionRequest) { r.MaxOutputTokens = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			request := visionRequest()
			mutate(&request)
			if _, err := service.Vision(context.Background(), request); !errors.Is(err, ErrInvalid) {
				t.Fatalf("error = %v", err)
			}
		})
	}
	if _, err := service.Vision(context.Background(), VisionRequest{ModelID: 8, KnowledgeBaseID: 1, Text: "x", Image: []byte("x"),
		MediaType: "image/png", MaxOutputTokens: 1}); !errors.Is(err, ErrModelUnknown) {
		t.Fatalf("unknown model error = %v", err)
	}
}

func TestDecodeVisionRejectsMissingChoices(t *testing.T) {
	if _, err := decodeVision([]byte(`{"choices":[]}`)); !errors.Is(err, ErrUpstream) {
		t.Fatalf("error = %v", err)
	}
	if _, err := decodeVision([]byte(`{"choices":[{"message":{"content":7}}]}`)); !errors.Is(err, ErrUpstream) {
		t.Fatalf("error = %v", err)
	}
}
