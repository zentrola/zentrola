package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	kb "github.com/zentrola/zentrola/internal/application/knowledge"
	appsec "github.com/zentrola/zentrola/internal/application/security"
	"github.com/zentrola/zentrola/internal/domain/admin"
	"github.com/zentrola/zentrola/internal/domain/shared"
	"github.com/zentrola/zentrola/internal/infrastructure/idgen"
	"github.com/zentrola/zentrola/internal/infrastructure/postgres/dbgen"
)

// KnowledgeStore 实现知识库管理用例的事务会话。写事务与其他管理写入共用同一把 advisory lock，
// 因而与模型、服务商的修改串行执行；事务内复核管理员仍然在职。
type KnowledgeStore struct {
	pool   *pgxpool.Pool
	audit  *SecurityStore
	logger *slog.Logger
}

func NewKnowledgeStore(pool *pgxpool.Pool, ids shared.IDGenerator, loggers ...*slog.Logger) *KnowledgeStore {
	logger := optionalLogger(loggers)
	return &KnowledgeStore{pool: pool, audit: NewSecurityStore(pool, ids, logger), logger: logger}
}

type knowledgeSession struct {
	q     *dbgen.Queries
	actor admin.Identity
	store *KnowledgeStore
}

func (s *KnowledgeStore) Read(ctx context.Context, actor admin.Identity, fn func(kb.Reader) error) error {
	return s.run(ctx, actor, false, func(session *knowledgeSession) error { return fn(session) })
}

func (s *KnowledgeStore) Write(ctx context.Context, actor admin.Identity, fn func(kb.Writer) error) error {
	return s.run(ctx, actor, true, func(session *knowledgeSession) error { return fn(session) })
}

func (s *KnowledgeStore) run(ctx context.Context, actor admin.Identity, write bool, fn func(*knowledgeSession) error) error {
	opts := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	if write {
		opts = pgx.TxOptions{}
	}
	tx, err := s.pool.BeginTx(ctx, opts)
	if err != nil {
		return s.knowledgeError(ctx, "begin_transaction", err)
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	ctx = idgen.WithQuerier(ctx, tx)
	q := dbgen.New(tx)
	if write {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(829314004)"); err != nil {
			return s.knowledgeError(ctx, "acquire_management_lock", err)
		}
	}
	if err := validateActor(ctx, q, actor); err != nil {
		return s.knowledgeError(ctx, "validate_actor", err)
	}
	if err := fn(&knowledgeSession{q: q, actor: actor, store: s}); err != nil {
		return s.knowledgeError(ctx, "execute_callback", err)
	}
	return s.knowledgeError(ctx, "commit_transaction", tx.Commit(ctx))
}

// knowledgeStorageLockClass 是原件路径锁的 advisory lock 类别；双参数形式与单个 bigint 的锁空间不重叠。
const knowledgeStorageLockClass = 829314010

// LockStorageKey 在短事务内按路径哈希加 advisory lock，复核是否仍有文件记录引用该路径后执行 fn；
// 锁随事务结束释放。不复核管理员身份：它只在已授权的写事务提交后做清理。
func (s *KnowledgeStore) LockStorageKey(ctx context.Context, key string, fn func(referenced bool) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return s.knowledgeError(ctx, "begin_transaction", err)
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1, hashtext($2))", knowledgeStorageLockClass, key); err != nil {
		return s.knowledgeError(ctx, "acquire_storage_key_lock", err)
	}
	referenced, err := dbgen.New(tx).KnowledgeStorageKeyReferenced(ctx, key)
	if err != nil {
		return s.knowledgeError(ctx, "check_storage_key_reference", err)
	}
	if err := fn(referenced); err != nil {
		return err
	}
	return s.knowledgeError(ctx, "commit_transaction", tx.Commit(ctx))
}

