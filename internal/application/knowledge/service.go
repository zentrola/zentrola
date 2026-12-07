package knowledge

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	appsec "github.com/zentrola/zentrola/internal/application/security"
	"github.com/zentrola/zentrola/internal/domain/admin"
	"github.com/zentrola/zentrola/internal/domain/catalog"
	domain "github.com/zentrola/zentrola/internal/domain/knowledge"
	"github.com/zentrola/zentrola/internal/domain/operation"
	"github.com/zentrola/zentrola/internal/domain/shared"
)

type Service struct {
	store   Store
	ids     shared.IDGenerator
	indexes VectorIndexes
	files   FileStore
	logger  *slog.Logger
	now     func() time.Time

	uploadMaxBytes int64
	uploadMaxFiles int

	search   SearchStore
	embedder Embedder
	reranker Reranker
	callers  CallerStore

	// runIndexTask 在后台执行向量索引维护；indexTasks 让 Close 等待进行中的任务，indexMu 让任务串行执行。
	runIndexTask func(func())
	indexTasks   sync.WaitGroup
	indexMu      sync.Mutex
}

type Option func(*Service)

// WithClock 替换业务时间来源，供测试使用。
func WithClock(now func() time.Time) Option { return func(s *Service) { s.now = now } }

func WithLogger(logger *slog.Logger) Option { return func(s *Service) { s.logger = logger } }

// WithFileStore 注入原件存储：上传 PDF 时写入原件，下载时读取，删除知识库或文件后清理原件。
// 未注入时删除操作不清理原件，需要读写原件的用例返回 appsec.ErrUnavailable。
func WithFileStore(files FileStore) Option { return func(s *Service) { s.files = files } }

// WithIndexTaskRunner 替换向量索引维护任务的执行方式，供测试同步执行；默认在后台 goroutine 中执行。
func WithIndexTaskRunner(run func(func())) Option {
	return func(s *Service) {
		if run != nil {
			s.runIndexTask = run
		}
	}
}

func New(store Store, ids shared.IDGenerator, indexes VectorIndexes, options ...Option) *Service {
	service := &Service{
		store: store, ids: ids, indexes: indexes, logger: slog.Default(), now: time.Now,
		uploadMaxBytes: DefaultUploadMaxBytes, uploadMaxFiles: DefaultUploadMaxFiles,
	}

	for _, option := range options {
		if option != nil {
			option(service)
		}
	}
	return service
}

func (s *Service) businessTime() time.Time {
	return s.now().UTC().Truncate(time.Microsecond)
}

func (s *Service) nextID(ctx context.Context) (int64, error) {
	if s.ids == nil {
		return 0, appsec.ErrUnavailable
	}
	id, err := s.ids.NextID(ctx)
	if err != nil {
		return 0, appsec.ErrUnavailable
	}
	return id, nil
}

func validText(s string, max int) bool {
	return utf8.ValidString(s) && s == strings.TrimSpace(s) && s != "" && len(s) <= max && !strings.ContainsRune(s, 0)
}

func validDescription(s string) bool { return s == "" || validText(s, 2000) }

func validStatusFilter(status string) bool {
	return status == "" || status == StatusReady || status == StatusReindexing || status == StatusDisabled
}

// validVectorConfig 校验不依赖数据库的参数范围；与模型相关的约束由 checkEmbeddingModel 校验。
func validVectorConfig(c VectorConfig) bool {
	chunk := domain.ChunkConfig{TargetTokens: c.ChunkTargetTokens, MaxTokens: c.ChunkMaxTokens, OverlapTokens: c.ChunkOverlapTokens}
	return c.EmbeddingModelID > 0 &&
		c.EmbeddingDimensions >= 1 && c.EmbeddingDimensions <= MaxVectorDimensions &&
		c.ChunkTargetTokens >= MinChunkTokens && c.ChunkMaxTokens <= MaxChunkTokens && chunk.Valid()
}

