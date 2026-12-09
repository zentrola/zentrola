package knowledge

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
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
	rejectedInputMessage  = "向量模型拒绝了切块内容，可能超过模型的输入长度上限；请调小知识库的切块最大长度，或修改内容后重试"
	maxLastErrorRuneCount = 500
)

// WorkItem 是领取到的一篇文章或一个文件。Content 为 nil 表示 PDF 尚未解析。
type WorkItem struct {
	Source          string
	ID              int64
	KnowledgeBaseID int64
	CategoryID      *int64
	FileType        string
	// StorageKey 是 PDF 原件路径；Content 为 nil 时据此读取原件并解析。
	StorageKey  *string
	Content     *string
	ContentHash *string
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
	// VisionModelID 是转写 PDF 扫描页和乱码页的视觉模型，为空表示不转写。
	VisionModelID *int64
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
	// SaveParsedPDF 写回 PDF 解析出的文字；文件已不由 owner 持有或已有正文时不写入并返回 false。
	SaveParsedPDF(ctx context.Context, owner string, item WorkItem, parsed ParsedPDF, now time.Time) (bool, error)
	// TranscribedPages 返回文件在 parserVersion 下已由视觉模型转写成功的页面，按页码索引，用于断点续做。
	TranscribedPages(ctx context.Context, fileID int64, parserVersion int) (map[int]ParsedPage, error)
	// SaveTranscribedPage 写入或覆盖一页的转写结果；文件已不由 owner 持有或已有正文时不写入并返回 false。
	SaveTranscribedPage(ctx context.Context, owner string, item WorkItem, page ParsedPage, parserVersion int, now time.Time) (bool, error)
	// ExtendLock 把仍由 owner 持有的处理中项的锁续期到 lockedUntil；返回 false 表示该项已不由 owner 持有
	// （被编辑、重新处理、删除，或锁过期后被其他实例接手），应停止处理。
	ExtendLock(ctx context.Context, owner string, item WorkItem, lockedUntil time.Time) (bool, error)
	// Release 在进程退出时归还未完成的项，并退回本次领取计入的尝试次数。
	Release(ctx context.Context, owner string, item WorkItem, now time.Time) error
	// FinishReindexing 把已经没有待处理项的 REINDEXING 知识库改为 READY，返回改动的数量。
	FinishReindexing(ctx context.Context) (int, error)
}

// ParsedPDF 是解析并规范化后的 PDF 正文与每页的判断结果。
type ParsedPDF struct {
	Content       string
	ContentHash   string
	PageCount     int
	ParserVersion int
	Pages         []ParsedPage
	// FailedPageCount 是没能取得文字的页数（需要视觉模型转写但没有转写成功的页面）。
	FailedPageCount int
}

// 每页的处理状态。
const (
	PageStatusDone   = "DONE"
	PageStatusFailed = "FAILED"
)

// ParsedPage 是一页的来源、处理状态、判断指标和规范化后的文字。调用了视觉模型的页面记录模型和 Token。
type ParsedPage struct {
	PageNo       int
	Source       domain.PageSource
	Status       string
	Metrics      domain.PageMetrics
	Content      string
	LastError    *string
	ModelID      *int64
	InputTokens  *int64
	OutputTokens *int64
}

// EmbedInput 是一次内部向量化请求，用量记在知识库名下。
type EmbedInput struct {
	KnowledgeBaseID int64
	ModelID         int64
	Dimensions      int
	Inputs          []string
	// CallerPrincipalID 为 0 时用量记在 SYSTEM 主体名下；成员或应用检索时为调用方，用量记在其名下并做额度准入。
	CallerPrincipalID int64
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

// ErrEmbedInputRejected 表示向量模型拒绝了输入本身（如超过输入长度上限），原样重试不会成功。
// 处理任务遇到时把批次对半拆开重试，单个切块仍被拒绝时直接标记失败。
var ErrEmbedInputRejected = errors.New("embedding input rejected")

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

	// pdf 为空时不处理尚未解析的 PDF（领取时跳过）。
	pdf *pdfParsing
	// vision 为空时不转写扫描页和乱码页，这些页面记为失败。
	vision *pdfVision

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

type pdfParsing struct {
	files     FileStore
	extractor PDFExtractor
	maxPages  int
	timeout   time.Duration
}

// WithPDFParsing 启用 PDF 解析：从原件存储读取尚未解析的 PDF，提取文字后写回正文再切块。
// 每个文件最多 maxPages 页、解析最多 timeout。
func WithPDFParsing(files FileStore, extractor PDFExtractor, maxPages int, timeout time.Duration) ProcessorOption {
	return func(p *Processor) {
		if files != nil && extractor != nil && maxPages > 0 && timeout > 0 {
			p.pdf = &pdfParsing{files: files, extractor: extractor, maxPages: maxPages, timeout: timeout}
		}
	}
}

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

// Start 在后台持续处理，启动后立即领取一次；只能调用一次。最多同时处理 Batch 项：每完成一项就补领，
// 其余时间按间隔轮询，一个耗时很长的项不会挡住后面的内容。
func (p *Processor) Start() {
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel, p.done = cancel, make(chan struct{})
	go func() {
		defer close(p.done)
		var wg sync.WaitGroup
		defer wg.Wait()
		slots := make(chan struct{}, p.options.Batch)
		// wake 在有项处理完时唤醒循环补领；容量为 1，多次完成合并为一次唤醒。
		wake := make(chan struct{}, 1)
		ticker := time.NewTicker(p.options.Interval)
		defer ticker.Stop()
		for {
			p.dispatch(ctx, slots, wake, &wg)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			case <-wake:
			}
		}
	}()
}

