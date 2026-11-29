package knowledge

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	appsec "github.com/zentrola/zentrola/internal/application/security"
	"github.com/zentrola/zentrola/internal/domain/admin"
	domain "github.com/zentrola/zentrola/internal/domain/knowledge"
)

// 检索模式。
const (
	SearchHybrid      = "HYBRID"
	SearchVectorOnly  = "VECTOR_ONLY"
	SearchKeywordOnly = "KEYWORD_ONLY"
)

const (
	DefaultSearchTopK = 5
	MaxSearchTopK     = 20
	// MaxSearchQueryBytes 限制检索问题的 UTF-8 字节数。
	MaxSearchQueryBytes = 2000
	// searchCandidates 是每一路检索取回的候选数，融合后再取 topK。
	searchCandidates = 50
	// MaxRerankCandidates 是送去重排序的候选数上限，不能超过网关单次重排的文档上限。
	MaxRerankCandidates = searchCandidates
	// 重排序候选数按 topK 的倍数取，至少 minRerankCandidates 条：候选越多重排越可能找回好结果，
	// 但每条候选都按全文计费并增加延迟。
	rerankCandidatesPerResult = 4
	minRerankCandidates       = 20
	// maxRerankDocumentRunes 截断送去重排的切块正文：默认切块远小于该长度，只截断自定义的超长切块，
	// 避免单次重排的 Token 用量和请求体过大。
	maxRerankDocumentRunes = 2000
	// searchEmbedTimeout 是检索时问题向量化的超时；超时后降级为只用关键词检索。
	searchEmbedTimeout  = 15 * time.Second
	searchRerankTimeout = 10 * time.Second
)

// ErrSearchUnavailable 表示问题向量化失败且拆不出关键词，两路检索都无法进行。
var ErrSearchUnavailable = errors.New("knowledge search unavailable")

// SearchInput 是检索测试的参数；CategoryID 非零时只检索该分类及其全部子分类。
type SearchInput struct {
	Query      string
	CategoryID int64
	TopK       int
}

// SearchProgress 是重新处理的进度：已处理完的文章与文件数 / 总数。
type SearchProgress struct {
	Done  int64 `json:"done"`
	Total int64 `json:"total"`
}

type SearchTiming struct {
	EmbedMs   int64 `json:"embedMs"`
	VectorMs  int64 `json:"vectorMs"`
	KeywordMs int64 `json:"keywordMs"`
	RerankMs  int64 `json:"rerankMs"`
	TotalMs   int64 `json:"totalMs"`
}

// SearchHit 是一条检索结果：切块正文及其来源。文章没有文件名与页码，只有 PDF 文件有页码；
// 某一路没有命中时不返回该路的名次与距离。
type SearchHit struct {
	ChunkID        int64    `json:"chunkId,string"`
	SourceType     string   `json:"sourceType" enums:"ARTICLE,FILE"`
	SourceID       int64    `json:"sourceId,string"`
	Title          string   `json:"title"`
	FileName       *string  `json:"fileName,omitempty"`
	CategoryID     *int64   `json:"categoryId,string,omitempty"`
	CategoryPath   []string `json:"categoryPath"`
	HeadingPath    string   `json:"headingPath"`
	PageStart      *int     `json:"pageStart,omitempty"`
	PageEnd        *int     `json:"pageEnd,omitempty"`
	Content        string   `json:"content"`
	Score          float64  `json:"score"`
	RerankScore    *float64 `json:"rerankScore,omitempty"`
	VectorRank     *int     `json:"vectorRank,omitempty"`
	VectorDistance *float64 `json:"vectorDistance,omitempty"`
	KeywordRank    *int     `json:"keywordRank,omitempty"`
}

// SearchResult 是检索结果。Reindexing 为 true 时结果只覆盖已处理完的内容，Progress 给出进度。
type SearchResult struct {
	Mode            string          `json:"mode" enums:"HYBRID,VECTOR_ONLY,KEYWORD_ONLY"`
	Keywords        []string        `json:"keywords"`
	Reindexing      bool            `json:"reindexing"`
	Progress        *SearchProgress `json:"progress"`
	Results         []SearchHit     `json:"results"`
	Timing          SearchTiming    `json:"timing"`
	RerankApplied   bool            `json:"rerankApplied"`
	RerankErrorCode string          `json:"rerankErrorCode,omitempty"`
}

// VectorQuery 是向量检索的条件；CategoryIDs 为空表示不按分类过滤。
type VectorQuery struct {
	KnowledgeBaseID  int64
	EmbeddingVersion int
	Dimensions       int
	Vector           []float32
	CategoryIDs      []int64
	Limit            int
}

