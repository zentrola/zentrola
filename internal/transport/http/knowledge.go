package http

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	kb "github.com/zentrola/zentrola/internal/application/knowledge"
	mgmt "github.com/zentrola/zentrola/internal/application/management"
)

// knowledgePage 把通用分页参数转换为知识库用例的分页；需要探测下一页时多取一条。
func knowledgePage(p mgmt.Page) kb.Page {
	limit := p.Limit
	if p.ProbeNext {
		limit++
	}
	return kb.Page{After: p.After, Limit: limit}
}

func knowledgePageData[T any](data kb.PageData[T], err error) (mgmt.PageData[T], error) {
	return mgmt.PageData[T]{Items: data.Items, Total: data.Total}, err
}

func (s *SecurityHandlers) mountKnowledgeRoutes(r chi.Router) {
	k := s.Knowledge
	// @Summary 知识库列表
	// @Tags 知识库
	// @Description 按 ID 倒序分页，含文章数、文件数、切块数，以及待处理与失败的数量。状态与名称筛选同时作用于列表和总数。
	// @Produce json
	// @Security AdminBearer
	// @Param status query string false "状态" Enums(READY,REINDEXING,DISABLED)
	// @Param keyword query string false "按知识库名称包含匹配，不区分大小写，最多 512 字节"
	// @Param after query string false "上一页最后一条的 ID"
	// @Param limit query int false "每页条数，1～100，默认 50"
	// @Success 200 {object} response{data=PageResponse[kb.KnowledgeBase]}
	// @Failure 400,401,503 {object} response
	// @Router /api/v1/knowledge-bases [get]
	r.Get("/knowledge-bases", listEndpoint(func(req *http.Request, page mgmt.Page) (mgmt.PageData[kb.KnowledgeBase], error) {
		query := req.URL.Query()
		filter := kb.BaseFilter{Status: strings.TrimSpace(query.Get("status")), Keyword: query.Get("keyword")}
		return knowledgePageData(k.KnowledgeBases(req.Context(), adminFrom(req), knowledgePage(page), filter))
	}, func(value kb.KnowledgeBase) int64 { return value.ID }, "status", "keyword"))
	// @Summary 创建知识库
	// @Tags 知识库
	// @Description 向量模型必须是已启用、只由一个服务商提供的向量模型；可选的重排序模型须已启用且有 OpenAI 兼容端点、以 API Key 接入的服务商映射；可选的视觉模型须是已启用、支持图片输入、有可用服务商映射的对话模型，用于转写 PDF 的扫描页和乱码页。维度不超过 2000 和模型默认维度，模型不支持自定义维度时必须等于默认维度；切块上限不超过模型的最大输入长度。切块参数不传时使用默认值 400 / 800 / 50，向量相关度阈值不传时为 0.5。
	// @Accept json
	// @Produce json
	// @Security AdminBearer
	// @Param body body KnowledgeBaseRequest true "知识库字段"
	// @Success 201 {object} response{data=kb.KnowledgeBase}
	// @Failure 400,401,404,409,503 {object} response
	// @Router /api/v1/knowledge-bases [post]
	r.Post("/knowledge-bases", func(w http.ResponseWriter, req *http.Request) {
		input, ok := decodeRequest[KnowledgeBaseRequest](w, req)
		if !ok {
			return
		}
		data, err := k.CreateKnowledgeBase(req.Context(), adminFrom(req), input.input(), requestMeta(req))
		adminResult(w, req, http.StatusCreated, data, err)
	})
	// @Summary 知识库详情
	// @Tags 知识库
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "知识库 ID"
	// @Success 200 {object} response{data=kb.KnowledgeBase}
	// @Failure 400,401,404,503 {object} response
	// @Router /api/v1/knowledge-bases/{id} [get]
	r.Get("/knowledge-bases/{id}", func(w http.ResponseWriter, req *http.Request) {
		id, err := routeID(req, "id")
		if err != nil {
			securityError(w, req, err)
			return
		}
		data, err := k.KnowledgeBase(req.Context(), adminFrom(req), id)
		adminResult(w, req, http.StatusOK, data, err)
	})
	// @Summary 修改知识库名称、说明、检索与解析设置
	// @Tags 知识库
	// @Description 在同一事务中修改名称、说明和可选的检索、解析设置，不触发重新处理；修改向量模型或切块参数请使用 reconfigure。retrieval 不传时不修改检索设置；传入时重排序模型须已启用且有 OpenAI 兼容端点、以 API Key 接入的服务商映射，rerankModelId 为 null 表示不使用；向量相关度阈值是向量候选允许的最大余弦距离（大于 0、不超过 2），修改后下次检索立即生效。parsing 不传时不修改解析设置；visionModelId 为 null 表示不转写扫描页，修改后只影响之后解析的 PDF，已有文件需要手动重新解析。
	// @Accept json
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "知识库 ID"
	// @Param body body KnowledgeBaseUpdateRequest true "名称、说明与可选的检索、解析设置"
	// @Success 200 {object} response{data=kb.KnowledgeBase}
	// @Failure 400,401,404,409,503 {object} response
	// @Router /api/v1/knowledge-bases/{id} [patch]
	r.Patch("/knowledge-bases/{id}", func(w http.ResponseWriter, req *http.Request) {
		input, ok := decodeRequest[KnowledgeBaseUpdateRequest](w, req)
		if !ok {
			return
		}
		id, err := routeID(req, "id")
		if err != nil {
			securityError(w, req, err)
			return
		}
		data, err := k.UpdateKnowledgeBase(req.Context(), adminFrom(req), id, input.info(), input.retrieval(), input.Parsing.config(), requestMeta(req))
		adminResult(w, req, http.StatusOK, data, err)
	})
	// @Summary 预估重新处理的影响
	// @Tags 知识库
	// @Description 按新的向量模型、维度和切块参数预估影响范围，不做修改：将删除的切块数、需重新处理的文章与文件数、按现有切块估算的 Token 数。
	// @Accept json
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "知识库 ID"
	// @Param body body KnowledgeVectorConfigRequest true "新配置"
	// @Success 200 {object} response{data=kb.ReindexEstimate}
	// @Failure 400,401,404,409,503 {object} response
	// @Router /api/v1/knowledge-bases/{id}/reindex-estimate [post]
	r.Post("/knowledge-bases/{id}/reindex-estimate", func(w http.ResponseWriter, req *http.Request) {
		input, ok := decodeRequest[KnowledgeVectorConfigRequest](w, req)
		if !ok {
			return
		}
		id, err := routeID(req, "id")
		if err != nil {
			securityError(w, req, err)
			return
		}
		data, err := k.EstimateReindex(req.Context(), adminFrom(req), id, input.config())
		adminResult(w, req, http.StatusOK, data, err)
	})
	// @Summary 修改向量配置并重新处理
	// @Tags 知识库
	// @Description 修改向量模型、维度或切块参数时，删除该库全部切块并重新排队。知识库进入 REINDEXING，处理期间可检索，但结果不完整。可用 info、retrieval、parsing 在同一事务中更新名称、说明、检索与解析设置。停用的知识库不能修改向量配置。
	// @Accept json
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "知识库 ID"
	// @Param body body KnowledgeReconfigureRequest true "新配置和可选基本信息"
	// @Success 200 {object} response{data=kb.KnowledgeBase}
	// @Failure 400,401,404,409,503 {object} response
	// @Router /api/v1/knowledge-bases/{id}/reconfigure [post]
	r.Post("/knowledge-bases/{id}/reconfigure", func(w http.ResponseWriter, req *http.Request) {
		input, ok := decodeRequest[KnowledgeReconfigureRequest](w, req)
		if !ok {
			return
		}
		id, err := routeID(req, "id")
		if err != nil {
			securityError(w, req, err)
			return
		}
		var info *kb.BaseInfo
		if input.Info != nil {
			info = &kb.BaseInfo{Name: input.Info.Name, Description: input.Info.Description}
		}
		var retrieval *kb.RetrievalConfig
		if input.Retrieval != nil {
			config := input.Retrieval.config()
			retrieval = &config
		}
		data, err := k.ReconfigureWithInfo(req.Context(), adminFrom(req), id, input.config(), info, retrieval, input.Parsing.config(), requestMeta(req))
		adminResult(w, req, http.StatusOK, data, err)
	})
	// @Summary 启用或停用知识库
	// @Tags 知识库
	// @Description 停用后不可检索，后台任务跳过该库；重新处理中不能停用。
	// @Accept json
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "知识库 ID"
	// @Param body body UpdateStatusRequest true "ACTIVE=启用；DISABLED=停用"
	// @Success 200 {object} response{data=kb.KnowledgeBase}
	// @Failure 400,401,404,409,503 {object} response
	// @Router /api/v1/knowledge-bases/{id}/status [post]
	r.Post("/knowledge-bases/{id}/status", func(w http.ResponseWriter, req *http.Request) {
		input, ok := decodeRequest[UpdateStatusRequest](w, req)
		if !ok {
			return
		}
		id, err := routeID(req, "id")
		if err != nil {
			securityError(w, req, err)
			return
		}
		data, err := k.SetKnowledgeBaseStatus(req.Context(), adminFrom(req), id, input.Status == "ACTIVE", requestMeta(req))
		adminResult(w, req, http.StatusOK, data, err)
	})
	// @Summary 删除知识库
	// @Tags 知识库
	// @Description 逻辑删除知识库和分类，物理删除文章、文件、切块与向量索引；不可恢复，用量与操作日志保留。
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "知识库 ID"
	// @Success 200 {object} response
	// @Failure 400,401,404,503 {object} response
	// @Router /api/v1/knowledge-bases/{id} [delete]
	r.Delete("/knowledge-bases/{id}", deleteEndpoint(k.DeleteKnowledgeBase))
	s.mountKnowledgeContentRoutes(r)
	s.mountKnowledgeFileRoutes(r)
	s.mountKnowledgeSearchRoutes(r)
}

