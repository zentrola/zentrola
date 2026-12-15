package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	gw "github.com/zentrola/zentrola/internal/application/gateway"
	kb "github.com/zentrola/zentrola/internal/application/knowledge"
	mgmt "github.com/zentrola/zentrola/internal/application/management"
	appsec "github.com/zentrola/zentrola/internal/application/security"
	"github.com/zentrola/zentrola/internal/domain/admin"
	domainquota "github.com/zentrola/zentrola/internal/domain/quota"
	"github.com/zentrola/zentrola/internal/infrastructure/postgres/dbgen"
)

// knowledgeCallerSession 以成员或应用身份读取知识库：不复核管理员，权限由每次查询按分组授权的当前状态判断。
type knowledgeCallerSession struct{ *knowledgeSession }

// ReadAsCaller 在只读事务中执行调用方读取，不加管理写锁、不复核管理员身份。
func (s *KnowledgeStore) ReadAsCaller(ctx context.Context, fn func(kb.CallerReader) error) error {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return s.knowledgeError(ctx, "begin_caller_transaction", err)
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	session := knowledgeCallerSession{&knowledgeSession{q: dbgen.New(tx), actor: admin.Identity{}, store: s}}
	if err := fn(session); err != nil {
		return s.knowledgeError(ctx, "execute_caller_callback", err)
	}
	return s.knowledgeError(ctx, "commit_caller_transaction", tx.Commit(ctx))
}

func (s knowledgeCallerSession) AccessibleKnowledgeBases(ctx context.Context, principalID int64) ([]kb.AccessibleKnowledgeBase, error) {
	rows, err := s.q.CallerKnowledgeBases(ctx, principalID)
	if err != nil {
		return nil, err
	}
	result := make([]kb.AccessibleKnowledgeBase, len(rows))
	for index, row := range rows {
		result[index] = kb.AccessibleKnowledgeBase{ID: row.ID, Name: row.Name, Description: row.Description, Status: row.Status}
	}
	return result, nil
}

func (s knowledgeCallerSession) KnowledgeBaseAccessible(ctx context.Context, principalID, knowledgeBaseID int64) (bool, error) {
	return s.q.CallerKnowledgeBaseAccessible(ctx, dbgen.CallerKnowledgeBaseAccessibleParams{
		PrincipalID: principalID, KnowledgeBaseID: knowledgeBaseID,
	})
}

// ResolveKnowledgeQuota 返回调用方检索知识库时的额度：个人月额度，以及授权了该知识库的启用分组的月额度。
func (s *GatewayStore) ResolveKnowledgeQuota(ctx context.Context, principalID, knowledgeBaseID int64) (gw.KnowledgeQuota, error) {
	row, err := dbgen.New(s.pool).GatewayKnowledgeQuotaConfiguration(ctx, dbgen.GatewayKnowledgeQuotaConfigurationParams{
		PrincipalID: principalID, KnowledgeBaseID: knowledgeBaseID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return gw.KnowledgeQuota{}, gw.ErrAuthentication
	}
	if err != nil {
		return gw.KnowledgeQuota{}, s.gatewayError(ctx, "get_knowledge_token_quota", err)
	}
	scopes, groupIDs, err := tokenQuotaScopes(principalID, row.MonthlyTokenLimit, row.GroupQuotas)
	if err != nil {
		return gw.KnowledgeQuota{}, s.gatewayError(ctx, "decode_knowledge_token_quota", err)
	}
	return gw.KnowledgeQuota{Scopes: scopes, GroupIDs: groupIDs}, nil
}

// tokenQuotaScopes 把个人额度与 JSON 形式的分组额度 [{"id":1,"limit":100}] 转成额度范围；
// 未设置额度的分组只出现在 groupIDs 中，用于计入分组的月度用量。
func tokenQuotaScopes(principalID int64, principalLimit *int64, groupQuotasJSON string) ([]domainquota.Scope, []int64, error) {
	scopes := make([]domainquota.Scope, 0)
	if principalLimit != nil {
		scopes = append(scopes, domainquota.Scope{Type: domainquota.Principal, ID: principalID, Limit: *principalLimit})
	}
	var groupQuotas []struct {
		ID    int64  `json:"id"`
		Limit *int64 `json:"limit"`
	}
	if err := json.Unmarshal([]byte(groupQuotasJSON), &groupQuotas); err != nil {
		return nil, nil, err
	}
	groupIDs := make([]int64, 0, len(groupQuotas))
	for _, groupQuota := range groupQuotas {
		groupIDs = append(groupIDs, groupQuota.ID)
		if groupQuota.Limit != nil {
			scopes = append(scopes, domainquota.Scope{Type: domainquota.Group, ID: groupQuota.ID, Limit: *groupQuota.Limit})
		}
	}
	return scopes, groupIDs, nil
}

func (s *managementSession) GroupKnowledgeBases(ctx context.Context, id int64, p mgmt.Page) ([]mgmt.KnowledgeBaseSummary, error) {
	rows, err := s.q.ManageGroupKnowledgeBases(ctx, dbgen.ManageGroupKnowledgeBasesParams{GroupID: id, ID: p.After, Limit: managementPageLimit(p)})
	if err != nil {
		return nil, err
	}
	result := make([]mgmt.KnowledgeBaseSummary, len(rows))
	for index, row := range rows {
		result[index] = mgmt.KnowledgeBaseSummary{ID: row.ID, Name: row.Name, Description: row.Description, Status: row.Status}
	}
	return result, nil
}

func (s *managementSession) CountGroupKnowledgeBases(ctx context.Context, id int64) (int64, error) {
	return s.q.CountManageGroupKnowledgeBases(ctx, id)
}

func (s *managementSession) KnowledgeBaseSummary(ctx context.Context, id int64) (mgmt.KnowledgeBaseSummary, error) {
	row, err := s.q.ManageKnowledgeBaseSummary(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return mgmt.KnowledgeBaseSummary{}, appsec.ErrNotFound
	}
	if err != nil {
		return mgmt.KnowledgeBaseSummary{}, err
	}
	return mgmt.KnowledgeBaseSummary{ID: row.ID, Name: row.Name, Description: row.Description, Status: row.Status}, nil
}

func (s *managementSession) SetGroupKnowledgeBase(ctx context.Context, groupID, knowledgeBaseID int64, grant bool) (bool, error) {
	exists, err := s.q.ManageKnowledgeBasePermissionExists(ctx, dbgen.ManageKnowledgeBasePermissionExistsParams{GroupID: groupID, KnowledgeBaseID: knowledgeBaseID})
	if err != nil || exists == grant {
		return false, err
	}
	now := pgTime(time.Now().UTC())
	if grant {
		id, err := s.store.ids.NextID(ctx)
		if err != nil {
			return false, err
		}
		err = s.q.ManageGrantKnowledgeBase(ctx, dbgen.ManageGrantKnowledgeBaseParams{
			ID: id, GroupID: groupID, KnowledgeBaseID: knowledgeBaseID, CreatedBy: actorRef(s.actor.ID), CreatedAt: now,
		})
		return err == nil, err
	}
	err = s.q.ManageRevokeKnowledgeBase(ctx, dbgen.ManageRevokeKnowledgeBaseParams{
		GroupID: groupID, KnowledgeBaseID: knowledgeBaseID, UpdatedBy: actorRef(s.actor.ID), UpdatedAt: now,
	})
	return err == nil, err
}

var (
	_ kb.CallerStore         = (*KnowledgeStore)(nil)
	_ gw.KnowledgeQuotaStore = (*GatewayStore)(nil)
)
