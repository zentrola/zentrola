package http

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	kb "github.com/zentrola/zentrola/internal/application/knowledge"
	mgmt "github.com/zentrola/zentrola/internal/application/management"
)

// knowledgeArticleBodyLimit 容纳 1 MiB 正文在 JSON 转义后的大小；超出时按参数错误拒绝，正文字节数由应用层校验。
const knowledgeArticleBodyLimit int64 = 4 << 20

// idHandler 解析路径参数 id 后执行处理函数。
func idHandler(handle func(http.ResponseWriter, *http.Request, int64)) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		id, err := routeID(req, "id")
		if err != nil {
			securityError(w, req, err)
			return
		}
		handle(w, req, id)
	}
}

// idBodyHandler 解码请求体并解析路径参数 id 后执行处理函数。
func idBodyHandler[T any](handle func(http.ResponseWriter, *http.Request, int64, T)) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		input, ok := decodeRequest[T](w, req)
		if !ok {
			return
		}
		id, err := routeID(req, "id")
		if err != nil {
			securityError(w, req, err)
			return
		}
		handle(w, req, id, input)
	}
}

func (s *SecurityHandlers) mountKnowledgeContentRoutes(r chi.Router) {
	k := s.Knowledge
	// @Summary 分类树
	// @Tags 知识库
	// @Description 返回知识库全部分类的扁平列表，按层级、排序值、ID 排序，由调用方按 parentId 组装成树；计数只统计直接下级与直接归属的文章、文件。
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "知识库 ID"
	// @Success 200 {object} response{data=[]kb.Category}
	// @Failure 400,401,404,503 {object} response
	// @Router /api/v1/knowledge-bases/{id}/categories [get]
	r.Get("/knowledge-bases/{id}/categories", idHandler(func(w http.ResponseWriter, req *http.Request, id int64) {
		data, err := k.Categories(req.Context(), adminFrom(req), id)
		adminResult(w, req, http.StatusOK, data, err)
	}))
	// @Summary 新建分类
	// @Tags 知识库
	// @Description 分类最多 3 级；同一父级下名称唯一。文章和文件共用同一棵分类树。
	// @Accept json
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "知识库 ID"
	// @Param body body KnowledgeCategoryRequest true "分类字段"
	// @Success 201 {object} response{data=kb.Category}
	// @Failure 400,401,404,409,422,503 {object} response
	// @Router /api/v1/knowledge-bases/{id}/categories [post]
	r.Post("/knowledge-bases/{id}/categories", idBodyHandler(func(w http.ResponseWriter, req *http.Request, id int64, input KnowledgeCategoryRequest) {
		data, err := k.CreateCategory(req.Context(), adminFrom(req), id, input.input(0), requestMeta(req))
		adminResult(w, req, http.StatusCreated, data, err)
	}))
	// @Summary 修改分类
	// @Tags 知识库
	// @Description 按完整字段重命名、调整排序或移动分类：parentId 为空表示移为一级分类。不能移到自身或子孙分类下，移动后整棵子树不能超过 3 级。分类不参与向量化，修改后无需重新处理。
	// @Accept json
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "分类 ID"
	// @Param body body KnowledgeCategoryUpdateRequest true "分类字段"
	// @Success 200 {object} response{data=kb.Category}
	// @Failure 400,401,404,409,422,503 {object} response
	// @Router /api/v1/knowledge-categories/{id} [patch]
	r.Patch("/knowledge-categories/{id}", idBodyHandler(func(w http.ResponseWriter, req *http.Request, id int64, input KnowledgeCategoryUpdateRequest) {
		data, err := k.UpdateCategory(req.Context(), adminFrom(req), id, input.input(), requestMeta(req))
		adminResult(w, req, http.StatusOK, data, err)
	}))
	// @Summary 删除分类
	// @Tags 知识库
	// @Description 下面还有子分类、文章或文件时拒绝删除。
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "分类 ID"
	// @Success 200 {object} response
	// @Failure 400,401,404,409,503 {object} response
	// @Router /api/v1/knowledge-categories/{id} [delete]
	r.Delete("/knowledge-categories/{id}", deleteEndpoint(k.DeleteCategory))

	// @Summary 文章列表
	// @Tags 知识库
	// @Description 按 ID 倒序分页，不返回正文；按分类筛选时包含其全部子分类，关键字按标题包含匹配。
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "知识库 ID"
	// @Param categoryId query string false "分类 ID（含子分类）"
	// @Param status query string false "处理状态" Enums(PENDING,PROCESSING,READY,FAILED)
	// @Param keyword query string false "标题关键字"
	// @Param after query string false "上一页最后一条的 ID"
	// @Param limit query int false "每页条数，1～100，默认 50"
	// @Success 200 {object} response{data=PageResponse[kb.Article]}
	// @Failure 400,401,404,503 {object} response
	// @Router /api/v1/knowledge-bases/{id}/articles [get]
	r.Get("/knowledge-bases/{id}/articles", listEndpoint(func(req *http.Request, page mgmt.Page) (mgmt.PageData[kb.Article], error) {
		id, err := routeID(req, "id")
		if err != nil {
			return mgmt.PageData[kb.Article]{}, err
		}
		query := req.URL.Query()
		filter := kb.ArticleFilter{Status: strings.TrimSpace(query.Get("status")), Keyword: strings.TrimSpace(query.Get("keyword"))}
		if value := strings.TrimSpace(query.Get("categoryId")); value != "" {
			if filter.CategoryID, err = positiveID(value); err != nil {
				return mgmt.PageData[kb.Article]{}, err
			}
		}
		return knowledgePageData(k.Articles(req.Context(), adminFrom(req), id, filter, knowledgePage(page)))
	}, func(value kb.Article) int64 { return value.ID }, "categoryId", "status", "keyword"))
	// @Summary 新建文章
	// @Tags 知识库
	// @Description 在后台编写 Markdown 文章，正文不超过 1 MiB；保存后进入待处理队列，由后台任务切块并向量化。
	// @Accept json
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "知识库 ID"
	// @Param body body KnowledgeArticleRequest true "文章字段"
	// @Success 201 {object} response{data=kb.ArticleDetail}
	// @Failure 400,401,404,409,503 {object} response
	// @Router /api/v1/knowledge-bases/{id}/articles [post]
	r.Post("/knowledge-bases/{id}/articles", idBodyHandler(func(w http.ResponseWriter, req *http.Request, id int64, input KnowledgeArticleRequest) {
		data, err := k.CreateArticle(req.Context(), adminFrom(req), id, input.input(), requestMeta(req))
		adminResult(w, req, http.StatusCreated, data, err)
	}))
	// @Summary 文章详情
	// @Tags 知识库
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "文章 ID"
	// @Success 200 {object} response{data=kb.ArticleDetail}
	// @Failure 400,401,404,503 {object} response
	// @Router /api/v1/knowledge-articles/{id} [get]
	r.Get("/knowledge-articles/{id}", idHandler(func(w http.ResponseWriter, req *http.Request, id int64) {
		data, err := k.Article(req.Context(), adminFrom(req), id)
		adminResult(w, req, http.StatusOK, data, err)
	}))
	// @Summary 修改文章
	// @Tags 知识库
	// @Description 按完整字段修改标题、正文、分类和排序：categoryId 为空表示未分类。正文变化时重新排队处理，处理完成前检索到的仍是旧切块；只改标题、分类或排序时不重新处理。
	// @Accept json
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "文章 ID"
	// @Param body body KnowledgeArticleUpdateRequest true "文章字段"
	// @Success 200 {object} response{data=kb.ArticleDetail}
	// @Failure 400,401,404,409,503 {object} response
	// @Router /api/v1/knowledge-articles/{id} [patch]
	r.Patch("/knowledge-articles/{id}", idBodyHandler(func(w http.ResponseWriter, req *http.Request, id int64, input KnowledgeArticleUpdateRequest) {
		data, err := k.UpdateArticle(req.Context(), adminFrom(req), id, input.input(), requestMeta(req))
		adminResult(w, req, http.StatusOK, data, err)
	}))
	// @Summary 重试失败的文章
	// @Tags 知识库
	// @Description 只有 FAILED 的文章可以重试：重新排队，尝试次数清零。
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "文章 ID"
	// @Success 200 {object} response{data=kb.ArticleDetail}
	// @Failure 400,401,404,409,503 {object} response
	// @Router /api/v1/knowledge-articles/{id}/retry [post]
	r.Post("/knowledge-articles/{id}/retry", idHandler(func(w http.ResponseWriter, req *http.Request, id int64) {
		data, err := k.RetryArticle(req.Context(), adminFrom(req), id, requestMeta(req))
		adminResult(w, req, http.StatusOK, data, err)
	}))
	// @Summary 删除文章
	// @Tags 知识库
	// @Description 物理删除文章及其切块，不可恢复。
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "文章 ID"
	// @Success 200 {object} response
	// @Failure 400,401,404,503 {object} response
	// @Router /api/v1/knowledge-articles/{id} [delete]
	r.Delete("/knowledge-articles/{id}", deleteEndpoint(k.DeleteArticle))
	// @Summary 文章切块
	// @Tags 知识库
	// @Description 按顺序返回文章当前的全部切块，用于排查切块与向量化结果；不返回向量值。
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "文章 ID"
	// @Success 200 {object} response{data=[]kb.ChunkView}
	// @Failure 400,401,404,503 {object} response
	// @Router /api/v1/knowledge-articles/{id}/chunks [get]
	r.Get("/knowledge-articles/{id}/chunks", idHandler(func(w http.ResponseWriter, req *http.Request, id int64) {
		data, err := k.ArticleChunks(req.Context(), adminFrom(req), id)
		adminResult(w, req, http.StatusOK, data, err)
	}))
}