// checkEmbeddingModel 校验模型是已启用、只由一个服务商提供的向量模型，维度与切块上限符合模型规格。
func checkEmbeddingModel(model EmbeddingModel, c VectorConfig) error {
	if model.Type != catalog.ModelTypeEmbedding || model.Status != "ACTIVE" || model.MappingCount != 1 || model.EmbeddingDimensions == nil {
		return ErrEmbeddingModelUnavailable
	}
	defaultDimensions := int(*model.EmbeddingDimensions)
	if c.EmbeddingDimensions > defaultDimensions || (!model.SupportsCustomDimensions && c.EmbeddingDimensions != defaultDimensions) {
		return appsec.ErrInvalidArgument
	}
	if model.MaxInputTokens != nil && c.ChunkMaxTokens > int(*model.MaxInputTokens) {
		return appsec.ErrInvalidArgument
	}
	return nil
}

func checkRerankModel(model RerankModel) error {
	if model.Type != catalog.ModelTypeRerank || model.Status != "ACTIVE" || model.MappingCount == 0 {
		return ErrRerankModelUnavailable
	}
	return nil
}

func checkVisionModel(model VisionModel) error {
	if model.Type != catalog.ModelTypeChat || !model.SupportsImage || model.Status != "ACTIVE" || model.MappingCount == 0 {
		return ErrVisionModelUnavailable
	}
	return nil
}

func validParsingConfig(c ParsingConfig) bool { return c.VisionModelID == nil || *c.VisionModelID > 0 }

func sameOptionalModel(a, b *int64) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

func validRetrievalConfig(c RetrievalConfig) bool {
	// 取反比较让 NaN 也被拒绝。
	return (c.RerankModelID == nil || *c.RerankModelID > 0) &&
		c.MaxVectorDistance > 0 && !(c.MaxVectorDistance > MaxVectorDistanceLimit)
}

func (s *Service) KnowledgeBases(ctx context.Context, actor admin.Identity, page Page, filter BaseFilter) (PageData[KnowledgeBase], error) {
	filter.Keyword = strings.TrimSpace(filter.Keyword)
	if page.After < 0 || page.Limit < 1 || !validStatusFilter(filter.Status) ||
		(filter.Keyword != "" && !validText(filter.Keyword, 512)) {
		return PageData[KnowledgeBase]{}, appsec.ErrInvalidArgument
	}
	var result PageData[KnowledgeBase]
	err := s.store.Read(ctx, actor, func(r Reader) error {
		var err error
		if result.Items, err = r.KnowledgeBases(ctx, page, filter); err != nil {
			return err
		}
		result.Total, err = r.CountKnowledgeBases(ctx, filter)
		return err
	})
	return result, err
}

func (s *Service) KnowledgeBase(ctx context.Context, actor admin.Identity, id int64) (KnowledgeBase, error) {
	if id <= 0 {
		return KnowledgeBase{}, appsec.ErrInvalidArgument
	}
	var result KnowledgeBase
	err := s.store.Read(ctx, actor, func(r Reader) error {
		var err error
		result, err = r.KnowledgeBase(ctx, id)
		return err
	})
	return result, err
}

