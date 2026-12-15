package postgres

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	kb "github.com/zentrola/zentrola/internal/application/knowledge"
	domain "github.com/zentrola/zentrola/internal/domain/knowledge"
	"github.com/zentrola/zentrola/internal/infrastructure/postgres/dbgen"
)

// insertChunkBatch 限制单条 INSERT 携带的切块数，避免高维向量让单条语句过大。
const insertChunkBatch = 200

// insertKnowledgeChunksSQL 用 unnest 一次写入多块；sqlc 不支持多参数 unnest，因此手写。
// 页码为 0 表示没有页码；content_lower 由数据库的 lower() 生成，与检索时处理关键词的方式一致。
const insertKnowledgeChunksSQL = `INSERT INTO knowledge_chunk (id,knowledge_base_id,knowledge_article_id,knowledge_file_id,category_id,
    seq,heading_path,page_start,page_end,content,content_lower,content_hash,token_count,
    embedding,embedding_version,embedding_model_id,created_at,updated_at)
SELECT nextval('zentrola_global_id_seq'),$1,$2,$3,$4,t.seq,t.heading_path,NULLIF(t.page_start,0),NULLIF(t.page_end,0),
       t.content,lower(t.content),t.content_hash,t.token_count,t.embedding::vector,$5,$6,$7,$7
FROM unnest($8::integer[],$9::text[],$10::integer[],$11::integer[],$12::text[],$13::text[],$14::integer[],$15::text[])
     AS t(seq,heading_path,page_start,page_end,content,content_hash,token_count,embedding)`

// KnowledgeWorkerStore 实现知识库后台处理任务的存储；不复核管理员身份，只由服务进程内的任务调用。
type KnowledgeWorkerStore struct {
	pool   *pgxpool.Pool
	logger *slog.Logger
}

var _ kb.ProcessingStore = (*KnowledgeWorkerStore)(nil)

func NewKnowledgeWorkerStore(pool *pgxpool.Pool, loggers ...*slog.Logger) *KnowledgeWorkerStore {
	return &KnowledgeWorkerStore{pool: pool, logger: optionalLogger(loggers)}
}

func (s *KnowledgeWorkerStore) storeError(ctx context.Context, operation string, err error) error {
	if err == nil {
		return nil
	}
	mapped := knowledgeError(err)
	return diagnosePostgresError(ctx, s.logger, "knowledge_worker", operation, err, mapped)
}

func (s *KnowledgeWorkerStore) inTx(ctx context.Context, operation string, fn func(pgx.Tx, *dbgen.Queries) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return s.storeError(ctx, "begin_transaction", err)
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	if err := fn(tx, dbgen.New(tx)); err != nil {
		return s.storeError(ctx, operation, err)
	}
	return s.storeError(ctx, "commit_transaction", tx.Commit(ctx))
}

func (s *KnowledgeWorkerStore) FailStale(ctx context.Context, now time.Time, maxAttempts int, message string) error {
	return s.inTx(ctx, "fail_stale_items", func(_ pgx.Tx, q *dbgen.Queries) error {
		if err := q.FailStaleKnowledgeArticles(ctx, dbgen.FailStaleKnowledgeArticlesParams{
			LastError: &message, Now: pgTime(now), MaxAttempts: int32(maxAttempts),
		}); err != nil {
			return err
		}
		return q.FailStaleKnowledgeFiles(ctx, dbgen.FailStaleKnowledgeFilesParams{
			LastError: &message, Now: pgTime(now), MaxAttempts: int32(maxAttempts),
		})
	})
}

