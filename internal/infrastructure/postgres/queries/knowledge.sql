-- name: KnowledgeBases :many
SELECT kb.id,kb.status,kb.name,kb.description,kb.embedding_model_id,m.model_code AS embedding_model_code,
       m.display_name AS embedding_model_name,kb.embedding_dimensions,kb.embedding_version,
       kb.chunk_target_tokens,kb.chunk_max_tokens,kb.chunk_overlap_tokens,kb.chunk_config_version,
       kb.reindex_started_at,kb.created_at,kb.updated_at,
       (SELECT count(*) FROM knowledge_article a WHERE a.knowledge_base_id=kb.id)::bigint AS article_count,
       (SELECT count(*) FROM knowledge_file f WHERE f.knowledge_base_id=kb.id)::bigint AS file_count,
       (SELECT count(*) FROM knowledge_chunk c WHERE c.knowledge_base_id=kb.id)::bigint AS chunk_count,
       ((SELECT count(*) FROM knowledge_article a WHERE a.knowledge_base_id=kb.id AND a.status IN ('PENDING','PROCESSING'))
        + (SELECT count(*) FROM knowledge_file f WHERE f.knowledge_base_id=kb.id AND f.status IN ('PENDING','PROCESSING')))::bigint AS pending_count,
       ((SELECT count(*) FROM knowledge_article a WHERE a.knowledge_base_id=kb.id AND a.status='FAILED')
        + (SELECT count(*) FROM knowledge_file f WHERE f.knowledge_base_id=kb.id AND f.status='FAILED'))::bigint AS failed_count
FROM knowledge_base kb
JOIN model m ON m.id=kb.embedding_model_id
WHERE NOT kb.is_deleted
  AND (sqlc.arg(status)::text = '' OR kb.status = sqlc.arg(status)::text)
  AND (kb.id < sqlc.arg(after_id) OR sqlc.arg(after_id) = 0)
ORDER BY kb.id DESC
LIMIT sqlc.arg(page_limit);

-- name: CountKnowledgeBases :one
SELECT count(*)::bigint FROM knowledge_base
WHERE NOT is_deleted AND (sqlc.arg(status)::text = '' OR status = sqlc.arg(status)::text);

-- name: KnowledgeBase :one
SELECT kb.id,kb.status,kb.name,kb.description,kb.embedding_model_id,m.model_code AS embedding_model_code,
       m.display_name AS embedding_model_name,kb.embedding_dimensions,kb.embedding_version,
       kb.chunk_target_tokens,kb.chunk_max_tokens,kb.chunk_overlap_tokens,kb.chunk_config_version,
       kb.reindex_started_at,kb.created_at,kb.updated_at,
       (SELECT count(*) FROM knowledge_article a WHERE a.knowledge_base_id=kb.id)::bigint AS article_count,
       (SELECT count(*) FROM knowledge_file f WHERE f.knowledge_base_id=kb.id)::bigint AS file_count,
       (SELECT count(*) FROM knowledge_chunk c WHERE c.knowledge_base_id=kb.id)::bigint AS chunk_count,
       ((SELECT count(*) FROM knowledge_article a WHERE a.knowledge_base_id=kb.id AND a.status IN ('PENDING','PROCESSING'))
        + (SELECT count(*) FROM knowledge_file f WHERE f.knowledge_base_id=kb.id AND f.status IN ('PENDING','PROCESSING')))::bigint AS pending_count,
       ((SELECT count(*) FROM knowledge_article a WHERE a.knowledge_base_id=kb.id AND a.status='FAILED')
        + (SELECT count(*) FROM knowledge_file f WHERE f.knowledge_base_id=kb.id AND f.status='FAILED'))::bigint AS failed_count
FROM knowledge_base kb
JOIN model m ON m.id=kb.embedding_model_id
WHERE kb.id=$1 AND NOT kb.is_deleted;

-- name: LockKnowledgeBase :one
-- 修改配置、状态或删除前锁定知识库记录，避免与 worker 的完成判定交错。
SELECT * FROM knowledge_base WHERE id=$1 AND NOT is_deleted FOR UPDATE;