func (s *Service) CreateKnowledgeBase(ctx context.Context, actor admin.Identity, input KnowledgeBaseInput, meta appsec.RequestMeta) (KnowledgeBase, error) {
	if !validText(input.Name, 128) || !validDescription(input.Description) || !validVectorConfig(input.VectorConfig) ||
		!validRetrievalConfig(input.RetrievalConfig) || !validParsingConfig(input.ParsingConfig) {
		return KnowledgeBase{}, appsec.ErrInvalidArgument
	}
	id, err := s.nextID(ctx)
	if err != nil {
		return KnowledgeBase{}, err
	}
	record := KnowledgeBaseRecord{
		ID: id, Status: StatusReady, Name: input.Name, Description: input.Description,
		EmbeddingModelID: input.EmbeddingModelID, EmbeddingDimensions: input.EmbeddingDimensions, EmbeddingVersion: 1,
		RerankModelID: input.RerankModelID, MaxVectorDistance: input.MaxVectorDistance, VisionModelID: input.VisionModelID,
		ChunkTargetTokens: input.ChunkTargetTokens, ChunkMaxTokens: input.ChunkMaxTokens,
		ChunkOverlapTokens: input.ChunkOverlapTokens, ChunkConfigVersion: 1,
	}
	var created KnowledgeBase
	err = s.store.Write(ctx, actor, func(w Writer) error {
		model, err := w.EmbeddingModel(ctx, input.EmbeddingModelID)
		if err != nil {
			return err
		}
		if err := checkEmbeddingModel(model, input.VectorConfig); err != nil {
			return err
		}
		if input.RerankModelID != nil {
			rerank, err := w.RerankModel(ctx, *input.RerankModelID)
			if err != nil {
				return err
			}
			if err := checkRerankModel(rerank); err != nil {
				return err
			}
		}
		if input.VisionModelID != nil {
			vision, err := w.VisionModel(ctx, *input.VisionModelID)
			if err != nil {
				return err
			}
			if err := checkVisionModel(vision); err != nil {
				return err
			}
		}
		if err := w.CreateKnowledgeBase(ctx, record, s.businessTime()); err != nil {
			return err
		}
		if created, err = w.KnowledgeBase(ctx, id); err != nil {
			return err
		}
		return w.Audit(ctx, Audit{Event: operation.KnowledgeBaseCreate, Target: TargetKnowledgeBase, ID: id, Name: input.Name, After: created}, meta)
	})
	if err != nil {
		return KnowledgeBase{}, err
	}
	s.scheduleIndexes(ctx, id)
	return created, nil
}

// updateRetrieval 在当前事务中修改重排序模型与向量相关度阈值；只影响检索，不修改向量代次或重新处理文档。
// 配置没有变化时不写入、不记审计。
func (s *Service) updateRetrieval(ctx context.Context, w Writer, current KnowledgeBaseRecord, config RetrievalConfig, meta appsec.RequestMeta) error {
	modelID := config.RerankModelID
	modelChanged := !sameOptionalModel(current.RerankModelID, modelID)
	if !modelChanged && current.MaxVectorDistance == config.MaxVectorDistance {
		return nil
	}
	if modelChanged && modelID != nil {
		model, err := w.RerankModel(ctx, *modelID)
		if err != nil {
			return err
		}
		if err := checkRerankModel(model); err != nil {
			return err
		}
	}
	if err := w.UpdateKnowledgeBaseRetrieval(ctx, current.ID, config, s.businessTime()); err != nil {
		return err
	}
	return w.Audit(ctx, Audit{Event: operation.KnowledgeBaseUpdate, Target: TargetKnowledgeBase, ID: current.ID, Name: current.Name,
		Before: map[string]any{"rerankModelId": current.RerankModelID, "maxVectorDistance": current.MaxVectorDistance},
		After:  map[string]any{"rerankModelId": modelID, "maxVectorDistance": config.MaxVectorDistance}}, meta)
}

// updateParsing 在当前事务中修改视觉模型；只影响之后的解析，不重新解析已有文件。没有变化时不写入、不记审计。
func (s *Service) updateParsing(ctx context.Context, w Writer, current KnowledgeBaseRecord, config ParsingConfig, meta appsec.RequestMeta) error {
	if sameOptionalModel(current.VisionModelID, config.VisionModelID) {
		return nil
	}
	if config.VisionModelID != nil {
		model, err := w.VisionModel(ctx, *config.VisionModelID)
		if err != nil {
			return err
		}
		if err := checkVisionModel(model); err != nil {
			return err
		}
	}
	if err := w.UpdateKnowledgeBaseVision(ctx, current.ID, config.VisionModelID, s.businessTime()); err != nil {
		return err
	}
	return w.Audit(ctx, Audit{Event: operation.KnowledgeBaseUpdate, Target: TargetKnowledgeBase, ID: current.ID, Name: current.Name,
		Before: map[string]any{"visionModelId": current.VisionModelID},
		After:  map[string]any{"visionModelId": config.VisionModelID}}, meta)
}

