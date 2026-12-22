-- name: ManageMembers :many
SELECT * FROM principal WHERE is_deleted=false AND principal_type='MEMBER' AND (id<$1 OR $1=0) ORDER BY id DESC LIMIT $2;
-- name: ManageMemberSuggestions :many
SELECT * FROM principal
WHERE is_deleted=false
  AND principal_type='MEMBER'
  AND strpos(lower(name), lower(sqlc.arg(member_name)::text)) > 0
  AND (id<sqlc.arg(after_id) OR sqlc.arg(after_id)=0)
ORDER BY id DESC
LIMIT sqlc.arg(page_limit);
-- name: ManageMember :one
SELECT * FROM principal WHERE id=$1 AND is_deleted=false AND principal_type='MEMBER';
-- name: ManageApplications :many
SELECT * FROM principal WHERE is_deleted=false AND principal_type='APPLICATION' AND (id<$1 OR $1=0) ORDER BY id DESC LIMIT $2;
-- name: ManageApplication :one
SELECT * FROM principal WHERE id=$1 AND is_deleted=false AND principal_type='APPLICATION';
-- name: ManageApplicationSuggestions :many
SELECT * FROM principal
WHERE is_deleted=false AND principal_type='APPLICATION'
  AND strpos(lower(name), lower(sqlc.arg(application_name)::text)) > 0
  AND (id<sqlc.arg(after_id) OR sqlc.arg(after_id)=0)
ORDER BY id DESC LIMIT sqlc.arg(page_limit);
-- name: ManageCreateApplication :exec
INSERT INTO principal(id,principal_type,name,remark,status,created_by,updated_by,created_at,updated_at)
VALUES($1,'APPLICATION',$2,$3,'DISABLED',$4,$4,$5,$5);
-- name: ManageUpdateApplication :exec
UPDATE principal SET name=$2,remark=$3,updated_by=$4,updated_at=$5
WHERE id=$1 AND is_deleted=false AND principal_type='APPLICATION';
-- name: ManageApplicationStatus :exec
UPDATE principal SET status=$2,updated_by=$3,updated_at=$4 WHERE id=$1 AND is_deleted=false AND principal_type='APPLICATION';
-- name: ManageDeleteApplication :exec
UPDATE principal SET is_deleted=true,status='DISABLED',updated_by=$2,updated_at=$3
WHERE id=$1 AND is_deleted=false AND principal_type='APPLICATION';
-- name: ManageCreateMember :exec
INSERT INTO principal(id,principal_type,name,remark,status,created_by,updated_by,created_at,updated_at)
VALUES($1,'MEMBER',$2,$3,'DISABLED',$4,$4,$5,$5);
-- name: ManageUpdateMember :exec
UPDATE principal SET name=$2,remark=$3,updated_by=$4,updated_at=$5
WHERE id=$1 AND is_deleted=false AND principal_type='MEMBER';
-- name: ManageMemberStatus :exec
UPDATE principal SET status=$2,updated_by=$3,updated_at=$4 WHERE id=$1 AND is_deleted=false AND principal_type='MEMBER';

-- name: ManageAddPrincipalTokenQuota :one
UPDATE principal
SET monthly_token_limit=COALESCE(monthly_token_limit, 0)+sqlc.arg(amount)::bigint,
    updated_by=sqlc.arg(updated_by),updated_at=sqlc.arg(updated_at)
WHERE id=sqlc.arg(principal_id) AND NOT is_deleted AND principal_type IN ('MEMBER','APPLICATION')
RETURNING monthly_token_limit;

-- name: ManageClearPrincipalTokenQuota :exec
UPDATE principal
SET monthly_token_limit=NULL,updated_by=sqlc.arg(updated_by),updated_at=sqlc.arg(updated_at)
WHERE id=sqlc.arg(principal_id) AND NOT is_deleted AND principal_type IN ('MEMBER','APPLICATION');

-- name: ManageDeleteMember :exec
UPDATE principal SET is_deleted=true,status='DISABLED',updated_by=$2,updated_at=$3
WHERE id=$1 AND is_deleted=false AND principal_type='MEMBER';
-- name: ManageDeleteMemberGroups :exec
UPDATE principal_group_membership SET is_deleted=true,updated_by=$2,updated_at=$3
WHERE principal_id=$1 AND is_deleted=false;
-- name: ManageRevokeMemberKeys :exec
UPDATE principal_access_key SET status='REVOKED',expires_at=sqlc.arg(revoked_at),revoked_at=sqlc.arg(revoked_at),
updated_by=sqlc.arg(updated_by),updated_at=sqlc.arg(revoked_at)
WHERE principal_id=sqlc.arg(principal_id) AND is_deleted=false AND status<>'REVOKED';

-- name: ManageGroups :many
SELECT * FROM principal_group
WHERE is_deleted=false
  AND (sqlc.arg(status)::text = '' OR status = sqlc.arg(status)::text)
  AND (id<sqlc.arg(after_id) OR sqlc.arg(after_id)=0)
