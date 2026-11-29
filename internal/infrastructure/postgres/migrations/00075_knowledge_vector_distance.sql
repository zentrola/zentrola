-- +goose Up
-- 向量检索的相关度阈值按知识库配置：余弦距离的分布随向量模型而不同，固定阈值会让部分模型漏掉相关内容。
ALTER TABLE knowledge_base
    ADD COLUMN max_vector_distance DOUBLE PRECISION NOT NULL DEFAULT 0.5
        CONSTRAINT knowledge_base_max_vector_distance_check CHECK (max_vector_distance > 0 AND max_vector_distance <= 2);
COMMENT ON COLUMN knowledge_base.max_vector_distance IS '检索时向量候选允许的最大余弦距离，超过的向量候选被过滤，关键词命中不受影响；只影响检索，不触发重新向量化';

-- +goose Down
ALTER TABLE knowledge_base DROP COLUMN max_vector_distance;
