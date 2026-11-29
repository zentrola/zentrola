-- +goose Up
-- 分组知识库授权：照搬分组模型授权，默认拒绝，多组授权取并集；成员与应用都通过所属分组获得权限。
-- 删除分组或知识库时在同一事务内逻辑删除对应授权。
CREATE TABLE principal_group_knowledge_base_permission (
    id BIGINT NOT NULL CONSTRAINT principal_group_knowledge_base_permission_id_check CHECK (id > 0),
    is_deleted BOOLEAN NOT NULL DEFAULT FALSE,
    group_id BIGINT NOT NULL REFERENCES principal_group(id),
    knowledge_base_id BIGINT NOT NULL REFERENCES knowledge_base(id),
    created_by VARCHAR(64) NOT NULL
        CONSTRAINT principal_group_knowledge_base_permission_created_by_check CHECK (btrim(created_by) <> ''),
    updated_by VARCHAR(64) NOT NULL
        CONSTRAINT principal_group_knowledge_base_permission_updated_by_check CHECK (btrim(updated_by) <> ''),
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    CONSTRAINT principal_group_knowledge_base_permission_pkey PRIMARY KEY (id)
);
CREATE UNIQUE INDEX uk_principal_group_knowledge_base_permission
    ON principal_group_knowledge_base_permission (group_id, knowledge_base_id) WHERE NOT is_deleted;
CREATE INDEX ix_principal_group_knowledge_base_permission_knowledge_base
    ON principal_group_knowledge_base_permission (knowledge_base_id) WHERE NOT is_deleted;
COMMENT ON TABLE principal_group_knowledge_base_permission IS '分组知识库显式授权；默认拒绝，多组授权取并集，组内成员和应用均可检索';
COMMENT ON COLUMN principal_group_knowledge_base_permission.id IS '主键，由应用侧生成的正数 64-bit ID';
COMMENT ON COLUMN principal_group_knowledge_base_permission.is_deleted IS '逻辑删除标识；删除后不可恢复';
COMMENT ON COLUMN principal_group_knowledge_base_permission.group_id IS '被授权分组 ID';
COMMENT ON COLUMN principal_group_knowledge_base_permission.knowledge_base_id IS '被授权知识库 ID';
COMMENT ON COLUMN principal_group_knowledge_base_permission.created_by IS '创建者引用：system、admin:<id> 或 principal:<id>';
COMMENT ON COLUMN principal_group_knowledge_base_permission.updated_by IS '更新者引用：system、admin:<id> 或 principal:<id>';
COMMENT ON COLUMN principal_group_knowledge_base_permission.created_at IS '创建时间，UTC';
COMMENT ON COLUMN principal_group_knowledge_base_permission.updated_at IS '更新时间，UTC';
COMMENT ON INDEX uk_principal_group_knowledge_base_permission IS '同一分组对同一知识库只保留一条有效授权';

-- 成员或应用用 Key 检索时，问题向量化与重排序记在调用方名下，场景仍为 KNOWLEDGE_BASE。
COMMENT ON COLUMN usage_record.usage_scene IS '使用场景：MODEL_GATEWAY=模型网关调用；KNOWLEDGE_BASE=知识库调用（后台处理与检索测试记在 SYSTEM 主体名下，成员或应用检索记在调用方名下）';
COMMENT ON COLUMN usage_record.knowledge_base_id IS '知识库 ID；仅知识库场景（切块向量化、检索时的问题向量化与重排序）有值';

-- 约束只放宽取值，历史记录必然满足，以 NOT VALID 添加。
ALTER TABLE operation_log DROP CONSTRAINT operation_log_operation_type_check;
ALTER TABLE operation_log ADD CONSTRAINT operation_log_operation_type_check CHECK (operation_type IN (
    'ADMIN_INITIALIZE','ADMIN_PASSWORD_RESET',
    'MEMBER_CREATE','MEMBER_UPDATE','MEMBER_DELETE','MEMBER_STATUS_CHANGE',
    'APPLICATION_CREATE','APPLICATION_UPDATE','APPLICATION_DELETE','APPLICATION_STATUS_CHANGE',
    'PRINCIPAL_TOKEN_QUOTA_ADD','PRINCIPAL_TOKEN_QUOTA_REMOVE',
    'ACCESS_KEY_CREATE','ACCESS_KEY_REVOKE','ACCESS_KEY_UPSTREAM_QUOTA_UPDATE','ACCESS_KEY_MEMBER_MANAGEMENT_UPDATE',
    'GROUP_CREATE','GROUP_UPDATE','GROUP_STATUS_CHANGE','GROUP_DELETE',
    'GROUP_TOKEN_QUOTA_ADD','GROUP_TOKEN_QUOTA_REMOVE',
    'GROUP_MEMBER_ADD','GROUP_MEMBER_REMOVE','GROUP_APPLICATION_ADD','GROUP_APPLICATION_REMOVE',
    'GROUP_MODEL_GRANT','GROUP_MODEL_REVOKE',
    'GROUP_KNOWLEDGE_BASE_GRANT','GROUP_KNOWLEDGE_BASE_REVOKE',
    'MODEL_CREATE','MODEL_UPDATE','MODEL_DELETE','MODEL_STATUS_CHANGE','MODEL_CATALOG_SYNC',
    'PROVIDER_CREATE','PROVIDER_UPDATE','PROVIDER_DELETE','PROVIDER_STATUS_CHANGE',
    'RESOURCE_CREATE','RESOURCE_CREDENTIAL_UPDATE','RESOURCE_CREDENTIAL_EXPORT','RESOURCE_STATUS_CHANGE',
    'RESOURCE_DELETE','RESOURCE_CONNECTION_TEST','RESOURCE_RATE_LIMIT_RESET','RESOURCE_PRICE_UPDATE',
    'RESOURCE_QUOTA_REFRESH',
    'LOGIN_SUCCESS','LOGIN_FAILED','LOGIN_LOCKED',
    'KNOWLEDGE_BASE_CREATE','KNOWLEDGE_BASE_UPDATE','KNOWLEDGE_BASE_RECONFIGURE','KNOWLEDGE_BASE_STATUS_CHANGE','KNOWLEDGE_BASE_DELETE',
    'KNOWLEDGE_CATEGORY_CREATE','KNOWLEDGE_CATEGORY_UPDATE','KNOWLEDGE_CATEGORY_DELETE',
    'KNOWLEDGE_ARTICLE_CREATE','KNOWLEDGE_ARTICLE_UPDATE','KNOWLEDGE_ARTICLE_DELETE','KNOWLEDGE_ARTICLE_RETRY',
    'KNOWLEDGE_FILE_UPLOAD','KNOWLEDGE_FILE_UPDATE','KNOWLEDGE_FILE_DELETE','KNOWLEDGE_FILE_RETRY'
)) NOT VALID;

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM operation_log WHERE operation_type IN ('GROUP_KNOWLEDGE_BASE_GRANT','GROUP_KNOWLEDGE_BASE_REVOKE')) THEN
        RAISE EXCEPTION 'Cannot remove group knowledge base audit types while such logs exist';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE operation_log DROP CONSTRAINT operation_log_operation_type_check;