// dispatch 清理多次超时的项、判定重新处理是否完成，并按空闲槽位领取新项交给后台处理。
func (p *Processor) dispatch(ctx context.Context, slots chan struct{}, wake chan struct{}, wg *sync.WaitGroup) {
	p.finishReindexing(ctx)
	now := p.businessTime()
	if err := p.store.FailStale(ctx, now, MaxProcessAttempts, staleLockMessage); err != nil && ctx.Err() == nil {
		p.logger.WarnContext(ctx, "knowledge stale item cleanup failed", "error_code", "KNOWLEDGE_PROCESS_STALE_FAILED")
	}
	free := cap(slots) - len(slots)
	if free <= 0 || ctx.Err() != nil {
		return
	}
	items, err := p.store.Claim(ctx, p.options.Owner, free, p.pdf != nil, now, now.Add(p.options.LockTTL))
	if err != nil {
		if ctx.Err() == nil {
			p.logger.WarnContext(ctx, "knowledge item claim failed", "error_code", "KNOWLEDGE_PROCESS_CLAIM_FAILED")
		}
		return
	}
	for _, item := range items {
		slots <- struct{}{}
		wg.Add(1)
		go func(item WorkItem) {
			defer func() {
				<-slots
				wg.Done()
				select {
				case wake <- struct{}{}:
				default:
				}
			}()
			p.handle(ctx, item)
		}(item)
	}
}