// VectorMatch 是向量检索命中的切块及余弦距离（越小越相近）。
type VectorMatch struct {
	ID       int64
	Distance float64
}

// KeywordQuery 是关键词检索的条件。
type KeywordQuery struct {
	KnowledgeBaseID int64
	Keywords        []string
	CategoryIDs     []int64
	Limit           int
}

// SearchChunk 是组装结果所需的切块与来源信息。
type SearchChunk struct {
	ID          int64
	ArticleID   *int64
	FileID      *int64
	CategoryID  *int64
	HeadingPath string
	PageStart   *int
	PageEnd     *int
	Content     string
	Title       string
	FileName    *string
}

// SearchStore 执行两路检索并取回结果的切块。
type SearchStore interface {
	// VectorSearch 按余弦距离升序返回最多 Limit 个切块，查询条件与按知识库、代次建的 HNSW 部分索引一致。
	VectorSearch(ctx context.Context, query VectorQuery) ([]VectorMatch, error)
	// KeywordSearch 返回命中任一关键词的切块 ID：先按命中的关键词数、再按 bigm 相似度之和降序。
	KeywordSearch(ctx context.Context, query KeywordQuery) ([]int64, error)
	SearchChunks(ctx context.Context, ids []int64) ([]SearchChunk, error)
}

// RerankInput 是一次重排序请求；CallerPrincipalID 为 0 时用量记在 SYSTEM 主体名下。
type RerankInput struct {
	ModelID           int64
	KnowledgeBaseID   int64
	CallerPrincipalID int64
	Query             string
	Documents         []string
}

type RerankResult struct {
	Index int
	Score float64
}

type Reranker interface {
	Rerank(context.Context, RerankInput) ([]RerankResult, error)
}

func WithReranker(reranker Reranker) Option {
	return func(s *Service) { s.reranker = reranker }
}

// WithSearch 注入检索能力；未注入时检索返回 appsec.ErrUnavailable。
func WithSearch(store SearchStore, embedder Embedder) Option {
	return func(s *Service) { s.search, s.embedder = store, embedder }
}

// Search 用混合检索测试知识库：问题向量化后走向量检索，同时拆出关键词走 pg_bigm 关键词检索，两路结果用
// RRF 融合。向量化失败时只用关键词检索（KEYWORD_ONLY），拆不出关键词时只用向量检索（VECTOR_ONLY）。
// 重新处理中照常混合检索，只是结果不完整。停用的知识库不能检索。
func (s *Service) Search(ctx context.Context, actor admin.Identity, knowledgeBaseID int64, input SearchInput) (SearchResult, error) {
	return s.runSearch(ctx, knowledgeBaseID, input, 0, func(load func(searchSource) error) error {
		return s.store.Read(ctx, actor, func(r Reader) error { return load(r) })
	})
}