ALTER TABLE operation_log ADD CONSTRAINT operation_log_operation_type_check CHECK (operation_type IN (
    'ADMIN_INITIALIZE','ADMIN_PASSWORD_RESET',
    'MEMBER_CREATE','MEMBER_UPDATE','MEMBER_DELETE','MEMBER_STATUS_CHANGE',
    'APPLICATION_CREATE','APPLICATION_UPDATE','APPLICATION_DELETE','APPLICATION_STATUS_CHANGE',
    'PRINCIPAL_TOKEN_QUOTA_ADD','PRINCIPAL_TOKEN_QUOTA_REMOVE',
    'ACCESS_KEY_CREATE','ACCESS_KEY_REVOKE','ACCESS_KEY_UPSTREAM_QUOTA_UPDATE','ACCESS_KEY_MEMBER_MANAGEMENT_UPDATE',
    'GROUP_CREATE','GROUP_UPDATE','GROUP_STATUS_CHANGE','GROUP_DELETE',
    'GROUP_TOKEN_QUOTA_ADD','GROUP_TOKEN_QUOTA_REMOVE',
    'GROUP_MEMBER_ADD','GROUP_MEMBER_REMOVE','GROUP_APPLICATION_ADD','GROUP_APPLICATION_REMOVE',
    'GROUP_MODEL_GRANT','GROUP_MODEL_REVOKE',
    'MODEL_CREATE','MODEL_UPDATE','MODEL_DELETE','MODEL_STATUS_CHANGE','MODEL_CATALOG_SYNC',
    'PROVIDER_CREATE','PROVIDER_UPDATE','PROVIDER_DELETE','PROVIDER_STATUS_CHANGE',
    'RESOURCE_CREATE','RESOURCE_CREDENTIAL_UPDATE','RESOURCE_CREDENTIAL_EXPORT','RESOURCE_STATUS_CHANGE',
    'RESOURCE_DELETE','RESOURCE_CONNECTION_TEST','RESOURCE_RATE_LIMIT_RESET','RESOURCE_PRICE_UPDATE',
    'RESOURCE_QUOTA_REFRESH',
    'LOGIN_SUCCESS','LOGIN_FAILED','LOGIN_LOCKED',
    'KNOWLEDGE_BASE_CREATE','KNOWLEDGE_BASE_UPDATE','KNOWLEDGE_BASE_RECONFIGURE','KNOWLEDGE_BASE_STATUS_CHANGE','KNOWLEDGE_BASE_DELETE',
    'KNOWLEDGE_CATEGORY_CREATE','KNOWLEDGE_CATEGORY_UPDATE','KNOWLEDGE_CATEGORY_DELETE',
    'KNOWLEDGE_ARTICLE_CREATE','KNOWLEDGE_ARTICLE_UPDATE','KNOWLEDGE_ARTICLE_DELETE','KNOWLEDGE_ARTICLE_RETRY',
    'KNOWLEDGE_FILE_UPLOAD','KNOWLEDGE_FILE_UPDATE','KNOWLEDGE_FILE_DELETE','KNOWLEDGE_FILE_RETRY'
)) NOT VALID;
COMMENT ON COLUMN usage_record.usage_scene IS '使用场景：MODEL_GATEWAY=模型网关调用；KNOWLEDGE_BASE=知识库后台调用（主体为 SYSTEM 主体）';
COMMENT ON COLUMN usage_record.knowledge_base_id IS '知识库 ID；仅知识库后台调用（切块向量化、检索问题向量化）有值';
DROP TABLE principal_group_knowledge_base_permission;