// Close 等待进行中的向量索引维护任务结束；超过 ctx 期限时返回 ctx 的错误。中断的 CONCURRENTLY 建索引会留下
// 无效索引，下次维护或后台处理任务补建时会删除重建。
func (s *Service) Close(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		s.indexTasks.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// scheduleIndexes 在事务提交后安排后台维护知识库的向量索引，不阻塞管理请求：CONCURRENTLY 建索引要扫描整张切块表，
// 数据量大时需要几分钟。
func (s *Service) scheduleIndexes(ctx context.Context, id int64) {
	if s.indexes == nil {
		return
	}
	taskCtx := context.WithoutCancel(ctx)
	task := func() { s.reconcileIndexes(taskCtx, id) }
	if s.runIndexTask != nil {
		s.runIndexTask(task)
		return
	}
	s.indexTasks.Add(1)
	go func() {
		defer s.indexTasks.Done()
		task()
	}()
}

// reconcileIndexes 按知识库的当前状态对齐向量索引：保留并补建当前代次的索引、删除其他代次；知识库已删除时全部删除。
// 每次都读取最新状态，多个任务的执行顺序与提交顺序不同也不会留下旧代次的索引；任务串行执行，避免并发建同一个索引。
// 读取状态不复核发起操作的管理员：管理员在任务执行前被停用，也不能让索引清理落空。
func (s *Service) reconcileIndexes(ctx context.Context, id int64) {
	s.indexMu.Lock()
	defer s.indexMu.Unlock()
	base, err := s.store.IndexState(ctx, id)
	switch {
	case errors.Is(err, appsec.ErrNotFound):
		s.dropIndexes(ctx, id, 0)
	case err != nil:
		s.logger.WarnContext(ctx, "knowledge vector index maintenance skipped", "knowledge_base_id", id,
			"error_code", "KNOWLEDGE_VECTOR_INDEX_FAILED")
	default:
		s.dropIndexes(ctx, id, base.EmbeddingVersion)
		s.ensureIndex(ctx, id, base.EmbeddingVersion, base.EmbeddingDimensions)
	}
}

// ensureIndex 创建向量索引。失败只记录日志：没有索引时向量检索仍然正确，只是更慢；
// 后台任务处理该知识库时会再次补建。
func (s *Service) ensureIndex(ctx context.Context, id int64, version, dimensions int) {
	if s.indexes == nil {
		return
	}
	indexCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Minute)
	defer cancel()
	if err := s.indexes.Ensure(indexCtx, id, int32(version), dimensions); err != nil {
		s.logger.WarnContext(ctx, "knowledge vector index creation failed; it will be retried by the worker",
			"knowledge_base_id", id, "embedding_version", version, "error_code", "KNOWLEDGE_VECTOR_INDEX_FAILED")
	}
}

func (s *Service) dropIndexes(ctx context.Context, id int64, keepVersion int) {
	if s.indexes == nil {
		return
	}
	indexCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Minute)
	defer cancel()
	if err := s.indexes.DropExcept(indexCtx, id, int32(keepVersion)); err != nil {
		s.logger.WarnContext(ctx, "knowledge vector index cleanup failed",
			"knowledge_base_id", id, "keep_version", keepVersion, "error_code", "KNOWLEDGE_VECTOR_INDEX_CLEANUP_FAILED")
	}
}