func (p *Processor) finishReindexing(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	if finished, err := p.store.FinishReindexing(ctx); err != nil {
		p.logger.WarnContext(ctx, "knowledge reindex completion check failed", "error_code", "KNOWLEDGE_REINDEX_CHECK_FAILED")
	} else if finished > 0 {
		p.logger.InfoContext(ctx, "knowledge base reindex completed", "knowledge_bases", finished)
	}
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

// RunOnce 同步执行一轮：清理多次超时的项、领取并发处理、等全部处理完后判定重新处理是否完成。
// 返回本轮领取的项数。后台运行由 Start 按空闲槽位持续领取，RunOnce 供测试和单次调用使用。
func (p *Processor) RunOnce(ctx context.Context) int {
	now := p.businessTime()
	if err := p.store.FailStale(ctx, now, MaxProcessAttempts, staleLockMessage); err != nil && ctx.Err() == nil {
		p.logger.WarnContext(ctx, "knowledge stale item cleanup failed", "error_code", "KNOWLEDGE_PROCESS_STALE_FAILED")
	}
	items, err := p.store.Claim(ctx, p.options.Owner, p.options.Batch, p.pdf != nil, now, now.Add(p.options.LockTTL))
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
	p.finishReindexing(ctx)
	return len(items)
}

// handle 处理一项并在失败时退避或标记失败；进程退出导致的中断归还该项，不计入尝试次数。
func (p *Processor) handle(ctx context.Context, item WorkItem) {
	itemCtx, stop, lost := p.keepLock(ctx, item)
	err := p.process(itemCtx, item)
	stop()
	if err == nil {
		return
	}
	if lost() && ctx.Err() == nil {
		// 该项已被编辑、重新处理、删除或由其他实例接手，处理结果作废，也不再记录失败。
		p.logger.InfoContext(ctx, "knowledge item lock lost; processing abandoned", "source_type", item.Source, "source_id", item.ID,
			"knowledge_base_id", item.KnowledgeBaseID)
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
	// 与文件本身有关的解析错误重试也不会成功，直接标记失败。
	if item.Attempt < MaxProcessAttempts && !permanentFailure(err) {
		status, next = ItemPending, now.Add(retryBackoff[min(item.Attempt, len(retryBackoff))-1])
	}
	message := failureMessage(err)
	if retryErr := p.store.RetryLater(finishCtx, p.options.Owner, item, status, next, message); retryErr != nil {
		p.logger.WarnContext(ctx, "knowledge item failure could not be recorded", "source_type", item.Source, "source_id", item.ID,
			"error_code", "KNOWLEDGE_PROCESS_RECORD_FAILED")
	}
	fields := []any{"source_type", item.Source, "source_id", item.ID,
		"knowledge_base_id", item.KnowledgeBaseID, "attempt", item.Attempt, "status", status, "reason", message,
		"error_code", "KNOWLEDGE_PROCESS_FAILED"}
	p.logger.WarnContext(ctx, "knowledge item processing failed", append(fields, failureCause(err)...)...)
}

// keepLock 在处理期间每隔锁有效期的三分之一续期一次处理锁，避免大文件处理超过锁有效期后被其他实例重复领取。
// 续期发现该项已不由本实例持有时取消返回的 ctx 以停止处理；lost 报告是否因此取消。续期出错只记日志，
// 锁过期前还会再试。调用方处理完后必须调用 stop 停止续期。
func (p *Processor) keepLock(ctx context.Context, item WorkItem) (context.Context, func(), func() bool) {
	itemCtx, cancel := context.WithCancel(ctx)
	var lost atomic.Bool
	stop := make(chan struct{})
	interval := max(p.options.LockTTL/3, 10*time.Millisecond)
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-itemCtx.Done():
				return
			case <-ticker.C:
			}
			extendCtx, extendCancel := context.WithTimeout(itemCtx, 10*time.Second)
			held, err := p.store.ExtendLock(extendCtx, p.options.Owner, item, p.businessTime().Add(p.options.LockTTL))
			extendCancel()
			switch {
			case err != nil:
				if itemCtx.Err() == nil {
					p.logger.WarnContext(ctx, "knowledge item lock renewal failed", "source_type", item.Source, "source_id", item.ID,
						"error_code", "KNOWLEDGE_PROCESS_LOCK_RENEW_FAILED")
				}
			case !held:
				lost.Store(true)
				cancel()
				return
			}
		}
	}()
	var once sync.Once
	return itemCtx, func() { once.Do(func() { close(stop); cancel() }) }, lost.Load
}

var errUnparsedPDF = errors.New("pdf has not been parsed")

func permanentFailure(err error) bool {
	var limitErr *VisionPageLimitError
	return errors.Is(err, domain.ErrNoTextLayer) || errors.Is(err, ErrPDFEncrypted) || errors.Is(err, ErrPDFInvalid) ||
		errors.Is(err, ErrPDFTooManyPages) || errors.Is(err, ErrEmbedInputRejected) || errors.As(err, &limitErr)
}

func failureMessage(err error) string {
	var embedErr *EmbedError
	var limitErr *VisionPageLimitError
	var visionErr *VisionCallError
	switch {
	case errors.As(err, &limitErr):
		return fmt.Sprintf("需要模型转写的页面有 %d 页，超过上限 %d", limitErr.Pages, limitErr.Limit)
	case errors.As(err, &visionErr) && visionErr.Code != "":
		return truncateRunes(fmt.Sprintf("调用视觉模型失败（%s），稍后重试", visionErr.Code), maxLastErrorRuneCount)
	case errors.Is(err, ErrVisionCallFailed):
		return "调用视觉模型失败，稍后重试"
	case errors.Is(err, errTranscribedEmpty):
		return "未识别到文字"
	case errors.Is(err, errNoTextWithoutVision):
		return "未识别到文字；可在知识库设置里绑定视觉模型后重新解析"
	case errors.Is(err, ErrEmbedInputRejected):
		return rejectedInputMessage
	case errors.As(err, &embedErr):
		return truncateRunes(embedErr.Message, maxLastErrorRuneCount)
	case errors.Is(err, errUnparsedPDF):
		return unparsedPDFMessage
	case errors.Is(err, domain.ErrNoTextLayer):
		return "未识别到文字"
	case errors.Is(err, ErrPDFEncrypted):
		return "PDF 已加密，暂不支持"
	case errors.Is(err, ErrPDFTooManyPages):
		return "PDF 页数超过上限"
	case errors.Is(err, ErrPDFInvalid):
		return "PDF 文件损坏或格式不受支持"
	case errors.Is(err, ErrPDFParseTimeout):
		return "PDF 解析超时"
	case errors.Is(err, ErrStoredFileMissing):
		return "原件不存在，请检查 KNOWLEDGE_FILE_DIR 是否为所有实例共享的目录"
	case errors.Is(err, domain.ErrInvalidChunkConfig):
		return invalidConfigMessage
	default:
		return unavailableMessage
	}
}

