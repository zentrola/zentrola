-- +goose Up
-- 向量维度上限收紧到知识库 pgvector HNSW 索引上限 2000。支持自定义维度的存量模型按 2000 登记，
-- 与同步新模型时的默认规格一致；知识库维度本就不超过 2000，不受影响。
-- 不支持自定义维度且超过 2000 的模型无法改写，保留原值（应用只允许它们原样保留维度），因此列约束仍为 1～4000。
UPDATE model SET embedding_dimensions = 2000
WHERE model_type = 'EMBEDDING' AND supports_custom_dimensions AND embedding_dimensions > 2000;
COMMENT ON COLUMN model.embedding_dimensions IS '向量模型默认输出维度，新填写的值不超过 2000；不支持自定义维度的存量模型可保留 2000～4000 的原值；非向量模型为空';

-- +goose Down
-- 收紧前的原始维度没有保留，无法还原，只恢复列注释。
COMMENT ON COLUMN model.embedding_dimensions IS '向量模型默认输出维度；非向量模型为空';
