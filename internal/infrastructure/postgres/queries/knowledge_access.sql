-- 调用方（成员或应用）通过所在的启用分组访问知识库：默认拒绝，多组授权取并集；
-- 调用方本身必须有效，知识库未删除且未停用。

-- name: CallerKnowledgeBases :many
SELECT kb.id,kb.name,kb.description,kb.status
FROM knowledge_base kb
WHERE NOT kb.is_deleted AND kb.status<>'DISABLED'
  AND EXISTS (
    SELECT 1 FROM principal p
    JOIN principal_group_membership membership ON membership.principal_id=p.id AND NOT membership.is_deleted
    JOIN principal_group g ON g.id=membership.group_id AND NOT g.is_deleted AND g.status='ACTIVE'
    JOIN principal_group_knowledge_base_permission permission
        ON permission.group_id=g.id AND permission.knowledge_base_id=kb.id AND NOT permission.is_deleted
    WHERE p.id=sqlc.arg(principal_id) AND NOT p.is_deleted AND p.status='ACTIVE' AND p.principal_type IN ('MEMBER','APPLICATION'))
ORDER BY kb.id DESC
LIMIT 500;

-- name: CallerKnowledgeBaseAccessible :one
SELECT EXISTS (
    SELECT 1 FROM principal p
    JOIN principal_group_membership membership ON membership.principal_id=p.id AND NOT membership.is_deleted
    JOIN principal_group g ON g.id=membership.group_id AND NOT g.is_deleted AND g.status='ACTIVE'
    JOIN principal_group_knowledge_base_permission permission
        ON permission.group_id=g.id AND NOT permission.is_deleted
    JOIN knowledge_base kb ON kb.id=permission.knowledge_base_id AND NOT kb.is_deleted AND kb.status<>'DISABLED'
    WHERE p.id=sqlc.arg(principal_id) AND kb.id=sqlc.arg(knowledge_base_id)
      AND NOT p.is_deleted AND p.status='ACTIVE' AND p.principal_type IN ('MEMBER','APPLICATION'));

-- name: SoftDeleteKnowledgeBasePermissions :exec
UPDATE principal_group_knowledge_base_permission SET is_deleted=true,updated_by=$2,updated_at=$3
WHERE knowledge_base_id=$1 AND NOT is_deleted;