// failureCause 给处理失败日志补充底层原因：错误类型，以及视觉模型调用的网关错误码和请求号，
// 用请求号可以在网关与上游的诊断日志里找到具体失败原因。不记录错误原文，避免带出上游返回的内容。
func failureCause(err error) []any {
	var visionErr *VisionCallError
	if errors.As(err, &visionErr) {
		return []any{"cause_type", rootErrorType(visionErr.Err), "cause_code", visionErr.Code, "upstream_request_id", visionErr.RequestID}
	}
	return []any{"cause_type", rootErrorType(err)}
}

// rootErrorType 沿单一包装链找到最底层的错误并返回其类型名。
func rootErrorType(err error) string {
	for {
		next := errors.Unwrap(err)
		if next == nil {
			return fmt.Sprintf("%T", err)
		}
		err = next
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
		parsed, applied, err := p.parsePDF(ctx, item)
		if err != nil || !applied {
			return err
		}
		item.Content, item.ContentHash = &parsed.Content, &parsed.ContentHash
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
		if err := p.embedBatch(ctx, config, batch, texts, vectors); err != nil {
			return nil, err
		}
	}
	return vectors, nil
}

// embedBatch 向量化一批切块并写入 vectors。上游拒绝输入本身时把批次对半拆开分别重试，
// 找出被拒绝的切块；单个切块仍被拒绝时返回 ErrEmbedInputRejected，不再退避重试。
func (p *Processor) embedBatch(ctx context.Context, config ProcessingConfig, batch []string, texts map[string]string, vectors map[string][]float32) error {
	inputs := make([]string, len(batch))
	for index, hash := range batch {
		inputs[index] = texts[hash]
	}
	embedCtx, cancel := context.WithTimeout(ctx, p.options.EmbedTimeout)
	result, err := p.embedder.Embed(embedCtx, EmbedInput{
		KnowledgeBaseID: config.KnowledgeBaseID, ModelID: config.EmbeddingModelID, Dimensions: config.Dimensions, Inputs: inputs,
	})
	cancel()
	if errors.Is(err, ErrEmbedInputRejected) && len(batch) > 1 {
		half := len(batch) / 2
		if err := p.embedBatch(ctx, config, batch[:half], texts, vectors); err != nil {
			return err
		}
		return p.embedBatch(ctx, config, batch[half:], texts, vectors)
	}
	if err != nil {
		return err
	}
	if len(result) != len(batch) {
		return &EmbedError{Message: "向量模型返回的向量数量不符", Err: appsec.ErrUnavailable}
	}
	for index, hash := range batch {
		if len(result[index]) != config.Dimensions {
			return &EmbedError{Message: "向量模型返回的维度不符", Err: appsec.ErrUnavailable}
		}
		vectors[hash] = result[index]
	}
	return nil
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
	// 这一项读到的配置可能已经过期（期间确认了重新处理或删除了知识库）：建之前核对一次，代次不同就不建；
	// 建好之后再核对一次，期间代次变了就按当前状态清理，免得留下没人删除的旧代次索引。
	if !p.indexCurrent(indexCtx, config) {
		return
	}
	if err := p.indexes.Ensure(indexCtx, config.KnowledgeBaseID, int32(config.EmbeddingVersion), config.Dimensions); err != nil {
		p.logger.WarnContext(ctx, "knowledge vector index creation failed; it will be retried", "knowledge_base_id", config.KnowledgeBaseID,
			"embedding_version", config.EmbeddingVersion, "error_code", "KNOWLEDGE_VECTOR_INDEX_FAILED")
		return
	}
	if !p.indexCurrent(indexCtx, config) {
		return
	}
	p.ensured.Store(config.KnowledgeBaseID, config.EmbeddingVersion)
}

// indexCurrent 判断 config 的代次是否仍是知识库的当前代次；不是时删除除当前代次以外的索引（知识库已删除时全部删除）。
// 读取失败时按“仍是当前代次”处理，由后续处理或索引维护再核对。
func (p *Processor) indexCurrent(ctx context.Context, config ProcessingConfig) bool {
	current, err := p.store.ProcessingConfig(ctx, config.KnowledgeBaseID)
	keep := 0
	switch {
	case errors.Is(err, appsec.ErrNotFound):
	case err != nil:
		return true
	case current.EmbeddingVersion == config.EmbeddingVersion:
		return true
	default:
		keep = current.EmbeddingVersion
	}
	if err := p.indexes.DropExcept(ctx, config.KnowledgeBaseID, int32(keep)); err != nil {
		p.logger.WarnContext(ctx, "knowledge vector index cleanup failed", "knowledge_base_id", config.KnowledgeBaseID,
			"keep_version", keep, "error_code", "KNOWLEDGE_VECTOR_INDEX_CLEANUP_FAILED")
	}
	return false
}

