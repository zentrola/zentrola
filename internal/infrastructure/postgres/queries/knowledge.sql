-- name: KnowledgeBases :many
SELECT kb.id,kb.status,kb.name,kb.description,kb.embedding_model_id,m.model_code AS embedding_model_code,
       m.display_name AS embedding_model_name,kb.rerank_model_id,
       rm.model_code AS rerank_model_code,rm.display_name AS rerank_model_name,kb.max_vector_distance,
       kb.vision_model_id,vm.model_code AS vision_model_code,vm.display_name AS vision_model_name,
       kb.embedding_dimensions,kb.embedding_version,
       kb.chunk_target_tokens,kb.chunk_max_tokens,kb.chunk_overlap_tokens,kb.chunk_config_version,
       kb.reindex_started_at,kb.created_at,kb.updated_at,
       (SELECT count(*) FROM knowledge_article a WHERE a.knowledge_base_id=kb.id)::bigint AS article_count,
       (SELECT count(*) FROM knowledge_file f WHERE f.knowledge_base_id=kb.id)::bigint AS file_count,
       (SELECT count(*) FROM knowledge_chunk c WHERE c.knowledge_base_id=kb.id)::bigint AS chunk_count,
       ((SELECT count(*) FROM knowledge_article a WHERE a.knowledge_base_id=kb.id AND a.status IN ('PENDING','PROCESSING'))
        + (SELECT count(*) FROM knowledge_file f WHERE f.knowledge_base_id=kb.id AND f.status IN ('PENDING','PROCESSING')))::bigint AS pending_count,
       ((SELECT count(*) FROM knowledge_article a WHERE a.knowledge_base_id=kb.id AND a.status='FAILED')
        + (SELECT count(*) FROM knowledge_file f WHERE f.knowledge_base_id=kb.id AND f.status='FAILED'))::bigint AS failed_count,
       -- 授权了该知识库的分组（只读展示）：未删除的授权与分组，按分组 ID 倒序。
       COALESCE((SELECT jsonb_agg(jsonb_build_object('id', g.id::text, 'name', g.group_name, 'status', g.status) ORDER BY g.id DESC)
                 FROM principal_group_knowledge_base_permission p
                 JOIN principal_group g ON g.id=p.group_id AND NOT g.is_deleted
                 WHERE p.knowledge_base_id=kb.id AND NOT p.is_deleted), '[]'::jsonb)::text AS authorized_groups