// KnowledgeBaseRequest 是创建知识库的 HTTP 契约；切块参数不传时使用默认值。
type KnowledgeBaseRequest struct {
	Name             string `json:"name" binding:"required"`
	Description      string `json:"description"`
	EmbeddingModelID int64  `json:"embeddingModelId,string" binding:"required"`
	RerankModelID    *int64 `json:"rerankModelId,string"`
	// VisionModelID 是可选的视觉对话模型，用于转写 PDF 的扫描页和乱码页。
	VisionModelID *int64 `json:"visionModelId,string"`
	// MaxVectorDistance 是向量候选允许的最大余弦距离，不传时为 0.5。
	MaxVectorDistance   *float64 `json:"maxVectorDistance" minimum:"0" maximum:"2" example:"0.5"`
	EmbeddingDimensions int      `json:"embeddingDimensions" binding:"required" minimum:"1" maximum:"2000"`
	ChunkTargetTokens   *int     `json:"chunkTargetTokens" minimum:"50" maximum:"8000" example:"400"`
	ChunkMaxTokens      *int     `json:"chunkMaxTokens" minimum:"50" maximum:"8000" example:"800"`
	ChunkOverlapTokens  *int     `json:"chunkOverlapTokens" minimum:"0" example:"50"`
}

func (r *KnowledgeBaseRequest) Normalize() {
	r.Name, r.Description = strings.TrimSpace(r.Name), strings.TrimSpace(r.Description)
}

