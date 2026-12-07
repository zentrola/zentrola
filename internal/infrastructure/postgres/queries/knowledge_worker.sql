-- 知识库后台处理任务。加锁顺序固定为“知识库 → 文章 / 文件”，与管理写入一致。

-- name: FailStaleKnowledgeArticles :exec
-- 锁过期且尝试次数已用完的文章直接标记失败，避免反复崩溃的内容无限重领。
UPDATE knowledge_article SET status='FAILED',locked_by=NULL,locked_until=NULL,last_error=sqlc.arg(last_error)
WHERE status='PROCESSING' AND locked_until < sqlc.arg(now) AND attempt_count >= sqlc.arg(max_attempts);

-- name: FailStaleKnowledgeFiles :exec
UPDATE knowledge_file SET status='FAILED',locked_by=NULL,locked_until=NULL,last_error=sqlc.arg(last_error)
WHERE status='PROCESSING' AND locked_until < sqlc.arg(now) AND attempt_count >= sqlc.arg(max_attempts);

-- name: ClaimKnowledgeArticles :many
-- 领取到期的待处理文章与锁已过期的处理中文章，跳过停用和已删除的知识库；领取即计一次尝试。
UPDATE knowledge_article a
SET status='PROCESSING',locked_by=sqlc.arg(owner),locked_until=sqlc.arg(locked_until),attempt_count=a.attempt_count+1
WHERE a.id IN (
    SELECT c.id FROM knowledge_article c
    JOIN knowledge_base kb ON kb.id=c.knowledge_base_id
    WHERE NOT kb.is_deleted AND kb.status<>'DISABLED'
      AND ((c.status='PENDING' AND c.next_attempt_at <= sqlc.arg(now))
           OR (c.status='PROCESSING' AND c.locked_until < sqlc.arg(now)))
    ORDER BY c.next_attempt_at, c.id
    LIMIT sqlc.arg(row_limit)
    FOR UPDATE OF c SKIP LOCKED)
RETURNING a.id,a.knowledge_base_id,a.category_id,a.content,a.content_hash,a.attempt_count;

-- name: ClaimKnowledgeFiles :many
-- include_unparsed 为 false 时不领取尚未解析出正文的 PDF（没有 PDF 解析器时保持 PENDING）。
UPDATE knowledge_file f
SET status='PROCESSING',locked_by=sqlc.arg(owner),locked_until=sqlc.arg(locked_until),attempt_count=f.attempt_count+1
WHERE f.id IN (
    SELECT c.id FROM knowledge_file c
    JOIN knowledge_base kb ON kb.id=c.knowledge_base_id
    WHERE NOT kb.is_deleted AND kb.status<>'DISABLED'
      AND (c.content IS NOT NULL OR sqlc.arg(include_unparsed)::boolean)
      AND ((c.status='PENDING' AND c.next_attempt_at <= sqlc.arg(now))
           OR (c.status='PROCESSING' AND c.locked_until < sqlc.arg(now)))
    ORDER BY c.next_attempt_at, c.id
    LIMIT sqlc.arg(row_limit)
    FOR UPDATE OF c SKIP LOCKED)
RETURNING f.id,f.knowledge_base_id,f.category_id,f.file_type,f.storage_key,f.content,f.content_hash,f.attempt_count;

-- name: SaveParsedKnowledgeFile :execrows
-- 写回 PDF 解析出的文字；只有仍由本实例持有、尚无正文的文件才写入。重新处理不会重新解析。
UPDATE knowledge_file SET content=sqlc.arg(content),content_hash=sqlc.arg(content_hash),content_size=sqlc.arg(content_size),
    page_count=sqlc.arg(page_count),parser_version=sqlc.arg(parser_version),parsed_at=sqlc.arg(now),
    failed_page_count=sqlc.arg(failed_page_count)
WHERE id=sqlc.arg(id) AND status='PROCESSING' AND locked_by=sqlc.arg(owner) AND content IS NULL;

-- name: DeleteKnowledgeFilePages :exec
DELETE FROM knowledge_file_page WHERE knowledge_file_id=$1;

-- name: KnowledgeProcessingConfig :one
SELECT id,status,embedding_model_id,embedding_dimensions,embedding_version,
       chunk_target_tokens,chunk_max_tokens,chunk_overlap_tokens,chunk_config_version,vision_model_id
FROM knowledge_base WHERE id=$1 AND NOT is_deleted;

-- name: KnowledgeReusableEmbeddings :many
-- 同库同代次内相同内容哈希的切块可直接复用向量（文章与文件之间也可以复用）。
SELECT DISTINCT ON (content_hash) content_hash::text AS content_hash, embedding::text AS embedding
FROM knowledge_chunk
WHERE knowledge_base_id=sqlc.arg(knowledge_base_id) AND embedding_version=sqlc.arg(embedding_version)
  AND content_hash = ANY(CAST(sqlc.arg(content_hashes)::text[] AS bpchar[])) AND embedding IS NOT NULL