// UpdateKnowledgeBase 在同一事务中修改名称、说明和可选的检索、解析设置（retrieval、parsing 为 nil 时不修改），不触发重新处理。
func (s *Service) UpdateKnowledgeBase(ctx context.Context, actor admin.Identity, id int64, info BaseInfo, retrieval *RetrievalConfig, parsing *ParsingConfig, meta appsec.RequestMeta) (KnowledgeBase, error) {
	if id <= 0 || !validText(info.Name, 128) || !validDescription(info.Description) ||
		(retrieval != nil && !validRetrievalConfig(*retrieval)) || (parsing != nil && !validParsingConfig(*parsing)) {
		return KnowledgeBase{}, appsec.ErrInvalidArgument
	}
	var result KnowledgeBase
	err := s.store.Write(ctx, actor, func(w Writer) error {
		current, err := w.LockKnowledgeBase(ctx, id)
		if err != nil {
			return err
		}
		if err := s.updateBaseInfo(ctx, w, current, info, meta); err != nil {
			return err
		}
		current.Name = info.Name
		if retrieval != nil {
			if err := s.updateRetrieval(ctx, w, current, *retrieval, meta); err != nil {
				return err
			}
		}
		if parsing != nil {
			if err := s.updateParsing(ctx, w, current, *parsing, meta); err != nil {
				return err
			}
		}
		result, err = w.KnowledgeBase(ctx, id)
		return err
	})
	return result, err
}

func (s *Service) updateBaseInfo(ctx context.Context, w Writer, current KnowledgeBaseRecord, info BaseInfo, meta appsec.RequestMeta) error {
	if current.Name == info.Name && current.Description == info.Description {
		return nil
	}
	if err := w.UpdateKnowledgeBaseInfo(ctx, current.ID, info.Name, info.Description, s.businessTime()); err != nil {
		return err
	}
	return w.Audit(ctx, Audit{
		Event: operation.KnowledgeBaseUpdate, Target: TargetKnowledgeBase, ID: current.ID, Name: info.Name,
		Before: map[string]string{"name": current.Name, "description": current.Description},
		After:  map[string]string{"name": info.Name, "description": info.Description},
	}, meta)
}

// changes 判断新配置会让哪些代次递增：换模型或维度只需重新向量化；改切块参数还要重新切块。
func changes(current KnowledgeBaseRecord, next VectorConfig) (embedding, chunking bool) {
	chunking = current.ChunkTargetTokens != next.ChunkTargetTokens || current.ChunkMaxTokens != next.ChunkMaxTokens ||
		current.ChunkOverlapTokens != next.ChunkOverlapTokens
	embedding = chunking || current.EmbeddingModelID != next.EmbeddingModelID || current.EmbeddingDimensions != next.EmbeddingDimensions
	return embedding, chunking
}

// EstimateReindex 按新配置预估重新处理的影响，不做任何修改。
func (s *Service) EstimateReindex(ctx context.Context, actor admin.Identity, id int64, config VectorConfig) (ReindexEstimate, error) {
	if id <= 0 || !validVectorConfig(config) {
		return ReindexEstimate{}, appsec.ErrInvalidArgument
	}
	var result ReindexEstimate
	err := s.store.Read(ctx, actor, func(r Reader) error {
		current, err := r.KnowledgeBase(ctx, id)
		if err != nil {
			return err
		}
		model, err := r.EmbeddingModel(ctx, config.EmbeddingModelID)
		if err != nil {
			return err
		}
		if err := checkEmbeddingModel(model, config); err != nil {
			return err
		}
		if result, err = r.ReindexEstimate(ctx, id); err != nil {
			return err
		}
		result.EmbeddingChanged, result.ChunkingChanged = changes(current.record(), config)
		return nil
	})
	return result, err
}