func (r KnowledgeBaseRequest) Valid() bool {
	return r.EmbeddingModelID > 0 && r.EmbeddingDimensions > 0 && (r.RerankModelID == nil || *r.RerankModelID > 0) &&
		(r.VisionModelID == nil || *r.VisionModelID > 0) &&
		(r.MaxVectorDistance == nil || validMaxVectorDistance(*r.MaxVectorDistance))
}

func (r KnowledgeBaseRequest) input() kb.KnowledgeBaseInput {
	value := func(v *int, fallback int) int {
		if v == nil {
			return fallback
		}
		return *v
	}
	distance := kb.DefaultMaxVectorDistance
	if r.MaxVectorDistance != nil {
		distance = *r.MaxVectorDistance
	}
	return kb.KnowledgeBaseInput{
		Name: r.Name, Description: r.Description,
		RetrievalConfig: kb.RetrievalConfig{RerankModelID: r.RerankModelID, MaxVectorDistance: distance},
		ParsingConfig:   kb.ParsingConfig{VisionModelID: r.VisionModelID},
		VectorConfig: kb.VectorConfig{
			EmbeddingModelID: r.EmbeddingModelID, EmbeddingDimensions: r.EmbeddingDimensions,
			ChunkTargetTokens:  value(r.ChunkTargetTokens, kb.DefaultTargetTokens),
			ChunkMaxTokens:     value(r.ChunkMaxTokens, kb.DefaultMaxTokens),
			ChunkOverlapTokens: value(r.ChunkOverlapTokens, kb.DefaultOverlapTokens),
		},
	}
}