ORDER BY id DESC
LIMIT sqlc.arg(page_limit);
-- name: ManageGroup :one
SELECT * FROM principal_group WHERE id=$1 AND is_deleted=false;
-- name: ManageCreateGroup :exec
INSERT INTO principal_group(id,group_code,group_name,remark,status,created_by,updated_by,created_at,updated_at)
VALUES($1,$2,$3,$4,'ACTIVE',$5,$5,$6,$6);
-- name: ManageUpdateGroup :exec
UPDATE principal_group SET group_name=$2,remark=$3,updated_by=$4,updated_at=$5
WHERE id=$1 AND is_deleted=false;
-- name: ManageGroupStatus :exec
UPDATE principal_group SET status=$2,updated_by=$3,updated_at=$4
WHERE id=$1 AND is_deleted=false;
-- name: ManageAddGroupTokenQuota :one
UPDATE principal_group
SET monthly_token_limit=COALESCE(monthly_token_limit, 0)+sqlc.arg(amount)::bigint,
    updated_by=sqlc.arg(updated_by),updated_at=sqlc.arg(updated_at)
WHERE id=sqlc.arg(group_id) AND NOT is_deleted
RETURNING monthly_token_limit;

-- name: ManageClearGroupTokenQuota :exec
UPDATE principal_group
SET monthly_token_limit=NULL,updated_by=sqlc.arg(updated_by),updated_at=sqlc.arg(updated_at)
WHERE id=sqlc.arg(group_id) AND NOT is_deleted;
-- name: ManageDeleteGroup :exec
UPDATE principal_group SET is_deleted=true,status='DISABLED',updated_by=$2,updated_at=$3
WHERE id=$1 AND is_deleted=false;
-- name: ManageDeleteGroupMembers :exec
UPDATE principal_group_membership SET is_deleted=true,updated_by=$2,updated_at=$3
WHERE group_id=$1 AND is_deleted=false;
-- name: ManageDeleteGroupModels :exec
UPDATE principal_group_model_permission SET is_deleted=true,updated_by=$2,updated_at=$3
WHERE group_id=$1 AND is_deleted=false;
-- name: ManageGroupMembers :many
SELECT p.* FROM principal p JOIN principal_group_membership g ON g.principal_id=p.id
WHERE g.group_id=$1 AND g.is_deleted=false AND p.is_deleted=false AND p.principal_type='MEMBER' AND (p.id<$2 OR $2=0) ORDER BY p.id DESC LIMIT $3;
-- name: ManageGroupApplications :many
SELECT p.* FROM principal p JOIN principal_group_membership g ON g.principal_id=p.id
WHERE g.group_id=$1 AND g.is_deleted=false AND p.is_deleted=false AND p.principal_type='APPLICATION' AND (p.id<$2 OR $2=0) ORDER BY p.id DESC LIMIT $3;
-- name: ManageMemberGroups :many
SELECT g.* FROM principal_group g JOIN principal_group_membership pg ON pg.group_id=g.id
WHERE pg.principal_id=$1 AND pg.is_deleted=false AND g.is_deleted=false AND (g.id<$2 OR $2=0) ORDER BY g.id DESC LIMIT $3;
-- name: ManageGroupModels :many
SELECT m.*,p.provider_name AS publisher_provider_name
FROM model m
JOIN principal_group_model_permission g ON g.model_id=m.id
LEFT JOIN provider p ON p.id=m.publisher_provider_id
WHERE g.group_id=$1 AND g.is_deleted=false AND m.is_deleted=false AND (m.id<$2 OR $2=0) ORDER BY m.id DESC LIMIT $3;
-- name: ManageMembershipExists :one
SELECT EXISTS(SELECT 1 FROM principal_group_membership WHERE group_id=$1 AND principal_id=$2 AND is_deleted=false);
-- name: ManageAddMember :exec
INSERT INTO principal_group_membership(id,group_id,principal_id,created_by,updated_by,created_at,updated_at)
VALUES($1,$2,$3,$4,$4,$5,$5);
-- name: ManageRemoveMember :exec
UPDATE principal_group_membership SET is_deleted=true,updated_by=$3,updated_at=$4 WHERE group_id=$1 AND principal_id=$2 AND is_deleted=false;
-- name: ManagePermissionExists :one
SELECT EXISTS(SELECT 1 FROM principal_group_model_permission WHERE group_id=$1 AND model_id=$2 AND is_deleted=false);
-- name: ManageGrantModel :exec
INSERT INTO principal_group_model_permission(id,group_id,model_id,created_by,updated_by,created_at,updated_at)
VALUES($1,$2,$3,$4,$4,$5,$5);
-- name: ManageRevokeModel :exec
UPDATE principal_group_model_permission SET is_deleted=true,updated_by=$3,updated_at=$4 WHERE group_id=$1 AND model_id=$2 AND is_deleted=false;

