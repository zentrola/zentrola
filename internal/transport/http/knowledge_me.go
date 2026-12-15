package http

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	kb "github.com/zentrola/zentrola/internal/application/knowledge"
	appsec "github.com/zentrola/zentrola/internal/application/security"
)

// mountCallerKnowledgeRoutes 挂载成员与应用用 Access Key 访问知识库的接口；权限来自所在启用分组的知识库授权。
func (s *SecurityHandlers) mountCallerKnowledgeRoutes(r chi.Router) {
	r.Get("/me/knowledge-bases", s.listMyKnowledgeBases)
	r.Get("/me/knowledge-bases/{id}/categories", s.listMyKnowledgeCategories)
	r.Post("/me/knowledge-bases/{id}/search", idBodyHandler(s.searchMyKnowledgeBase))
}

func knowledgeCaller(r *http.Request) kb.Caller { return kb.Caller{PrincipalID: principalFrom(r).ID} }

// listMyKnowledgeBases 列出调用方可检索的知识库。
// @Summary 我可检索的知识库
// @Tags 知识库检索
// @Description 返回 Access Key 所属成员或应用可检索的知识库，按 ID 倒序，最多 500 个。权限来自所在启用分组的知识库授权，默认拒绝，多个分组取并集；停用的知识库不会列出。status 为 REINDEXING 时检索结果只覆盖已处理完的内容。
// @Produce json
// @Security GatewayKey
// @Security GatewayBearer
// @Success 200 {object} response{data=[]kb.AccessibleKnowledgeBase}
// @Failure 400,401,503 {object} response
// @Header all {string} X-Request-ID "请求追踪 ID"
// @Router /api/v1/me/knowledge-bases [get]
func (s *SecurityHandlers) listMyKnowledgeBases(w http.ResponseWriter, r *http.Request) {
	if len(r.URL.Query()) > 0 {
		securityError(w, r, appsec.ErrInvalidArgument)
		return
	}
	data, err := s.Knowledge.AccessibleKnowledgeBases(r.Context(), knowledgeCaller(r))
	adminResult(w, r, http.StatusOK, data, err)
}

// listMyKnowledgeCategories 返回调用方可检索的知识库的分类。
// @Summary 我可检索的知识库分类
// @Tags 知识库检索
// @Description 返回知识库全部分类的扁平列表，按层级、排序值、ID 排序，由调用方按 parentId 组装成树；检索时可用分类 ID 只检索该分类及其全部子分类。没有权限、知识库不存在或已停用时返回 404。
// @Produce json
// @Security GatewayKey
// @Security GatewayBearer
// @Param id path string true "知识库 ID"
// @Success 200 {object} response{data=[]kb.AccessibleCategory}
// @Failure 400,401,404,503 {object} response
// @Header all {string} X-Request-ID "请求追踪 ID"
// @Router /api/v1/me/knowledge-bases/{id}/categories [get]
func (s *SecurityHandlers) listMyKnowledgeCategories(w http.ResponseWriter, r *http.Request) {
	if len(r.URL.Query()) > 0 {
		securityError(w, r, appsec.ErrInvalidArgument)
		return
	}
	id, err := routeID(r, "id")
	if err != nil {
		securityError(w, r, err)
		return
	}
	data, err := s.Knowledge.AccessibleCategories(r.Context(), knowledgeCaller(r), id)
	adminResult(w, r, http.StatusOK, data, err)
}

// searchMyKnowledgeBase 以调用方身份检索知识库。
// @Summary 检索知识库
// @Tags 知识库检索
// @Description 混合检索：向量与 pg_bigm 关键词两路结果按 RRF 融合，知识库配置了重排序模型时再重排，返回前 topK 条（默认 5，最多 20）切块及其来源。问题向量化与重排序的 Token 计入调用方及授权了该知识库的分组的月度用量；个人或分组额度用完时返回 429 BUDGET_EXCEEDED。问题向量化失败时只用关键词检索（mode=KEYWORD_ONLY），拆不出关键词时只用向量检索（mode=VECTOR_ONLY），两路都无法进行时返回 KNOWLEDGE_SEARCH_UNAVAILABLE。没有权限、知识库不存在或已停用时返回 404；分类不属于该知识库时返回 KNOWLEDGE_CATEGORY_NOT_FOUND。
// @Accept json
// @Produce json
// @Security GatewayKey
// @Security GatewayBearer
// @Param id path string true "知识库 ID"
// @Param body body KnowledgeSearchRequest true "检索参数"
// @Success 200 {object} response{data=kb.CallerSearchResult}
// @Failure 400,401,404,429,503 {object} response
// @Header all {string} X-Request-ID "请求追踪 ID"
// @Router /api/v1/me/knowledge-bases/{id}/search [post]
func (s *SecurityHandlers) searchMyKnowledgeBase(w http.ResponseWriter, r *http.Request, id int64, input KnowledgeSearchRequest) {
	data, err := s.Knowledge.SearchAs(r.Context(), knowledgeCaller(r), id, input.input())
	adminResult(w, r, http.StatusOK, data, err)
}