// KnowledgeCategoryRequest 是新建分类的 HTTP 契约；parentId 不传表示一级分类，sortOrder 默认 0。
type KnowledgeCategoryRequest struct {
	Name      string `json:"name" binding:"required"`
	ParentID  *int64 `json:"parentId,string"`
	SortOrder *int32 `json:"sortOrder"`
}

func (r *KnowledgeCategoryRequest) Normalize() { r.Name = strings.TrimSpace(r.Name) }

func (r KnowledgeCategoryRequest) Valid() bool { return true }

func (r KnowledgeCategoryRequest) input(defaultSort int32) kb.CategoryInput {
	if r.SortOrder != nil {
		defaultSort = *r.SortOrder
	}
	return kb.CategoryInput{Name: r.Name, ParentID: r.ParentID, SortOrder: defaultSort}
}

// KnowledgeCategoryUpdateRequest 是修改分类的完整字段；parentId 为空表示一级分类。
type KnowledgeCategoryUpdateRequest struct {
	Name      string `json:"name" binding:"required"`
	ParentID  *int64 `json:"parentId,string"`
	SortOrder *int32 `json:"sortOrder" binding:"required"`
}

func (r *KnowledgeCategoryUpdateRequest) Normalize() { r.Name = strings.TrimSpace(r.Name) }