// KnowledgeRetrievalRequest 是只影响检索的设置，随修改名称或重新处理一起提交；两个字段按整体替换，rerankModelId 为 null 表示不使用重排序。
type KnowledgeRetrievalRequest struct {
	RerankModelID     *int64   `json:"rerankModelId,string"`
	MaxVectorDistance *float64 `json:"maxVectorDistance" binding:"required" minimum:"0" maximum:"2" example:"0.5"`
}

func (*KnowledgeRetrievalRequest) Normalize() {}
func (r KnowledgeRetrievalRequest) Valid() bool {
	return (r.RerankModelID == nil || *r.RerankModelID > 0) && r.MaxVectorDistance != nil &&
		validMaxVectorDistance(*r.MaxVectorDistance)
}

func (r KnowledgeRetrievalRequest) config() kb.RetrievalConfig {
	return kb.RetrievalConfig{RerankModelID: r.RerankModelID, MaxVectorDistance: *r.MaxVectorDistance}
}

// KnowledgeParsingRequest 是解析 PDF 的设置，随修改名称或重新处理一起提交；visionModelId 为 null 表示不转写扫描页和乱码页。
type KnowledgeParsingRequest struct {
	VisionModelID *int64 `json:"visionModelId,string"`
}

func (*KnowledgeParsingRequest) Normalize() {}
func (r *KnowledgeParsingRequest) Valid() bool {
	return r == nil || r.VisionModelID == nil || *r.VisionModelID > 0
}

// config 在请求未带 parsing 时返回 nil，表示不修改。
func (r *KnowledgeParsingRequest) config() *kb.ParsingConfig {
	if r == nil {
		return nil
	}
	return &kb.ParsingConfig{VisionModelID: r.VisionModelID}
}

// validMaxVectorDistance 只做形状检查，取值规则由 application 统一校验；取反比较让 NaN 也被拒绝。
func validMaxVectorDistance(value float64) bool {
	return value > 0 && !(value > kb.MaxVectorDistanceLimit)
}

type KnowledgeBaseInfoRequest struct {
	Name        string `json:"name" binding:"required"`
	Description string `json:"description"`
}

func (r *KnowledgeBaseInfoRequest) Normalize() {
	r.Name, r.Description = strings.TrimSpace(r.Name), strings.TrimSpace(r.Description)
}

func (r KnowledgeBaseInfoRequest) Valid() bool { return true }

// KnowledgeVectorConfigRequest 是会触发重新处理的完整配置，全部字段必填。
type KnowledgeVectorConfigRequest struct {
	EmbeddingModelID    int64 `json:"embeddingModelId,string" binding:"required"`
	EmbeddingDimensions int   `json:"embeddingDimensions" binding:"required" minimum:"1" maximum:"2000"`
	ChunkTargetTokens   int   `json:"chunkTargetTokens" binding:"required" minimum:"50" maximum:"8000"`
	ChunkMaxTokens      int   `json:"chunkMaxTokens" binding:"required" minimum:"50" maximum:"8000"`
	ChunkOverlapTokens  *int  `json:"chunkOverlapTokens" binding:"required" minimum:"0"`
}

func (*KnowledgeVectorConfigRequest) Normalize() {}

func (r KnowledgeVectorConfigRequest) Valid() bool { return r.ChunkOverlapTokens != nil }