-- name: KnowledgeEmbeddingModel :one
SELECT m.id,m.status,m.model_type,m.display_name,m.embedding_dimensions,m.supports_custom_dimensions,m.max_input_tokens,
       (SELECT count(*) FROM provider_model pm WHERE pm.model_id=m.id AND NOT pm.is_deleted)::bigint AS mapping_count
FROM model m WHERE m.id=$1 AND NOT m.is_deleted;

-- name: CreateKnowledgeBase :exec
INSERT INTO knowledge_base(id,status,name,description,embedding_model_id,embedding_dimensions,
    chunk_target_tokens,chunk_max_tokens,chunk_overlap_tokens,created_by,updated_by,created_at,updated_at)
VALUES($1,'READY',$2,$3,$4,$5,$6,$7,$8,$9,$9,$10,$10);

-- name: UpdateKnowledgeBaseInfo :exec
UPDATE knowledge_base SET name=$2,description=$3,updated_by=$4,updated_at=$5 WHERE id=$1 AND NOT is_deleted;

-- name: SetKnowledgeBaseStatus :exec
UPDATE knowledge_base SET status=$2,reindex_started_at=NULL,updated_by=$3,updated_at=$4 WHERE id=$1 AND NOT is_deleted;

-- name: ReconfigureKnowledgeBase :exec
UPDATE knowledge_base SET status='REINDEXING',embedding_model_id=$2,embedding_dimensions=$3,embedding_version=$4,
    chunk_target_tokens=$5,chunk_max_tokens=$6,chunk_overlap_tokens=$7,chunk_config_version=$8,
    reindex_started_at=$9,updated_by=$10,updated_at=$9
WHERE id=$1 AND NOT is_deleted;

-- name: KnowledgeReindexEstimate :one
-- 预估按当前切块的 Token 总数估算；重新切块后的实际数量会随切块参数变化。
SELECT (SELECT count(*) FROM knowledge_article a WHERE a.knowledge_base_id=$1)::bigint AS article_count,
       (SELECT count(*) FROM knowledge_file f WHERE f.knowledge_base_id=$1)::bigint AS file_count,
       count(c.id)::bigint AS chunk_count,
       COALESCE(sum(c.token_count),0)::bigint AS token_count
FROM knowledge_chunk c WHERE c.knowledge_base_id=$1;

-- name: DeleteKnowledgeBaseChunks :exec
DELETE FROM knowledge_chunk WHERE knowledge_base_id=$1;

-- name: ResetKnowledgeArticles :exec
UPDATE knowledge_article SET status='PENDING',attempt_count=0,chunk_count=0,token_count=0,
    next_attempt_at=$2,locked_by=NULL,locked_until=NULL,last_error=NULL
WHERE knowledge_base_id=$1;

-- name: ResetKnowledgeFiles :exec
UPDATE knowledge_file SET status='PENDING',attempt_count=0,chunk_count=0,token_count=0,
    next_attempt_at=$2,locked_by=NULL,locked_until=NULL,last_error=NULL
WHERE knowledge_base_id=$1;

-- name: SoftDeleteKnowledgeBase :exec
UPDATE knowledge_base SET is_deleted=true,status='DISABLED',reindex_started_at=NULL,updated_by=$2,updated_at=$3
WHERE id=$1 AND NOT is_deleted;

-- name: SoftDeleteKnowledgeCategories :exec
UPDATE knowledge_category SET is_deleted=true,updated_by=$2,updated_at=$3 WHERE knowledge_base_id=$1 AND NOT is_deleted;

-- name: DeleteKnowledgeArticles :exec
DELETE FROM knowledge_article WHERE knowledge_base_id=$1;

-- name: DeleteKnowledgeFiles :many
-- 返回需要在事务提交后从文件存储删除的原件路径。
DELETE FROM knowledge_file WHERE knowledge_base_id=$1 RETURNING storage_key;