func (r KnowledgeCategoryUpdateRequest) Valid() bool { return r.SortOrder != nil }

func (r KnowledgeCategoryUpdateRequest) input() kb.CategoryInput {
	return kb.CategoryInput{Name: r.Name, ParentID: r.ParentID, SortOrder: *r.SortOrder}
}

// KnowledgeArticleRequest 是新建文章的 HTTP 契约；categoryId 不传表示未分类，sortOrder 默认 0。
type KnowledgeArticleRequest struct {
	Title      string `json:"title" binding:"required"`
	Content    string `json:"content" binding:"required"`
	CategoryID *int64 `json:"categoryId,string"`
	SortOrder  *int32 `json:"sortOrder"`
}

// Normalize 只去掉标题首尾空白；正文原样保留，由应用层统一换行符并校验。
func (r *KnowledgeArticleRequest) Normalize() { r.Title = strings.TrimSpace(r.Title) }

func (r KnowledgeArticleRequest) Valid() bool { return true }

func (r KnowledgeArticleRequest) input() kb.ArticleInput {
	var sortOrder int32
	if r.SortOrder != nil {
		sortOrder = *r.SortOrder
	}
	return kb.ArticleInput{Title: r.Title, Content: r.Content, CategoryID: r.CategoryID, SortOrder: sortOrder}
}

// KnowledgeArticleUpdateRequest 是修改文章的完整字段；categoryId 为空表示未分类。
type KnowledgeArticleUpdateRequest struct {
	Title      string `json:"title" binding:"required"`
	Content    string `json:"content" binding:"required"`
	CategoryID *int64 `json:"categoryId,string"`
	SortOrder  *int32 `json:"sortOrder" binding:"required"`
}

func (r *KnowledgeArticleUpdateRequest) Normalize() { r.Title = strings.TrimSpace(r.Title) }

func (r KnowledgeArticleUpdateRequest) Valid() bool { return r.SortOrder != nil }

func (r KnowledgeArticleUpdateRequest) input() kb.ArticleInput {
	return kb.ArticleInput{Title: r.Title, Content: r.Content, CategoryID: r.CategoryID, SortOrder: *r.SortOrder}
}

var knowledgeContentErrorMappings = []applicationErrorMapping{
	{kb.ErrCategoryNotFound, http.StatusNotFound, "KNOWLEDGE_CATEGORY_NOT_FOUND", "The category does not exist in this knowledge base."},
	{kb.ErrCategoryNameExists, http.StatusConflict, "KNOWLEDGE_CATEGORY_NAME_EXISTS", "A category with this name already exists under the same parent."},
	{kb.ErrCategoryNotEmpty, http.StatusConflict, "KNOWLEDGE_CATEGORY_NOT_EMPTY", "Remove the subcategories, articles, and files in this category first."},
	{kb.ErrCategoryTooDeep, http.StatusUnprocessableEntity, "KNOWLEDGE_CATEGORY_TOO_DEEP", "Categories can be nested at most 3 levels deep."},
	{kb.ErrCategoryCycle, http.StatusUnprocessableEntity, "KNOWLEDGE_CATEGORY_CYCLE", "A category cannot be moved into itself or its subcategories."},
	{kb.ErrNotRetryable, http.StatusConflict, "KNOWLEDGE_NOT_RETRYABLE", "Only failed items can be retried."},
	{kb.ErrNotReparsable, http.StatusConflict, "KNOWLEDGE_FILE_NOT_REPARSABLE", "Only ready or failed PDF files can be reparsed."},
}

var _ requestPayload = (*KnowledgeCategoryRequest)(nil)
var _ requestPayload = (*KnowledgeCategoryUpdateRequest)(nil)
var _ requestPayload = (*KnowledgeArticleRequest)(nil)
var _ requestPayload = (*KnowledgeArticleUpdateRequest)(nil)