-- name: ManageModels :many
SELECT m.*,p.provider_name AS publisher_provider_name
FROM model m
LEFT JOIN provider p ON p.id=m.publisher_provider_id
WHERE m.is_deleted=false
  AND (sqlc.arg(status)::text = '' OR m.status = sqlc.arg(status)::text)
  AND (m.id<sqlc.arg(after_id) OR sqlc.arg(after_id)=0)
ORDER BY m.id DESC
LIMIT sqlc.arg(page_limit);
-- name: ManageModel :one
SELECT m.*,p.provider_name AS publisher_provider_name
FROM model m
LEFT JOIN provider p ON p.id=m.publisher_provider_id
WHERE m.id=$1 AND m.is_deleted=false;

-- name: ManageModelStatus :exec
UPDATE model SET status=$2,updated_by=$3,updated_at=$4 WHERE id=$1 AND is_deleted=false;
-- name: ManageCreateModel :exec
INSERT INTO model(id,model_code,display_name,model_type,input_modalities,embedding_dimensions,supports_custom_dimensions,max_input_tokens,remark,status,publisher_provider_id,created_by,updated_by,created_at,updated_at)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$12,$13,$13);
-- name: ManageUpdateModel :exec
UPDATE model SET model_code=$2,display_name=$3,model_type=$4,input_modalities=$5,embedding_dimensions=$6,supports_custom_dimensions=$7,max_input_tokens=$8,remark=$9,publisher_provider_id=$10,updated_by=$11,updated_at=$12
WHERE id=$1 AND is_deleted=false;
-- name: ManageDeleteModelMappings :exec
UPDATE provider_model SET is_deleted=true,updated_by=$2,updated_at=$3
WHERE model_id=$1 AND is_deleted=false;
-- name: ManageDeleteModelPermissions :exec
UPDATE principal_group_model_permission SET is_deleted=true,updated_by=$2,updated_at=$3
WHERE model_id=$1 AND is_deleted=false;
-- name: ManageDeleteModel :exec
UPDATE model SET is_deleted=true,status='DISABLED',updated_by=$2,updated_at=$3
WHERE id=$1 AND is_deleted=false;
-- name: ManageProviders :many
SELECT * FROM provider
WHERE is_deleted=false
  AND (sqlc.arg(provider_type)::text = '' OR provider_type = sqlc.arg(provider_type)::text)
  AND (id < sqlc.arg(after_id) OR sqlc.arg(after_id) = 0)
ORDER BY id DESC
LIMIT sqlc.arg(page_limit);
-- name: ManageProvider :one
SELECT * FROM provider WHERE id=$1 AND is_deleted=false;
-- name: ManageProviderModelCounts :many
SELECT pm.provider_id, COUNT(*)::bigint AS model_count
FROM provider_model pm
JOIN model m ON m.id=pm.model_id
WHERE pm.provider_id=ANY(sqlc.arg(provider_ids)::bigint[])
  AND pm.is_deleted=false
  AND m.is_deleted=false
  AND m.status='ACTIVE'
GROUP BY pm.provider_id
ORDER BY pm.provider_id;
-- name: ManageProviderCredentialConfigured :one
SELECT EXISTS(
    SELECT 1 FROM provider_credential
    WHERE provider_id=$1 AND is_deleted=false AND is_enabled
);
-- name: ManageProviderHasCredentials :one
SELECT EXISTS(
    SELECT 1 FROM provider_credential
    WHERE provider_id=$1 AND is_deleted=false
);
-- name: ManageProviderActivationResourceIDs :many
SELECT id FROM provider_credential
WHERE provider_id=$1 AND is_deleted=false AND is_enabled
  AND (effective_at IS NULL OR effective_at<=sqlc.arg(at)::timestamptz)
  AND (expires_at IS NULL OR expires_at>sqlc.arg(at)::timestamptz)