func (s *KnowledgeWorkerStore) Claim(ctx context.Context, owner string, limit int, includeUnparsed bool, now, lockedUntil time.Time) ([]kb.WorkItem, error) {
	var items []kb.WorkItem
	err := s.inTx(ctx, "claim_items", func(_ pgx.Tx, q *dbgen.Queries) error {
		items = items[:0]
		claimArticles := func(n int) (int, error) {
			if n <= 0 {
				return 0, nil
			}
			rows, err := q.ClaimKnowledgeArticles(ctx, dbgen.ClaimKnowledgeArticlesParams{
				Owner: &owner, LockedUntil: pgTime(lockedUntil), Now: pgTime(now), RowLimit: int32(n),
			})
			for _, r := range rows {
				content, hash := r.Content, r.ContentHash
				items = append(items, kb.WorkItem{
					Source: kb.SourceArticle, ID: r.ID, KnowledgeBaseID: r.KnowledgeBaseID, CategoryID: r.CategoryID,
					Content: &content, ContentHash: &hash, Attempt: int(r.AttemptCount),
				})
			}
			return len(rows), err
		}
		// 文章与文件各占一半，一边不够时由另一边补足，避免某一类长期排不上。
		half := (limit + 1) / 2
		articles, err := claimArticles(half)
		if err != nil {
			return err
		}
		rows, err := q.ClaimKnowledgeFiles(ctx, dbgen.ClaimKnowledgeFilesParams{
			Owner: &owner, LockedUntil: pgTime(lockedUntil), IncludeUnparsed: includeUnparsed, Now: pgTime(now), RowLimit: int32(limit - articles),
		})
		if err != nil {
			return err
		}
		for _, r := range rows {
			items = append(items, kb.WorkItem{
				Source: kb.SourceFile, ID: r.ID, KnowledgeBaseID: r.KnowledgeBaseID, CategoryID: r.CategoryID, FileType: r.FileType,
				StorageKey: r.StorageKey, Content: r.Content, ContentHash: r.ContentHash, Attempt: int(r.AttemptCount),
			})
		}
		if articles == half {
			_, err = claimArticles(limit - articles - len(rows))
		}
		return err
	})
	return items, err
}

func (s *KnowledgeWorkerStore) ProcessingConfig(ctx context.Context, knowledgeBaseID int64) (kb.ProcessingConfig, error) {
	r, err := dbgen.New(s.pool).KnowledgeProcessingConfig(ctx, knowledgeBaseID)
	if err != nil {
		return kb.ProcessingConfig{}, s.storeError(ctx, "load_processing_config", err)
	}
	return kb.ProcessingConfig{
		KnowledgeBaseID: r.ID, EmbeddingModelID: r.EmbeddingModelID, Dimensions: int(r.EmbeddingDimensions),
		EmbeddingVersion: int(r.EmbeddingVersion), ChunkConfigVersion: int(r.ChunkConfigVersion),
		Chunk:         domain.ChunkConfig{TargetTokens: int(r.ChunkTargetTokens), MaxTokens: int(r.ChunkMaxTokens), OverlapTokens: int(r.ChunkOverlapTokens)},
		VisionModelID: r.VisionModelID,
	}, nil
}

func (s *KnowledgeWorkerStore) ReusableEmbeddings(ctx context.Context, knowledgeBaseID int64, embeddingVersion int, hashes []string) (map[string][]float32, error) {
	version := int32(embeddingVersion)
	rows, err := dbgen.New(s.pool).KnowledgeReusableEmbeddings(ctx, dbgen.KnowledgeReusableEmbeddingsParams{
		KnowledgeBaseID: knowledgeBaseID, EmbeddingVersion: &version, ContentHashes: hashes,
	})
	if err != nil {
		return nil, s.storeError(ctx, "load_reusable_embeddings", err)
	}
	result := make(map[string][]float32, len(rows))
	for _, r := range rows {
		vector, err := decodeVector(r.Embedding)
		if err != nil {
			// 无法解析的旧向量不复用，按需重新向量化。
			continue
		}
		result[r.ContentHash] = vector
	}
	return result, nil
}

