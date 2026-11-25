package knowledge

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	appsec "github.com/zentrola/zentrola/internal/application/security"
	domain "github.com/zentrola/zentrola/internal/domain/knowledge"
)

// 处理队列里的来源类型。
const (
	SourceArticle = "ARTICLE"
	SourceFile    = "FILE"
)

const (
	// MaxProcessAttempts 是一轮处理的最多尝试次数（领取即计一次），用完后标记为 FAILED。
	MaxProcessAttempts = 5
	// MaxEmbedBatch 是单次向量化的最多切块数，不超过网关内部向量化的上限。
	MaxEmbedBatch = 32
)

// retryBackoff 是第 1～4 次失败后的等待时间；始终重试同一服务商（向量模型只绑定一个服务商）。
var retryBackoff = []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour}

// 写入 last_error 的说明，面向管理员展示。
const (
	staleLockMessage      = "处理多次超时，已停止重试"
	unparsedPDFMessage    = "PDF 尚未解析出文字"
	invalidConfigMessage  = "知识库切块参数无效"
	unavailableMessage    = "处理失败，稍后重试"
	maxLastErrorRuneCount = 500
)

// WorkItem 是领取到的一篇文章或一个文件。Content 为 nil 表示 PDF 尚未解析。
type WorkItem struct {
	Source          string
	ID              int64
	KnowledgeBaseID int64
	CategoryID      *int64
	FileType        string
	Content         *string
	ContentHash     *string
	// Attempt 是包括本次在内的尝试次数。
	Attempt int
}

// ProcessingConfig 是处理时读取的知识库当前配置。
type ProcessingConfig struct {
	KnowledgeBaseID    int64
	EmbeddingModelID   int64
	Dimensions         int
	EmbeddingVersion   int
	Chunk              domain.ChunkConfig
	ChunkConfigVersion int
}

// ProcessedChunk 是切好并向量化的一块。
type ProcessedChunk struct {
	domain.Chunk
	Embedding []float32
}

// ItemOutcome 是一项的处理结果，由存储在一个事务内替换切块并把来源标记为 READY。
type ItemOutcome struct {
	Item   WorkItem
	Config ProcessingConfig
	Chunks []ProcessedChunk
}

// ProcessingStore 是后台处理任务需要的存储能力。
type ProcessingStore interface {
	// FailStale 把锁已过期且尝试次数用完的文章与文件标记为 FAILED。
	FailStale(ctx context.Context, now time.Time, maxAttempts int, message string) error
	// Claim 用 SKIP LOCKED 领取到期的待处理项与锁已过期的处理中项，文章与文件各占一半、一边不够时由另一边补足；
	// 跳过停用和已删除的知识库；includeUnparsed 为 false 时不领取尚未解析的 PDF。
	Claim(ctx context.Context, owner string, limit int, includeUnparsed bool, now, lockedUntil time.Time) ([]WorkItem, error)
	ProcessingConfig(ctx context.Context, knowledgeBaseID int64) (ProcessingConfig, error)
	// ReusableEmbeddings 返回同库同代次中已有的向量，按切块内容哈希索引。
	ReusableEmbeddings(ctx context.Context, knowledgeBaseID int64, embeddingVersion int, hashes []string) (map[string][]float32, error)
	// Complete 在一个事务内共享锁定知识库后写回结果：知识库代次变化、来源已不由 owner 持有或正文已变化时
	// 丢弃结果并返回 false，否则替换该来源的全部切块并标记为 READY。
	Complete(ctx context.Context, owner string, outcome ItemOutcome, now time.Time) (bool, error)
	// RetryLater 把仍由 owner 持有的项改为 status（PENDING 或 FAILED），PENDING 时在 nextAttemptAt 之后重试。
	RetryLater(ctx context.Context, owner string, item WorkItem, status string, nextAttemptAt time.Time, message string) error
	// Release 在进程退出时归还未完成的项，并退回本次领取计入的尝试次数。
	Release(ctx context.Context, owner string, item WorkItem, now time.Time) error
	// FinishReindexing 把已经没有待处理项的 REINDEXING 知识库改为 READY，返回改动的数量。
	FinishReindexing(ctx context.Context) (int, error)
}

