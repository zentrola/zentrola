package gateway

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/zentrola/zentrola/internal/domain/usage"
)

// maxVisionResponseBytes 限制读取的上游响应大小；一页转写的文字远小于该值。
const maxVisionResponseBytes = 4 << 20

// MaxVisionImageBytes 是单张图片的上限（编码前），超过时调用方应降低分辨率。
const MaxVisionImageBytes = 8 << 20

// ErrVisionRejected 表示上游以请求错误类的 4xx 拒绝了输入（不含 401/402/403/404/429），例如图片过大；
// 调用方可以降低分辨率后重试，不应原样重试。
var ErrVisionRejected = &Failure{"UPSTREAM_REJECTED_INPUT", "invalid_request_error", "The vision model rejected the input.", 422}

// VisionRequest 是知识库转写 PDF 页面等后台功能的内部看图请求：一张图片加一段说明，不经过 Access Key 与分组授权，
// 用量记在内置 SYSTEM 主体名下并带上知识库 ID。
type VisionRequest struct {
	ModelID         int64
	KnowledgeBaseID int64
	// System 是系统提示，Text 是随图片一起发送的用户说明。
	System, Text string
	Image        []byte
	MediaType    string
	// MaxOutputTokens 是输出上限，按 max_completion_tokens 发送，协议转换时映射为各上游的对应字段。
	MaxOutputTokens int
	// RequestID 为空时自动生成，用于关联用量记录与日志。
	RequestID string
}

// VisionResult 是模型输出。Truncated 表示因达到输出上限而截断；Token 在上游未返回用量时为 nil。
type VisionResult struct {
	Text                                         string
	Truncated                                    bool
	InputTokens, OutputTokens, CachedInputTokens *int64
}

// VisionTarget 是按模型 ID 解析出的对话模型、候选路由和承接用量的 SYSTEM 主体。
type VisionTarget struct {
	SystemPrincipalID int64
	ModelCode         string
	Routes            []Route
}

// VisionStore 按模型 ID 解析内部看图路由：只接受支持图片输入的对话模型，允许不同服务商故障转移。
type VisionStore interface {
	ResolveVisionRoutes(ctx context.Context, modelID int64) (VisionTarget, error)
}

func validVisionRequest(request VisionRequest) bool {
	return request.ModelID > 0 && request.KnowledgeBaseID > 0 && strings.TrimSpace(request.Text) != "" &&
		len(request.Image) > 0 && len(request.Image) <= MaxVisionImageBytes &&
		(request.MediaType == "image/png" || request.MediaType == "image/jpeg") &&
		request.MaxOutputTokens > 0 && len(request.RequestID) <= 64
}