// IndexState 只读知识库的向量代次与维度，不开启管理事务、不复核管理员身份，供后台维护索引。
func (s *KnowledgeStore) IndexState(ctx context.Context, knowledgeBaseID int64) (kb.IndexState, error) {
	r, err := dbgen.New(s.pool).KnowledgeProcessingConfig(ctx, knowledgeBaseID)
	if err != nil {
		return kb.IndexState{}, s.knowledgeError(ctx, "load_index_state", err)
	}
	return kb.IndexState{EmbeddingVersion: int(r.EmbeddingVersion), EmbeddingDimensions: int(r.EmbeddingDimensions)}, nil
}

func (s *KnowledgeStore) knowledgeError(ctx context.Context, operation string, err error) error {
	mapped := knowledgeError(err)
	if err != nil && errors.Is(mapped, appsec.ErrUnavailable) && !errors.Is(err, appsec.ErrUnavailable) {
		return diagnosePostgresError(ctx, s.logger, "knowledge", operation, err, mapped)
	}
	return mapped
}

// knowledgeError 把驱动错误翻译为稳定的应用错误；唯一约束按约束名映射为具体业务错误。
func knowledgeError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return appsec.ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch {
		case pgErr.Code == "23505" && pgErr.ConstraintName == "uk_knowledge_base_name":
			return kb.ErrNameExists
		case pgErr.Code == "23505" && pgErr.ConstraintName == "uk_knowledge_category_name":
			return kb.ErrCategoryNameExists
		case pgErr.Code == "23505", pgErr.Code == "40001", pgErr.Code == "40P01":
			return kb.ErrConflict
		case pgErr.Code == "22001", pgErr.Code == "23514":
			return appsec.ErrInvalidArgument
		}
	}
	for _, known := range append([]error{appsec.ErrInvalidArgument, appsec.ErrUnauthenticated, appsec.ErrNotFound, appsec.ErrUnavailable}, kb.PublicErrors()...) {
		if errors.Is(err, known) {
			return known
		}
	}
	return appsec.ErrUnavailable
}

func knowledgeBaseView(id int64, status, name, description string, modelID int64, modelCode, modelName string,
	rerankID *int64, rerankCode, rerankName *string, maxVectorDistance float64,
	dimensions, embeddingVersion, target, max, overlap, chunkVersion int32, reindexStartedAt, createdAt, updatedAt time.Time,
	reindexing bool, articles, files, chunks, pending, failed int64, authorizedGroups string) (kb.KnowledgeBase, error) {
	groups := []kb.AuthorizedGroup{}
	if err := json.Unmarshal([]byte(authorizedGroups), &groups); err != nil {
		return kb.KnowledgeBase{}, err
	}
	view := kb.KnowledgeBase{AuthorizedGroups: groups,
		ID: id, Status: status, Name: name, Description: description,
		EmbeddingModelID: modelID, EmbeddingModelCode: modelCode, EmbeddingModelName: modelName,
		RerankModelID: rerankID, RerankModelCode: rerankCode, RerankModelName: rerankName, MaxVectorDistance: maxVectorDistance,
		EmbeddingDimensions: int(dimensions), EmbeddingVersion: int(embeddingVersion),
		ChunkTargetTokens: int(target), ChunkMaxTokens: int(max), ChunkOverlapTokens: int(overlap),
		ChunkConfigVersion: int(chunkVersion), ArticleCount: articles, FileCount: files, ChunkCount: chunks,
		PendingCount: pending, FailedCount: failed, CreatedAt: createdAt.UTC(), UpdatedAt: updatedAt.UTC(),
	}
	if reindexing {
		started := reindexStartedAt.UTC()
		view.ReindexStartedAt = &started
	}
	return view, nil
}