// EmbedInput 是一次内部向量化请求，用量记在知识库名下。
type EmbedInput struct {
	KnowledgeBaseID int64
	ModelID         int64
	Dimensions      int
	Inputs          []string
}

// Embedder 调用向量模型，返回与 Inputs 一一对应、维度等于 Dimensions 的向量。
type Embedder interface {
	Embed(ctx context.Context, input EmbedInput) ([][]float32, error)
}

// EmbedError 是向量化失败的原因；Message 可以展示给管理员，不含凭据或上游原文。
type EmbedError struct {
	Message string
	Err     error
}

func (e *EmbedError) Error() string { return e.Message }
func (e *EmbedError) Unwrap() error { return e.Err }

// ProcessorOptions 是后台处理任务的运行参数。
type ProcessorOptions struct {
	// Owner 是写入 locked_by 的实例标识，多实例之间必须不同。
	Owner        string
	Interval     time.Duration
	Batch        int
	LockTTL      time.Duration
	EmbedTimeout time.Duration
}

// Processor 轮询处理队列：领取文章与文件 → 切块 → 复用或调用向量化 → 一个事务内写回，
// 并在知识库没有待处理项时结束重新处理。多实例靠 SKIP LOCKED 与处理锁分工，不需要额外的分布式锁。
type Processor struct {
	store    ProcessingStore
	embedder Embedder
	indexes  VectorIndexes
	logger   *slog.Logger
	options  ProcessorOptions
	now      func() time.Time

	// ensured 记录本进程已确认存在的向量索引（知识库 ID → 代次），避免每项都检查；
	// indexMu 让并发处理的多项不会同时对同一索引执行 CREATE INDEX CONCURRENTLY。
	ensured   sync.Map
	indexMu   sync.Mutex
	cancel    context.CancelFunc
	done      chan struct{}
	closeOnce sync.Once
}

// ProcessorOption 调整 Processor 的可替换依赖，供测试使用。
type ProcessorOption func(*Processor)

// WithProcessorClock 替换处理任务的时间来源。
func WithProcessorClock(now func() time.Time) ProcessorOption {
	return func(p *Processor) { p.now = now }
}

func NewProcessor(store ProcessingStore, embedder Embedder, indexes VectorIndexes, logger *slog.Logger, options ProcessorOptions, opts ...ProcessorOption) (*Processor, error) {
	if store == nil || embedder == nil || options.Owner == "" || len(options.Owner) > 128 || options.Interval <= 0 ||
		options.Batch < 1 || options.LockTTL <= 0 || options.EmbedTimeout <= 0 {
		return nil, errors.New("invalid knowledge processor options")
	}
	if logger == nil {
		logger = slog.Default()
	}
	processor := &Processor{store: store, embedder: embedder, indexes: indexes, logger: logger, options: options, now: time.Now}
	for _, opt := range opts {
		if opt != nil {
			opt(processor)
		}
	}
	return processor, nil
}

// Start 在后台按间隔轮询，启动后立即执行一轮；只能调用一次。
func (p *Processor) Start() {
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel, p.done = cancel, make(chan struct{})
	go func() {
		defer close(p.done)
		p.RunOnce(ctx)
		ticker := time.NewTicker(p.options.Interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				p.RunOnce(ctx)
			}
		}
	}()
}