FROM knowledge_base kb
JOIN model m ON m.id=kb.embedding_model_id
LEFT JOIN model rm ON rm.id=kb.rerank_model_id
LEFT JOIN model vm ON vm.id=kb.vision_model_id
WHERE NOT kb.is_deleted
  AND (sqlc.arg(status)::text = '' OR kb.status = sqlc.arg(status)::text)
  AND (sqlc.arg(name_pattern)::text = '' OR kb.name ILIKE sqlc.arg(name_pattern)::text ESCAPE '\')
  AND (kb.id < sqlc.arg(after_id) OR sqlc.arg(after_id) = 0)
ORDER BY kb.id DESC
LIMIT sqlc.arg(page_limit);

-- name: CountKnowledgeBases :one
SELECT count(*)::bigint FROM knowledge_base
WHERE NOT is_deleted AND (sqlc.arg(status)::text = '' OR status = sqlc.arg(status)::text)
  AND (sqlc.arg(name_pattern)::text = '' OR name ILIKE sqlc.arg(name_pattern)::text ESCAPE '\');

-- name: KnowledgeBase :one
SELECT kb.id,kb.status,kb.name,kb.description,kb.embedding_model_id,m.model_code AS embedding_model_code,
       m.display_name AS embedding_model_name,kb.rerank_model_id,
       rm.model_code AS rerank_model_code,rm.display_name AS rerank_model_name,kb.max_vector_distance,
       kb.vision_model_id,vm.model_code AS vision_model_code,vm.display_name AS vision_model_name,
       kb.embedding_dimensions,kb.embedding_version,
       kb.chunk_target_tokens,kb.chunk_max_tokens,kb.chunk_overlap_tokens,kb.chunk_config_version,
       kb.reindex_started_at,kb.created_at,kb.updated_at,
       (SELECT count(*) FROM knowledge_article a WHERE a.knowledge_base_id=kb.id)::bigint AS article_count,
       (SELECT count(*) FROM knowledge_file f WHERE f.knowledge_base_id=kb.id)::bigint AS file_count,
       (SELECT count(*) FROM knowledge_chunk c WHERE c.knowledge_base_id=kb.id)::bigint AS chunk_count,
       ((SELECT count(*) FROM knowledge_article a WHERE a.knowledge_base_id=kb.id AND a.status IN ('PENDING','PROCESSING'))
        + (SELECT count(*) FROM knowledge_file f WHERE f.knowledge_base_id=kb.id AND f.status IN ('PENDING','PROCESSING')))::bigint AS pending_count,
       ((SELECT count(*) FROM knowledge_article a WHERE a.knowledge_base_id=kb.id AND a.status='FAILED')
        + (SELECT count(*) FROM knowledge_file f WHERE f.knowledge_base_id=kb.id AND f.status='FAILED'))::bigint AS failed_count,
       -- 授权了该知识库的分组（只读展示）：未删除的授权与分组，按分组 ID 倒序。
       COALESCE((SELECT jsonb_agg(jsonb_build_object('id', g.id::text, 'name', g.group_name, 'status', g.status) ORDER BY g.id DESC)
                 FROM principal_group_knowledge_base_permission p
                 JOIN principal_group g ON g.id=p.group_id AND NOT g.is_deleted
                 WHERE p.knowledge_base_id=kb.id AND NOT p.is_deleted), '[]'::jsonb)::text AS authorized_groups
FROM knowledge_base kb
JOIN model m ON m.id=kb.embedding_model_id
LEFT JOIN model rm ON rm.id=kb.rerank_model_id
LEFT JOIN model vm ON vm.id=kb.vision_model_id
WHERE kb.id=$1 AND NOT kb.is_deleted;

-- name: LockKnowledgeBase :one
-- 修改配置、状态或删除前锁定知识库记录，避免与 worker 的完成判定交错。
SELECT * FROM knowledge_base WHERE id=$1 AND NOT is_deleted FOR UPDATE;

-- name: KnowledgeEmbeddingModel :one
SELECT m.id,m.status,m.model_type,m.display_name,m.embedding_dimensions,m.supports_custom_dimensions,m.max_input_tokens,
       (SELECT count(*) FROM provider_model pm WHERE pm.model_id=m.id AND NOT pm.is_deleted)::bigint AS mapping_count
FROM model m WHERE m.id=$1 AND NOT m.is_deleted;

-- name: KnowledgeRerankModel :one
-- 重排序只走 OpenAI 兼容端点，订阅凭证不支持重排序，因此只统计有已启用 API Key 凭证的服务商映射。
SELECT m.id,m.status,m.model_type,
       (SELECT count(DISTINCT pm.id) FROM provider_model pm JOIN provider p ON p.id=pm.provider_id
        JOIN provider_endpoint pe ON pe.provider_id=p.id AND pe.protocol_type='OPENAI'
        WHERE pm.model_id=m.id AND NOT pm.is_deleted AND NOT p.is_deleted AND p.status='ACTIVE'
          AND EXISTS (SELECT 1 FROM provider_credential r WHERE r.provider_id=p.id AND NOT r.is_deleted
                      AND r.is_enabled AND r.auth_type='API_KEY'))::bigint AS mapping_count
FROM model m WHERE m.id=$1 AND NOT m.is_deleted;

-- name: KnowledgeVisionModel :one
-- 视觉模型按对话协议调用，允许 OpenAI 与 Anthropic 端点，因此只统计有这两类端点和已启用凭证的服务商映射。
SELECT m.id,m.status,m.model_type,(m.input_modalities @> '["IMAGE"]'::jsonb)::boolean AS supports_image,
       (SELECT count(DISTINCT pm.id) FROM provider_model pm JOIN provider p ON p.id=pm.provider_id
        JOIN provider_endpoint pe ON pe.provider_id=p.id AND pe.protocol_type IN ('OPENAI','ANTHROPIC')
        WHERE pm.model_id=m.id AND NOT pm.is_deleted AND NOT p.is_deleted AND p.status='ACTIVE'
          AND EXISTS (SELECT 1 FROM provider_credential r WHERE r.provider_id=p.id AND NOT r.is_deleted
                      AND r.is_enabled))::bigint AS mapping_count
FROM model m WHERE m.id=$1 AND NOT m.is_deleted;

-- name: CreateKnowledgeBase :exec
INSERT INTO knowledge_base(id,status,name,description,embedding_model_id,rerank_model_id,max_vector_distance,vision_model_id,
    embedding_dimensions,chunk_target_tokens,chunk_max_tokens,chunk_overlap_tokens,created_by,updated_by,created_at,updated_at)
VALUES($1,'READY',$2,$3,$4,sqlc.narg(rerank_model_id),sqlc.arg(max_vector_distance),sqlc.narg(vision_model_id),$5,$6,$7,$8,$9,$9,$10,$10);

-- name: UpdateKnowledgeBaseVision :exec
UPDATE knowledge_base SET vision_model_id=sqlc.narg(vision_model_id),updated_by=sqlc.arg(updated_by),updated_at=sqlc.arg(updated_at)
WHERE id=sqlc.arg(id) AND NOT is_deleted;

-- name: UpdateKnowledgeBaseRetrieval :exec
UPDATE knowledge_base SET rerank_model_id=sqlc.narg(rerank_model_id),max_vector_distance=sqlc.arg(max_vector_distance),
    updated_by=sqlc.arg(updated_by),updated_at=sqlc.arg(updated_at)
WHERE id=sqlc.arg(id) AND NOT is_deleted;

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

-- 文件 -------------------------------------------------------------------------

-- name: KnowledgeFile :one
-- 不读取正文；预览正文使用单独的查询。
SELECT f.id,f.knowledge_base_id,f.category_id,f.status,f.title,f.file_name,f.file_type,f.file_size,f.file_hash,
       f.page_count,f.content_size,f.sort_order,f.chunk_count,f.token_count,f.attempt_count,f.last_error,
       f.parsed_at,f.processed_at,f.created_at,f.updated_at
FROM knowledge_file f WHERE f.id=$1;

-- name: KnowledgeFileDetail :one
-- 详情含正文（md/txt 为解码后的原文，PDF 为解析出的文字，未解析时为空），用于预览。
SELECT f.id,f.knowledge_base_id,f.category_id,f.status,f.title,f.file_name,f.file_type,f.file_size,f.file_hash,
       f.page_count,f.content_size,f.sort_order,f.chunk_count,f.token_count,f.attempt_count,f.last_error,
       f.parsed_at,f.processed_at,f.created_at,f.updated_at,f.content,f.content_hash,f.failed_page_count
FROM knowledge_file f WHERE f.id=$1;

-- name: KnowledgeFilePages :many
-- PDF 逐页解析结果，按页码排序；解析版本 3 之前的文件没有记录。
SELECT p.page_no,p.source,p.status,p.text_chars,p.garbled_ratio,p.image_coverage,p.invisible_text,
       char_length(p.content)::integer AS content_chars,p.last_error,p.parser_version,
       p.model_id,m.model_code,m.display_name AS model_name,p.input_tokens,p.output_tokens
FROM knowledge_file_page p LEFT JOIN model m ON m.id=p.model_id
WHERE p.knowledge_file_id=$1 ORDER BY p.page_no;

-- name: KnowledgeFileSource :one
-- 下载所需的来源：PDF 读原件，md/txt 返回入库的正文。
SELECT f.id,f.file_name,f.file_type,f.file_hash,f.storage_driver,f.storage_key,f.content,f.content_hash,f.created_at
FROM knowledge_file f WHERE f.id=$1;

-- name: KnowledgeFiles :many
-- 列表不读取正文；category_path 非空时按分类子树过滤；关键字同时匹配文件名与标题。
SELECT f.id,f.knowledge_base_id,f.category_id,f.status,f.title,f.file_name,f.file_type,f.file_size,f.file_hash,
       f.page_count,f.content_size,f.sort_order,f.chunk_count,f.token_count,f.attempt_count,f.last_error,
       f.parsed_at,f.processed_at,f.created_at,f.updated_at
FROM knowledge_file f
WHERE f.knowledge_base_id=sqlc.arg(knowledge_base_id)
  AND (sqlc.arg(status)::text = '' OR f.status = sqlc.arg(status)::text)
  AND (sqlc.arg(file_type)::text = '' OR f.file_type = sqlc.arg(file_type)::text)
  AND (sqlc.arg(name_pattern)::text = '' OR f.file_name ILIKE sqlc.arg(name_pattern)::text ESCAPE '\'
       OR f.title ILIKE sqlc.arg(name_pattern)::text ESCAPE '\')
  AND (sqlc.arg(category_path)::text = '' OR f.category_id IN (
        SELECT c.id FROM knowledge_category c
        WHERE c.knowledge_base_id=sqlc.arg(knowledge_base_id) AND NOT c.is_deleted
          AND starts_with(c.path, sqlc.arg(category_path)::text)))
  AND (f.id < sqlc.arg(after_id) OR sqlc.arg(after_id) = 0)
ORDER BY f.id DESC
LIMIT sqlc.arg(page_limit);

-- name: CountKnowledgeFiles :one
SELECT count(*)::bigint FROM knowledge_file f
WHERE f.knowledge_base_id=sqlc.arg(knowledge_base_id)
  AND (sqlc.arg(status)::text = '' OR f.status = sqlc.arg(status)::text)
  AND (sqlc.arg(file_type)::text = '' OR f.file_type = sqlc.arg(file_type)::text)
  AND (sqlc.arg(name_pattern)::text = '' OR f.file_name ILIKE sqlc.arg(name_pattern)::text ESCAPE '\'
       OR f.title ILIKE sqlc.arg(name_pattern)::text ESCAPE '\')
  AND (sqlc.arg(category_path)::text = '' OR f.category_id IN (
        SELECT c.id FROM knowledge_category c
        WHERE c.knowledge_base_id=sqlc.arg(knowledge_base_id) AND NOT c.is_deleted
          AND starts_with(c.path, sqlc.arg(category_path)::text)));

-- name: KnowledgeFileBaseID :one
SELECT knowledge_base_id FROM knowledge_file WHERE id=$1;

-- name: LockKnowledgeFile :one
SELECT id,knowledge_base_id,category_id,status,title,file_name,sort_order,file_type
FROM knowledge_file WHERE id=$1 FOR UPDATE;

-- name: UpdateKnowledgeFileInfo :exec
-- 文件内容只读，只能修改标题、分类与排序，不重新处理。
UPDATE knowledge_file SET title=sqlc.arg(title),category_id=sqlc.narg(category_id),sort_order=sqlc.arg(sort_order),
    updated_by=sqlc.arg(updated_by),updated_at=sqlc.arg(updated_at)
WHERE id=sqlc.arg(id);

-- name: MoveKnowledgeFileChunks :exec
UPDATE knowledge_chunk SET category_id=sqlc.narg(category_id),updated_at=sqlc.arg(updated_at)
WHERE knowledge_file_id=sqlc.arg(knowledge_file_id);

-- name: RetryKnowledgeFile :exec
-- PDF 还没有正文时，后台任务会先重新解析。
UPDATE knowledge_file SET status='PENDING',attempt_count=0,next_attempt_at=sqlc.arg(updated_at),last_error=NULL,
    updated_by=sqlc.arg(updated_by),updated_at=sqlc.arg(updated_at)
WHERE id=sqlc.arg(id) AND status='FAILED';

-- name: ReparseKnowledgeFile :execrows
-- 清空 PDF 的正文与解析结果并重新排队，后台任务会重新解析；旧切块保留到新结果写回时整体替换，期间仍可检索。
UPDATE knowledge_file SET status='PENDING',content=NULL,content_hash=NULL,content_size=NULL,parser_version=NULL,parsed_at=NULL,
    failed_page_count=0,attempt_count=0,next_attempt_at=sqlc.arg(updated_at),last_error=NULL,locked_by=NULL,locked_until=NULL,
    updated_by=sqlc.arg(updated_by),updated_at=sqlc.arg(updated_at)
WHERE id=sqlc.arg(id) AND status IN ('READY','FAILED') AND file_type='PDF';

-- name: DeleteKnowledgeFile :one
-- 切块随之级联删除；返回原件路径，事务提交后在路径锁内复核引用再清理。
DELETE FROM knowledge_file WHERE id=$1 RETURNING storage_key;

-- name: KnowledgeFileChunks :many
SELECT id,seq,heading_path,page_start,page_end,content,token_count,embedding_version,
       (embedding IS NOT NULL)::boolean AS embedded,created_at,updated_at
FROM knowledge_chunk WHERE knowledge_file_id=$1
ORDER BY seq;

-- name: KnowledgeDuplicateFiles :many
SELECT id,title,file_name,created_at FROM knowledge_file
WHERE knowledge_base_id=sqlc.arg(knowledge_base_id) AND file_hash=sqlc.arg(file_hash)
ORDER BY id
LIMIT sqlc.arg(row_limit);

-- name: CreateKnowledgeFile :exec
INSERT INTO knowledge_file(id,status,knowledge_base_id,category_id,title,file_name,file_type,file_size,file_hash,
    storage_driver,storage_key,content,content_hash,content_size,parser_version,parsed_at,
    next_attempt_at,created_by,updated_by,created_at,updated_at)
VALUES(sqlc.arg(id),'PENDING',sqlc.arg(knowledge_base_id),sqlc.narg(category_id),sqlc.arg(title),sqlc.arg(file_name),
       sqlc.arg(file_type),sqlc.arg(file_size),sqlc.arg(file_hash),sqlc.narg(storage_driver),sqlc.narg(storage_key),
       sqlc.narg(content),sqlc.narg(content_hash),sqlc.narg(content_size),sqlc.narg(parser_version),sqlc.narg(parsed_at),
       sqlc.arg(created_at),sqlc.arg(created_by),sqlc.arg(created_by),sqlc.arg(created_at),sqlc.arg(created_at));

-- name: KnowledgeStorageKeyReferenced :one
-- 原件按文件哈希命名，可能被同一知识库内的多条记录共用；只有不再被引用时才能删除。
SELECT EXISTS(SELECT 1 FROM knowledge_file WHERE storage_key=sqlc.arg(storage_key)::text)::boolean;

-- name: KnowledgeBaseExists :one
SELECT EXISTS(SELECT 1 FROM knowledge_base WHERE id=$1 AND NOT is_deleted)::boolean;

-- 分类 -------------------------------------------------------------------------

-- name: KnowledgeCategories :many
-- 返回整棵分类树的扁平列表，由调用方按 parent_id 组装；计数只统计直接下级与直接归属的文章、文件。
SELECT c.id,c.knowledge_base_id,c.parent_id,c.depth,c.name,c.sort_order,c.created_at,c.updated_at,
       (SELECT count(*) FROM knowledge_category s WHERE s.parent_id=c.id AND NOT s.is_deleted)::bigint AS child_count,
       (SELECT count(*) FROM knowledge_article a WHERE a.category_id=c.id)::bigint AS article_count,
       (SELECT count(*) FROM knowledge_file f WHERE f.category_id=c.id)::bigint AS file_count
FROM knowledge_category c
WHERE c.knowledge_base_id=$1 AND NOT c.is_deleted
ORDER BY c.depth, c.sort_order, c.id;

-- name: KnowledgeCategory :one
SELECT c.id,c.knowledge_base_id,c.parent_id,c.depth,c.name,c.sort_order,c.created_at,c.updated_at,
       (SELECT count(*) FROM knowledge_category s WHERE s.parent_id=c.id AND NOT s.is_deleted)::bigint AS child_count,
       (SELECT count(*) FROM knowledge_article a WHERE a.category_id=c.id)::bigint AS article_count,
       (SELECT count(*) FROM knowledge_file f WHERE f.category_id=c.id)::bigint AS file_count
FROM knowledge_category c
WHERE c.id=$1 AND NOT c.is_deleted;

-- name: KnowledgeCategoryRef :one
-- 校验引用的分类并取得物化路径；不加锁。
SELECT id,knowledge_base_id,parent_id,path,depth,name,sort_order
FROM knowledge_category WHERE id=$1 AND NOT is_deleted;

-- name: LockKnowledgeCategory :one
SELECT id,knowledge_base_id,parent_id,path,depth,name,sort_order
FROM knowledge_category WHERE id=$1 AND NOT is_deleted FOR UPDATE;

-- name: KnowledgeCategorySubtreeDepth :one
-- 子树（含自身）的最大层级；移动分类时据此判断移动后是否超过 3 级。
SELECT COALESCE(max(depth),0)::integer FROM knowledge_category
WHERE knowledge_base_id=sqlc.arg(knowledge_base_id) AND NOT is_deleted AND starts_with(path, sqlc.arg(path_prefix)::text);

-- name: CreateKnowledgeCategory :exec
INSERT INTO knowledge_category(id,knowledge_base_id,parent_id,path,depth,name,sort_order,created_by,updated_by,created_at,updated_at)
VALUES(sqlc.arg(id),sqlc.arg(knowledge_base_id),sqlc.narg(parent_id),sqlc.arg(path),sqlc.arg(depth),sqlc.arg(name),
       sqlc.arg(sort_order),sqlc.arg(created_by),sqlc.arg(created_by),sqlc.arg(created_at),sqlc.arg(created_at));

-- name: UpdateKnowledgeCategory :exec
UPDATE knowledge_category SET parent_id=sqlc.narg(parent_id),path=sqlc.arg(path),depth=sqlc.arg(depth),name=sqlc.arg(name),
    sort_order=sqlc.arg(sort_order),updated_by=sqlc.arg(updated_by),updated_at=sqlc.arg(updated_at)
WHERE id=sqlc.arg(id) AND NOT is_deleted;

-- name: MoveKnowledgeCategoryDescendants :exec
-- 移动分类后同步改写子孙分类的物化路径与层级（不含自身）。
UPDATE knowledge_category
SET path=sqlc.arg(new_prefix)::text || substr(path, length(sqlc.arg(old_prefix)::text)+1),
    depth=depth+sqlc.arg(depth_delta)::smallint,
    updated_by=sqlc.arg(updated_by),updated_at=sqlc.arg(updated_at)
WHERE knowledge_base_id=sqlc.arg(knowledge_base_id) AND NOT is_deleted
  AND id<>sqlc.arg(id) AND starts_with(path, sqlc.arg(old_prefix)::text);

-- name: KnowledgeCategoryUsage :one
SELECT (SELECT count(*) FROM knowledge_category s WHERE s.parent_id=$1 AND NOT s.is_deleted)::bigint AS child_count,
       (SELECT count(*) FROM knowledge_article a WHERE a.category_id=$1)::bigint AS article_count,
       (SELECT count(*) FROM knowledge_file f WHERE f.category_id=$1)::bigint AS file_count;

-- name: SoftDeleteKnowledgeCategory :exec
UPDATE knowledge_category SET is_deleted=true,updated_by=$2,updated_at=$3 WHERE id=$1 AND NOT is_deleted;

-- 文章 -------------------------------------------------------------------------

-- name: KnowledgeArticles :many
-- 列表不读取正文；category_path 非空时按分类子树过滤。
SELECT a.id,a.knowledge_base_id,a.category_id,a.status,a.title,a.byte_size,a.sort_order,a.chunk_count,a.token_count,
       a.attempt_count,a.last_error,a.processed_at,a.created_by,a.updated_by,a.created_at,a.updated_at
FROM knowledge_article a
WHERE a.knowledge_base_id=sqlc.arg(knowledge_base_id)
  AND (sqlc.arg(status)::text = '' OR a.status = sqlc.arg(status)::text)
  AND (sqlc.arg(title_pattern)::text = '' OR a.title ILIKE sqlc.arg(title_pattern)::text ESCAPE '\')
  AND (sqlc.arg(category_path)::text = '' OR a.category_id IN (
        SELECT c.id FROM knowledge_category c
        WHERE c.knowledge_base_id=sqlc.arg(knowledge_base_id) AND NOT c.is_deleted
          AND starts_with(c.path, sqlc.arg(category_path)::text)))
  AND (a.id < sqlc.arg(after_id) OR sqlc.arg(after_id) = 0)
ORDER BY a.id DESC
LIMIT sqlc.arg(page_limit);

-- name: CountKnowledgeArticles :one
SELECT count(*)::bigint FROM knowledge_article a
WHERE a.knowledge_base_id=sqlc.arg(knowledge_base_id)
  AND (sqlc.arg(status)::text = '' OR a.status = sqlc.arg(status)::text)
  AND (sqlc.arg(title_pattern)::text = '' OR a.title ILIKE sqlc.arg(title_pattern)::text ESCAPE '\')
  AND (sqlc.arg(category_path)::text = '' OR a.category_id IN (
        SELECT c.id FROM knowledge_category c
        WHERE c.knowledge_base_id=sqlc.arg(knowledge_base_id) AND NOT c.is_deleted
          AND starts_with(c.path, sqlc.arg(category_path)::text)));

-- name: KnowledgeArticle :one
SELECT a.id,a.knowledge_base_id,a.category_id,a.status,a.title,a.content,a.content_hash,a.byte_size,a.sort_order,
       a.chunk_count,a.token_count,a.attempt_count,a.last_error,a.processed_at,a.created_by,a.updated_by,a.created_at,a.updated_at
FROM knowledge_article a WHERE a.id=$1;

-- name: KnowledgeArticleBaseID :one
SELECT knowledge_base_id FROM knowledge_article WHERE id=$1;

-- name: LockKnowledgeArticle :one
SELECT id,knowledge_base_id,category_id,status,title,content_hash,byte_size,sort_order
FROM knowledge_article WHERE id=$1 FOR UPDATE;

-- name: CreateKnowledgeArticle :exec
INSERT INTO knowledge_article(id,status,knowledge_base_id,category_id,title,content,content_hash,byte_size,sort_order,
    next_attempt_at,created_by,updated_by,created_at,updated_at)
VALUES(sqlc.arg(id),'PENDING',sqlc.arg(knowledge_base_id),sqlc.narg(category_id),sqlc.arg(title),sqlc.arg(content),
       sqlc.arg(content_hash),sqlc.arg(byte_size),sqlc.arg(sort_order),sqlc.arg(created_at),
       sqlc.arg(created_by),sqlc.arg(created_by),sqlc.arg(created_at),sqlc.arg(created_at));

-- name: UpdateKnowledgeArticleInfo :exec
-- 只改标题、分类或排序，不重新处理。
UPDATE knowledge_article SET title=sqlc.arg(title),category_id=sqlc.narg(category_id),sort_order=sqlc.arg(sort_order),
    updated_by=sqlc.arg(updated_by),updated_at=sqlc.arg(updated_at)
WHERE id=sqlc.arg(id);

-- name: UpdateKnowledgeArticleContent :exec
-- 正文变化时重新排队；旧切块保留到 worker 用新正文替换为止，worker 写入前须核对 content_hash。
UPDATE knowledge_article SET title=sqlc.arg(title),category_id=sqlc.narg(category_id),sort_order=sqlc.arg(sort_order),
    content=sqlc.arg(content),content_hash=sqlc.arg(content_hash),byte_size=sqlc.arg(byte_size),
    status='PENDING',attempt_count=0,next_attempt_at=sqlc.arg(updated_at),locked_by=NULL,locked_until=NULL,last_error=NULL,
    updated_by=sqlc.arg(updated_by),updated_at=sqlc.arg(updated_at)
WHERE id=sqlc.arg(id);

-- name: RetryKnowledgeArticle :exec
UPDATE knowledge_article SET status='PENDING',attempt_count=0,next_attempt_at=sqlc.arg(updated_at),last_error=NULL,
    updated_by=sqlc.arg(updated_by),updated_at=sqlc.arg(updated_at)
WHERE id=sqlc.arg(id) AND status='FAILED';

-- name: DeleteKnowledgeArticle :exec
DELETE FROM knowledge_article WHERE id=$1;

-- name: MoveKnowledgeArticleChunks :exec
-- 切块冗余了来源的分类，移动文章时同步更新，无需重新向量化。
UPDATE knowledge_chunk SET category_id=sqlc.narg(category_id),updated_at=sqlc.arg(updated_at)
WHERE knowledge_article_id=sqlc.arg(knowledge_article_id);

-- name: KnowledgeArticleChunks :many
SELECT id,seq,heading_path,content,token_count,embedding_version,
       (embedding IS NOT NULL)::boolean AS embedded,created_at,updated_at
FROM knowledge_chunk WHERE knowledge_article_id=$1
ORDER BY seq;