// Vision 以 OpenAI Chat Completions 协议（非流式）调用对话模型看一张图。上游是 Anthropic 或 Codex 订阅时
// 由协议兼容层转换请求和响应；凭证、代理、冷却熔断和故障转移都沿用网关转发逻辑。
// 不设置 temperature：部分模型只接受默认值，设置后会被拒绝。
func (s *Service) Vision(ctx context.Context, request VisionRequest) (VisionResult, error) {
	if !validVisionRequest(request) {
		return VisionResult{}, ErrInvalid
	}
	store, ok := s.store.(VisionStore)
	if !ok {
		return VisionResult{}, ErrUnavailable
	}
	target, err := store.ResolveVisionRoutes(ctx, request.ModelID)
	if err != nil {
		return VisionResult{}, err
	}
	if len(target.Routes) == 0 {
		return VisionResult{}, ErrRoute
	}
	messages := make([]any, 0, 2)
	if strings.TrimSpace(request.System) != "" {
		messages = append(messages, map[string]any{"role": "system", "content": request.System})
	}
	messages = append(messages, map[string]any{"role": "user", "content": []any{
		map[string]any{"type": "text", "text": request.Text},
		map[string]any{"type": "image_url", "image_url": map[string]any{
			"url": "data:" + request.MediaType + ";base64," + base64.StdEncoding.EncodeToString(request.Image),
		}},
	}})
	body, err := json.Marshal(map[string]any{
		"model": target.ModelCode, "messages": messages, "stream": false,
		"max_completion_tokens": request.MaxOutputTokens,
	})
	if err != nil {
		return VisionResult{}, ErrInvalid
	}
	parsed, err := ParseOpenAI(body)
	if err != nil {
		return VisionResult{}, err
	}
	identity, quotaGroupIDs, err := s.knowledgeCaller(ctx, 0, request.KnowledgeBaseID, target.SystemPrincipalID)
	if err != nil {
		return VisionResult{}, err
	}
	if request.RequestID == "" {
		request.RequestID = newInternalRequestID()
	}
	event := &usage.Event{
		RequestID: request.RequestID, ClientProtocol: OpenAIProtocol,
		Scene: usage.SceneKnowledgeBase, KnowledgeBaseID: request.KnowledgeBaseID,
		PrincipalID: identity.ID, ModelID: request.ModelID, QuotaGroupIDs: quotaGroupIDs,
		RequestAt: time.Now().UTC(), Status: usage.Failed, ErrorType: "INVALID_REQUEST",
	}
	defer s.submitInternalUsage(event)
	response, err := s.forwardCandidates(ctx, identity, Request{
		Protocol: OpenAIProtocol, Path: "/v1/chat/completions", Body: body,
		RequestID: request.RequestID, Trace: event,
	}, parsed, target.Routes)
	if err != nil {
		event.ErrorType = failureCode(err)
		return VisionResult{}, err
	}
	defer response.Body.Close()
	data, readErr := io.ReadAll(io.LimitReader(response.Body, maxVisionResponseBytes+1))
	if readErr != nil || len(data) > maxVisionResponseBytes {
		failure := ErrUpstream
		if readErr != nil && ctx.Err() != nil {
			failure = ErrCancelled
		}
		finishVisionAttempt(event, usage.Failed, failure.Code, VisionResult{})
		return VisionResult{}, failure
	}
	if response.Status < 200 || response.Status >= 300 {
		code := response.ErrorType
		if code == "" {
			code = "UPSTREAM_HTTP_" + strconv.Itoa(response.Status)
		}
		finishVisionAttempt(event, usage.Failed, code, VisionResult{})
		if clientRequestError(response.Status) {
			return VisionResult{}, ErrVisionRejected
		}
		return VisionResult{}, ErrUpstream
	}
	result, err := decodeVision(data)
	if err != nil {
		finishVisionAttempt(event, usage.Failed, "UPSTREAM_INVALID_RESPONSE", result)
		return VisionResult{}, ErrUpstream
	}
	finishVisionAttempt(event, usage.Success, "", result)
	return result, nil
}

// finishVisionAttempt 结束一次内部看图调用的用量记录；三项计数齐全时才写入尝试记录，缺项的按 0 补齐以便计费核算。
func finishVisionAttempt(event *usage.Event, status usage.Status, errorType string, result VisionResult) {
	finishInternalAttempt(event, status, errorType, result.InputTokens)
	if event.Attempt == nil || result.InputTokens == nil {
		return
	}
	output, cached := int64(0), int64(0)
	if result.OutputTokens != nil {
		output = *result.OutputTokens
	}
	if result.CachedInputTokens != nil {
		cached = *result.CachedInputTokens
	}
	event.Attempt.OutputTokens, event.Attempt.CachedInputTokens = &output, &cached
}

// decodeVision 解析 OpenAI Chat Completions 响应。content 可以是字符串，也可以是文字片段数组。
func decodeVision(data []byte) (VisionResult, error) {
	var payload struct {
		Choices []struct {
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage *struct {
			PromptTokens        *int64 `json:"prompt_tokens"`
			CompletionTokens    *int64 `json:"completion_tokens"`
			PromptTokensDetails *struct {
				CachedTokens *int64 `json:"cached_tokens"`
			} `json:"prompt_tokens_details"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return VisionResult{}, err
	}
	var result VisionResult
	if payload.Usage != nil {
		result.InputTokens = nonNegative(payload.Usage.PromptTokens)
		result.OutputTokens = nonNegative(payload.Usage.CompletionTokens)
		if payload.Usage.PromptTokensDetails != nil {
			result.CachedInputTokens = nonNegative(payload.Usage.PromptTokensDetails.CachedTokens)
		}
	}
	if len(payload.Choices) == 0 {
		return result, ErrUpstream
	}
	choice := payload.Choices[0]
	text, ok := chatContentText(choice.Message.Content)
	if !ok {
		return result, ErrUpstream
	}
	result.Text = text
	result.Truncated = choice.FinishReason == "length"
	return result, nil
}

func chatContentText(raw json.RawMessage) (string, bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return "", true
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return text, true
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &parts); err != nil {
		return "", false
	}
	var builder strings.Builder
	for _, part := range parts {
		if part.Type == "text" || part.Type == "output_text" {
			builder.WriteString(part.Text)
		}
	}
	return builder.String(), true
}

func nonNegative(value *int64) *int64 {
	if value == nil || *value < 0 {
		return nil
	}
	return value
}