// Close 停止轮询并等待正在处理的项归还或写完；超过 ctx 期限时返回 ctx 的错误。
func (p *Processor) Close(ctx context.Context) error {
	if p.cancel == nil {
		return nil
	}
	p.closeOnce.Do(p.cancel)
	select {
	case <-p.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (p *Processor) businessTime() time.Time { return p.now().UTC().Truncate(time.Microsecond) }

// RunOnce 执行一轮：清理多次超时的项、领取并发处理、判定重新处理是否完成。返回本轮领取的项数。
func (p *Processor) RunOnce(ctx context.Context) int {
	now := p.businessTime()
	if err := p.store.FailStale(ctx, now, MaxProcessAttempts, staleLockMessage); err != nil && ctx.Err() == nil {
		p.logger.WarnContext(ctx, "knowledge stale item cleanup failed", "error_code", "KNOWLEDGE_PROCESS_STALE_FAILED")
	}
	items, err := p.store.Claim(ctx, p.options.Owner, p.options.Batch, false, now, now.Add(p.options.LockTTL))
	if err != nil {
		if ctx.Err() == nil {
			p.logger.WarnContext(ctx, "knowledge item claim failed", "error_code", "KNOWLEDGE_PROCESS_CLAIM_FAILED")
		}
		return 0
	}
	var wg sync.WaitGroup
	for _, item := range items {
		wg.Add(1)
		go func(item WorkItem) {
			defer wg.Done()
			p.handle(ctx, item)
		}(item)
	}
	wg.Wait()
	if ctx.Err() != nil {
		return len(items)
	}
	if finished, err := p.store.FinishReindexing(ctx); err != nil {
		p.logger.WarnContext(ctx, "knowledge reindex completion check failed", "error_code", "KNOWLEDGE_REINDEX_CHECK_FAILED")
	} else if finished > 0 {
		p.logger.InfoContext(ctx, "knowledge base reindex completed", "knowledge_bases", finished)
	}
	return len(items)
}

// handle 处理一项并在失败时退避或标记失败；进程退出导致的中断归还该项，不计入尝试次数。
func (p *Processor) handle(ctx context.Context, item WorkItem) {
	err := p.process(ctx, item)
	if err == nil {
		return
	}
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	now := p.businessTime()
	if ctx.Err() != nil {
		if releaseErr := p.store.Release(finishCtx, p.options.Owner, item, now); releaseErr != nil {
			p.logger.WarnContext(ctx, "knowledge item release failed", "source_type", item.Source, "source_id", item.ID,
				"error_code", "KNOWLEDGE_PROCESS_RELEASE_FAILED")
		}
		return
	}
	status, next := ItemFailed, now
	if item.Attempt < MaxProcessAttempts {
		status, next = ItemPending, now.Add(retryBackoff[min(item.Attempt, len(retryBackoff))-1])
	}
	message := failureMessage(err)
	if retryErr := p.store.RetryLater(finishCtx, p.options.Owner, item, status, next, message); retryErr != nil {
		p.logger.WarnContext(ctx, "knowledge item failure could not be recorded", "source_type", item.Source, "source_id", item.ID,
			"error_code", "KNOWLEDGE_PROCESS_RECORD_FAILED")
	}
	p.logger.WarnContext(ctx, "knowledge item processing failed", "source_type", item.Source, "source_id", item.ID,
		"knowledge_base_id", item.KnowledgeBaseID, "attempt", item.Attempt, "status", status, "reason", message,
		"error_code", "KNOWLEDGE_PROCESS_FAILED")
}

var errUnparsedPDF = errors.New("pdf has not been parsed")

func failureMessage(err error) string {
	var embedErr *EmbedError
	switch {
	case errors.As(err, &embedErr):
		return truncateRunes(embedErr.Message, maxLastErrorRuneCount)
	case errors.Is(err, errUnparsedPDF):
		return unparsedPDFMessage
	case errors.Is(err, domain.ErrInvalidChunkConfig):
		return invalidConfigMessage
	default:
		return unavailableMessage
	}
}

func truncateRunes(text string, max int) string {
	runes := []rune(text)
	if len(runes) <= max {
		return text
	}
	return string(runes[:max])
}

func chunkFormat(item WorkItem) domain.Format {
	switch {
	case item.Source == SourceArticle, item.FileType == FileTypeMarkdown:
		return domain.FormatMarkdown
	case item.FileType == FileTypePDF:
		return domain.FormatPDFText
	default:
		return domain.FormatText
	}
}

// process 切块并向量化一项，最后一次性写回。已有相同内容哈希的向量直接复用，同一项内重复的块只向量化一次。
func (p *Processor) process(ctx context.Context, item WorkItem) error {
	if item.Content == nil {
		return errUnparsedPDF
	}
	config, err := p.store.ProcessingConfig(ctx, item.KnowledgeBaseID)
	if err != nil {
		return err
	}
	chunks, err := domain.Split(*item.Content, chunkFormat(item), config.Chunk)
	if err != nil {
		return err
	}
	p.ensureIndex(ctx, config)
	vectors, err := p.embedChunks(ctx, config, chunks)
	if err != nil {
		return err
	}
	outcome := ItemOutcome{Item: item, Config: config, Chunks: make([]ProcessedChunk, len(chunks))}
	for index, chunk := range chunks {
		outcome.Chunks[index] = ProcessedChunk{Chunk: chunk, Embedding: vectors[chunk.ContentHash]}
	}
	applied, err := p.store.Complete(ctx, p.options.Owner, outcome, p.businessTime())
	if err != nil {
		return err
	}
	if !applied {
		// 处理期间被编辑、重新处理或删除：结果作废，由新的一轮按最新内容和配置处理。
		p.logger.InfoContext(ctx, "knowledge item result discarded", "source_type", item.Source, "source_id", item.ID,
			"knowledge_base_id", item.KnowledgeBaseID)
	}
	return nil
}

func (p *Processor) embedChunks(ctx context.Context, config ProcessingConfig, chunks []domain.Chunk) (map[string][]float32, error) {
	texts := make(map[string]string, len(chunks))
	hashes := make([]string, 0, len(chunks))
	for _, chunk := range chunks {
		if _, ok := texts[chunk.ContentHash]; !ok {
			texts[chunk.ContentHash] = domain.EmbeddingText(chunk.HeadingPath, chunk.Content)
			hashes = append(hashes, chunk.ContentHash)
		}
	}
	vectors := map[string][]float32{}
	if len(hashes) == 0 {
		return vectors, nil
	}
	reused, err := p.store.ReusableEmbeddings(ctx, config.KnowledgeBaseID, config.EmbeddingVersion, hashes)
	if err != nil {
		return nil, err
	}
	var missing []string
	for _, hash := range hashes {
		if vector, ok := reused[hash]; ok && len(vector) == config.Dimensions {
			vectors[hash] = vector
		} else {
			missing = append(missing, hash)
		}
	}
	for start := 0; start < len(missing); start += MaxEmbedBatch {
		batch := missing[start:min(start+MaxEmbedBatch, len(missing))]
		inputs := make([]string, len(batch))
		for index, hash := range batch {
			inputs[index] = texts[hash]
		}
		embedCtx, cancel := context.WithTimeout(ctx, p.options.EmbedTimeout)
		result, err := p.embedder.Embed(embedCtx, EmbedInput{
			KnowledgeBaseID: config.KnowledgeBaseID, ModelID: config.EmbeddingModelID, Dimensions: config.Dimensions, Inputs: inputs,
		})
		cancel()
		if err != nil {
			return nil, err
		}
		if len(result) != len(batch) {
			return nil, &EmbedError{Message: "向量模型返回的向量数量不符", Err: appsec.ErrUnavailable}
		}
		for index, hash := range batch {
			if len(result[index]) != config.Dimensions {
				return nil, &EmbedError{Message: "向量模型返回的维度不符", Err: appsec.ErrUnavailable}
			}
			vectors[hash] = result[index]
		}
	}
	return vectors, nil
}

// ensureIndex 补建当前代次的向量索引：创建知识库或重新处理时的建索引失败后，由这里重试。
// 失败只记日志：没有索引时向量检索仍然正确，只是更慢。
func (p *Processor) ensureIndex(ctx context.Context, config ProcessingConfig) {
	if p.indexes == nil {
		return
	}
	if version, ok := p.ensured.Load(config.KnowledgeBaseID); ok && version.(int) == config.EmbeddingVersion {
		return
	}
	p.indexMu.Lock()
	defer p.indexMu.Unlock()
	if version, ok := p.ensured.Load(config.KnowledgeBaseID); ok && version.(int) == config.EmbeddingVersion {
		return
	}
	indexCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	if err := p.indexes.Ensure(indexCtx, config.KnowledgeBaseID, int32(config.EmbeddingVersion), config.Dimensions); err != nil {
		p.logger.WarnContext(ctx, "knowledge vector index creation failed; it will be retried", "knowledge_base_id", config.KnowledgeBaseID,
			"embedding_version", config.EmbeddingVersion, "error_code", "KNOWLEDGE_VECTOR_INDEX_FAILED")
		return
	}
	p.ensured.Store(config.KnowledgeBaseID, config.EmbeddingVersion)
}
