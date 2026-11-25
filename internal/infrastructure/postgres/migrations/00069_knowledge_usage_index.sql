-- +goose NO TRANSACTION

-- +goose Up
-- 按知识库统计向量化用量；只索引知识库场景的记录，并发创建，不阻塞网关写入用量。
DROP INDEX CONCURRENTLY IF EXISTS ix_usage_record_knowledge_base_time;
CREATE INDEX CONCURRENTLY ix_usage_record_knowledge_base_time
    ON usage_record (knowledge_base_id, started_at DESC)
    WHERE knowledge_base_id IS NOT NULL;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS ix_usage_record_knowledge_base_time;