func (s *knowledgeSession) KnowledgeBases(ctx context.Context, page kb.Page, filter kb.BaseFilter) ([]kb.KnowledgeBase, error) {
	rows, err := s.q.KnowledgeBases(ctx, dbgen.KnowledgeBasesParams{
		Status: filter.Status, NamePattern: likeContainsPattern(filter.Keyword), AfterID: page.After, PageLimit: page.Limit,
	})
	if err != nil {
		return nil, err
	}
	result := make([]kb.KnowledgeBase, 0, len(rows))
	for _, r := range rows {
		view, err := knowledgeBaseView(r.ID, r.Status, r.Name, r.Description, r.EmbeddingModelID, r.EmbeddingModelCode,
			r.EmbeddingModelName, r.RerankModelID, r.RerankModelCode, r.RerankModelName, r.MaxVectorDistance,
			r.EmbeddingDimensions, r.EmbeddingVersion, r.ChunkTargetTokens, r.ChunkMaxTokens,
			r.ChunkOverlapTokens, r.ChunkConfigVersion, r.ReindexStartedAt.Time, r.CreatedAt.Time, r.UpdatedAt.Time,
			r.ReindexStartedAt.Valid, r.ArticleCount, r.FileCount, r.ChunkCount, r.PendingCount, r.FailedCount, r.AuthorizedGroups)
		if err != nil {
			return nil, err
		}
		view.VisionModelID, view.VisionModelCode, view.VisionModelName = r.VisionModelID, r.VisionModelCode, r.VisionModelName
		result = append(result, view)
	}
	return result, nil
}

func (s *knowledgeSession) CountKnowledgeBases(ctx context.Context, filter kb.BaseFilter) (int64, error) {
	return s.q.CountKnowledgeBases(ctx, dbgen.CountKnowledgeBasesParams{
		Status: filter.Status, NamePattern: likeContainsPattern(filter.Keyword),
	})
}

func (s *knowledgeSession) KnowledgeBase(ctx context.Context, id int64) (kb.KnowledgeBase, error) {
	r, err := s.q.KnowledgeBase(ctx, id)
	if err != nil {
		return kb.KnowledgeBase{}, err
	}
	view, err := knowledgeBaseView(r.ID, r.Status, r.Name, r.Description, r.EmbeddingModelID, r.EmbeddingModelCode,
		r.EmbeddingModelName, r.RerankModelID, r.RerankModelCode, r.RerankModelName, r.MaxVectorDistance,
		r.EmbeddingDimensions, r.EmbeddingVersion, r.ChunkTargetTokens, r.ChunkMaxTokens,
		r.ChunkOverlapTokens, r.ChunkConfigVersion, r.ReindexStartedAt.Time, r.CreatedAt.Time, r.UpdatedAt.Time,
		r.ReindexStartedAt.Valid, r.ArticleCount, r.FileCount, r.ChunkCount, r.PendingCount, r.FailedCount, r.AuthorizedGroups)
	view.VisionModelID, view.VisionModelCode, view.VisionModelName = r.VisionModelID, r.VisionModelCode, r.VisionModelName
	return view, err
}

func (s *knowledgeSession) EmbeddingModel(ctx context.Context, id int64) (kb.EmbeddingModel, error) {
	r, err := s.q.KnowledgeEmbeddingModel(ctx, id)
	if err != nil {
		return kb.EmbeddingModel{}, err
	}
	return kb.EmbeddingModel{
		ID: r.ID, Status: r.Status, Type: r.ModelType, EmbeddingDimensions: r.EmbeddingDimensions,
		SupportsCustomDimensions: r.SupportsCustomDimensions, MaxInputTokens: r.MaxInputTokens, MappingCount: r.MappingCount,
	}, nil
}

func (s *knowledgeSession) RerankModel(ctx context.Context, id int64) (kb.RerankModel, error) {
	r, err := s.q.KnowledgeRerankModel(ctx, id)
	if err != nil {
		return kb.RerankModel{}, err
	}
	return kb.RerankModel{ID: r.ID, Status: r.Status, Type: r.ModelType, MappingCount: r.MappingCount}, nil
}