ORDER BY content_hash, id;

-- name: ShareLockKnowledgeBaseVersion :one
-- 写入切块前共享锁定知识库，与重新处理（FOR UPDATE）互斥，并读取当前代次。
SELECT embedding_version,chunk_config_version,embedding_model_id
FROM knowledge_base WHERE id=$1 AND NOT is_deleted FOR SHARE;

-- name: LockOwnedKnowledgeArticle :one
-- 只有仍由本实例持有且正文未变的文章才能写回结果；否则已被编辑、重新处理或被其他实例接手。
SELECT content_hash::text AS content_hash, category_id FROM knowledge_article
WHERE id=$1 AND status='PROCESSING' AND locked_by=$2 FOR UPDATE;

-- name: LockOwnedKnowledgeFile :one
SELECT content_hash::text AS content_hash, category_id FROM knowledge_file
WHERE id=$1 AND status='PROCESSING' AND locked_by=$2 FOR UPDATE;

-- name: DeleteKnowledgeArticleChunks :exec
DELETE FROM knowledge_chunk WHERE knowledge_article_id=$1;

-- name: DeleteKnowledgeFileChunks :exec
DELETE FROM knowledge_chunk WHERE knowledge_file_id=$1;

-- 批量写入切块的 INSERT ... SELECT FROM unnest(...) 由 knowledge_worker.go 手写（sqlc 不支持多参数 unnest）。

-- name: CompleteKnowledgeArticle :exec
UPDATE knowledge_article SET status='READY',chunk_count=sqlc.arg(chunk_count),token_count=sqlc.arg(token_count),
    chunker_version=sqlc.arg(chunker_version),chunk_config_version=sqlc.arg(chunk_config_version),
    embedding_version=sqlc.arg(embedding_version),processed_at=sqlc.arg(now),
    locked_by=NULL,locked_until=NULL,last_error=NULL
WHERE id=sqlc.arg(id);

-- name: CompleteKnowledgeFile :exec
UPDATE knowledge_file SET status='READY',chunk_count=sqlc.arg(chunk_count),token_count=sqlc.arg(token_count),
    chunker_version=sqlc.arg(chunker_version),chunk_config_version=sqlc.arg(chunk_config_version),
    embedding_version=sqlc.arg(embedding_version),processed_at=sqlc.arg(now),
    locked_by=NULL,locked_until=NULL,last_error=NULL
WHERE id=sqlc.arg(id);

-- name: RetryLaterKnowledgeArticle :exec
-- 处理失败：未用完尝试次数时按 next_attempt_at 退避重排；用完时 status 传 FAILED。只改仍由本实例持有的记录。
UPDATE knowledge_article SET status=sqlc.arg(status),next_attempt_at=sqlc.arg(next_attempt_at),
    locked_by=NULL,locked_until=NULL,last_error=sqlc.narg(last_error)
WHERE id=sqlc.arg(id) AND status='PROCESSING' AND locked_by=sqlc.arg(owner);

-- name: RetryLaterKnowledgeFile :exec
UPDATE knowledge_file SET status=sqlc.arg(status),next_attempt_at=sqlc.arg(next_attempt_at),
    locked_by=NULL,locked_until=NULL,last_error=sqlc.narg(last_error)
WHERE id=sqlc.arg(id) AND status='PROCESSING' AND locked_by=sqlc.arg(owner);

-- name: ReleaseKnowledgeArticle :exec
-- 进程退出时归还未完成的文章：恢复为待处理并退回本次领取计入的尝试次数。
UPDATE knowledge_article SET status='PENDING',next_attempt_at=sqlc.arg(now),locked_by=NULL,locked_until=NULL,
    attempt_count=GREATEST(attempt_count-1,0)
WHERE id=sqlc.arg(id) AND status='PROCESSING' AND locked_by=sqlc.arg(owner);

-- name: ExtendKnowledgeArticleLock :execrows
-- 处理中定期续期处理锁；记录已不由本实例持有（被编辑、重新处理、删除或锁过期后被接手）时不更新。
UPDATE knowledge_article SET locked_until=sqlc.arg(locked_until)
WHERE id=sqlc.arg(id) AND status='PROCESSING' AND locked_by=sqlc.arg(owner);

-- name: ExtendKnowledgeFileLock :execrows
UPDATE knowledge_file SET locked_until=sqlc.arg(locked_until)
WHERE id=sqlc.arg(id) AND status='PROCESSING' AND locked_by=sqlc.arg(owner);