// Reconfigure 修改向量模型、维度或切块参数并开始重新处理（D4）：同一事务删除全部切块，
// 文章和文件全部重新排队，库里任何时刻只有一代切块。配置没有变化时不做任何事。
// 事务提交后删除旧代次索引并创建新索引。
func (s *Service) Reconfigure(ctx context.Context, actor admin.Identity, id int64, config VectorConfig, meta appsec.RequestMeta) (KnowledgeBase, error) {
	return s.ReconfigureWithInfo(ctx, actor, id, config, nil, nil, nil, meta)
}

// ReconfigureWithInfo 在确认重新处理时，可在同一事务中保存名称、说明、检索与解析设置；info、retrieval、parsing 为 nil 时不修改。
func (s *Service) ReconfigureWithInfo(ctx context.Context, actor admin.Identity, id int64, config VectorConfig, info *BaseInfo, retrieval *RetrievalConfig, parsing *ParsingConfig, meta appsec.RequestMeta) (KnowledgeBase, error) {
	if id <= 0 || !validVectorConfig(config) || (info != nil && (!validText(info.Name, 128) || !validDescription(info.Description))) ||
		(retrieval != nil && !validRetrievalConfig(*retrieval)) || (parsing != nil && !validParsingConfig(*parsing)) {
		return KnowledgeBase{}, appsec.ErrInvalidArgument
	}
	var result KnowledgeBase
	var next KnowledgeBaseRecord
	changed := false
	err := s.store.Write(ctx, actor, func(w Writer) error {
		current, err := w.LockKnowledgeBase(ctx, id)
		if err != nil {
			return err
		}
		if current.Status == StatusDisabled {
			return ErrStateConflict
		}
		// 名称、说明与检索设置先保存；它们不影响是否需要重新处理。
		saveSettings := func(record KnowledgeBaseRecord) error {
			if info != nil {
				if err := s.updateBaseInfo(ctx, w, record, *info, meta); err != nil {
					return err
				}
				record.Name = info.Name
			}
			if retrieval != nil {
				if err := s.updateRetrieval(ctx, w, record, *retrieval, meta); err != nil {
					return err
				}
			}
			if parsing != nil {
				return s.updateParsing(ctx, w, record, *parsing, meta)
			}
			return nil
		}
		embedding, chunking := changes(current, config)
		if !embedding {
			if err := saveSettings(current); err != nil {
				return err
			}
			result, err = w.KnowledgeBase(ctx, id)
			return err
		}
		model, err := w.EmbeddingModel(ctx, config.EmbeddingModelID)
		if err != nil {
			return err
		}
		if err := checkEmbeddingModel(model, config); err != nil {
			return err
		}
		next = current
		next.Status = StatusReindexing
		next.EmbeddingModelID, next.EmbeddingDimensions = config.EmbeddingModelID, config.EmbeddingDimensions
		next.ChunkTargetTokens, next.ChunkMaxTokens, next.ChunkOverlapTokens = config.ChunkTargetTokens, config.ChunkMaxTokens, config.ChunkOverlapTokens
		next.EmbeddingVersion++
		if chunking {
			next.ChunkConfigVersion++
		}
		if err := w.ReconfigureKnowledgeBase(ctx, next, s.businessTime()); err != nil {
			return err
		}
		if err := saveSettings(current); err != nil {
			return err
		}
		if info != nil {
			next.Name, next.Description = info.Name, info.Description
		}
		if result, err = w.KnowledgeBase(ctx, id); err != nil {
			return err
		}
		changed = true
		return w.Audit(ctx, Audit{
			Event: operation.KnowledgeBaseReconfigure, Target: TargetKnowledgeBase, ID: id, Name: next.Name,
			Before: auditVectorConfig(current), After: auditVectorConfig(next),
		}, meta)
	})
	if err != nil || !changed {
		return result, err
	}
	s.scheduleIndexes(ctx, id)
	return result, nil
}

