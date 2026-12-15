package gateway

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"strconv"
	"time"

	"github.com/zentrola/zentrola/internal/domain/catalog"
	"github.com/zentrola/zentrola/internal/domain/usage"
)

// MaxEmbedInputs 是单次内部向量化的最大输入条数，由调用方（知识库 worker）负责分批。
const MaxEmbedInputs = 32

// maxEmbedResponseBytes 限制读取的上游响应大小：32 条 × 2000 维的 JSON 浮点数远小于该值。
const maxEmbedResponseBytes = 64 << 20

var (
	// ErrEmbedRejected 表示上游以请求错误类的 4xx 拒绝了输入（不含 401/402/403/404/429），例如输入过长；
	// 调用方可以拆分后重试，不应原样重试。
	ErrEmbedRejected = &Failure{"UPSTREAM_REJECTED_INPUT", "invalid_request_error", "The embedding provider rejected the input.", 422}
	// ErrEmbedInvalidResponse 表示上游返回的向量个数、序号或维度与请求不符，结果不能入库。
	ErrEmbedInvalidResponse = &Failure{"UPSTREAM_INVALID_RESPONSE", "api_error", "The embedding provider returned an invalid response.", 502}
)

// EmbedRequest 是知识库等后台功能的内部向量化请求，不经过 Access Key 与分组模型授权，用量带上知识库 ID。
// CallerPrincipalID 为 0 时记在内置 SYSTEM 主体名下；成员或应用检索知识库时传调用方，用量记在其名下并做额度准入。
type EmbedRequest struct {
	ModelID           int64
	Inputs            []string
	Dimensions        int
	KnowledgeBaseID   int64
	CallerPrincipalID int64
	// RequestID 为空时自动生成，用于关联用量记录与日志。
	RequestID string
}

type EmbedResult struct {
	// Vectors 与 Inputs 一一对应，按输入顺序排列。
	Vectors [][]float32
	// InputTokens 为上游返回的输入 Token；上游未返回用量时为 nil。
	InputTokens *int64
}

// EmbeddingTarget 是按模型 ID 解析出的向量模型规格、候选路由和承接用量的 SYSTEM 主体。
type EmbeddingTarget struct {
	SystemPrincipalID        int64
	ModelCode                string
	EmbeddingDimensions      int
	SupportsCustomDimensions bool
	Routes                   []Route
}

// EmbeddingStore 按模型 ID 解析内部向量化路由；只返回同一服务商映射下的候选（不跨服务商故障转移）。
type EmbeddingStore interface {
	ResolveEmbeddingRoutes(ctx context.Context, modelID int64) (EmbeddingTarget, error)
}

// UsageSubmitter 异步写入用量事件。
type UsageSubmitter interface {
	Submit(usage.Event) error
}

func WithUsageSubmitter(submitter UsageSubmitter) Option {
	return func(service *Service) { service.usage = submitter }
}

func validEmbedRequest(request EmbedRequest) bool {
	if request.ModelID <= 0 || request.KnowledgeBaseID <= 0 ||
		request.Dimensions < 1 || request.Dimensions > catalog.MaxEmbeddingDimensions ||
		len(request.Inputs) == 0 || len(request.Inputs) > MaxEmbedInputs || len(request.RequestID) > 64 ||
		request.CallerPrincipalID < 0 {
		return false
	}
	for _, input := range request.Inputs {
		if len(bytes.TrimSpace([]byte(input))) == 0 {
			return false
		}
	}
	return true
}