ORDER BY id DESC;
-- name: ManageProviderEndpoints :many
SELECT * FROM provider_endpoint WHERE provider_id=$1 ORDER BY protocol_type;
-- name: ManageProviderEndpointsByProviders :many
SELECT * FROM provider_endpoint
WHERE provider_id=ANY(sqlc.arg(provider_ids)::bigint[])
ORDER BY provider_id,protocol_type;
-- name: ManageCreateProvider :exec
INSERT INTO provider(id,provider_code,provider_name,provider_type,official_website,proxy_enabled,proxy_url_display,proxy_url_ciphertext,proxy_url_nonce,proxy_url_key_version,proxy_header_names,proxy_headers_ciphertext,proxy_headers_nonce,proxy_headers_key_version,status,created_by,updated_by,created_at,updated_at)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$16,$17,$17);
-- name: ManageUpdateProvider :exec
UPDATE provider SET provider_name=$2,official_website=$3,proxy_enabled=$4,proxy_url_display=$5,proxy_url_ciphertext=$6,proxy_url_nonce=$7,proxy_url_key_version=$8,proxy_header_names=$9,proxy_headers_ciphertext=$10,proxy_headers_nonce=$11,proxy_headers_key_version=$12,updated_by=$13,updated_at=$14
WHERE id=$1 AND is_deleted=false;
-- name: ManageUpsertProviderEndpoint :exec
INSERT INTO provider_endpoint(provider_id,protocol_type,base_url,network_scope,created_by,updated_by,created_at,updated_at)
VALUES($1,$2,$3,$4,$5,$5,$6,$6)
ON CONFLICT(provider_id,protocol_type) DO UPDATE
SET base_url=excluded.base_url,network_scope=excluded.network_scope,updated_by=excluded.updated_by,updated_at=excluded.updated_at;
-- name: ManageDeleteProviderEndpoint :exec
DELETE FROM provider_endpoint WHERE provider_id=$1 AND protocol_type=$2;
-- name: ManageDeleteProvider :exec
UPDATE provider
SET status='DISABLED',is_deleted=true,proxy_enabled=false,proxy_url_display=NULL,
    proxy_url_ciphertext=NULL,proxy_url_nonce=NULL,proxy_url_key_version=NULL,
    proxy_header_names='[]'::jsonb,proxy_headers_ciphertext=NULL,proxy_headers_nonce=NULL,
    proxy_headers_key_version=NULL,updated_by=$2,updated_at=$3
WHERE id=$1 AND is_deleted=false;
-- name: ManageDeleteProviderMappings :exec
UPDATE provider_model
SET is_deleted=true,updated_by=$2,updated_at=$3
WHERE provider_id=$1 AND is_deleted=false;
-- name: ManageDeleteProviderResources :exec
UPDATE provider_credential
SET is_deleted=true,updated_by=$2,updated_at=$3
WHERE provider_id=$1 AND is_deleted=false;
-- name: ManageProviderStatus :exec
UPDATE provider SET status=$2,updated_by=$3,updated_at=$4 WHERE id=$1 AND is_deleted=false;

-- name: ManageProviderMappings :many
SELECT * FROM provider_model
WHERE provider_id=$1 AND is_deleted=false
ORDER BY priority,id;

-- name: ManageCountKnowledgeBasesUsingModel :one
SELECT count(*) FROM knowledge_base WHERE (embedding_model_id=$1 OR rerank_model_id=$1 OR vision_model_id=$1) AND NOT is_deleted;

-- name: ManageModelProviderMappings :many
SELECT pm.id,pm.provider_id,p.provider_name,p.status AS provider_status,
       pm.model_id,pm.upstream_model_code,pm.priority,pm.updated_at,
       EXISTS(SELECT 1 FROM provider_endpoint pe WHERE pe.provider_id=p.id AND pe.protocol_type IN ('OPENAI','ANTHROPIC')) AS endpoint_configured,
       EXISTS(SELECT 1 FROM provider_credential r WHERE r.provider_id=p.id AND NOT r.is_deleted
           AND r.is_enabled AND r.runtime_status='HEALTHY'
           AND (r.effective_at IS NULL OR r.effective_at<=now())
           AND (r.expires_at IS NULL OR r.expires_at>now())
           AND (r.auth_type='API_KEY' OR r.quota_status IN ('AVAILABLE','NEAR_LIMIT')
               OR (r.quota_status='EXHAUSTED' AND r.quota_resets_at IS NOT NULL AND r.quota_resets_at<=now()))) AS resource_available
FROM provider_model pm
JOIN provider p ON p.id=pm.provider_id AND NOT p.is_deleted
WHERE pm.model_id=$1 AND NOT pm.is_deleted
ORDER BY pm.priority,pm.provider_id;

-- name: ManageCreateProviderMapping :exec
INSERT INTO provider_model(id,provider_id,model_id,upstream_model_code,priority,created_by,updated_by,created_at,updated_at)
VALUES($1,$2,$3,$4,$5,$6,$6,$7,$7);

-- name: ManageUpdateProviderMapping :exec
UPDATE provider_model
SET upstream_model_code=$3,priority=$4,updated_by=$5,updated_at=$6
WHERE id=$1 AND provider_id=$2 AND is_deleted=false;

-- name: ManageUpdateModelMappingPriority :execrows
UPDATE provider_model SET priority=$2,updated_by=$3,updated_at=$4
WHERE id=$1 AND is_deleted=false;

-- name: ManageDeleteProviderMapping :exec
UPDATE provider_model
SET is_deleted=true,updated_by=$3,updated_at=$4
WHERE id=$1 AND provider_id=$2 AND is_deleted=false;

