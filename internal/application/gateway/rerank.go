package gateway

import (
	"context"
	"encoding/json"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/zentrola/zentrola/internal/domain/usage"
)

const maxRerankResponseBytes = 1 << 20

// MaxRerankDocuments 是单次内部重排序的最大文档数，由调用方（知识库检索）控制候选数。
const MaxRerankDocuments = 50

// RerankRequest 是知识库检索的内部重排序请求；CallerPrincipalID 的含义与 EmbedRequest 相同。
type RerankRequest struct {
	ModelID           int64
	KnowledgeBaseID   int64
	CallerPrincipalID int64
	Query             string
	Documents         []string
	RequestID         string
}

type RerankItem struct {
	Index int
	Score float64
}

type RerankTarget struct {
	SystemPrincipalID int64
	ModelCode         string
	Routes            []Route
}

type RerankStore interface {
	ResolveRerankRoutes(context.Context, int64) (RerankTarget, error)
}

// Rerank 使用常见的 /rerank 协议：model、query、documents、top_n；
// 校验响应索引完整且评分有限，防止上游异常结果改变候选集。
func (s *Service) Rerank(ctx context.Context, request RerankRequest) ([]RerankItem, error) {
	if request.ModelID <= 0 || request.KnowledgeBaseID <= 0 || strings.TrimSpace(request.Query) == "" ||
		len(request.Documents) == 0 || len(request.Documents) > MaxRerankDocuments || len(request.RequestID) > 64 ||
		request.CallerPrincipalID < 0 {
		return nil, ErrInvalid
	}
	for _, document := range request.Documents {
		if strings.TrimSpace(document) == "" {
			return nil, ErrInvalid
		}
	}
	store, ok := s.store.(RerankStore)
	if !ok {
		return nil, ErrUnavailable
	}
	target, err := store.ResolveRerankRoutes(ctx, request.ModelID)
	if err != nil {
		return nil, err
	}
	if len(target.Routes) == 0 {
		return nil, ErrRoute
	}
	body, err := json.Marshal(map[string]any{
		"model": target.ModelCode, "query": request.Query,
		"documents": request.Documents, "top_n": len(request.Documents),
	})
	if err != nil {
		return nil, ErrInvalid
	}
	parsed, err := ParseOpenAI(body)
	if err != nil {
		return nil, err
	}
	identity, quotaGroupIDs, err := s.knowledgeCaller(ctx, request.CallerPrincipalID, request.KnowledgeBaseID, target.SystemPrincipalID)
	if err != nil {
		return nil, err
	}
	if request.RequestID == "" {
		request.RequestID = newInternalRequestID()
	}
	event := &usage.Event{
		RequestID: request.RequestID, ClientProtocol: OpenAIRerankProtocol,
		Scene: usage.SceneKnowledgeBase, KnowledgeBaseID: request.KnowledgeBaseID,
		PrincipalID: identity.ID, ModelID: request.ModelID, QuotaGroupIDs: quotaGroupIDs,
		RequestAt: time.Now().UTC(), Status: usage.Failed, ErrorType: "INVALID_REQUEST",
	}
	defer s.submitInternalUsage(event)
	response, err := s.forwardCandidates(ctx, identity, Request{
		Protocol: OpenAIRerankProtocol, Path: "/v1/rerank", Body: body,
		RequestID: request.RequestID, Trace: event,
	}, parsed, target.Routes)
	if err != nil {
		event.ErrorType = failureCode(err)
		return nil, err
	}
	defer response.Body.Close()
	data, readErr := io.ReadAll(io.LimitReader(response.Body, maxRerankResponseBytes+1))
	if readErr != nil || len(data) > maxRerankResponseBytes {
		finishInternalAttempt(event, usage.Failed, ErrUpstream.Code, nil)
		return nil, ErrUpstream
	}
	if response.Status < 200 || response.Status >= 300 {
		code := response.ErrorType
		if code == "" {
			code = "UPSTREAM_HTTP_" + strconv.Itoa(response.Status)
		}
		finishInternalAttempt(event, usage.Failed, code, nil)
		return nil, ErrUpstream
	}
	items, tokens, err := decodeRerank(data, len(request.Documents))
	if err != nil {
		finishInternalAttempt(event, usage.Failed, "UPSTREAM_INVALID_RESPONSE", tokens)
		return nil, ErrUpstream
	}
	finishInternalAttempt(event, usage.Success, "", tokens)
	return items, nil
}

func decodeRerank(data []byte, count int) ([]RerankItem, *int64, error) {
	var payload struct {
		Results []struct {
			Index          *int     `json:"index"`
			RelevanceScore *float64 `json:"relevance_score"`
		} `json:"results"`
		Usage *struct {
			TotalTokens *int64 `json:"total_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, nil, err
	}
	var tokens *int64
	if payload.Usage != nil && payload.Usage.TotalTokens != nil && *payload.Usage.TotalTokens >= 0 {
		tokens = payload.Usage.TotalTokens
	}
	if len(payload.Results) != count {
		return nil, tokens, ErrUpstream
	}
	seen := make([]bool, count)
	items := make([]RerankItem, 0, count)
	for _, row := range payload.Results {
		if row.Index == nil || row.RelevanceScore == nil || *row.Index < 0 || *row.Index >= count ||
			seen[*row.Index] || math.IsNaN(*row.RelevanceScore) || math.IsInf(*row.RelevanceScore, 0) {
			return nil, tokens, ErrUpstream
		}
		seen[*row.Index] = true
		items = append(items, RerankItem{Index: *row.Index, Score: *row.RelevanceScore})
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Score == items[j].Score {
			return items[i].Index < items[j].Index
		}
		return items[i].Score > items[j].Score
	})
	return items, tokens, nil
}