func (s *KnowledgeWorkerStore) Complete(ctx context.Context, owner string, outcome kb.ItemOutcome, now time.Time) (bool, error) {
	item, config := outcome.Item, outcome.Config
	applied := false
	err := s.inTx(ctx, "complete_item", func(tx pgx.Tx, q *dbgen.Queries) error {
		current, err := q.ShareLockKnowledgeBaseVersion(ctx, item.KnowledgeBaseID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if int(current.EmbeddingVersion) != config.EmbeddingVersion || int(current.ChunkConfigVersion) != config.ChunkConfigVersion ||
			current.EmbeddingModelID != config.EmbeddingModelID {
			return nil
		}
		var hash string
		var category *int64
		ownerRef := &owner
		if item.Source == kb.SourceArticle {
			row, lockErr := q.LockOwnedKnowledgeArticle(ctx, dbgen.LockOwnedKnowledgeArticleParams{ID: item.ID, LockedBy: ownerRef})
			hash, category, err = row.ContentHash, row.CategoryID, lockErr
		} else {
			row, lockErr := q.LockOwnedKnowledgeFile(ctx, dbgen.LockOwnedKnowledgeFileParams{ID: item.ID, LockedBy: ownerRef})
			hash, category, err = row.ContentHash, row.CategoryID, lockErr
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if item.ContentHash == nil || hash != *item.ContentHash {
			return nil
		}
		var articleID, fileID *int64
		if item.Source == kb.SourceArticle {
			articleID = &item.ID
			err = q.DeleteKnowledgeArticleChunks(ctx, articleID)
		} else {
			fileID = &item.ID
			err = q.DeleteKnowledgeFileChunks(ctx, fileID)
		}
		if err != nil {
			return err
		}
		tokens := 0
		for start := 0; start < len(outcome.Chunks); start += insertChunkBatch {
			batch := outcome.Chunks[start:min(start+insertChunkBatch, len(outcome.Chunks))]
			n := len(batch)
			seqs, starts, ends, counts := make([]int32, n), make([]int32, n), make([]int32, n), make([]int32, n)
			paths, contents, hashes, embeddings := make([]string, n), make([]string, n), make([]string, n), make([]string, n)
			for index, chunk := range batch {
				encoded, encodeErr := encodeVector(chunk.Embedding)
				if encodeErr != nil {
					return encodeErr
				}
				seqs[index], starts[index], ends[index], counts[index] = int32(chunk.Seq), int32(chunk.PageStart), int32(chunk.PageEnd), int32(chunk.TokenCount)
				paths[index], contents[index], hashes[index], embeddings[index] = chunk.HeadingPath, chunk.Content, chunk.ContentHash, encoded
				tokens += chunk.TokenCount
			}
			// 切块的分类取写入时来源的当前分类，处理期间移动过分类也不会写错。
			if _, err := tx.Exec(ctx, insertKnowledgeChunksSQL, item.KnowledgeBaseID, articleID, fileID, category,
				config.EmbeddingVersion, config.EmbeddingModelID, pgTime(now),
				seqs, paths, starts, ends, contents, hashes, counts, embeddings); err != nil {
				return err
			}
		}
		completion := struct {
			chunks, tokens, chunkConfig, embedding int32
		}{int32(len(outcome.Chunks)), int32(tokens), int32(config.ChunkConfigVersion), int32(config.EmbeddingVersion)}
		chunker := int32(domain.ChunkerVersion)
		if item.Source == kb.SourceArticle {
			err = q.CompleteKnowledgeArticle(ctx, dbgen.CompleteKnowledgeArticleParams{
				ID: item.ID, ChunkCount: completion.chunks, TokenCount: completion.tokens, ChunkerVersion: &chunker,
				ChunkConfigVersion: &completion.chunkConfig, EmbeddingVersion: &completion.embedding, Now: pgTime(now),
			})
		} else {
			err = q.CompleteKnowledgeFile(ctx, dbgen.CompleteKnowledgeFileParams{
				ID: item.ID, ChunkCount: completion.chunks, TokenCount: completion.tokens, ChunkerVersion: &chunker,
				ChunkConfigVersion: &completion.chunkConfig, EmbeddingVersion: &completion.embedding, Now: pgTime(now),
			})
		}
		applied = err == nil
		return err
	})
	return applied, err
}

func (s *KnowledgeWorkerStore) RetryLater(ctx context.Context, owner string, item kb.WorkItem, status string, nextAttemptAt time.Time, message string) error {
	q := dbgen.New(s.pool)
	var err error
	if item.Source == kb.SourceArticle {
		err = q.RetryLaterKnowledgeArticle(ctx, dbgen.RetryLaterKnowledgeArticleParams{
			ID: item.ID, Owner: &owner, Status: status, NextAttemptAt: pgTime(nextAttemptAt), LastError: &message,
		})
	} else {
		err = q.RetryLaterKnowledgeFile(ctx, dbgen.RetryLaterKnowledgeFileParams{
			ID: item.ID, Owner: &owner, Status: status, NextAttemptAt: pgTime(nextAttemptAt), LastError: &message,
		})
	}
	return s.storeError(ctx, "record_item_failure", err)
}

func (s *KnowledgeWorkerStore) Release(ctx context.Context, owner string, item kb.WorkItem, now time.Time) error {
	q := dbgen.New(s.pool)
	var err error
	if item.Source == kb.SourceArticle {
		err = q.ReleaseKnowledgeArticle(ctx, dbgen.ReleaseKnowledgeArticleParams{ID: item.ID, Owner: &owner, Now: pgTime(now)})
	} else {
		err = q.ReleaseKnowledgeFile(ctx, dbgen.ReleaseKnowledgeFileParams{ID: item.ID, Owner: &owner, Now: pgTime(now)})
	}
	return s.storeError(ctx, "release_item", err)
}

func (s *KnowledgeWorkerStore) ExtendLock(ctx context.Context, owner string, item kb.WorkItem, lockedUntil time.Time) (bool, error) {
	q := dbgen.New(s.pool)
	var rows int64
	var err error
	if item.Source == kb.SourceArticle {
		rows, err = q.ExtendKnowledgeArticleLock(ctx, dbgen.ExtendKnowledgeArticleLockParams{ID: item.ID, Owner: &owner, LockedUntil: pgTime(lockedUntil)})
	} else {
		rows, err = q.ExtendKnowledgeFileLock(ctx, dbgen.ExtendKnowledgeFileLockParams{ID: item.ID, Owner: &owner, LockedUntil: pgTime(lockedUntil)})
	}
	if err != nil {
		return false, s.storeError(ctx, "extend_item_lock", err)
	}
	return rows == 1, nil
}

// FinishReindexing 逐个知识库在 FOR UPDATE 后重新检查待处理项：与确认重新处理的事务互斥，
// 不会把刚开始重新处理的知识库误判为完成。
func (s *KnowledgeWorkerStore) FinishReindexing(ctx context.Context) (int, error) {
	ids, err := dbgen.New(s.pool).ReindexingKnowledgeBases(ctx)
	if err != nil {
		return 0, s.storeError(ctx, "list_reindexing_knowledge_bases", err)
	}
	finished := 0
	for _, id := range ids {
		err := s.inTx(ctx, "finish_reindexing", func(_ pgx.Tx, q *dbgen.Queries) error {
			if _, err := q.LockReindexingKnowledgeBase(ctx, id); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return nil
				}
				return err
			}
			pending, err := q.KnowledgeBaseHasPendingItems(ctx, id)
			if err != nil || pending {
				return err
			}
			if err := q.FinishKnowledgeBaseReindex(ctx, id); err != nil {
				return err
			}
			finished++
			return nil
		})
		if err != nil {
			return finished, err
		}
	}
	return finished, nil
}