func countPages(pages []domain.ParsedPDFPage, source domain.PageSource) int {
	count := 0
	for _, page := range pages {
		if page.Source == source {
			count++
		}
	}
	return count
}

// errNoTextWithoutVision 表示没有可用的文字层，且知识库没有绑定视觉模型。
var errNoTextWithoutVision = fmt.Errorf("%w: no vision model bound", domain.ErrNoTextLayer)

// parsePDF 读取原件，逐页提取文字并判断来源；知识库绑定了视觉模型时逐页转写扫描页和乱码页，
// 最后按页序合并正文，连同每页结果写回。返回 applied=false 表示文件已被其他实例接手或删除，本次作废。
func (p *Processor) parsePDF(ctx context.Context, item WorkItem) (ParsedPDF, bool, error) {
	if p.pdf == nil || item.FileType != FileTypePDF || item.StorageKey == nil {
		return ParsedPDF{}, false, errUnparsedPDF
	}
	modelID, err := p.visionModel(ctx, item)
	if err != nil {
		return ParsedPDF{}, false, err
	}
	reader, err := p.pdf.files.Open(ctx, *item.StorageKey)
	if err != nil {
		return ParsedPDF{}, false, err
	}
	data, err := io.ReadAll(reader)
	_ = reader.Close()
	if err != nil {
		return ParsedPDF{}, false, err
	}
	parseCtx, cancel := context.WithTimeout(ctx, p.pdf.timeout)
	inputs, err := p.pdf.extractor.Extract(parseCtx, data, p.pdf.maxPages)
	cancel()
	if err != nil {
		// 进程退出导致的中断按归还处理，而不是解析超时。
		if ctx.Err() != nil {
			return ParsedPDF{}, false, ctx.Err()
		}
		return ParsedPDF{}, false, err
	}
	_, pages, err := domain.ParsePDFPages(inputs, domain.DefaultRouteThresholds)
	// 绑定了视觉模型时，没有文字层（扫描件）不算失败，转写后正文仍为空才失败。
	if err != nil && !(errors.Is(err, domain.ErrNoTextLayer) && modelID != nil) {
		if errors.Is(err, domain.ErrNoTextLayer) {
			p.logger.InfoContext(ctx, "knowledge pdf has no usable text", "source_id", item.ID, "knowledge_base_id", item.KnowledgeBaseID,
				"pages", len(pages), "vision_pages", countPages(pages, domain.PageVision), "skipped_pages", countPages(pages, domain.PageSkipped))
			if p.vision != nil && countPages(pages, domain.PageVision) > 0 {
				return ParsedPDF{}, false, errNoTextWithoutVision
			}
		}
		return ParsedPDF{}, false, err
	}
	parsed := ParsedPDF{PageCount: len(pages), ParserVersion: domain.PDFParserVersion, Pages: make([]ParsedPage, len(pages))}
	for index, page := range pages {
		parsed.Pages[index] = ParsedPage{PageNo: page.PageNo, Source: page.Source, Status: PageStatusDone, Metrics: page.Metrics, Content: page.Content}
	}
	if modelID == nil {
		markUntranscribed(&parsed)
	} else {
		held, err := p.transcribePages(ctx, item, data, *modelID, &parsed)
		if err != nil {
			return ParsedPDF{}, false, err
		}
		if !held {
			p.logger.InfoContext(ctx, "knowledge pdf transcription abandoned", "source_id", item.ID, "knowledge_base_id", item.KnowledgeBaseID)
			return ParsedPDF{}, false, nil
		}
	}
	content, visible := mergePages(parsed.Pages)
	if !visible {
		return ParsedPDF{}, false, errTranscribedEmpty
	}
	parsed.Content, parsed.ContentHash = content, contentHash(content)
	for _, page := range parsed.Pages {
		if page.Status == PageStatusFailed {
			parsed.FailedPageCount++
		}
	}
	applied, err := p.store.SaveParsedPDF(ctx, p.options.Owner, item, parsed, p.businessTime())
	if err == nil && !applied {
		p.logger.InfoContext(ctx, "knowledge pdf parse result discarded", "source_id", item.ID, "knowledge_base_id", item.KnowledgeBaseID)
	}
	return parsed, applied, err
}