-- name: ManageResources :many
SELECT r.id,r.provider_id,r.resource_name,r.is_enabled,r.auth_type,r.auth_adapter,r.subscription_type,r.plan_code,
       r.external_account_ref,r.priority,r.effective_at,r.expires_at,r.quota_status,r.quota_checked_at,
       r.quota_resets_at,r.credential_refreshed_at,r.credential_expires_at,
       r.runtime_status,r.blocked_reason,r.blocked_at,r.last_error_at,r.last_http_status,
       r.last_error_code,r.version,r.created_at,r.updated_at,
       COALESCE(price.currency,'') AS subscription_price_currency,
       price.period_amount AS subscription_period_amount,
       COALESCE(price.billing_period,'') AS subscription_billing_period,
       price.effective_at AS subscription_price_effective_at,
       recent_success.completed_at AS last_success_at
FROM provider_credential r
LEFT JOIN LATERAL (
    SELECT currency,period_amount,billing_period,effective_at
    FROM provider_credential_subscription_price
    WHERE provider_credential_id=r.id AND effective_at<=CURRENT_TIMESTAMP
    ORDER BY effective_at DESC,id DESC
    LIMIT 1
) price ON r.auth_type='SUBSCRIPTION'
LEFT JOIN LATERAL (
    SELECT u.completed_at
    FROM usage_record u
    WHERE u.provider_credential_id=r.id AND u.usage_scene='MODEL_GATEWAY'
      AND u.status='SUCCESS' AND u.started_at>=sqlc.arg(recent_since)::timestamptz
    ORDER BY u.started_at DESC,u.completed_at DESC
    LIMIT 1
) recent_success ON true
WHERE r.is_deleted=false AND (r.id<$1 OR $1=0) ORDER BY r.id DESC LIMIT $2;
-- name: ManageResource :one
SELECT * FROM provider_credential WHERE id=$1 AND is_deleted=false;
-- name: ManageCreateResource :exec
INSERT INTO provider_credential(
    id,provider_id,resource_name,auth_type,auth_adapter,subscription_type,plan_code,
    external_account_ref,priority,effective_at,expires_at,quota_status,quota_checked_at,
    quota_resets_at,credential_refreshed_at,credential_expires_at,
    credential_ciphertext,credential_nonce,key_version,created_by,updated_by,created_at,updated_at)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$20,$21,$21);
-- name: ManageUpdateResource :execrows
UPDATE provider_credential SET resource_name=$2,auth_type=$3,auth_adapter=$4,subscription_type=$5,
plan_code=$6,external_account_ref=$7,priority=$8,effective_at=$9,expires_at=$10,
quota_status=$11,quota_checked_at=$12,quota_resets_at=$13,
credential_refreshed_at=$14,credential_expires_at=$15,
credential_ciphertext=$16,credential_nonce=$17,key_version=$18,
runtime_status=CASE WHEN credential_ciphertext IS DISTINCT FROM $16 THEN 'HEALTHY' ELSE runtime_status END,
blocked_reason=CASE WHEN credential_ciphertext IS DISTINCT FROM $16 THEN NULL ELSE blocked_reason END,
blocked_at=CASE WHEN credential_ciphertext IS DISTINCT FROM $16 THEN NULL ELSE blocked_at END,
last_error_at=CASE WHEN credential_ciphertext IS DISTINCT FROM $16 THEN NULL ELSE last_error_at END,
last_http_status=CASE WHEN credential_ciphertext IS DISTINCT FROM $16 THEN NULL ELSE last_http_status END,
last_error_code=CASE WHEN credential_ciphertext IS DISTINCT FROM $16 THEN NULL ELSE last_error_code END,
updated_by=$19,updated_at=$20,version=version+1
WHERE id=$1 AND is_deleted=false AND version=$21;

-- name: ManageDeleteResource :execrows
UPDATE provider_credential
SET is_deleted=true,updated_by=$2,updated_at=$3
WHERE id=$1 AND is_deleted=false;

-- name: ManageSetResourceEnabled :execrows
UPDATE provider_credential
SET is_enabled=sqlc.arg(is_enabled),updated_by=sqlc.arg(updated_by),updated_at=sqlc.arg(updated_at),version=version+1
WHERE id=sqlc.arg(id) AND is_deleted=false AND version=sqlc.arg(expected_version)
  AND is_enabled<>sqlc.arg(is_enabled);

-- name: ManageDeleteResourceQuotas :exec
DELETE FROM provider_credential_quota WHERE provider_credential_id=$1;

-- name: ManageCreateResourceQuota :exec
INSERT INTO provider_credential_quota(
    provider_credential_id,quota_code,quota_name,quota_status,quota_unit,limit_value,
    used_value,remaining_value,used_percent,window_duration_seconds,resets_at,reached_type,
    observed_at,created_at,updated_at)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$13,$13);

-- name: ManageResourceQuotas :many
SELECT * FROM provider_credential_quota
WHERE provider_credential_id=$1 ORDER BY quota_code;

-- name: ManageRestoreResourceRuntime :execrows
UPDATE provider_credential
SET runtime_status='HEALTHY',blocked_reason=NULL,blocked_at=NULL,last_error_at=NULL,
    last_http_status=NULL,last_error_code=NULL,
    updated_by=CASE WHEN runtime_status='BLOCKED' THEN $2 ELSE updated_by END,
    updated_at=CASE WHEN runtime_status='BLOCKED' THEN $3 ELSE updated_at END,
    version=version+CASE WHEN runtime_status='BLOCKED' THEN 1 ELSE 0 END