func auditVectorConfig(r KnowledgeBaseRecord) map[string]any {
	return map[string]any{
		"embeddingModelId": idString(r.EmbeddingModelID), "embeddingDimensions": r.EmbeddingDimensions,
		"embeddingVersion": r.EmbeddingVersion, "chunkTargetTokens": r.ChunkTargetTokens,
		"chunkMaxTokens": r.ChunkMaxTokens, "chunkOverlapTokens": r.ChunkOverlapTokens,
		"chunkConfigVersion": r.ChunkConfigVersion,
	}
}

// SetKnowledgeBaseStatus 启用或停用知识库。重新处理中不能停用；停用期间 worker 跳过该库、不可检索。
func (s *Service) SetKnowledgeBaseStatus(ctx context.Context, actor admin.Identity, id int64, enabled bool, meta appsec.RequestMeta) (KnowledgeBase, error) {
	if id <= 0 {
		return KnowledgeBase{}, appsec.ErrInvalidArgument
	}
	target := StatusDisabled
	if enabled {
		target = StatusReady
	}
	var result KnowledgeBase
	err := s.store.Write(ctx, actor, func(w Writer) error {
		current, err := w.LockKnowledgeBase(ctx, id)
		if err != nil {
			return err
		}
		if current.Status == target || (enabled && current.Status == StatusReindexing) {
			result, err = w.KnowledgeBase(ctx, id)
			return err
		}
		if current.Status == StatusReindexing {
			return ErrStateConflict
		}
		if err := w.SetKnowledgeBaseStatus(ctx, id, target, s.businessTime()); err != nil {
			return err
		}
		if result, err = w.KnowledgeBase(ctx, id); err != nil {
			return err
		}
		return w.Audit(ctx, Audit{
			Event: operation.KnowledgeBaseStatusChange, Target: TargetKnowledgeBase, ID: id, Name: current.Name,
			Before: map[string]string{"status": current.Status}, After: map[string]string{"status": target},
		}, meta)
	})
	return result, err
}

// DeleteKnowledgeBase 删除知识库：同一事务逻辑删除知识库与分类、物理删除文章、文件与切块；
// 提交后删除向量索引与原件。原件删除失败只记录日志，不影响结果。
func (s *Service) DeleteKnowledgeBase(ctx context.Context, actor admin.Identity, id int64, meta appsec.RequestMeta) error {
	if id <= 0 {
		return appsec.ErrInvalidArgument
	}
	var storageKeys []string
	err := s.store.Write(ctx, actor, func(w Writer) error {
		current, err := w.LockKnowledgeBase(ctx, id)
		if err != nil {
			return err
		}
		if storageKeys, err = w.DeleteKnowledgeBase(ctx, id, s.businessTime()); err != nil {
			return err
		}
		return w.Audit(ctx, Audit{
			Event: operation.KnowledgeBaseDelete, Target: TargetKnowledgeBase, ID: id, Name: current.Name,
			Before: map[string]string{"name": current.Name}, After: map[string]bool{"deleted": true},
		}, meta)
	})
	if err != nil {
		return err
	}
	s.scheduleIndexes(ctx, id)
	s.removeFiles(ctx, storageKeys)
	return nil
}

// removeFiles 在事务提交后清理原件：同一路径只处理一次，在路径锁内复核没有记录再引用时才删除，
// 失败只记录日志，留下的孤儿文件由后续清理命令处理。
func (s *Service) removeFiles(ctx context.Context, keys []string) {
	if s.files == nil {
		return
	}
	seen := make(map[string]struct{}, len(keys))
	for _, key := range keys {
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		removeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		err := s.store.LockStorageKey(removeCtx, key, func(referenced bool) error {
			if referenced {
				return nil
			}
			return s.files.Delete(removeCtx, key)
		})
		cancel()
		if err != nil {
			s.logger.WarnContext(ctx, "knowledge file removal failed", "storage_key", key, "error_code", "KNOWLEDGE_FILE_DELETE_FAILED")
		}
	}
}

func idString(id int64) string { return strconv.FormatInt(id, 10) }
