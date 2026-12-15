-- name: GatewayIdentityActive :one
SELECT EXISTS (SELECT 1 FROM principal_access_key k
JOIN principal p ON p.id=k.principal_id
WHERE k.id=sqlc.arg(access_key_id) AND k.principal_id=sqlc.arg(principal_id)
AND NOT k.is_deleted AND k.status='ACTIVE' AND k.revoked_at IS NULL AND (k.expires_at IS NULL OR k.expires_at>now())
AND NOT p.is_deleted AND p.status='ACTIVE' AND p.principal_type IN ('MEMBER','APPLICATION'));

-- name: GatewayModel :one
SELECT id,model_code,display_name,status,model_type FROM model WHERE model_code=$1 AND NOT is_deleted;

-- name: GatewayTokenQuotaConfiguration :one
SELECT p.monthly_token_limit,
       COALESCE(
           jsonb_agg(DISTINCT jsonb_build_object('id', g.id, 'limit', g.monthly_token_limit))
               FILTER (WHERE permission.group_id IS NOT NULL),
           '[]'::jsonb
       )::text AS group_quotas
FROM principal p
LEFT JOIN principal_group_membership membership
    ON membership.principal_id=p.id AND NOT membership.is_deleted
LEFT JOIN principal_group g
    ON g.id=membership.group_id AND NOT g.is_deleted AND g.status='ACTIVE'
LEFT JOIN principal_group_model_permission permission
    ON permission.group_id=g.id AND permission.model_id=sqlc.arg(model_id) AND NOT permission.is_deleted
WHERE p.id=sqlc.arg(principal_id) AND NOT p.is_deleted
GROUP BY p.id, p.monthly_token_limit;

-- name: GatewayCandidates :many
-- 按调用方所属分组筛选候选服务商：Default Deny，多组取并集。
-- principal_id 传 0 表示知识库向量化、重排序与视觉转写等内部调用，这些调用走内置 SYSTEM 主体、
-- 不属于任何分组，不做分组服务商过滤。
WITH allowed_provider AS (
    SELECT DISTINCT permission.provider_id
    FROM principal_group_membership membership
    JOIN principal_group g
        ON g.id=membership.group_id AND NOT g.is_deleted AND g.status='ACTIVE'
    JOIN principal_group_provider_permission permission
        ON permission.group_id=g.id AND NOT permission.is_deleted
    WHERE membership.principal_id=sqlc.arg(principal_id) AND NOT membership.is_deleted
)
SELECT pm.id AS provider_model_id,pm.provider_id,p.provider_name,pm.upstream_model_code,pe.base_url,pe.protocol_type,pe.network_scope,
       p.proxy_enabled,p.proxy_url_ciphertext,p.proxy_url_nonce,p.proxy_url_key_version,
       p.proxy_headers_ciphertext,p.proxy_headers_nonce,p.proxy_headers_key_version,
       r.id AS resource_id,r.auth_type,r.auth_adapter,r.subscription_type,r.priority AS resource_priority,r.expires_at,
       r.quota_status,r.quota_checked_at,r.quota_resets_at,r.credential_refreshed_at,r.credential_expires_at,
       r.credential_ciphertext,r.credential_nonce,r.key_version
FROM provider_model pm
JOIN provider p ON p.id=pm.provider_id
JOIN provider_endpoint pe ON pe.provider_id=p.id AND pe.protocol_type IN ('OPENAI','ANTHROPIC')
JOIN provider_credential r ON r.provider_id=p.id
    AND NOT r.is_deleted AND r.is_enabled AND r.runtime_status='HEALTHY'
    AND (r.effective_at IS NULL OR r.effective_at<=now())
    AND (r.expires_at IS NULL OR r.expires_at>now())
    AND (r.auth_type='API_KEY' OR r.quota_status IN ('AVAILABLE','NEAR_LIMIT')
         OR (r.quota_status='EXHAUSTED' AND r.quota_resets_at IS NOT NULL AND r.quota_resets_at<=now()))
WHERE pm.model_id=sqlc.arg(model_id) AND NOT pm.is_deleted
  AND NOT p.is_deleted AND p.status='ACTIVE'
  AND (sqlc.arg(principal_id)::bigint=0 OR pm.provider_id IN (SELECT provider_id FROM allowed_provider))
ORDER BY pm.priority,pm.provider_id,
    CASE WHEN pe.protocol_type=sqlc.arg(preferred_protocol) THEN 0 ELSE 1 END,
    CASE WHEN r.auth_type='SUBSCRIPTION' THEN 0 ELSE 1 END,
    r.priority,pm.id,r.id;