-- name: ReleaseKnowledgeFile :exec
UPDATE knowledge_file SET status='PENDING',next_attempt_at=sqlc.arg(now),locked_by=NULL,locked_until=NULL,
    attempt_count=GREATEST(attempt_count-1,0)
WHERE id=sqlc.arg(id) AND status='PROCESSING' AND locked_by=sqlc.arg(owner);

-- name: KnowledgeCategorySubtreeIDs :many
-- 检索按分类过滤时包含其全部子分类。
SELECT id FROM knowledge_category
WHERE knowledge_base_id=sqlc.arg(knowledge_base_id) AND NOT is_deleted AND starts_with(path, sqlc.arg(path_prefix)::text)
ORDER BY id;

-- name: KnowledgeSearchChunks :many
-- 检索结果组装：一次取出切块及来源文章或文件的标题与文件名。
SELECT c.id,c.knowledge_base_id,c.knowledge_article_id,c.knowledge_file_id,c.category_id,c.heading_path,
       c.page_start,c.page_end,c.content,
       COALESCE(a.title,f.title,'')::text AS title,f.file_name
FROM knowledge_chunk c
LEFT JOIN knowledge_article a ON a.id=c.knowledge_article_id
LEFT JOIN knowledge_file f ON f.id=c.knowledge_file_id
WHERE c.id = ANY(sqlc.arg(ids)::bigint[]);

-- name: ReindexingKnowledgeBases :many
SELECT id FROM knowledge_base WHERE status='REINDEXING' AND NOT is_deleted ORDER BY id;

-- name: LockReindexingKnowledgeBase :one
SELECT id FROM knowledge_base WHERE id=$1 AND status='REINDEXING' AND NOT is_deleted FOR UPDATE;

-- name: KnowledgeBaseHasPendingItems :one
SELECT (EXISTS(SELECT 1 FROM knowledge_article a WHERE a.knowledge_base_id=sqlc.arg(knowledge_base_id)::bigint AND a.status IN ('PENDING','PROCESSING'))
     OR EXISTS(SELECT 1 FROM knowledge_file f WHERE f.knowledge_base_id=sqlc.arg(knowledge_base_id)::bigint AND f.status IN ('PENDING','PROCESSING')))::boolean;

-- name: FinishKnowledgeBaseReindex :exec
UPDATE knowledge_base SET status='READY',reindex_started_at=NULL WHERE id=$1 AND status='REINDEXING';

-- name: KnowledgeTranscribedPages :many
-- 同一解析版本下已由视觉模型转写成功的页面，重新解析时直接复用（断点续做、只重做失败的页面）。
SELECT page_no,content,model_id,input_tokens,output_tokens
FROM knowledge_file_page
WHERE knowledge_file_id=sqlc.arg(knowledge_file_id) AND parser_version=sqlc.arg(parser_version)
  AND source='VISION' AND status='DONE' AND model_id IS NOT NULL;

-- name: UpsertTranscribedKnowledgeFilePage :execrows
-- 写入或覆盖一页的转写结果；只有仍由本实例持有、尚无正文的文件才写入。共享锁定文件行，与重新解析互斥。
INSERT INTO knowledge_file_page (status,knowledge_file_id,page_no,source,text_chars,garbled_ratio,image_coverage,invisible_text,
    content,last_error,parser_version,model_id,input_tokens,output_tokens,created_at,updated_at)
SELECT 'DONE',f.id,sqlc.arg(page_no),'VISION',sqlc.arg(text_chars),sqlc.arg(garbled_ratio),sqlc.arg(image_coverage),
    sqlc.arg(invisible_text),sqlc.arg(content),NULL,sqlc.arg(parser_version),sqlc.arg(model_id),
    sqlc.narg(input_tokens),sqlc.narg(output_tokens),sqlc.arg(now),sqlc.arg(now)
FROM (SELECT id FROM knowledge_file
      WHERE id=sqlc.arg(knowledge_file_id) AND status='PROCESSING' AND locked_by=sqlc.arg(owner) AND content IS NULL
      FOR SHARE) f
ON CONFLICT (knowledge_file_id,page_no) DO UPDATE SET status=EXCLUDED.status,source=EXCLUDED.source,
    text_chars=EXCLUDED.text_chars,garbled_ratio=EXCLUDED.garbled_ratio,image_coverage=EXCLUDED.image_coverage,
    invisible_text=EXCLUDED.invisible_text,content=EXCLUDED.content,last_error=NULL,parser_version=EXCLUDED.parser_version,
    model_id=EXCLUDED.model_id,input_tokens=EXCLUDED.input_tokens,output_tokens=EXCLUDED.output_tokens,updated_at=EXCLUDED.updated_at;
