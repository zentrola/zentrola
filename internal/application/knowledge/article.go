package knowledge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"
	"unicode/utf8"

	appsec "github.com/zentrola/zentrola/internal/application/security"
	"github.com/zentrola/zentrola/internal/domain/admin"
	"github.com/zentrola/zentrola/internal/domain/operation"
)

// 文章与文件的处理状态。
const (
	ItemPending    = "PENDING"
	ItemProcessing = "PROCESSING"
	ItemReady      = "READY"
	ItemFailed     = "FAILED"
)

const (
	// MaxArticleTitleBytes 与 MaxArticleBytes 分别限制文章标题与 Markdown 正文的 UTF-8 字节数。
	MaxArticleTitleBytes = 512
	MaxArticleBytes      = 1 << 20
)

// Article 是文章列表项，不含正文。
type Article struct {
	ID              int64      `json:"id,string"`
	KnowledgeBaseID int64      `json:"knowledgeBaseId,string"`
	CategoryID      *int64     `json:"categoryId,string"`
	Status          string     `json:"status"`
	Title           string     `json:"title"`
	ByteSize        int        `json:"byteSize"`
	SortOrder       int32      `json:"sortOrder"`
	ChunkCount      int        `json:"chunkCount"`
	TokenCount      int        `json:"tokenCount"`
	AttemptCount    int        `json:"attemptCount"`
	LastError       *string    `json:"lastError"`
	ProcessedAt     *time.Time `json:"processedAt"`
	CreatedAt       time.Time  `json:"createdAt"`
	UpdatedAt       time.Time  `json:"updatedAt"`
}

// ArticleDetail 是文章详情，含 Markdown 正文。
type ArticleDetail struct {
	Article
	Content     string `json:"content"`
	ContentHash string `json:"contentHash"`
}

// ArticleRecord 是写入用例需要的文章当前状态（加锁读取）。
type ArticleRecord struct {
	ID              int64
	KnowledgeBaseID int64
	CategoryID      *int64
	Status          string
	Title           string
	ContentHash     string
	ByteSize        int
	SortOrder       int32
}

// ArticleInput 是新建或修改文章的完整字段；CategoryID 为空表示未分类。
type ArticleInput struct {
	Title      string
	Content    string
	CategoryID *int64
	SortOrder  int32
}

// ArticleFilter 是文章列表的筛选条件；CategoryID 非零时包含其全部子分类。
type ArticleFilter struct {
	CategoryID int64
	Status     string
	Keyword    string
}

// ArticleQuery 是传给存储的列表条件；CategoryPath 为空表示不按分类过滤。
type ArticleQuery struct {
	KnowledgeBaseID int64
	CategoryPath    string
	Status          string
	Keyword         string
}