-- name: GatewayRouteExists :one
-- 与 GatewayCandidates 用同一套分组服务商过滤，否则调用方会拿到与实际不符的错误码。
SELECT EXISTS(
    SELECT 1
    FROM provider_model pm
    JOIN provider p ON p.id=pm.provider_id
    JOIN provider_endpoint pe ON pe.provider_id=p.id AND pe.protocol_type IN ('OPENAI','ANTHROPIC')
    WHERE pm.model_id=sqlc.arg(model_id) AND NOT pm.is_deleted
      AND NOT p.is_deleted AND p.status='ACTIVE'
      AND (sqlc.arg(principal_id)::bigint=0 OR EXISTS(
          SELECT 1
          FROM principal_group_membership membership
          JOIN principal_group g
              ON g.id=membership.group_id AND NOT g.is_deleted AND g.status='ACTIVE'
          JOIN principal_group_provider_permission permission
              ON permission.group_id=g.id AND NOT permission.is_deleted
          WHERE membership.principal_id=sqlc.arg(principal_id) AND NOT membership.is_deleted
            AND permission.provider_id=pm.provider_id))
);

-- name: GatewayProviderQuotaExhausted :one
-- 只有该模型关联的非删除账号全部因订阅额度耗尽而不可用时，才返回明确的额度错误。
-- 停用、过期、被封锁或 API Key 账号混在其中时，保留通用不可用错误，避免误报。
SELECT COUNT(*) > 0 AND COALESCE(BOOL_AND(
    r.is_enabled AND r.runtime_status='HEALTHY'
    AND (r.effective_at IS NULL OR r.effective_at<=now())
    AND (r.expires_at IS NULL OR r.expires_at>now())
    AND r.auth_type='SUBSCRIPTION' AND r.quota_status='EXHAUSTED'
    AND (r.quota_resets_at IS NULL OR r.quota_resets_at>now())
), false)
FROM provider_model pm
JOIN provider p ON p.id=pm.provider_id AND NOT p.is_deleted AND p.status='ACTIVE'
JOIN provider_endpoint pe ON pe.provider_id=p.id AND pe.protocol_type IN ('OPENAI','ANTHROPIC')
JOIN provider_credential r ON r.provider_id=p.id AND NOT r.is_deleted
WHERE pm.model_id=sqlc.arg(model_id) AND NOT pm.is_deleted;

-- name: BlockGatewayResource :execrows
UPDATE provider_credential
SET runtime_status='BLOCKED',blocked_reason=sqlc.arg(blocked_reason),blocked_at=sqlc.arg(blocked_at),
    last_error_at=sqlc.arg(blocked_at),last_http_status=sqlc.narg(http_status),
    last_error_code=sqlc.arg(error_code),updated_by='system',updated_at=sqlc.arg(blocked_at),version=version+1
WHERE id=sqlc.arg(resource_id)
  AND NOT is_deleted AND runtime_status='HEALTHY';

-- name: UpdateGatewayResourceCredential :execrows
UPDATE provider_credential
SET credential_ciphertext=sqlc.arg(credential_ciphertext),credential_nonce=sqlc.arg(credential_nonce),
    key_version=sqlc.arg(key_version),credential_refreshed_at=sqlc.narg(credential_refreshed_at),
    credential_expires_at=sqlc.narg(credential_expires_at),updated_by='system',updated_at=sqlc.arg(updated_at),version=version+1
WHERE id=sqlc.arg(resource_id) AND provider_id=sqlc.arg(provider_id) AND NOT is_deleted
  AND auth_type='SUBSCRIPTION'
  AND credential_ciphertext=sqlc.arg(expected_credential_ciphertext)
  AND credential_nonce=sqlc.arg(expected_credential_nonce)
  AND key_version=sqlc.arg(expected_key_version);

-- name: UpdateGatewayResourceCredentialRefreshMetadata :execrows
UPDATE provider_credential
SET credential_refreshed_at=sqlc.narg(credential_refreshed_at),
    credential_expires_at=sqlc.narg(credential_expires_at),updated_by='system',updated_at=sqlc.arg(updated_at),version=version+1
WHERE id=sqlc.arg(resource_id) AND provider_id=sqlc.arg(provider_id) AND NOT is_deleted
  AND auth_type='SUBSCRIPTION' AND credential_expires_at IS NULL
  AND credential_ciphertext=sqlc.arg(expected_credential_ciphertext)
  AND credential_nonce=sqlc.arg(expected_credential_nonce)
  AND key_version=sqlc.arg(expected_key_version);

