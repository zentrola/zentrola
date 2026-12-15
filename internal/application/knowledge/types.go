// Package knowledge 编排知识库的管理用例：知识库、分类、文章与文件的增删改查，以及重新处理。
package knowledge

import (
	"context"
	"errors"
	"time"

	appsec "github.com/zentrola/zentrola/internal/application/security"
	"github.com/zentrola/zentrola/internal/domain/admin"
	"github.com/zentrola/zentrola/internal/domain/operation"
)

// 知识库状态。
const (
	StatusReady      = "READY"
	StatusReindexing = "REINDEXING"
	StatusDisabled   = "DISABLED"
)

// 切块参数的取值范围，与数据库约束一致。
const (
	MinChunkTokens       = 50
	MaxChunkTokens       = 8000
	MaxVectorDimensions  = 2000
	DefaultTargetTokens  = 400
	DefaultMaxTokens     = 800
	DefaultOverlapTokens = 50
)

var (
	// ErrConflict 表示并发修改或唯一约束冲突，调用方刷新后重试。
	ErrConflict   = errors.New("knowledge conflict")
	ErrNameExists = errors.New("knowledge base name already exists")
	// ErrEmbeddingModelUnavailable 表示所选模型不是已启用、且只由一个服务商提供的向量模型。
	ErrEmbeddingModelUnavailable = errors.New("embedding model unavailable for knowledge base")
	ErrRerankModelUnavailable    = errors.New("rerank model unavailable for knowledge base")
	// ErrVisionModelUnavailable 表示所选模型不是已启用、支持图片输入且有可用服务商的对话模型。
	ErrVisionModelUnavailable = errors.New("vision model unavailable for knowledge base")
	// ErrStateConflict 表示知识库当前状态不允许该操作，例如重新处理中停用、停用状态下修改配置。
	ErrStateConflict = errors.New("knowledge base state conflict")
	// ErrCategoryNotFound 表示引用的分类不存在或不属于该知识库（父分类、文章分类、筛选条件）。
	ErrCategoryNotFound   = errors.New("knowledge category not found")
	ErrCategoryNameExists = errors.New("knowledge category name already exists")
	// ErrCategoryNotEmpty 表示分类下还有子分类、文章或文件，不能删除。
	ErrCategoryNotEmpty = errors.New("knowledge category is not empty")
	// ErrCategoryTooDeep 表示新建或移动后分类层级会超过上限。
	ErrCategoryTooDeep = errors.New("knowledge category depth exceeded")
	// ErrCategoryCycle 表示把分类移动到自身或其子孙分类下。
	ErrCategoryCycle = errors.New("knowledge category cannot move into its own subtree")
	// ErrNotRetryable 表示只有处理失败的文章或文件可以重试。
	ErrNotRetryable = errors.New("knowledge item is not failed")
	// ErrNotReparsable 表示只有处理完成或失败的 PDF 文件可以重新解析。
	ErrNotReparsable = errors.New("knowledge file cannot be reparsed")
)

var publicErrors = []error{
	ErrConflict, ErrNameExists, ErrEmbeddingModelUnavailable, ErrRerankModelUnavailable, ErrVisionModelUnavailable, ErrStateConflict,
	ErrCategoryNotFound, ErrCategoryNameExists, ErrCategoryNotEmpty, ErrCategoryTooDeep, ErrCategoryCycle, ErrNotRetryable, ErrNotReparsable, ErrStoredFileMissing,
	ErrFileNameInvalid, ErrFileTypeUnsupported, ErrFileTooLarge, ErrFileEmpty, ErrFileInvalidPDF, ErrFileEncodingUnsupported,
	ErrTooManyFiles, ErrSearchUnavailable,
}

// PublicErrors 返回允许跨 adapter / transport 边界传播的稳定业务错误。
func PublicErrors() []error { return append([]error(nil), publicErrors...) }

type Page struct {
	After int64
	// Limit 已包含探测下一页所需的额外一条，由调用方决定。
	Limit int32
}

type PageData[T any] struct {
	Items []T
	Total int64
}

type BaseFilter struct {
	Status  string
	Keyword string
}

type BaseInfo struct {
	Name        string
	Description string
}

// 向量相关度阈值：检索时余弦距离超过它的向量候选被过滤，关键词命中不受影响。余弦距离的取值范围是 0～2。
const (
	DefaultMaxVectorDistance = 0.5
	MaxVectorDistanceLimit   = 2
)