WHERE id=$1 AND is_deleted=false AND version=sqlc.arg(expected_version);

-- name: ManageReplaceSubscriptionCredential :execrows
-- 管理端探测轮换出的新凭据单独落盘：仅当库中密文仍是本次探测读取的版本时更新，
-- 避免覆盖网关并发刷新的结果；资源其他字段的版本冲突不影响凭据保存。
UPDATE provider_credential
SET credential_ciphertext=sqlc.arg(credential_ciphertext),credential_nonce=sqlc.arg(credential_nonce),
    key_version=sqlc.arg(key_version),credential_refreshed_at=sqlc.narg(credential_refreshed_at),
    credential_expires_at=sqlc.narg(credential_expires_at),updated_by=sqlc.arg(updated_by),
    updated_at=sqlc.arg(updated_at),version=version+1
WHERE id=sqlc.arg(id) AND is_deleted=false AND auth_type='SUBSCRIPTION'
  AND credential_ciphertext=sqlc.arg(expected_credential_ciphertext)
  AND credential_nonce=sqlc.arg(expected_credential_nonce)
  AND key_version=sqlc.arg(expected_key_version);

-- name: ManageBlockResourceRuntime :execrows
UPDATE provider_credential
SET runtime_status='BLOCKED',blocked_reason=$2,blocked_at=$3,last_error_at=$3,
    last_http_status=$4,last_error_code=$5,updated_by=$6,updated_at=$3,version=version+1
WHERE id=$1 AND is_deleted=false AND version=sqlc.arg(expected_version);

-- name: ManageKeys :many
SELECT id,name,masked_key,status,expires_at,revoked_at,created_at,can_manage FROM principal_access_key
WHERE principal_id=$1 AND is_deleted=false
  AND (sqlc.arg(include_expired)::boolean OR
       (status='ACTIVE' AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at>sqlc.arg(at)::timestamptz)))
  AND (id<$2 OR $2=0) ORDER BY id DESC LIMIT $3;
-- name: ManageHasUsableApplicationKey :one
SELECT EXISTS(SELECT 1 FROM principal_access_key
WHERE principal_id=sqlc.arg(principal_id) AND is_deleted=false AND status='ACTIVE' AND revoked_at IS NULL
  AND (expires_at IS NULL OR expires_at>sqlc.arg(now)::timestamptz));