// ChunkView 是调试用的切块视图，不含向量值。
type ChunkView struct {
	ID               int64     `json:"id,string"`
	Seq              int       `json:"seq"`
	HeadingPath      string    `json:"headingPath"`
	PageStart        *int      `json:"pageStart,omitempty"`
	PageEnd          *int      `json:"pageEnd,omitempty"`
	Content          string    `json:"content"`
	TokenCount       int       `json:"tokenCount"`
	Embedded         bool      `json:"embedded"`
	EmbeddingVersion *int      `json:"embeddingVersion"`
	CreatedAt        time.Time `json:"createdAt"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

func validItemStatus(status string) bool {
	switch status {
	case "", ItemPending, ItemProcessing, ItemReady, ItemFailed:
		return true
	}
	return false
}

// normalizeArticleContent 统一换行符，使同一正文在不同系统下得到相同的哈希。
func normalizeArticleContent(content string) string {
	return strings.ReplaceAll(content, "\r\n", "\n")
}

func validArticleContent(content string) bool {
	return utf8.ValidString(content) && strings.TrimSpace(content) != "" && len(content) <= MaxArticleBytes &&
		!strings.ContainsRune(content, 0)
}

func validArticleInput(input ArticleInput) bool {
	return validText(input.Title, MaxArticleTitleBytes) && validArticleContent(input.Content) && validOptionalID(input.CategoryID)
}

func contentHash(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

func (s *Service) Articles(ctx context.Context, actor admin.Identity, knowledgeBaseID int64, filter ArticleFilter, page Page) (PageData[Article], error) {
	filter.Keyword = strings.TrimSpace(filter.Keyword)
	if knowledgeBaseID <= 0 || filter.CategoryID < 0 || !validItemStatus(filter.Status) || page.After < 0 || page.Limit < 1 ||
		!utf8.ValidString(filter.Keyword) || len(filter.Keyword) > MaxArticleTitleBytes {
		return PageData[Article]{}, appsec.ErrInvalidArgument
	}
	var result PageData[Article]
	err := s.store.Read(ctx, actor, func(r Reader) error {
		exists, err := r.KnowledgeBaseExists(ctx, knowledgeBaseID)
		if err != nil {
			return err
		}
		if !exists {
			return appsec.ErrNotFound
		}
		query := ArticleQuery{KnowledgeBaseID: knowledgeBaseID, Status: filter.Status, Keyword: filter.Keyword}
		if filter.CategoryID > 0 {
			category, err := categoryRef(ctx, r, knowledgeBaseID, filter.CategoryID)
			if err != nil {
				return err
			}
			query.CategoryPath = category.Path
		}
		if result.Items, err = r.Articles(ctx, query, page); err != nil {
			return err
		}
		result.Total, err = r.CountArticles(ctx, query)
		return err
	})
	return result, err
}

func (s *Service) Article(ctx context.Context, actor admin.Identity, id int64) (ArticleDetail, error) {
	if id <= 0 {
		return ArticleDetail{}, appsec.ErrInvalidArgument
	}
	var result ArticleDetail
	err := s.store.Read(ctx, actor, func(r Reader) error {
		var err error
		result, err = r.Article(ctx, id)
		return err
	})
	return result, err
}

// ArticleChunks 返回文章当前的全部切块，用于排查切块与向量化结果。
func (s *Service) ArticleChunks(ctx context.Context, actor admin.Identity, id int64) ([]ChunkView, error) {
	if id <= 0 {
		return nil, appsec.ErrInvalidArgument
	}
	var result []ChunkView
	err := s.store.Read(ctx, actor, func(r Reader) error {
		var err error
		if result, err = r.ArticleChunks(ctx, id); err != nil || len(result) > 0 {
			return err
		}
		// 没有切块时再确认文章存在，避免有切块时多读一次正文。
		_, err = r.Article(ctx, id)
		return err
	})
	return result, err
}

// CreateArticle 在后台编写文章；文章进入待处理队列，由后台任务切块并向量化。
func (s *Service) CreateArticle(ctx context.Context, actor admin.Identity, knowledgeBaseID int64, input ArticleInput, meta appsec.RequestMeta) (ArticleDetail, error) {
	input.Content = normalizeArticleContent(input.Content)
	if knowledgeBaseID <= 0 || !validArticleInput(input) {
		return ArticleDetail{}, appsec.ErrInvalidArgument
	}
	id, err := s.nextID(ctx)
	if err != nil {
		return ArticleDetail{}, err
	}
	record := ArticleRecord{
		ID: id, KnowledgeBaseID: knowledgeBaseID, CategoryID: input.CategoryID, Status: ItemPending, Title: input.Title,
		ContentHash: contentHash(input.Content), ByteSize: len(input.Content), SortOrder: input.SortOrder,
	}
	var result ArticleDetail
	err = s.store.Write(ctx, actor, func(w Writer) error {
		if _, err := w.LockKnowledgeBase(ctx, knowledgeBaseID); err != nil {
			return err
		}
		if input.CategoryID != nil {
			if _, err := categoryRef(ctx, w, knowledgeBaseID, *input.CategoryID); err != nil {
				return err
			}
		}
		if err := w.CreateArticle(ctx, record, input.Content, s.businessTime()); err != nil {
			return err
		}
		var err error
		if result, err = w.Article(ctx, id); err != nil {
			return err
		}
		return w.Audit(ctx, Audit{Event: operation.KnowledgeArticleCreate, Target: TargetKnowledgeArticle, ID: id, Name: input.Title, After: auditArticle(record)}, meta)
	})
	return result, err
}

// UpdateArticle 按完整字段修改文章。正文变化（哈希不同）时重新排队处理；只改标题、分类或排序时不重新处理，
// 移动分类时同步更新切块的分类。没有任何变化时不写入、不记操作日志。
func (s *Service) UpdateArticle(ctx context.Context, actor admin.Identity, id int64, input ArticleInput, meta appsec.RequestMeta) (ArticleDetail, error) {
	input.Content = normalizeArticleContent(input.Content)
	if id <= 0 || !validArticleInput(input) {
		return ArticleDetail{}, appsec.ErrInvalidArgument
	}
	var result ArticleDetail
	err := s.store.Write(ctx, actor, func(w Writer) error {
		current, err := w.LockArticle(ctx, id)
		if err != nil {
			return err
		}
		next := current
		next.Title, next.SortOrder = input.Title, input.SortOrder
		if !sameID(current.CategoryID, input.CategoryID) {
			if input.CategoryID != nil {
				if _, err := categoryRef(ctx, w, current.KnowledgeBaseID, *input.CategoryID); err != nil {
					return err
				}
			}
			next.CategoryID = input.CategoryID
		}
		var content *string
		if hash := contentHash(input.Content); hash != current.ContentHash {
			next.ContentHash, next.ByteSize, next.Status = hash, len(input.Content), ItemPending
			content = &input.Content
		}
		if next == current {
			result, err = w.Article(ctx, id)
			return err
		}
		if err := w.UpdateArticle(ctx, current, next, content, s.businessTime()); err != nil {
			return err
		}
		if result, err = w.Article(ctx, id); err != nil {
			return err
		}
		return w.Audit(ctx, Audit{
			Event: operation.KnowledgeArticleUpdate, Target: TargetKnowledgeArticle, ID: id, Name: next.Title,
			Before: auditArticle(current), After: auditArticle(next),
		}, meta)
	})
	return result, err
}

// RetryArticle 让处理失败的文章重新排队，尝试次数清零。
func (s *Service) RetryArticle(ctx context.Context, actor admin.Identity, id int64, meta appsec.RequestMeta) (ArticleDetail, error) {
	if id <= 0 {
		return ArticleDetail{}, appsec.ErrInvalidArgument
	}
	var result ArticleDetail
	err := s.store.Write(ctx, actor, func(w Writer) error {
		current, err := w.LockArticle(ctx, id)
		if err != nil {
			return err
		}
		if current.Status != ItemFailed {
			return ErrNotRetryable
		}
		if err := w.RetryArticle(ctx, id, s.businessTime()); err != nil {
			return err
		}
		if result, err = w.Article(ctx, id); err != nil {
			return err
		}
		return w.Audit(ctx, Audit{
			Event: operation.KnowledgeArticleRetry, Target: TargetKnowledgeArticle, ID: id, Name: current.Title,
			Before: map[string]string{"status": current.Status}, After: map[string]string{"status": ItemPending},
		}, meta)
	})
	return result, err
}

// DeleteArticle 物理删除文章，切块随之删除。
func (s *Service) DeleteArticle(ctx context.Context, actor admin.Identity, id int64, meta appsec.RequestMeta) error {
	if id <= 0 {
		return appsec.ErrInvalidArgument
	}
	return s.store.Write(ctx, actor, func(w Writer) error {
		current, err := w.LockArticle(ctx, id)
		if err != nil {
			return err
		}
		if err := w.DeleteArticle(ctx, id); err != nil {
			return err
		}
		return w.Audit(ctx, Audit{
			Event: operation.KnowledgeArticleDelete, Target: TargetKnowledgeArticle, ID: id, Name: current.Title,
			Before: auditArticle(current), After: map[string]bool{"deleted": true},
		}, meta)
	})
}

// auditArticle 只记录正文哈希与大小，不把正文写入操作日志。
func auditArticle(r ArticleRecord) map[string]any {
	var category any
	if r.CategoryID != nil {
		category = idString(*r.CategoryID)
	}
	return map[string]any{
		"knowledgeBaseId": idString(r.KnowledgeBaseID), "categoryId": category, "title": r.Title,
		"sortOrder": r.SortOrder, "contentHash": r.ContentHash, "byteSize": r.ByteSize,
	}
}
