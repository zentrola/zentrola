package knowledge

import (
	"context"
	"errors"

	appsec "github.com/zentrola/zentrola/internal/application/security"
)

// ErrQuotaExceeded 表示调用方或其授权分组的月度 Token 额度已用完，检索被拒绝。
var ErrQuotaExceeded = errors.New("knowledge search token quota exceeded")

// Caller 是用 Access Key 访问知识库的成员或应用。
type Caller struct{ PrincipalID int64 }

// AccessibleKnowledgeBase 是调用方可检索的知识库摘要，不含向量模型与切块配置。
type AccessibleKnowledgeBase struct {
	ID          int64  `json:"id,string"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Status      string `json:"status" enums:"READY,REINDEXING"`
}

// AccessibleCategory 是调用方可见的分类；parentId 为空表示一级分类。
type AccessibleCategory struct {
	ID       int64  `json:"id,string"`
	ParentID *int64 `json:"parentId,string"`
	Depth    int    `json:"depth"`
	Name     string `json:"name"`
}

// CallerSearchHit 是返回给调用方的检索结果，不含名次、距离等调试信息。
type CallerSearchHit struct {
	ChunkID      int64    `json:"chunkId,string"`
	SourceType   string   `json:"sourceType" enums:"ARTICLE,FILE"`
	SourceID     int64    `json:"sourceId,string"`
	Title        string   `json:"title"`
	FileName     *string  `json:"fileName,omitempty"`
	CategoryID   *int64   `json:"categoryId,string,omitempty"`
	CategoryPath []string `json:"categoryPath"`
	HeadingPath  string   `json:"headingPath"`
	PageStart    *int     `json:"pageStart,omitempty"`
	PageEnd      *int     `json:"pageEnd,omitempty"`
	Content      string   `json:"content"`
	Score        float64  `json:"score"`
}

// CallerSearchResult 是返回给调用方的检索结果。Reindexing 为 true 时结果只覆盖已处理完的内容。
type CallerSearchResult struct {
	Mode          string            `json:"mode" enums:"HYBRID,VECTOR_ONLY,KEYWORD_ONLY"`
	Reindexing    bool              `json:"reindexing"`
	Progress      *SearchProgress   `json:"progress"`
	RerankApplied bool              `json:"rerankApplied"`
	Results       []CallerSearchHit `json:"results"`
}

// searchSource 是检索加载知识库与分类所需的读取能力，管理端与调用方读取都满足它。
type searchSource interface {
	KnowledgeBase(context.Context, int64) (KnowledgeBase, error)
	Categories(context.Context, int64) ([]Category, error)
	CategoryRef(context.Context, int64) (CategoryRecord, error)
	CategorySubtreeIDs(ctx context.Context, knowledgeBaseID int64, path string) ([]int64, error)
}

// CallerReader 以调用方身份读取知识库，不复核管理员；权限按分组授权的当前状态判断：
// 调用方有效，且所在的某个启用分组授权了未删除、未停用的知识库。
type CallerReader interface {
	searchSource
	AccessibleKnowledgeBases(ctx context.Context, principalID int64) ([]AccessibleKnowledgeBase, error)
	KnowledgeBaseAccessible(ctx context.Context, principalID, knowledgeBaseID int64) (bool, error)
}

// CallerStore 在只读事务中执行调用方读取。
type CallerStore interface {
	ReadAsCaller(ctx context.Context, fn func(CallerReader) error) error
}

// WithCallerStore 注入调用方读取能力；未注入时调用方接口返回 appsec.ErrUnavailable。
func WithCallerStore(store CallerStore) Option { return func(s *Service) { s.callers = store } }

func (s *Service) callerRead(ctx context.Context, caller Caller, fn func(CallerReader) error) error {
	if caller.PrincipalID <= 0 {
		return appsec.ErrUnauthenticated
	}
	if s.callers == nil {
		return appsec.ErrUnavailable
	}
	return s.callers.ReadAsCaller(ctx, fn)
}

// accessible 复核调用方能访问知识库；没有权限、知识库不存在或已停用时一律返回 appsec.ErrNotFound，不暴露知识库是否存在。
func accessible(ctx context.Context, r CallerReader, caller Caller, knowledgeBaseID int64) error {
	ok, err := r.KnowledgeBaseAccessible(ctx, caller.PrincipalID, knowledgeBaseID)
	if err != nil {
		return err
	}
	if !ok {
		return appsec.ErrNotFound
	}
	return nil
}

// AccessibleKnowledgeBases 列出调用方可检索的知识库，按 ID 倒序。
func (s *Service) AccessibleKnowledgeBases(ctx context.Context, caller Caller) ([]AccessibleKnowledgeBase, error) {
	var result []AccessibleKnowledgeBase
	err := s.callerRead(ctx, caller, func(r CallerReader) error {
		var err error
		result, err = r.AccessibleKnowledgeBases(ctx, caller.PrincipalID)
		return err
	})
	if result == nil {
		result = []AccessibleKnowledgeBase{}
	}
	return result, err
}

// AccessibleCategories 返回调用方可检索的知识库的分类，按层级、排序值排列。
func (s *Service) AccessibleCategories(ctx context.Context, caller Caller, knowledgeBaseID int64) ([]AccessibleCategory, error) {
	if knowledgeBaseID <= 0 {
		return nil, appsec.ErrInvalidArgument
	}
	var categories []Category
	err := s.callerRead(ctx, caller, func(r CallerReader) error {
		if err := accessible(ctx, r, caller, knowledgeBaseID); err != nil {
			return err
		}
		var err error
		categories, err = r.Categories(ctx, knowledgeBaseID)
		return err
	})
	if err != nil {
		return nil, err
	}
	result := make([]AccessibleCategory, len(categories))
	for index, category := range categories {
		result[index] = AccessibleCategory{ID: category.ID, ParentID: category.ParentID, Depth: category.Depth, Name: category.Name}
	}
	return result, nil
}

// SearchAs 以调用方身份检索知识库：检索方式与管理端检索测试相同，问题向量化与重排序的用量记在调用方名下，
// 额度用完时返回 ErrQuotaExceeded。
func (s *Service) SearchAs(ctx context.Context, caller Caller, knowledgeBaseID int64, input SearchInput) (CallerSearchResult, error) {
	if caller.PrincipalID <= 0 {
		return CallerSearchResult{}, appsec.ErrUnauthenticated
	}
	result, err := s.runSearch(ctx, knowledgeBaseID, input, caller.PrincipalID, func(load func(searchSource) error) error {
		return s.callerRead(ctx, caller, func(r CallerReader) error {
			if err := accessible(ctx, r, caller, knowledgeBaseID); err != nil {
				return err
			}
			return load(r)
		})
	})
	if err != nil {
		return CallerSearchResult{}, err
	}
	hits := make([]CallerSearchHit, len(result.Results))
	for index, hit := range result.Results {
		hits[index] = CallerSearchHit{
			ChunkID: hit.ChunkID, SourceType: hit.SourceType, SourceID: hit.SourceID, Title: hit.Title, FileName: hit.FileName,
			CategoryID: hit.CategoryID, CategoryPath: hit.CategoryPath, HeadingPath: hit.HeadingPath,
			PageStart: hit.PageStart, PageEnd: hit.PageEnd, Content: hit.Content, Score: hit.Score,
		}
		if hit.RerankScore != nil {
			hits[index].Score = *hit.RerankScore
		}
	}
	return CallerSearchResult{
		Mode: result.Mode, Reindexing: result.Reindexing, Progress: result.Progress,
		RerankApplied: result.RerankApplied, Results: hits,
	}, nil
}
