package http

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	kb "github.com/zentrola/zentrola/internal/application/knowledge"
)

func (s *SecurityHandlers) mountKnowledgeSearchRoutes(r chi.Router) {
	k := s.Knowledge
	// @Summary 检索测试
	// @Tags 知识库
	// @Description 混合检索：向量与 pg_bigm 关键词两路结果按 RRF 融合；余弦距离超过知识库向量相关度阈值（默认 0.5）的向量候选会被过滤，关键词命中不受此限制。配置重排序模型时对 max(topK×4, 20) 条、最多 50 条候选重排（正文超过 2000 字的切块截断后送去重排），再返回前 topK 条（默认 5，最多 20）。重排失败时回退 RRF，并返回 rerankErrorCode。问题向量化失败时只用关键词检索（mode=KEYWORD_ONLY），拆不出关键词时只用向量检索（mode=VECTOR_ONLY）；两路都无法进行时返回 KNOWLEDGE_SEARCH_UNAVAILABLE。重新处理中结果只覆盖已处理完的内容。停用的知识库不能检索。
	// @Accept json
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "知识库 ID"
	// @Param body body KnowledgeSearchRequest true "检索参数"
	// @Success 200 {object} response{data=kb.SearchResult}
	// @Failure 400,401,404,409,503 {object} response
	// @Router /api/v1/knowledge-bases/{id}/search [post]
	r.Post("/knowledge-bases/{id}/search", idBodyHandler(func(w http.ResponseWriter, req *http.Request, id int64, input KnowledgeSearchRequest) {
		data, err := k.Search(req.Context(), adminFrom(req), id, input.input())
		adminResult(w, req, http.StatusOK, data, err)
	}))
}

// KnowledgeSearchRequest 是检索测试的参数；categoryId 不传表示整个知识库，topK 不传时为 5。
type KnowledgeSearchRequest struct {
	Query      string `json:"query" binding:"required" maxLength:"2000"`
	CategoryID *int64 `json:"categoryId,string"`
	TopK       *int   `json:"topK" minimum:"1" maximum:"20" example:"5"`
}

func (r *KnowledgeSearchRequest) Normalize() { r.Query = strings.TrimSpace(r.Query) }

func (r KnowledgeSearchRequest) Valid() bool {
	return (r.CategoryID == nil || *r.CategoryID > 0) && (r.TopK == nil || (*r.TopK >= 1 && *r.TopK <= kb.MaxSearchTopK))
}

func (r KnowledgeSearchRequest) input() kb.SearchInput {
	input := kb.SearchInput{Query: r.Query, TopK: kb.DefaultSearchTopK}
	if r.CategoryID != nil {
		input.CategoryID = *r.CategoryID
	}
	if r.TopK != nil {
		input.TopK = *r.TopK
	}
	return input
}

var knowledgeSearchErrorMappings = []applicationErrorMapping{
	{kb.ErrQuotaExceeded, http.StatusTooManyRequests, "BUDGET_EXCEEDED", "The monthly token quota has been reached. Ask an administrator to add quota or retry next month."},
	{kb.ErrSearchUnavailable, http.StatusServiceUnavailable, "KNOWLEDGE_SEARCH_UNAVAILABLE", "The embedding model is unavailable and the query has no usable keywords. Try again later."},
}

var _ requestPayload = (*KnowledgeSearchRequest)(nil)