func (s *knowledgeSession) VisionModel(ctx context.Context, id int64) (kb.VisionModel, error) {
	r, err := s.q.KnowledgeVisionModel(ctx, id)
	if err != nil {
		return kb.VisionModel{}, err
	}
	return kb.VisionModel{ID: r.ID, Status: r.Status, Type: r.ModelType, SupportsImage: r.SupportsImage, MappingCount: r.MappingCount}, nil
}

func (s *knowledgeSession) ReindexEstimate(ctx context.Context, id int64) (kb.ReindexEstimate, error) {
	r, err := s.q.KnowledgeReindexEstimate(ctx, id)
	if err != nil {
		return kb.ReindexEstimate{}, err
	}
	return kb.ReindexEstimate{ArticleCount: r.ArticleCount, FileCount: r.FileCount, ChunkCount: r.ChunkCount, EstimatedTokens: r.TokenCount}, nil
}

func (s *knowledgeSession) LockKnowledgeBase(ctx context.Context, id int64) (kb.KnowledgeBaseRecord, error) {
	r, err := s.q.LockKnowledgeBase(ctx, id)
	if err != nil {
		return kb.KnowledgeBaseRecord{}, err
	}
	return kb.KnowledgeBaseRecord{
		ID: r.ID, Status: r.Status, Name: r.Name, Description: r.Description,
		RerankModelID: r.RerankModelID, MaxVectorDistance: r.MaxVectorDistance, VisionModelID: r.VisionModelID,
		EmbeddingModelID: r.EmbeddingModelID, EmbeddingDimensions: int(r.EmbeddingDimensions), EmbeddingVersion: int(r.EmbeddingVersion),
		ChunkTargetTokens: int(r.ChunkTargetTokens), ChunkMaxTokens: int(r.ChunkMaxTokens),
		ChunkOverlapTokens: int(r.ChunkOverlapTokens), ChunkConfigVersion: int(r.ChunkConfigVersion),
	}, nil
}

func (s *knowledgeSession) CreateKnowledgeBase(ctx context.Context, r kb.KnowledgeBaseRecord, at time.Time) error {
	return s.q.CreateKnowledgeBase(ctx, dbgen.CreateKnowledgeBaseParams{
		ID: r.ID, Name: r.Name, Description: r.Description, EmbeddingModelID: r.EmbeddingModelID,
		RerankModelID: r.RerankModelID, MaxVectorDistance: r.MaxVectorDistance, VisionModelID: r.VisionModelID,
		EmbeddingDimensions: int32(r.EmbeddingDimensions), ChunkTargetTokens: int32(r.ChunkTargetTokens),
		ChunkMaxTokens: int32(r.ChunkMaxTokens), ChunkOverlapTokens: int32(r.ChunkOverlapTokens),
		CreatedBy: actorRef(s.actor.ID), CreatedAt: pgTime(at),
	})
}

func (s *knowledgeSession) UpdateKnowledgeBaseRetrieval(ctx context.Context, id int64, c kb.RetrievalConfig, at time.Time) error {
	return s.q.UpdateKnowledgeBaseRetrieval(ctx, dbgen.UpdateKnowledgeBaseRetrievalParams{
		ID: id, RerankModelID: c.RerankModelID, MaxVectorDistance: c.MaxVectorDistance,
		UpdatedBy: actorRef(s.actor.ID), UpdatedAt: pgTime(at),
	})
}

func (s *knowledgeSession) UpdateKnowledgeBaseVision(ctx context.Context, id int64, modelID *int64, at time.Time) error {
	return s.q.UpdateKnowledgeBaseVision(ctx, dbgen.UpdateKnowledgeBaseVisionParams{
		ID: id, VisionModelID: modelID, UpdatedBy: actorRef(s.actor.ID), UpdatedAt: pgTime(at),
	})
}

func (s *knowledgeSession) UpdateKnowledgeBaseInfo(ctx context.Context, id int64, name, description string, at time.Time) error {
	return s.q.UpdateKnowledgeBaseInfo(ctx, dbgen.UpdateKnowledgeBaseInfoParams{
		ID: id, Name: name, Description: description, UpdatedBy: actorRef(s.actor.ID), UpdatedAt: pgTime(at),
	})
}