-- name: UpdateGatewayResourceQuota :execrows
-- 被动观测的额度不是配置变更：不递增 version，避免与管理端乐观锁冲突；只接受比已记录更新的观测。
UPDATE provider_credential
SET quota_status=sqlc.arg(quota_status),quota_checked_at=sqlc.arg(quota_checked_at),
    quota_resets_at=sqlc.narg(quota_resets_at)
WHERE id=sqlc.arg(resource_id) AND provider_id=sqlc.arg(provider_id) AND NOT is_deleted
  AND auth_type='SUBSCRIPTION' AND auth_adapter=sqlc.arg(auth_adapter)
  AND (quota_checked_at IS NULL OR quota_checked_at<=sqlc.arg(quota_checked_at));

-- name: GatewayResourceCredential :one
SELECT credential_ciphertext,credential_nonce,key_version
FROM provider_credential
WHERE id=sqlc.arg(resource_id) AND provider_id=sqlc.arg(provider_id)
  AND NOT is_deleted AND auth_type='SUBSCRIPTION';

-- name: LockGatewaySubscriptionRefresh :one
SELECT pg_advisory_lock(-(sqlc.arg(resource_id)::bigint));

-- name: UnlockGatewaySubscriptionRefresh :one
SELECT pg_advisory_unlock(-(sqlc.arg(resource_id)::bigint));

-- name: ListGatewaySubscriptionCredentials :many
SELECT r.id AS resource_id,r.provider_id,r.auth_adapter,r.credential_refreshed_at,r.credential_expires_at,
       p.proxy_enabled,p.proxy_url_ciphertext,p.proxy_url_nonce,p.proxy_url_key_version,
       p.proxy_headers_ciphertext,p.proxy_headers_nonce,p.proxy_headers_key_version,
       r.credential_ciphertext,r.credential_nonce,r.key_version
FROM provider_credential r
JOIN provider p ON p.id=r.provider_id
WHERE r.id>sqlc.arg(after_id)
  AND NOT r.is_deleted AND r.auth_type='SUBSCRIPTION' AND r.subscription_type='PERSONAL'
  AND r.runtime_status='HEALTHY'
  AND (r.effective_at IS NULL OR r.effective_at<=now())
  AND (r.expires_at IS NULL OR r.expires_at>now())
  AND (r.credential_expires_at IS NULL OR r.credential_expires_at<=sqlc.arg(refresh_before)::timestamptz)
  AND NOT p.is_deleted AND p.status='ACTIVE'
ORDER BY r.id
LIMIT sqlc.arg(page_limit);

-- name: OpenAIModels :many
SELECT DISTINCT ON (m.model_code) m.model_code,m.created_at,p.provider_code FROM model m
JOIN provider_model pm ON pm.model_id=m.id AND NOT pm.is_deleted
JOIN provider p ON p.id=pm.provider_id AND NOT p.is_deleted AND p.status='ACTIVE'
JOIN provider_endpoint pe ON pe.provider_id=p.id AND pe.protocol_type IN ('OPENAI','ANTHROPIC')
WHERE NOT m.is_deleted AND m.status='ACTIVE' AND m.model_type='CHAT'
AND EXISTS(SELECT 1 FROM provider_credential r WHERE r.provider_id=p.id AND NOT r.is_deleted AND r.is_enabled AND r.runtime_status='HEALTHY'
    AND (r.effective_at IS NULL OR r.effective_at<=now()) AND (r.expires_at IS NULL OR r.expires_at>now())
    AND (r.auth_type='API_KEY' OR r.quota_status IN ('AVAILABLE','NEAR_LIMIT')
         OR (r.quota_status='EXHAUSTED' AND r.quota_resets_at IS NOT NULL AND r.quota_resets_at<=now())))
AND EXISTS(SELECT 1 FROM principal_group_membership pg JOIN principal_group g ON g.id=pg.group_id
JOIN principal_group_model_permission gp ON gp.group_id=g.id
WHERE pg.principal_id=sqlc.arg(principal_id)
AND NOT pg.is_deleted AND NOT g.is_deleted AND g.status='ACTIVE' AND NOT gp.is_deleted AND gp.model_id=m.id)
-- 只列出调用方所属分组授权了服务商的模型，与实际可路由一致。
AND EXISTS(SELECT 1 FROM principal_group_membership pgm JOIN principal_group pgg ON pgg.id=pgm.group_id
JOIN principal_group_provider_permission ppp ON ppp.group_id=pgg.id
WHERE pgm.principal_id=sqlc.arg(principal_id)
AND NOT pgm.is_deleted AND NOT pgg.is_deleted AND pgg.status='ACTIVE' AND NOT ppp.is_deleted AND ppp.provider_id=p.id)
ORDER BY m.model_code,pm.priority,p.id,CASE pe.protocol_type WHEN 'OPENAI' THEN 0 ELSE 1 END,pm.id;