-- name: ManageOperations :many
-- keyword_pattern 由应用层转义 LIKE 通配符并包裹 %，空串表示不按关键字过滤。
SELECT id,operator_name,operation_type,target_type,target_id,target_name,request_id,result,error_code,before_data,after_data,created_at
FROM operation_log
WHERE (id<sqlc.arg(after_id) OR sqlc.arg(after_id)=0)
  AND (sqlc.arg(operation_type)::text = '' OR operation_type = sqlc.arg(operation_type)::text)
  AND (sqlc.arg(result)::text = '' OR result = sqlc.arg(result)::text)
  AND (sqlc.arg(keyword_pattern)::text = ''
    OR operator_name ILIKE sqlc.arg(keyword_pattern)::text ESCAPE '\'
    OR operation_type ILIKE sqlc.arg(keyword_pattern)::text ESCAPE '\'
    OR target_type ILIKE sqlc.arg(keyword_pattern)::text ESCAPE '\'
    OR target_name ILIKE sqlc.arg(keyword_pattern)::text ESCAPE '\'
    OR target_id::text ILIKE sqlc.arg(keyword_pattern)::text ESCAPE '\'
    OR request_id ILIKE sqlc.arg(keyword_pattern)::text ESCAPE '\'
    OR result ILIKE sqlc.arg(keyword_pattern)::text ESCAPE '\')
ORDER BY id DESC LIMIT sqlc.arg(page_limit);
-- name: ManageApplicationOperations :many
SELECT id,operator_name,operation_type,target_type,target_id,target_name,request_id,result,error_code,before_data,after_data,created_at
FROM operation_log
WHERE (id<sqlc.arg(after_id) OR sqlc.arg(after_id)=0)
  AND ((target_type='APPLICATION' AND target_id=sqlc.arg(application_id))
    OR (target_type='ACCESS_KEY' AND after_data->>'principalId'=sqlc.arg(application_id)::text)
    OR (target_type='GROUP' AND after_data->>'applicationId'=sqlc.arg(application_id)::text))
  AND (sqlc.arg(operation_type)::text = '' OR operation_type = sqlc.arg(operation_type)::text)
  AND (sqlc.arg(result)::text = '' OR result = sqlc.arg(result)::text)
  AND (sqlc.arg(keyword_pattern)::text = ''
    OR operator_name ILIKE sqlc.arg(keyword_pattern)::text ESCAPE '\'
    OR operation_type ILIKE sqlc.arg(keyword_pattern)::text ESCAPE '\'
    OR target_type ILIKE sqlc.arg(keyword_pattern)::text ESCAPE '\'
    OR target_name ILIKE sqlc.arg(keyword_pattern)::text ESCAPE '\'
    OR target_id::text ILIKE sqlc.arg(keyword_pattern)::text ESCAPE '\'
    OR request_id ILIKE sqlc.arg(keyword_pattern)::text ESCAPE '\'
    OR result ILIKE sqlc.arg(keyword_pattern)::text ESCAPE '\')
ORDER BY id DESC LIMIT sqlc.arg(page_limit);

-- 分页总数不受 after cursor 影响；过滤口径必须与对应列表查询保持一致。
-- name: CountManageMembers :one
SELECT COUNT(*)::bigint FROM principal
WHERE is_deleted=false AND principal_type='MEMBER';
-- name: CountManageApplications :one
SELECT COUNT(*)::bigint FROM principal WHERE is_deleted=false AND principal_type='APPLICATION';
-- name: CountManageApplicationSuggestions :one
SELECT COUNT(*)::bigint FROM principal
WHERE is_deleted=false AND principal_type='APPLICATION'
  AND strpos(lower(name), lower(sqlc.arg(application_name)::text)) > 0;

-- name: CountManageMemberSuggestions :one
SELECT COUNT(*)::bigint FROM principal
WHERE is_deleted=false
  AND principal_type='MEMBER'
  AND strpos(lower(name), lower(sqlc.arg(member_name)::text)) > 0;

-- name: CountManageGroups :one
SELECT COUNT(*)::bigint FROM principal_group
WHERE is_deleted=false
  AND (sqlc.arg(status)::text = '' OR status = sqlc.arg(status)::text);

-- name: CountManageModels :one
SELECT COUNT(*)::bigint FROM model
WHERE is_deleted=false
  AND (sqlc.arg(status)::text = '' OR status = sqlc.arg(status)::text);

-- name: CountManageProviders :one
SELECT COUNT(*)::bigint FROM provider
WHERE is_deleted=false
  AND (sqlc.arg(provider_type)::text = '' OR provider_type = sqlc.arg(provider_type)::text);

-- name: CountManageResources :one
SELECT COUNT(*)::bigint FROM provider_credential
WHERE is_deleted=false;

-- name: CountManageKeys :one
SELECT COUNT(*)::bigint FROM principal_access_key
WHERE principal_id=$1 AND is_deleted=false
  AND (sqlc.arg(include_expired)::boolean OR
       (status='ACTIVE' AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at>sqlc.arg(at)::timestamptz)));

-- name: CountManageOperations :one
SELECT COUNT(*)::bigint FROM operation_log
WHERE TRUE
  AND (sqlc.arg(operation_type)::text = '' OR operation_type = sqlc.arg(operation_type)::text)
  AND (sqlc.arg(result)::text = '' OR result = sqlc.arg(result)::text)
  AND (sqlc.arg(keyword_pattern)::text = ''
    OR operator_name ILIKE sqlc.arg(keyword_pattern)::text ESCAPE '\'
    OR operation_type ILIKE sqlc.arg(keyword_pattern)::text ESCAPE '\'
    OR target_type ILIKE sqlc.arg(keyword_pattern)::text ESCAPE '\'
    OR target_name ILIKE sqlc.arg(keyword_pattern)::text ESCAPE '\'
    OR target_id::text ILIKE sqlc.arg(keyword_pattern)::text ESCAPE '\'
    OR request_id ILIKE sqlc.arg(keyword_pattern)::text ESCAPE '\'
    OR result ILIKE sqlc.arg(keyword_pattern)::text ESCAPE '\');
-- name: CountManageApplicationOperations :one
SELECT COUNT(*)::bigint FROM operation_log
WHERE ((target_type='APPLICATION' AND target_id=sqlc.arg(application_id))
   OR (target_type='ACCESS_KEY' AND after_data->>'principalId'=sqlc.arg(application_id)::text)
   OR (target_type='GROUP' AND after_data->>'applicationId'=sqlc.arg(application_id)::text))
  AND (sqlc.arg(operation_type)::text = '' OR operation_type = sqlc.arg(operation_type)::text)
  AND (sqlc.arg(result)::text = '' OR result = sqlc.arg(result)::text)
  AND (sqlc.arg(keyword_pattern)::text = ''
    OR operator_name ILIKE sqlc.arg(keyword_pattern)::text ESCAPE '\'
    OR operation_type ILIKE sqlc.arg(keyword_pattern)::text ESCAPE '\'
    OR target_type ILIKE sqlc.arg(keyword_pattern)::text ESCAPE '\'
    OR target_name ILIKE sqlc.arg(keyword_pattern)::text ESCAPE '\'
    OR target_id::text ILIKE sqlc.arg(keyword_pattern)::text ESCAPE '\'
    OR request_id ILIKE sqlc.arg(keyword_pattern)::text ESCAPE '\'
    OR result ILIKE sqlc.arg(keyword_pattern)::text ESCAPE '\');

-- name: CountManageGroupMembers :one
SELECT COUNT(*)::bigint
FROM principal p
JOIN principal_group_membership g
  ON g.principal_id=p.id
WHERE g.group_id=$1 AND g.is_deleted=false
  AND p.is_deleted=false AND p.principal_type='MEMBER';

-- name: CountManageMemberGroups :one
SELECT COUNT(*)::bigint
FROM principal_group g
JOIN principal_group_membership pg
  ON pg.group_id=g.id
WHERE pg.principal_id=$1
  AND pg.is_deleted=false AND g.is_deleted=false;

-- name: CountManageGroupModels :one
SELECT COUNT(*)::bigint
FROM model m
JOIN principal_group_model_permission g ON g.model_id=m.id
WHERE g.group_id=$1
  AND g.is_deleted=false AND m.is_deleted=false;

-- name: ManageGroupKnowledgeBases :many
SELECT kb.id,kb.name,kb.description,kb.status
FROM knowledge_base kb
JOIN principal_group_knowledge_base_permission g ON g.knowledge_base_id=kb.id
WHERE g.group_id=$1 AND NOT g.is_deleted AND NOT kb.is_deleted AND (kb.id<$2 OR $2=0)
ORDER BY kb.id DESC LIMIT $3;
-- name: CountManageGroupKnowledgeBases :one
SELECT COUNT(*)::bigint
FROM knowledge_base kb
JOIN principal_group_knowledge_base_permission g ON g.knowledge_base_id=kb.id
WHERE g.group_id=$1 AND NOT g.is_deleted AND NOT kb.is_deleted;
-- name: ManageKnowledgeBaseSummary :one
SELECT id,name,description,status FROM knowledge_base WHERE id=$1 AND NOT is_deleted;
-- name: ManageKnowledgeBasePermissionExists :one
SELECT EXISTS(SELECT 1 FROM principal_group_knowledge_base_permission WHERE group_id=$1 AND knowledge_base_id=$2 AND NOT is_deleted);
-- name: ManageGrantKnowledgeBase :exec
INSERT INTO principal_group_knowledge_base_permission(id,group_id,knowledge_base_id,created_by,updated_by,created_at,updated_at)
VALUES($1,$2,$3,$4,$4,$5,$5);
-- name: ManageRevokeKnowledgeBase :exec
UPDATE principal_group_knowledge_base_permission SET is_deleted=true,updated_by=$3,updated_at=$4
WHERE group_id=$1 AND knowledge_base_id=$2 AND NOT is_deleted;
-- name: ManageDeleteGroupKnowledgeBases :exec
UPDATE principal_group_knowledge_base_permission SET is_deleted=true,updated_by=$2,updated_at=$3
WHERE group_id=$1 AND NOT is_deleted;

-- name: ManageGroupProviders :many
SELECT p.id,p.provider_code,p.provider_name,p.status
FROM provider p
JOIN principal_group_provider_permission g ON g.provider_id=p.id
WHERE g.group_id=$1 AND NOT g.is_deleted AND NOT p.is_deleted AND (p.id<$2 OR $2=0)
ORDER BY p.id DESC LIMIT $3;
-- name: CountManageGroupProviders :one
SELECT COUNT(*)::bigint
FROM provider p
JOIN principal_group_provider_permission g ON g.provider_id=p.id
WHERE g.group_id=$1 AND NOT g.is_deleted AND NOT p.is_deleted;
-- name: ManageProviderSummary :one
SELECT id,provider_code,provider_name,status FROM provider WHERE id=$1 AND NOT is_deleted;
-- name: ManageProviderPermissionExists :one
SELECT EXISTS(SELECT 1 FROM principal_group_provider_permission WHERE group_id=$1 AND provider_id=$2 AND NOT is_deleted);
-- name: ManageGrantProvider :exec
INSERT INTO principal_group_provider_permission(id,group_id,provider_id,created_by,updated_by,created_at,updated_at)
VALUES($1,$2,$3,$4,$4,$5,$5);
-- name: ManageRevokeProvider :exec
UPDATE principal_group_provider_permission SET is_deleted=true,updated_by=$3,updated_at=$4
WHERE group_id=$1 AND provider_id=$2 AND NOT is_deleted;
-- name: ManageDeleteGroupProviders :exec
UPDATE principal_group_provider_permission SET is_deleted=true,updated_by=$2,updated_at=$3
WHERE group_id=$1 AND NOT is_deleted;
-- name: ManageDeleteProviderPermissions :exec
UPDATE principal_group_provider_permission SET is_deleted=true,updated_by=$2,updated_at=$3
WHERE provider_id=$1 AND NOT is_deleted;