// runSearch 执行混合检索；read 在事务中调用 load 加载知识库与分类。callerID 非零时问题向量化与重排序记在调用方名下。
func (s *Service) runSearch(ctx context.Context, knowledgeBaseID int64, input SearchInput, callerID int64,
	read func(load func(searchSource) error) error) (SearchResult, error) {
	started := time.Now()
	input.Query = strings.TrimSpace(input.Query)
	if input.TopK == 0 {
		input.TopK = DefaultSearchTopK
	}
	if knowledgeBaseID <= 0 || input.Query == "" || len(input.Query) > MaxSearchQueryBytes || !utf8.ValidString(input.Query) ||
		strings.ContainsRune(input.Query, 0) || input.CategoryID < 0 || input.TopK < 1 || input.TopK > MaxSearchTopK {
		return SearchResult{}, appsec.ErrInvalidArgument
	}
	if s.search == nil || s.embedder == nil {
		return SearchResult{}, appsec.ErrUnavailable
	}
	var base KnowledgeBase
	var categories []Category
	var categoryIDs []int64
	err := read(func(r searchSource) error {
		var err error
		if base, err = r.KnowledgeBase(ctx, knowledgeBaseID); err != nil {
			return err
		}
		if base.Status == StatusDisabled {
			return ErrStateConflict
		}
		if categories, err = r.Categories(ctx, knowledgeBaseID); err != nil {
			return err
		}
		if input.CategoryID > 0 {
			category, err := categoryRef(ctx, r, knowledgeBaseID, input.CategoryID)
			if err != nil {
				return err
			}
			categoryIDs, err = r.CategorySubtreeIDs(ctx, knowledgeBaseID, category.Path)
			return err
		}
		return nil
	})
	if err != nil {
		return SearchResult{}, err
	}

	result := SearchResult{Mode: SearchHybrid, Keywords: domain.Keywords(input.Query), Results: []SearchHit{}}
	if base.Status == StatusReindexing {
		total := base.ArticleCount + base.FileCount
		result.Reindexing, result.Progress = true, &SearchProgress{Done: max(total-base.PendingCount, 0), Total: total}
	}
	var (
		wg                      sync.WaitGroup
		vectorMatches           []VectorMatch
		keywordIDs              []int64
		embedErr, vectorErr     error
		keywordErr              error
		embedMs, vectorMs, kwMs int64
	)
	wg.Add(1)
	go func() {
		defer wg.Done()
		embedStarted := time.Now()
		embedCtx, cancel := context.WithTimeout(ctx, searchEmbedTimeout)
		vectors, err := s.embedder.Embed(embedCtx, EmbedInput{
			KnowledgeBaseID: knowledgeBaseID, ModelID: base.EmbeddingModelID, Dimensions: base.EmbeddingDimensions, Inputs: []string{input.Query},
			CallerPrincipalID: callerID,
		})
		cancel()
		embedMs = time.Since(embedStarted).Milliseconds()
		if err == nil && (len(vectors) != 1 || len(vectors[0]) != base.EmbeddingDimensions) {
			err = &EmbedError{Message: "向量模型返回的维度不符", Err: appsec.ErrUnavailable}
		}
		if err != nil {
			embedErr = err
			return
		}
		vectorStarted := time.Now()
		vectorMatches, vectorErr = s.search.VectorSearch(ctx, VectorQuery{
			KnowledgeBaseID: knowledgeBaseID, EmbeddingVersion: base.EmbeddingVersion, Dimensions: base.EmbeddingDimensions,
			Vector: vectors[0], CategoryIDs: categoryIDs, Limit: searchCandidates,
		})
		vectorMs = time.Since(vectorStarted).Milliseconds()
	}()
	if len(result.Keywords) > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			keywordStarted := time.Now()
			keywordIDs, keywordErr = s.search.KeywordSearch(ctx, KeywordQuery{
				KnowledgeBaseID: knowledgeBaseID, Keywords: result.Keywords, CategoryIDs: categoryIDs, Limit: searchCandidates,
			})
			kwMs = time.Since(keywordStarted).Milliseconds()
		}()
	}
	wg.Wait()
	result.Timing = SearchTiming{EmbedMs: embedMs, VectorMs: vectorMs, KeywordMs: kwMs}
	if err := errors.Join(vectorErr, keywordErr); err != nil {
		return SearchResult{}, err
	}
	switch {
	case errors.Is(embedErr, ErrQuotaExceeded):
		// 额度用完时拒绝检索，不降级为关键词检索。
		return SearchResult{}, ErrQuotaExceeded
	case embedErr != nil && len(result.Keywords) == 0:
		s.logger.WarnContext(ctx, "knowledge search query embedding failed", "knowledge_base_id", knowledgeBaseID,
			"reason", failureMessage(embedErr), "error_code", "KNOWLEDGE_SEARCH_EMBED_FAILED")
		return SearchResult{}, ErrSearchUnavailable
	case embedErr != nil:
		// 降级为只用关键词检索，仍然返回结果。
		s.logger.WarnContext(ctx, "knowledge search degraded to keywords", "knowledge_base_id", knowledgeBaseID,
			"reason", failureMessage(embedErr), "error_code", "KNOWLEDGE_SEARCH_EMBED_FAILED")
		result.Mode = SearchKeywordOnly
	case len(result.Keywords) == 0:
		result.Mode = SearchVectorOnly
	}

	vectorIDs := make([]int64, 0, len(vectorMatches))
	distances := make(map[int64]float64, len(vectorMatches))
	for _, match := range vectorMatches {
		// 余弦距离超过知识库阈值的向量候选缺少足够语义证据；关键词命中的切块仍可进入融合。
		if match.Distance > base.MaxVectorDistance {
			continue
		}
		vectorIDs = append(vectorIDs, match.ID)
		distances[match.ID] = match.Distance
	}
	candidateLimit := input.TopK
	if base.RerankModelID != nil {
		candidateLimit = rerankCandidateLimit(input.TopK)
	}
	fused := domain.FuseRRF(vectorIDs, keywordIDs, candidateLimit)
	if len(fused) > 0 {
		ids := make([]int64, len(fused))
		for index, item := range fused {
			ids[index] = item.ID
		}
		chunks, err := s.search.SearchChunks(ctx, ids)
		if err != nil {
			return SearchResult{}, err
		}
		byID := make(map[int64]SearchChunk, len(chunks))
		for _, chunk := range chunks {
			byID[chunk.ID] = chunk
		}
		paths := categoryPaths(categories)
		for _, item := range fused {
			chunk, ok := byID[item.ID]
			if !ok {
				// 检索与组装之间来源被删除，跳过即可。
				continue
			}
			result.Results = append(result.Results, searchHit(item, chunk, distances, paths))
		}
		if base.RerankModelID != nil && len(result.Results) > 1 {
			if s.reranker == nil {
				result.RerankErrorCode = "RERANK_UNAVAILABLE"
			} else {
				documents := make([]string, len(result.Results))
				for index, hit := range result.Results {
					documents[index] = truncateRunes(hit.Content, maxRerankDocumentRunes)
				}
				rerankStarted := time.Now()
				rerankCtx, cancel := context.WithTimeout(ctx, searchRerankTimeout)
				ranked, err := s.reranker.Rerank(rerankCtx, RerankInput{
					ModelID: *base.RerankModelID, KnowledgeBaseID: knowledgeBaseID, CallerPrincipalID: callerID,
					Query: input.Query, Documents: documents,
				})
				cancel()
				result.Timing.RerankMs = time.Since(rerankStarted).Milliseconds()
				if err != nil || !validRerankOrder(ranked, len(result.Results)) {
					result.RerankErrorCode = "RERANK_UNAVAILABLE"
					s.logger.WarnContext(ctx, "knowledge search rerank failed; using RRF order",
						"knowledge_base_id", knowledgeBaseID, "error_code", result.RerankErrorCode)
				} else {
					ordered := make([]SearchHit, len(ranked))
					for index, item := range ranked {
						ordered[index] = result.Results[item.Index]
						ordered[index].RerankScore = &ranked[index].Score
					}
					result.Results = ordered
					result.RerankApplied = true
				}
			}
		}
		if len(result.Results) > input.TopK {
			result.Results = result.Results[:input.TopK]
		}
	}
	result.Timing.TotalMs = time.Since(started).Milliseconds()
	return result, nil
}