// RetrievalConfig 是只影响检索、不触发重新处理的配置。
type RetrievalConfig struct {
	RerankModelID     *int64
	MaxVectorDistance float64
}

// ParsingConfig 是解析 PDF 的配置。VisionModelID 为空时扫描页和乱码页不转写；修改后只影响之后的解析，
// 不自动重新解析已有文件。
type ParsingConfig struct {
	VisionModelID *int64
}

type KnowledgeBase struct {
	ID                  int64      `json:"id,string"`
	Status              string     `json:"status"`
	Name                string     `json:"name"`
	Description         string     `json:"description"`
	EmbeddingModelID    int64      `json:"embeddingModelId,string"`
	EmbeddingModelCode  string     `json:"embeddingModelCode"`
	EmbeddingModelName  string     `json:"embeddingModelName"`
	RerankModelID       *int64     `json:"rerankModelId,string"`
	RerankModelCode     *string    `json:"rerankModelCode"`
	RerankModelName     *string    `json:"rerankModelName"`
	MaxVectorDistance   float64    `json:"maxVectorDistance"`
	VisionModelID       *int64     `json:"visionModelId,string"`
	VisionModelCode     *string    `json:"visionModelCode"`
	VisionModelName     *string    `json:"visionModelName"`
	EmbeddingDimensions int        `json:"embeddingDimensions"`
	EmbeddingVersion    int        `json:"embeddingVersion"`
	ChunkTargetTokens   int        `json:"chunkTargetTokens"`
	ChunkMaxTokens      int        `json:"chunkMaxTokens"`
	ChunkOverlapTokens  int        `json:"chunkOverlapTokens"`
	ChunkConfigVersion  int        `json:"chunkConfigVersion"`
	ReindexStartedAt    *time.Time `json:"reindexStartedAt"`
	ArticleCount        int64      `json:"articleCount"`
	FileCount           int64      `json:"fileCount"`
	ChunkCount          int64      `json:"chunkCount"`
	// PendingCount 是待处理和处理中的文章与文件数；重新处理进度 = 1 - PendingCount / (ArticleCount + FileCount)。
	PendingCount int64     `json:"pendingCount"`
	FailedCount  int64     `json:"failedCount"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
	// AuthorizedGroups 是授权了该知识库的分组，只读展示；授权在用户分组上配置。没有授权时为空数组。
	AuthorizedGroups []AuthorizedGroup `json:"authorizedGroups"`
}

// AuthorizedGroup 是授权了知识库的分组摘要；停用分组（status=DISABLED）的授权暂不生效。
type AuthorizedGroup struct {
	ID     int64  `json:"id,string"`
	Name   string `json:"name"`
	Status string `json:"status" enums:"ACTIVE,DISABLED"`
}

func (b KnowledgeBase) record() KnowledgeBaseRecord {
	return KnowledgeBaseRecord{
		ID: b.ID, Status: b.Status, Name: b.Name, Description: b.Description,
		EmbeddingModelID: b.EmbeddingModelID, EmbeddingDimensions: b.EmbeddingDimensions, EmbeddingVersion: b.EmbeddingVersion,
		RerankModelID: b.RerankModelID, MaxVectorDistance: b.MaxVectorDistance,
		ChunkTargetTokens: b.ChunkTargetTokens, ChunkMaxTokens: b.ChunkMaxTokens, ChunkOverlapTokens: b.ChunkOverlapTokens,
		ChunkConfigVersion: b.ChunkConfigVersion,
	}
}

// VectorConfig 是会触发重新处理的配置：向量模型、维度与切块参数。
type VectorConfig struct {
	EmbeddingModelID    int64
	EmbeddingDimensions int
	ChunkTargetTokens   int
	ChunkMaxTokens      int
	ChunkOverlapTokens  int
}

type KnowledgeBaseInput struct {
	Name        string
	Description string
	RetrievalConfig
	ParsingConfig
	VectorConfig
}

// ReindexEstimate 是修改配置前展示给管理员的影响范围。
type ReindexEstimate struct {
	EmbeddingChanged bool  `json:"embeddingChanged"`
	ChunkingChanged  bool  `json:"chunkingChanged"`
	ArticleCount     int64 `json:"articleCount"`
	FileCount        int64 `json:"fileCount"`
	// ChunkCount 是将被删除的现有切块数；EstimatedTokens 按现有切块的 Token 总数估算。
	ChunkCount      int64 `json:"chunkCount"`
	EstimatedTokens int64 `json:"estimatedTokens"`
}

// EmbeddingModel 是创建或修改知识库时校验所需的向量模型规格。
type EmbeddingModel struct {
	ID                       int64
	Status                   string
	Type                     string
	EmbeddingDimensions      *int32
	SupportsCustomDimensions bool
	MaxInputTokens           *int32
	MappingCount             int64
}

type RerankModel struct {
	ID           int64
	Status       string
	Type         string
	MappingCount int64
}

type VisionModel struct {
	ID            int64
	Status        string
	Type          string
	SupportsImage bool
	MappingCount  int64
}

// KnowledgeBaseRecord 是写入用例需要的知识库当前配置（加锁读取）。
type KnowledgeBaseRecord struct {
	ID                  int64
	Status              string
	Name                string
	Description         string
	EmbeddingModelID    int64
	RerankModelID       *int64
	MaxVectorDistance   float64
	VisionModelID       *int64
	EmbeddingDimensions int
	EmbeddingVersion    int
	ChunkTargetTokens   int
	ChunkMaxTokens      int
	ChunkOverlapTokens  int
	ChunkConfigVersion  int
}

type Audit struct {
	Event         operation.Type
	Target        string
	ID            int64
	Name          string
	Before, After any
}

// 操作日志的目标类型。
const (
	TargetKnowledgeBase     = "KNOWLEDGE_BASE"
	TargetKnowledgeCategory = "KNOWLEDGE_CATEGORY"
	TargetKnowledgeArticle  = "KNOWLEDGE_ARTICLE"
	TargetKnowledgeFile     = "KNOWLEDGE_FILE"
)

type Reader interface {
	KnowledgeBases(context.Context, Page, BaseFilter) ([]KnowledgeBase, error)
	CountKnowledgeBases(context.Context, BaseFilter) (int64, error)
	KnowledgeBase(context.Context, int64) (KnowledgeBase, error)
	EmbeddingModel(context.Context, int64) (EmbeddingModel, error)
	RerankModel(context.Context, int64) (RerankModel, error)
	VisionModel(context.Context, int64) (VisionModel, error)
	ReindexEstimate(context.Context, int64) (ReindexEstimate, error)
	KnowledgeBaseExists(context.Context, int64) (bool, error)
	Categories(context.Context, int64) ([]Category, error)
	Category(context.Context, int64) (Category, error)
	// CategoryRef 读取分类的物化路径与层级，用于校验引用与按子树过滤；不加锁，不存在时返回 appsec.ErrNotFound。
	CategoryRef(context.Context, int64) (CategoryRecord, error)
	Articles(context.Context, ArticleQuery, Page) ([]Article, error)
	CountArticles(context.Context, ArticleQuery) (int64, error)
	Article(context.Context, int64) (ArticleDetail, error)
	ArticleChunks(context.Context, int64) ([]ChunkView, error)
	File(context.Context, int64) (File, error)
	FileDetail(context.Context, int64) (FileDetail, error)
	Files(context.Context, FileQuery, Page) ([]File, error)
	CountFiles(context.Context, FileQuery) (int64, error)
	FileSource(context.Context, int64) (FileSource, error)
	FileChunks(context.Context, int64) ([]ChunkView, error)
	FilePages(context.Context, int64) ([]FilePageView, error)
	// CategorySubtreeIDs 返回以 path 为前缀的分类（含自身）的 ID。
	CategorySubtreeIDs(ctx context.Context, knowledgeBaseID int64, path string) ([]int64, error)
}

type Writer interface {
	Reader
	LockKnowledgeBase(context.Context, int64) (KnowledgeBaseRecord, error)
	CreateKnowledgeBase(context.Context, KnowledgeBaseRecord, time.Time) error
	UpdateKnowledgeBaseRetrieval(context.Context, int64, RetrievalConfig, time.Time) error
	UpdateKnowledgeBaseVision(context.Context, int64, *int64, time.Time) error
	UpdateKnowledgeBaseInfo(context.Context, int64, string, string, time.Time) error
	SetKnowledgeBaseStatus(context.Context, int64, string, time.Time) error
	// ReconfigureKnowledgeBase 更新配置并把知识库置为重新处理中：删除全部切块，文章与文件全部重新排队。
	ReconfigureKnowledgeBase(context.Context, KnowledgeBaseRecord, time.Time) error
	// DeleteKnowledgeBase 逻辑删除知识库与分类，物理删除文章、文件与切块，返回需要删除的原件路径。
	DeleteKnowledgeBase(context.Context, int64, time.Time) ([]string, error)
	// LockCategory 先锁所属知识库再锁分类，与 worker 保持“知识库 → 分类 / 文章”的加锁顺序。
	LockCategory(context.Context, int64) (CategoryRecord, error)
	// CategorySubtreeDepth 返回以 path 为前缀的子树（含自身）的最大层级。
	CategorySubtreeDepth(ctx context.Context, knowledgeBaseID int64, path string) (int, error)
	CategoryUsage(context.Context, int64) (CategoryUsage, error)
	CreateCategory(context.Context, CategoryRecord, time.Time) error
	// UpdateCategory 写入分类的新状态；路径变化时同步改写子孙分类的路径与层级。
	UpdateCategory(ctx context.Context, before, after CategoryRecord, at time.Time) error
	DeleteCategory(context.Context, int64, time.Time) error
	// LockArticle 先锁所属知识库再锁文章。
	LockArticle(context.Context, int64) (ArticleRecord, error)
	CreateArticle(context.Context, ArticleRecord, string, time.Time) error
	// UpdateArticle 写入标题、分类与排序；content 非空时同时替换正文并重新排队，分类变化时同步切块的分类。
	UpdateArticle(ctx context.Context, before, after ArticleRecord, content *string, at time.Time) error
	RetryArticle(context.Context, int64, time.Time) error
	DeleteArticle(context.Context, int64) error
	// DuplicateFiles 返回同一知识库内 file_hash 相同的已有文件，最多 limit 条，按 ID 升序。
	DuplicateFiles(ctx context.Context, knowledgeBaseID int64, fileHash string, limit int) ([]DuplicateFile, error)
	CreateFile(context.Context, FileRecord, time.Time) error
	// LockFile 先锁所属知识库再锁文件。
	LockFile(context.Context, int64) (FileState, error)
	// UpdateFile 写入标题、分类与排序；分类变化时同步切块的分类。
	UpdateFile(ctx context.Context, before, after FileState, at time.Time) error
	RetryFile(context.Context, int64, time.Time) error
	// ReparseFile 清空 PDF 的正文与解析结果并重新排队；onlyFailedPages 为 true 时保留已转写成功的页面供复用。
	ReparseFile(ctx context.Context, id int64, onlyFailedPages bool, at time.Time) error
	// DeleteFile 物理删除文件记录（切块级联删除），返回原件路径；md/txt 没有原件时为空。
	DeleteFile(context.Context, int64) (*string, error)
	Audit(context.Context, Audit, appsec.RequestMeta) error
}

// Store 以事务回调提供读写会话；写会话与其他管理写入串行执行，并在事务内复核管理员身份。
type Store interface {
	Read(context.Context, admin.Identity, func(Reader) error) error
	Write(context.Context, admin.Identity, func(Writer) error) error
	// LockStorageKey 持有原件路径锁执行 fn，referenced 表示仍有文件记录引用该路径。
	// 清理原件与上传原件并写入记录都须持有这把锁，保证删除最后一个引用与重复上传不会交错。
	LockStorageKey(ctx context.Context, key string, fn func(referenced bool) error) error
	// IndexState 读取知识库当前的向量代次与维度，供后台维护索引；不复核管理员身份。知识库已删除时返回 appsec.ErrNotFound。
	IndexState(ctx context.Context, knowledgeBaseID int64) (IndexState, error)
}

// IndexState 是维护向量索引所需的知识库状态。
type IndexState struct {
	EmbeddingVersion    int
	EmbeddingDimensions int
}

// VectorIndexes 管理按知识库与向量代次创建的 HNSW 索引；必须在事务外执行。
type VectorIndexes interface {
	Ensure(ctx context.Context, knowledgeBaseID int64, version int32, dimensions int) error
	DropExcept(ctx context.Context, knowledgeBaseID int64, keepVersion int32) error
}