func (s *KnowledgeWorkerStore) SaveParsedPDF(ctx context.Context, owner string, item kb.WorkItem, parsed kb.ParsedPDF, now time.Time) (bool, error) {
	size, pages, version := int32(len(parsed.Content)), int32(parsed.PageCount), int32(parsed.ParserVersion)
	saved := false
	err := s.inTx(ctx, "save_parsed_pdf", func(tx pgx.Tx, q *dbgen.Queries) error {
		rows, err := q.SaveParsedKnowledgeFile(ctx, dbgen.SaveParsedKnowledgeFileParams{
			ID: item.ID, Owner: &owner, Content: &parsed.Content, ContentHash: &parsed.ContentHash, ContentSize: &size,
			PageCount: &pages, ParserVersion: &version, FailedPageCount: int32(parsed.FailedPageCount), Now: pgTime(now),
		})
		if err != nil || rows != 1 {
			return err
		}
		if err := q.DeleteKnowledgeFilePages(ctx, item.ID); err != nil {
			return err
		}
		if err := insertFilePages(ctx, tx, item.ID, version, parsed.Pages, now); err != nil {
			return err
		}
		saved = true
		return nil
	})
	return saved, err
}

func (s *KnowledgeWorkerStore) TranscribedPages(ctx context.Context, fileID int64, parserVersion int) (map[int]kb.ParsedPage, error) {
	rows, err := dbgen.New(s.pool).KnowledgeTranscribedPages(ctx, dbgen.KnowledgeTranscribedPagesParams{
		KnowledgeFileID: fileID, ParserVersion: int32(parserVersion),
	})
	if err != nil {
		return nil, s.storeError(ctx, "load_transcribed_pages", err)
	}
	pages := make(map[int]kb.ParsedPage, len(rows))
	for _, r := range rows {
		pages[int(r.PageNo)] = kb.ParsedPage{
			PageNo: int(r.PageNo), Source: domain.PageVision, Status: kb.PageStatusDone, Content: r.Content,
			ModelID: r.ModelID, InputTokens: widenTokens(r.InputTokens), OutputTokens: widenTokens(r.OutputTokens),
		}
	}
	return pages, nil
}