func (r KnowledgeVectorConfigRequest) config() kb.VectorConfig {
	overlap := 0
	if r.ChunkOverlapTokens != nil {
		overlap = *r.ChunkOverlapTokens
	}
	return kb.VectorConfig{
		EmbeddingModelID: r.EmbeddingModelID, EmbeddingDimensions: r.EmbeddingDimensions,
		ChunkTargetTokens: r.ChunkTargetTokens, ChunkMaxTokens: r.ChunkMaxTokens, ChunkOverlapTokens: overlap,
	}
}

type KnowledgeReconfigureRequest struct {
	KnowledgeVectorConfigRequest
	Info      *KnowledgeBaseInfoRequest  `json:"info,omitempty"`
	Retrieval *KnowledgeRetrievalRequest `json:"retrieval,omitempty"`
	Parsing   *KnowledgeParsingRequest   `json:"parsing,omitempty"`
}

func (r *KnowledgeReconfigureRequest) Normalize() {
	if r.Info != nil {
		r.Info.Normalize()
	}
}

func (r KnowledgeReconfigureRequest) Valid() bool {
	return r.KnowledgeVectorConfigRequest.Valid() && (r.Info == nil || r.Info.Valid()) &&
		(r.Retrieval == nil || r.Retrieval.Valid()) && r.Parsing.Valid()
}

// KnowledgeBaseUpdateRequest 修改名称、说明，以及可选的检索设置。
type KnowledgeBaseUpdateRequest struct {
	KnowledgeBaseInfoRequest
	Retrieval *KnowledgeRetrievalRequest `json:"retrieval,omitempty"`
	Parsing   *KnowledgeParsingRequest   `json:"parsing,omitempty"`
}

func (r *KnowledgeBaseUpdateRequest) Normalize() { r.KnowledgeBaseInfoRequest.Normalize() }
func (r KnowledgeBaseUpdateRequest) Valid() bool {
	return r.KnowledgeBaseInfoRequest.Valid() && (r.Retrieval == nil || r.Retrieval.Valid()) && r.Parsing.Valid()
}

func (r KnowledgeBaseUpdateRequest) info() kb.BaseInfo {
	return kb.BaseInfo{Name: r.Name, Description: r.Description}
}

func (r KnowledgeBaseUpdateRequest) retrieval() *kb.RetrievalConfig {
	if r.Retrieval == nil {
		return nil
	}
	config := r.Retrieval.config()
	return &config
}

var knowledgeErrorMappings = []applicationErrorMapping{
	{kb.ErrConflict, http.StatusConflict, "CONFLICT", "The request conflicts with the current state."},
	{kb.ErrNameExists, http.StatusConflict, "KNOWLEDGE_BASE_NAME_EXISTS", "A knowledge base with this name already exists."},
	{kb.ErrEmbeddingModelUnavailable, http.StatusConflict, "KNOWLEDGE_EMBEDDING_MODEL_UNAVAILABLE", "Choose an active embedding model that is served by exactly one provider."},
	{kb.ErrRerankModelUnavailable, http.StatusConflict, "KNOWLEDGE_RERANK_MODEL_UNAVAILABLE", "Choose an active rerank model mapped to a provider with an OpenAI-compatible endpoint and an API key."},
	{kb.ErrVisionModelUnavailable, http.StatusConflict, "KNOWLEDGE_VISION_MODEL_UNAVAILABLE", "Choose an active chat model that accepts image input and is mapped to an available provider."},
	{kb.ErrStateConflict, http.StatusConflict, "KNOWLEDGE_BASE_STATE_CONFLICT", "The knowledge base status does not allow this operation."},
}

// knowledgeMappings 是管理与知识库业务错误的完整映射表，启动时拼好，避免每次出错都重新分配。
var knowledgeMappings = append(append(append([]applicationErrorMapping(nil), managementErrorMappings...),
	knowledgeErrorMappings...), append(append(knowledgeContentErrorMappings, knowledgeFileErrorMappings...), knowledgeSearchErrorMappings...)...)

var _ requestPayload = (*KnowledgeBaseRequest)(nil)
var _ requestPayload = (*KnowledgeBaseUpdateRequest)(nil)
var _ requestPayload = (*KnowledgeBaseInfoRequest)(nil)
var _ requestPayload = (*KnowledgeVectorConfigRequest)(nil)
var _ requestPayload = (*KnowledgeReconfigureRequest)(nil)