func (s *knowledgeSession) SetKnowledgeBaseStatus(ctx context.Context, id int64, status string, at time.Time) error {
	return s.q.SetKnowledgeBaseStatus(ctx, dbgen.SetKnowledgeBaseStatusParams{
		ID: id, Status: status, UpdatedBy: actorRef(s.actor.ID), UpdatedAt: pgTime(at),
	})
}

func (s *knowledgeSession) ReconfigureKnowledgeBase(ctx context.Context, r kb.KnowledgeBaseRecord, at time.Time) error {
	if err := s.q.ReconfigureKnowledgeBase(ctx, dbgen.ReconfigureKnowledgeBaseParams{
		ID: r.ID, EmbeddingModelID: r.EmbeddingModelID, EmbeddingDimensions: int32(r.EmbeddingDimensions),
		EmbeddingVersion: int32(r.EmbeddingVersion), ChunkTargetTokens: int32(r.ChunkTargetTokens),
		ChunkMaxTokens: int32(r.ChunkMaxTokens), ChunkOverlapTokens: int32(r.ChunkOverlapTokens),
		ChunkConfigVersion: int32(r.ChunkConfigVersion), ReindexStartedAt: pgTime(at), UpdatedBy: actorRef(s.actor.ID),
	}); err != nil {
		return err
	}
	if err := s.q.DeleteKnowledgeBaseChunks(ctx, r.ID); err != nil {
		return err
	}
	if err := s.q.ResetKnowledgeArticles(ctx, dbgen.ResetKnowledgeArticlesParams{KnowledgeBaseID: r.ID, NextAttemptAt: pgTime(at)}); err != nil {
		return err
	}
	return s.q.ResetKnowledgeFiles(ctx, dbgen.ResetKnowledgeFilesParams{KnowledgeBaseID: r.ID, NextAttemptAt: pgTime(at)})
}

func (s *knowledgeSession) DeleteKnowledgeBase(ctx context.Context, id int64, at time.Time) ([]string, error) {
	actor, updatedAt := actorRef(s.actor.ID), pgTime(at)
	if err := s.q.SoftDeleteKnowledgeBase(ctx, dbgen.SoftDeleteKnowledgeBaseParams{ID: id, UpdatedBy: actor, UpdatedAt: updatedAt}); err != nil {
		return nil, err
	}
	if err := s.q.SoftDeleteKnowledgeCategories(ctx, dbgen.SoftDeleteKnowledgeCategoriesParams{KnowledgeBaseID: id, UpdatedBy: actor, UpdatedAt: updatedAt}); err != nil {
		return nil, err
	}
	if err := s.q.SoftDeleteKnowledgeBasePermissions(ctx, dbgen.SoftDeleteKnowledgeBasePermissionsParams{KnowledgeBaseID: id, UpdatedBy: actor, UpdatedAt: updatedAt}); err != nil {
		return nil, err
	}
	if err := s.q.DeleteKnowledgeArticles(ctx, id); err != nil {
		return nil, err
	}
	keys, err := s.q.DeleteKnowledgeFiles(ctx, id)
	if err != nil {
		return nil, err
	}
	result := make([]string, 0, len(keys))
	for _, key := range keys {
		if key != nil {
			result = append(result, *key)
		}
	}
	return result, nil
}

func (s *knowledgeSession) Audit(ctx context.Context, a kb.Audit, meta appsec.RequestMeta) error {
	var before, after []byte
	var err error
	if a.Before != nil {
		if before, err = json.Marshal(a.Before); err != nil {
			return err
		}
	}
	if a.After != nil {
		if after, err = json.Marshal(a.After); err != nil {
			return err
		}
	}
	return s.store.audit.appendLog(ctx, s.q, s.actor, "KNOWLEDGE", a.Event, a.Target, a.ID, a.Name, "SUCCESS", "", meta, before, after, "")
}