func (s *KnowledgeWorkerStore) SaveTranscribedPage(ctx context.Context, owner string, item kb.WorkItem, page kb.ParsedPage, parserVersion int, now time.Time) (bool, error) {
	rows, err := dbgen.New(s.pool).UpsertTranscribedKnowledgeFilePage(ctx, dbgen.UpsertTranscribedKnowledgeFilePageParams{
		PageNo: int32(page.PageNo), TextChars: int32(page.Metrics.TextChars), GarbledRatio: float32(page.Metrics.GarbledRatio),
		ImageCoverage: float32(page.Metrics.ImageCoverage), InvisibleText: page.Metrics.InvisibleText, Content: page.Content,
		ParserVersion: int32(parserVersion), ModelID: page.ModelID, InputTokens: narrowTokens(page.InputTokens),
		OutputTokens: narrowTokens(page.OutputTokens), Now: pgTime(now), KnowledgeFileID: item.ID, Owner: &owner,
	})
	if err != nil {
		return false, s.storeError(ctx, "save_transcribed_page", err)
	}
	return rows == 1, nil
}

func widenTokens(value *int32) *int64 {
	if value == nil {
		return nil
	}
	widened := int64(*value)
	return &widened
}

// narrowTokens 把 Token 数收窄到 INTEGER；负数和超出范围的值按未知处理。
func narrowTokens(value *int64) *int32 {
	if value == nil || *value < 0 || *value > math.MaxInt32 {
		return nil
	}
	narrowed := int32(*value)
	return &narrowed
}

// insertKnowledgeFilePagesSQL 用 unnest 一次写入一个文件的全部页面；sqlc 不支持多参数 unnest，因此手写。
const insertKnowledgeFilePagesSQL = `INSERT INTO knowledge_file_page (knowledge_file_id,page_no,source,status,text_chars,garbled_ratio,
    image_coverage,invisible_text,content,last_error,model_id,input_tokens,output_tokens,parser_version,created_at,updated_at)
SELECT $1,t.page_no,t.source,t.status,t.text_chars,t.garbled_ratio,t.image_coverage,t.invisible_text,t.content,t.last_error,
       t.model_id,t.input_tokens,t.output_tokens,$2,$3,$3
FROM unnest($4::integer[],$5::text[],$6::text[],$7::integer[],$8::real[],$9::real[],$10::boolean[],$11::text[],$12::text[],
            $13::bigint[],$14::integer[],$15::integer[])
     AS t(page_no,source,status,text_chars,garbled_ratio,image_coverage,invisible_text,content,last_error,model_id,input_tokens,output_tokens)`

func insertFilePages(ctx context.Context, tx pgx.Tx, fileID int64, version int32, pages []kb.ParsedPage, now time.Time) error {
	if len(pages) == 0 {
		return nil
	}
	pageNos, textChars := make([]int32, len(pages)), make([]int32, len(pages))
	sources, statuses, contents := make([]string, len(pages)), make([]string, len(pages)), make([]string, len(pages))
	garbled, coverage := make([]float32, len(pages)), make([]float32, len(pages))
	invisible, lastErrors := make([]bool, len(pages)), make([]*string, len(pages))
	models, inputs, outputs := make([]*int64, len(pages)), make([]*int32, len(pages)), make([]*int32, len(pages))
	for index, page := range pages {
		pageNos[index], sources[index], statuses[index] = int32(page.PageNo), string(page.Source), page.Status
		textChars[index], garbled[index], coverage[index] = int32(page.Metrics.TextChars), float32(page.Metrics.GarbledRatio), float32(page.Metrics.ImageCoverage)
		invisible[index], contents[index], lastErrors[index] = page.Metrics.InvisibleText, page.Content, page.LastError
		models[index], inputs[index], outputs[index] = page.ModelID, narrowTokens(page.InputTokens), narrowTokens(page.OutputTokens)
	}
	_, err := tx.Exec(ctx, insertKnowledgeFilePagesSQL, fileID, version, pgTime(now),
		pageNos, sources, statuses, textChars, garbled, coverage, invisible, contents, lastErrors, models, inputs, outputs)
	return err
}
