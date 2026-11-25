-- +goose Up
-- 模型按用途区分对话、向量化与重排序；向量模型额外声明输出维度和单次输入上限。
ALTER TABLE model
    ADD COLUMN model_type VARCHAR(32) NOT NULL DEFAULT 'CHAT'
        CONSTRAINT model_model_type_check CHECK (model_type IN ('CHAT', 'EMBEDDING', 'RERANK')),
    ADD COLUMN embedding_dimensions INTEGER
        CONSTRAINT model_embedding_dimensions_check CHECK (embedding_dimensions BETWEEN 1 AND 4000),
    ADD COLUMN supports_custom_dimensions BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN max_input_tokens INTEGER
        CONSTRAINT model_max_input_tokens_check CHECK (max_input_tokens > 0),
    ADD CONSTRAINT ck_model_embedding_spec CHECK (
        (model_type = 'EMBEDDING' AND embedding_dimensions IS NOT NULL)
        OR
        (model_type <> 'EMBEDDING' AND embedding_dimensions IS NULL AND NOT supports_custom_dimensions)
    );

COMMENT ON COLUMN model.model_type IS '模型用途：CHAT=对话；EMBEDDING=向量化；RERANK=重排序；存量模型回填为 CHAT';
COMMENT ON COLUMN model.embedding_dimensions IS '向量模型默认输出维度；非向量模型为空';
COMMENT ON COLUMN model.supports_custom_dimensions IS '向量模型是否支持通过 dimensions 参数指定输出维度；非向量模型固定为 FALSE';
COMMENT ON COLUMN model.max_input_tokens IS '单次输入最大 token 数；为空表示未知；知识库切块上限不得超过该值';
COMMENT ON CONSTRAINT ck_model_embedding_spec ON model IS '向量模型必须声明默认维度；非向量模型不得填写向量规格';

-- 输出类型对网关路由没有作用，也不适用于向量、重排序模型，随本迁移移除；
-- 输入类型保留，用于筛选支持图片输入的多模态模型。
ALTER TABLE model
    DROP CONSTRAINT ck_model_output_modalities,
    DROP COLUMN output_modalities,
    ALTER COLUMN input_modalities SET DEFAULT '["TEXT"]'::jsonb;
COMMENT ON COLUMN model.input_modalities IS '输入类型 JSON 数组：TEXT、IMAGE、AUDIO、VIDEO，非空且无重复；默认 ["TEXT"]；用于筛选多模态模型';

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM model WHERE NOT is_deleted AND model_type <> 'CHAT') THEN
        RAISE EXCEPTION 'Cannot remove model type while embedding or rerank models exist';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE model
    ALTER COLUMN input_modalities DROP DEFAULT,
    ADD COLUMN output_modalities JSONB NOT NULL DEFAULT '["TEXT"]'::jsonb
        CONSTRAINT ck_model_output_modalities CHECK (valid_model_modalities(output_modalities));
ALTER TABLE model ALTER COLUMN output_modalities DROP DEFAULT;
COMMENT ON COLUMN model.output_modalities IS '输出类型 JSON 数组：TEXT、IMAGE、AUDIO、VIDEO，非空且无重复';
COMMENT ON COLUMN model.input_modalities IS '输入类型 JSON 数组：TEXT、IMAGE、AUDIO、VIDEO，非空且无重复';
ALTER TABLE model
    DROP CONSTRAINT ck_model_embedding_spec,
    DROP COLUMN max_input_tokens,
    DROP COLUMN supports_custom_dimensions,
    DROP COLUMN embedding_dimensions,
    DROP COLUMN model_type;