-- name: AnthropicModels :many
SELECT m.model_code,m.display_name,m.created_at FROM model m
WHERE NOT m.is_deleted AND m.status='ACTIVE' AND m.model_type='CHAT'
AND EXISTS(
    SELECT 1 FROM provider_model pm
    JOIN provider p ON p.id=pm.provider_id AND NOT p.is_deleted AND p.status='ACTIVE'
    JOIN provider_endpoint pe ON pe.provider_id=p.id AND pe.protocol_type IN ('OPENAI','ANTHROPIC')
    JOIN provider_credential r ON r.provider_id=p.id AND NOT r.is_deleted AND r.is_enabled AND r.runtime_status='HEALTHY'
        AND (r.effective_at IS NULL OR r.effective_at<=now()) AND (r.expires_at IS NULL OR r.expires_at>now())
        AND (r.auth_type='API_KEY' OR (r.auth_type='SUBSCRIPTION' AND r.auth_adapter='ANTHROPIC_CLAUDE_CODE'
            AND (r.quota_status IN ('AVAILABLE','NEAR_LIMIT')
                OR (r.quota_status='EXHAUSTED' AND r.quota_resets_at IS NOT NULL AND r.quota_resets_at<=now()))))
    WHERE pm.model_id=m.id AND NOT pm.is_deleted
      -- 只列出调用方所属分组授权了服务商的模型，与实际可路由一致。
      AND EXISTS(SELECT 1 FROM principal_group_membership pgm JOIN principal_group pgg ON pgg.id=pgm.group_id
          JOIN principal_group_provider_permission ppp ON ppp.group_id=pgg.id
          WHERE pgm.principal_id=sqlc.arg(principal_id)
            AND NOT pgm.is_deleted AND NOT pgg.is_deleted AND pgg.status='ACTIVE'
            AND NOT ppp.is_deleted AND ppp.provider_id=p.id)
)
AND EXISTS(SELECT 1 FROM principal_group_membership pg JOIN principal_group g ON g.id=pg.group_id
JOIN principal_group_model_permission gp ON gp.group_id=g.id
WHERE pg.principal_id=sqlc.arg(principal_id)
AND NOT pg.is_deleted AND NOT g.is_deleted AND g.status='ACTIVE' AND NOT gp.is_deleted AND gp.model_id=m.id)
ORDER BY m.model_code;

-- name: GatewayEmbeddingModel :one
-- 知识库内部向量化按模型 ID 解析，不经过 Access Key 与分组授权。
SELECT id,model_code,display_name,status,model_type,embedding_dimensions,supports_custom_dimensions
FROM model WHERE id=$1 AND NOT is_deleted;

-- name: GatewayVisionModel :one
SELECT id,model_code,display_name,status,model_type,(input_modalities @> '["IMAGE"]'::jsonb)::boolean AS supports_image
FROM model WHERE id=$1 AND NOT is_deleted;

-- name: GatewayRerankModel :one
SELECT id,model_code,display_name,status,model_type
FROM model WHERE id=$1 AND NOT is_deleted;

-- name: GatewaySystemPrincipal :one
SELECT id FROM principal WHERE principal_type='SYSTEM' AND NOT is_deleted;

-- name: GatewayKnowledgeQuotaConfiguration :one
-- 成员或应用检索知识库时的额度：个人月额度与授权了该知识库的启用分组；不要求调用方对向量模型有授权。
SELECT p.monthly_token_limit,
       COALESCE(
           jsonb_agg(DISTINCT jsonb_build_object('id', g.id, 'limit', g.monthly_token_limit))
               FILTER (WHERE permission.group_id IS NOT NULL),
           '[]'::jsonb
       )::text AS group_quotas
FROM principal p
LEFT JOIN principal_group_membership membership
    ON membership.principal_id=p.id AND NOT membership.is_deleted
LEFT JOIN principal_group g
    ON g.id=membership.group_id AND NOT g.is_deleted AND g.status='ACTIVE'
LEFT JOIN principal_group_knowledge_base_permission permission
    ON permission.group_id=g.id AND permission.knowledge_base_id=sqlc.arg(knowledge_base_id) AND NOT permission.is_deleted
WHERE p.id=sqlc.arg(principal_id) AND NOT p.is_deleted
GROUP BY p.id, p.monthly_token_limit;
