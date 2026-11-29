-- +goose Up
-- 新约束只放宽取值范围，历史记录必然满足；以 NOT VALID 添加，避免迁移时全表扫描用量事实表。
ALTER TABLE usage_record DROP CONSTRAINT usage_record_client_protocol_check;
ALTER TABLE usage_record ADD CONSTRAINT usage_record_client_protocol_check
    CHECK (client_protocol IN ('OPENAI_CHAT', 'OPENAI_RESPONSES', 'OPENAI_IMAGES', 'OPENAI_EMBEDDINGS', 'ANTHROPIC_MESSAGES')) NOT VALID;
COMMENT ON COLUMN usage_record.client_protocol IS '客户端协议：OPENAI_CHAT=Chat Completions；OPENAI_RESPONSES=Responses；OPENAI_IMAGES=Images；OPENAI_EMBEDDINGS=Embeddings；ANTHROPIC_MESSAGES=Messages';

-- +goose Down
-- 已存在 Embeddings 用量记录时拒绝回滚，避免把合法历史数据变成违反约束的数据。
-- +goose StatementBegin
DO $$ BEGIN
IF EXISTS (SELECT 1 FROM usage_record WHERE client_protocol='OPENAI_EMBEDDINGS') THEN
    RAISE EXCEPTION 'Cannot remove OPENAI_EMBEDDINGS while usage records still reference it';
END IF;
END $$;
-- +goose StatementEnd
-- 上面已确认没有 Embeddings 记录，收窄后的约束同样以 NOT VALID 添加。
ALTER TABLE usage_record DROP CONSTRAINT usage_record_client_protocol_check;
ALTER TABLE usage_record ADD CONSTRAINT usage_record_client_protocol_check
    CHECK (client_protocol IN ('OPENAI_CHAT', 'OPENAI_RESPONSES', 'OPENAI_IMAGES', 'ANTHROPIC_MESSAGES')) NOT VALID;
COMMENT ON COLUMN usage_record.client_protocol IS '客户端协议：OPENAI_CHAT=Chat Completions；OPENAI_RESPONSES=Responses；OPENAI_IMAGES=Images；ANTHROPIC_MESSAGES=Messages';
