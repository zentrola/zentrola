-- +goose Up
-- 知识库在后台调用向量模型（切块向量化、检索时的问题向量化）没有成员或应用作为调用方。
-- 为了让现有的额度、计费核算和成本查询（均按 principal 关联）照常覆盖这部分用量，
-- 内置一个 SYSTEM 类型的主体“知识库”承接这些调用，并用 knowledge_base_id 区分具体知识库。
-- SYSTEM 主体不能登录、不能签发 Key、不能加入分组，成员与应用的管理查询都按类型过滤，不会列出它。
ALTER TABLE principal
    DROP CONSTRAINT principal_principal_type_check,
    ADD CONSTRAINT principal_principal_type_check CHECK (principal_type IN ('MEMBER', 'APPLICATION', 'SYSTEM'));
COMMENT ON COLUMN principal.principal_type IS '主体类型：MEMBER=成员；APPLICATION=应用；SYSTEM=平台内置主体，承接知识库等后台调用，不能调用网关';

CREATE UNIQUE INDEX uk_principal_system ON principal (principal_type)
    WHERE principal_type = 'SYSTEM' AND NOT is_deleted;
COMMENT ON INDEX uk_principal_system IS '平台内置主体只有一个（知识库），由迁移创建，应用按类型读取';

INSERT INTO principal (id, principal_type, name, remark, status, created_by, updated_by, created_at, updated_at)
VALUES (nextval('zentrola_global_id_seq'), 'SYSTEM', '知识库', '平台内置主体：知识库向量化与检索产生的模型调用记在其名下',
        'ACTIVE', 'system', 'system', now(), now());

-- 新列全部为 NULL、历史记录都是 MODEL_GATEWAY，必然满足新约束；约束以 NOT VALID 添加，
-- 只校验新写入的记录，避免迁移时全表扫描用量事实表。按知识库查询的索引在 00069 中并发创建。
ALTER TABLE usage_record
    ADD COLUMN knowledge_base_id BIGINT,
    ADD CONSTRAINT usage_record_knowledge_base_id_check CHECK (knowledge_base_id > 0) NOT VALID,
    DROP CONSTRAINT usage_record_usage_scene_check,
    ADD CONSTRAINT usage_record_usage_scene_check CHECK (usage_scene IN ('MODEL_GATEWAY', 'KNOWLEDGE_BASE')) NOT VALID,
    ADD CONSTRAINT ck_usage_record_scene_knowledge_base CHECK (
        (usage_scene = 'KNOWLEDGE_BASE' AND knowledge_base_id IS NOT NULL)
        OR
        (usage_scene <> 'KNOWLEDGE_BASE' AND knowledge_base_id IS NULL)
    ) NOT VALID;

COMMENT ON COLUMN usage_record.usage_scene IS '使用场景：MODEL_GATEWAY=模型网关调用；KNOWLEDGE_BASE=知识库后台调用（主体为 SYSTEM 主体）';
COMMENT ON COLUMN usage_record.knowledge_base_id IS '知识库 ID；仅知识库后台调用（切块向量化、检索问题向量化）有值';
COMMENT ON CONSTRAINT ck_usage_record_scene_knowledge_base ON usage_record IS '知识库场景必须记录知识库 ID，其他场景不得记录';

-- +goose Down
-- 已存在知识库用量时拒绝回滚，避免删除内置主体后历史用量失去归属。
-- +goose StatementBegin
DO $$ BEGIN
IF EXISTS (SELECT 1 FROM usage_record WHERE usage_scene = 'KNOWLEDGE_BASE')
   OR EXISTS (SELECT 1 FROM usage_record u JOIN principal p ON p.id = u.principal_id WHERE p.principal_type = 'SYSTEM') THEN
    RAISE EXCEPTION 'Cannot remove knowledge base usage while knowledge base usage records exist';
END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE usage_record
    DROP CONSTRAINT ck_usage_record_scene_knowledge_base,
    DROP CONSTRAINT usage_record_usage_scene_check,
    ADD CONSTRAINT usage_record_usage_scene_check CHECK (usage_scene IN ('MODEL_GATEWAY')) NOT VALID,
    DROP COLUMN knowledge_base_id;
COMMENT ON COLUMN usage_record.usage_scene IS '使用场景：MODEL_GATEWAY=模型网关调用';
DELETE FROM monthly_token_usage
WHERE scope_type = 'PRINCIPAL' AND scope_id IN (SELECT id FROM principal WHERE principal_type = 'SYSTEM');
DELETE FROM principal WHERE principal_type = 'SYSTEM';
DROP INDEX uk_principal_system;
ALTER TABLE principal
    DROP CONSTRAINT principal_principal_type_check,
    ADD CONSTRAINT principal_principal_type_check CHECK (principal_type IN ('MEMBER', 'APPLICATION'));
COMMENT ON COLUMN principal.principal_type IS '主体类型：MEMBER=成员；APPLICATION=应用';
