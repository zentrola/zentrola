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
	// ErrStateConflict 表示知识库当前状态不允许该操作，例如重新处理中停用、停用状态下修改配置。
	ErrStateConflict = errors.New("knowledge base state conflict")
)

var publicErrors = []error{ErrConflict, ErrNameExists, ErrEmbeddingModelUnavailable, ErrStateConflict}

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

type KnowledgeBase struct {
	ID                  int64      `json:"id,string"`
	Status              string     `json:"status"`
	Name                string     `json:"name"`
	Description         string     `json:"description"`
	EmbeddingModelID    int64      `json:"embeddingModelId,string"`
	EmbeddingModelCode  string     `json:"embeddingModelCode"`
	EmbeddingModelName  string     `json:"embeddingModelName"`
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
}

func (b KnowledgeBase) record() KnowledgeBaseRecord {
	return KnowledgeBaseRecord{
		ID: b.ID, Status: b.Status, Name: b.Name, Description: b.Description,
		EmbeddingModelID: b.EmbeddingModelID, EmbeddingDimensions: b.EmbeddingDimensions, EmbeddingVersion: b.EmbeddingVersion,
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

// KnowledgeBaseRecord 是写入用例需要的知识库当前配置（加锁读取）。
type KnowledgeBaseRecord struct {
	ID                  int64
	Status              string
	Name                string
	Description         string
	EmbeddingModelID    int64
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
	KnowledgeBases(context.Context, Page, string) ([]KnowledgeBase, error)
	CountKnowledgeBases(context.Context, string) (int64, error)
	KnowledgeBase(context.Context, int64) (KnowledgeBase, error)
	EmbeddingModel(context.Context, int64) (EmbeddingModel, error)
	ReindexEstimate(context.Context, int64) (ReindexEstimate, error)
}

type Writer interface {
	Reader
	LockKnowledgeBase(context.Context, int64) (KnowledgeBaseRecord, error)
	CreateKnowledgeBase(context.Context, KnowledgeBaseRecord, time.Time) error
	UpdateKnowledgeBaseInfo(context.Context, int64, string, string, time.Time) error
	SetKnowledgeBaseStatus(context.Context, int64, string, time.Time) error
	// ReconfigureKnowledgeBase 更新配置并把知识库置为重新处理中：删除全部切块，文章与文件全部重新排队。
	ReconfigureKnowledgeBase(context.Context, KnowledgeBaseRecord, time.Time) error
	// DeleteKnowledgeBase 逻辑删除知识库与分类，物理删除文章、文件与切块，返回需要删除的原件路径。
	DeleteKnowledgeBase(context.Context, int64, time.Time) ([]string, error)
	Audit(context.Context, Audit, appsec.RequestMeta) error
}

// Store 以事务回调提供读写会话；写会话与其他管理写入串行执行，并在事务内复核管理员身份。
type Store interface {
	Read(context.Context, admin.Identity, func(Reader) error) error
	Write(context.Context, admin.Identity, func(Writer) error) error
}

// VectorIndexes 管理按知识库与向量代次创建的 HNSW 索引；必须在事务外执行。
type VectorIndexes interface {
	Ensure(ctx context.Context, knowledgeBaseID int64, version int32, dimensions int) error
	DropExcept(ctx context.Context, knowledgeBaseID int64, keepVersion int32) error
}