// Embed 调用向量模型并校验返回的向量：个数等于输入个数、序号完整、维度等于请求维度、数值有限。
// 凭证解密、代理、冷却熔断和同一映射下多个凭证的重试都沿用网关转发逻辑。
func (s *Service) Embed(ctx context.Context, request EmbedRequest) (EmbedResult, error) {
	if !validEmbedRequest(request) {
		return EmbedResult{}, ErrInvalid
	}
	store, ok := s.store.(EmbeddingStore)
	if !ok {
		return EmbedResult{}, ErrUnavailable
	}
	target, err := store.ResolveEmbeddingRoutes(ctx, request.ModelID)
	if err != nil {
		return EmbedResult{}, err
	}
	if len(target.Routes) == 0 {
		return EmbedResult{}, ErrRoute
	}
	// 不支持自定义维度的模型只能按默认维度调用；支持时也不能超过默认维度。
	if request.Dimensions > target.EmbeddingDimensions ||
		(!target.SupportsCustomDimensions && request.Dimensions != target.EmbeddingDimensions) {
		return EmbedResult{}, ErrInvalid
	}
	payload := map[string]any{"model": target.ModelCode, "input": request.Inputs, "encoding_format": "float"}
	if target.SupportsCustomDimensions {
		payload["dimensions"] = request.Dimensions
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return EmbedResult{}, ErrInvalid
	}
	parsed, err := ParseOpenAI(body)
	if err != nil {
		return EmbedResult{}, err
	}
	identity, quotaGroupIDs, err := s.knowledgeCaller(ctx, request.CallerPrincipalID, request.KnowledgeBaseID, target.SystemPrincipalID)
	if err != nil {
		return EmbedResult{}, err
	}
	if request.RequestID == "" {
		request.RequestID = NewInternalRequestID()
	}
	event := &usage.Event{
		RequestID: request.RequestID, ClientProtocol: OpenAIEmbeddingsProtocol,
		Scene: usage.SceneKnowledgeBase, KnowledgeBaseID: request.KnowledgeBaseID,
		PrincipalID: identity.ID, ModelID: request.ModelID, QuotaGroupIDs: quotaGroupIDs,
		RequestAt: time.Now().UTC(), Status: usage.Failed, ErrorType: "INVALID_REQUEST",
	}
	defer s.submitInternalUsage(event)

	upstreamRequest := Request{
		Protocol: OpenAIEmbeddingsProtocol, Path: "/v1/embeddings", Body: body,
		RequestID: request.RequestID, Trace: event,
	}
	response, err := s.forwardCandidates(ctx, identity, upstreamRequest, parsed, target.Routes)
	if err != nil {
		event.ErrorType = failureCode(err)
		return EmbedResult{}, err
	}
	defer response.Body.Close()
	data, readErr := io.ReadAll(io.LimitReader(response.Body, maxEmbedResponseBytes+1))
	if readErr != nil || len(data) > maxEmbedResponseBytes {
		failure := ErrUpstream
		if readErr != nil && ctx.Err() != nil {
			failure = ErrCancelled
		}
		finishInternalAttempt(event, usage.Failed, failure.Code, nil)
		return EmbedResult{}, failure
	}
	if response.Status < 200 || response.Status >= 300 {
		code := response.ErrorType
		if code == "" {
			code = "UPSTREAM_HTTP_" + strconv.Itoa(response.Status)
		}
		finishInternalAttempt(event, usage.Failed, code, nil)
		// 只有请求本身的错误（如输入过长）才算拒绝输入；401/402/403/404/429 是凭证或额度问题，拆分输入也无济于事。
		if clientRequestError(response.Status) {
			return EmbedResult{}, ErrEmbedRejected
		}
		return EmbedResult{}, ErrUpstream
	}
	vectors, inputTokens, err := decodeEmbeddings(data, len(request.Inputs), request.Dimensions)
	if err != nil {
		// 上游已经处理并可能计费，Token 照常记录；结果不可用，按失败记录且不返回向量。
		finishInternalAttempt(event, usage.Failed, ErrEmbedInvalidResponse.Code, inputTokens)
		return EmbedResult{}, ErrEmbedInvalidResponse
	}
	finishInternalAttempt(event, usage.Success, "", inputTokens)
	return EmbedResult{Vectors: vectors, InputTokens: inputTokens}, nil
}

// finishInternalAttempt 结束一次内部调用（知识库的向量化与重排序）的用量记录。
func finishInternalAttempt(event *usage.Event, status usage.Status, errorType string, inputTokens *int64) {
	event.CompletedAt = time.Now().UTC()
	event.Status, event.ErrorType = status, errorType
	attempt := event.Attempt
	if attempt == nil {
		return
	}
	attempt.CompletedAt, attempt.Status, attempt.ErrorType = event.CompletedAt, status, errorType
	if inputTokens != nil {
		// 向量化与重排序没有输出和缓存命中，记为 0；计费核算要求三项计数齐全。
		zeroOutput, zeroCached := int64(0), int64(0)
		attempt.InputTokens, attempt.OutputTokens, attempt.CachedInputTokens = inputTokens, &zeroOutput, &zeroCached
	}
}

// submitInternalUsage 提交内部调用的用量，记在系统主体名下。
func (s *Service) submitInternalUsage(event *usage.Event) {
	if s.usage == nil || (event.Attempt == nil && len(event.Attempts) == 0) {
		return
	}
	if event.CompletedAt.IsZero() {
		event.CompletedAt = time.Now().UTC()
	}
	_ = s.usage.Submit(*event)
}

// decodeEmbeddings 解析 OpenAI Embeddings 响应并校验向量；用量可以缺失，向量不能有任何偏差。
func decodeEmbeddings(data []byte, count, dimensions int) ([][]float32, *int64, error) {
	var payload struct {
		Object string `json:"object"`
		Data   []struct {
			Index     *int      `json:"index"`
			Embedding []float64 `json:"embedding"`
		} `json:"data"`
		Usage *struct {
			PromptTokens *int64 `json:"prompt_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, nil, err
	}
	var inputTokens *int64
	if payload.Usage != nil && payload.Usage.PromptTokens != nil && *payload.Usage.PromptTokens >= 0 {
		inputTokens = payload.Usage.PromptTokens
	}
	if payload.Object != "list" || len(payload.Data) != count {
		return nil, inputTokens, errInvalidEmbeddings
	}
	vectors := make([][]float32, count)
	for _, item := range payload.Data {
		if item.Index == nil || *item.Index < 0 || *item.Index >= count || vectors[*item.Index] != nil ||
			len(item.Embedding) != dimensions {
			return nil, inputTokens, errInvalidEmbeddings
		}
		vector := make([]float32, dimensions)
		for i, value := range item.Embedding {
			if math.IsNaN(value) || math.IsInf(value, 0) || math.Abs(value) > math.MaxFloat32 {
				return nil, inputTokens, errInvalidEmbeddings
			}
			vector[i] = float32(value)
		}
		vectors[*item.Index] = vector
	}
	return vectors, inputTokens, nil
}

var errInvalidEmbeddings = errors.New("invalid embeddings response")

// NewInternalRequestID 为内部调用生成请求号；调用方预先生成时可用它关联自己的日志与网关、上游的诊断日志。
func NewInternalRequestID() string {
	var random [12]byte
	_, _ = rand.Read(random[:])
	return "kb_" + hex.EncodeToString(random[:])
}
