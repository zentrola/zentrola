-- +goose Up
-- 分组服务商授权：照搬分组模型授权，默认拒绝，多组授权取并集；成员与应用都通过所属分组获得权限。
-- 同一个模型可以映射到多个服务商，网关据此按调用方所属分组筛选候选服务商，
-- 让不同分组用同一个模型编码分别走官方与第三方中转。
-- 知识库向量化、重排序与视觉转写走内置 SYSTEM 主体、不属于任何分组，网关对这些内部调用不做本表过滤。
-- 删除分组或服务商时在同一事务内逻辑删除对应授权。
CREATE TABLE principal_group_provider_permission (
    id BIGINT NOT NULL CONSTRAINT principal_group_provider_permission_id_check CHECK (id > 0),
    is_deleted BOOLEAN NOT NULL DEFAULT FALSE,
    group_id BIGINT NOT NULL REFERENCES principal_group(id),
    provider_id BIGINT NOT NULL REFERENCES provider(id),
    created_by VARCHAR(64) NOT NULL
        CONSTRAINT principal_group_provider_permission_created_by_check CHECK (btrim(created_by) <> ''),
    updated_by VARCHAR(64) NOT NULL
        CONSTRAINT principal_group_provider_permission_updated_by_check CHECK (btrim(updated_by) <> ''),
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    CONSTRAINT principal_group_provider_permission_pkey PRIMARY KEY (id)
);
CREATE UNIQUE INDEX uk_principal_group_provider_permission
    ON principal_group_provider_permission (group_id, provider_id) WHERE NOT is_deleted;
CREATE INDEX ix_principal_group_provider_permission_provider
    ON principal_group_provider_permission (provider_id) WHERE NOT is_deleted;
COMMENT ON TABLE principal_group_provider_permission IS '分组服务商显式授权；默认拒绝，多组授权取并集，网关按调用方所属分组筛选候选服务商';
COMMENT ON COLUMN principal_group_provider_permission.id IS '主键，由应用侧生成的正数 64-bit ID';
COMMENT ON COLUMN principal_group_provider_permission.is_deleted IS '逻辑删除标识；删除后不可恢复';
COMMENT ON COLUMN principal_group_provider_permission.group_id IS '被授权分组 ID';
COMMENT ON COLUMN principal_group_provider_permission.provider_id IS '被授权服务商 ID';
COMMENT ON COLUMN principal_group_provider_permission.created_by IS '创建者引用：system、admin:<id> 或 principal:<id>';
COMMENT ON COLUMN principal_group_provider_permission.updated_by IS '更新者引用：system、admin:<id> 或 principal:<id>';
COMMENT ON COLUMN principal_group_provider_permission.created_at IS '创建时间，UTC';
COMMENT ON COLUMN principal_group_provider_permission.updated_at IS '更新时间，UTC';
COMMENT ON INDEX uk_principal_group_provider_permission IS '同一分组对同一服务商只保留一条有效授权';

-- 回填历史数据：给每个分组授权全部服务商，保持升级前后的路由行为一致。
-- 含已停用的服务商：停用的服务商本就不参与路由，漏掉授权会让它重新启用后该分组走不通。
INSERT INTO principal_group_provider_permission
    (id, group_id, provider_id, created_by, updated_by, created_at, updated_at)
SELECT nextval('zentrola_global_id_seq'), g.id, p.id, 'system', 'system', now(), now()
FROM principal_group g
CROSS JOIN provider p
WHERE NOT g.is_deleted AND NOT p.is_deleted;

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
    'GROUP_PROVIDER_GRANT','GROUP_PROVIDER_REVOKE',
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
    IF EXISTS (SELECT 1 FROM operation_log WHERE operation_type IN ('GROUP_PROVIDER_GRANT','GROUP_PROVIDER_REVOKE')) THEN
        RAISE EXCEPTION 'Cannot remove group provider audit types while such logs exist';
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
DROP TABLE principal_group_provider_permission;