func rerankCandidateLimit(topK int) int {
	return min(MaxRerankCandidates, max(topK*rerankCandidatesPerResult, minRerankCandidates))
}

func validRerankOrder(items []RerankResult, count int) bool {
	if len(items) != count {
		return false
	}
	seen := make([]bool, count)
	for _, item := range items {
		if item.Index < 0 || item.Index >= count || seen[item.Index] {
			return false
		}
		seen[item.Index] = true
	}
	return true
}

func searchHit(item domain.Fused, chunk SearchChunk, distances map[int64]float64, paths map[int64][]string) SearchHit {
	hit := SearchHit{
		ChunkID: chunk.ID, Title: chunk.Title, FileName: chunk.FileName, CategoryID: chunk.CategoryID, CategoryPath: []string{},
		HeadingPath: chunk.HeadingPath, PageStart: chunk.PageStart, PageEnd: chunk.PageEnd, Content: chunk.Content, Score: item.Score,
	}
	if chunk.ArticleID != nil {
		hit.SourceType, hit.SourceID = SourceArticle, *chunk.ArticleID
	} else if chunk.FileID != nil {
		hit.SourceType, hit.SourceID = SourceFile, *chunk.FileID
	}
	if chunk.CategoryID != nil {
		if path, ok := paths[*chunk.CategoryID]; ok {
			hit.CategoryPath = path
		}
	}
	if item.VectorRank > 0 {
		rank, distance := item.VectorRank, distances[chunk.ID]
		hit.VectorRank, hit.VectorDistance = &rank, &distance
	}
	if item.KeywordRank > 0 {
		rank := item.KeywordRank
		hit.KeywordRank = &rank
	}
	return hit
}

// categoryPaths 按 parentId 拼出每个分类从一级到自身的名称路径。
func categoryPaths(categories []Category) map[int64][]string {
	byID := make(map[int64]Category, len(categories))
	for _, category := range categories {
		byID[category.ID] = category
	}
	paths := make(map[int64][]string, len(categories))
	for _, category := range categories {
		var path []string
		for current, ok := category, true; ok && len(path) <= MaxCategoryDepth; {
			path = append([]string{current.Name}, path...)
			if current.ParentID == nil {
				break
			}
			current, ok = byID[*current.ParentID]
		}
		paths[category.ID] = path
	}
	return paths
}
