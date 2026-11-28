-- +goose Up
ALTER TABLE knowledge_base
    ADD COLUMN rerank_model_id BIGINT REFERENCES model(id);
CREATE INDEX ix_knowledge_base_rerank_model ON knowledge_base (rerank_model_id)
    WHERE NOT is_deleted AND rerank_model_id IS NOT NULL;
COMMENT ON COLUMN knowledge_base.rerank_model_id IS '可选的重排序逻辑模型；只影响检索，不触发重新向量化';

ALTER TABLE usage_record DROP CONSTRAINT usage_record_client_protocol_check;
ALTER TABLE usage_record ADD CONSTRAINT usage_record_client_protocol_check
    CHECK (client_protocol IN ('OPENAI_CHAT', 'OPENAI_RESPONSES', 'OPENAI_IMAGES', 'OPENAI_EMBEDDINGS', 'OPENAI_RERANK', 'ANTHROPIC_MESSAGES')) NOT VALID;
COMMENT ON COLUMN usage_record.client_protocol IS '客户端协议：OPENAI_CHAT=Chat Completions；OPENAI_RESPONSES=Responses；OPENAI_IMAGES=Images；OPENAI_EMBEDDINGS=Embeddings；OPENAI_RERANK=Rerank；ANTHROPIC_MESSAGES=Messages';

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
IF EXISTS (SELECT 1 FROM usage_record WHERE client_protocol='OPENAI_RERANK') THEN
    RAISE EXCEPTION 'Cannot remove OPENAI_RERANK while usage records still reference it';
END IF;
IF EXISTS (SELECT 1 FROM knowledge_base WHERE rerank_model_id IS NOT NULL) THEN
    RAISE EXCEPTION 'Cannot remove rerank model while knowledge bases use it';
END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE usage_record DROP CONSTRAINT usage_record_client_protocol_check;
ALTER TABLE usage_record ADD CONSTRAINT usage_record_client_protocol_check
    CHECK (client_protocol IN ('OPENAI_CHAT', 'OPENAI_RESPONSES', 'OPENAI_IMAGES', 'OPENAI_EMBEDDINGS', 'ANTHROPIC_MESSAGES')) NOT VALID;
COMMENT ON COLUMN usage_record.client_protocol IS '客户端协议：OPENAI_CHAT=Chat Completions；OPENAI_RESPONSES=Responses；OPENAI_IMAGES=Images；OPENAI_EMBEDDINGS=Embeddings；ANTHROPIC_MESSAGES=Messages';
DROP INDEX ix_knowledge_base_rerank_model;
ALTER TABLE knowledge_base DROP COLUMN rerank_model_id;
