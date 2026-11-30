package gateway

import (
	"context"
	"time"

	appsec "github.com/zentrola/zentrola/internal/application/security"
	domainquota "github.com/zentrola/zentrola/internal/domain/quota"
)

// KnowledgeQuota 是成员或应用检索知识库时适用的额度：个人月额度，以及授权了该知识库的启用分组的月额度。
// GroupIDs 列出这些分组（不论是否设置了额度），用量计入它们的月度统计。
type KnowledgeQuota struct {
	Scopes   []domainquota.Scope
	GroupIDs []int64
}

// KnowledgeQuotaStore 解析调用方检索某个知识库时的额度范围。
type KnowledgeQuotaStore interface {
	ResolveKnowledgeQuota(ctx context.Context, principalID, knowledgeBaseID int64) (KnowledgeQuota, error)
}

// knowledgeCaller 决定内部调用记在谁名下：callerID 为 0 时记在 SYSTEM 主体名下且不做额度准入；
// 否则记在调用方名下、计入授权分组，并在调用上游前做额度准入，超额时返回 ErrBudgetExceeded。
func (s *Service) knowledgeCaller(ctx context.Context, callerID, knowledgeBaseID, systemPrincipalID int64) (appsec.PrincipalIdentity, []int64, error) {
	if callerID == 0 {
		return appsec.PrincipalIdentity{ID: systemPrincipalID}, nil, nil
	}
	store, ok := s.store.(KnowledgeQuotaStore)
	if !ok {
		return appsec.PrincipalIdentity{}, nil, ErrUnavailable
	}
	quota, err := store.ResolveKnowledgeQuota(ctx, callerID, knowledgeBaseID)
	if err != nil {
		return appsec.PrincipalIdentity{}, nil, err
	}
	if s.quotaAdmission != nil && len(quota.Scopes) > 0 {
		decision, err := s.quotaAdmission.Check(ctx, quota.Scopes, time.Now().UTC())
		if err != nil {
			return appsec.PrincipalIdentity{}, nil, ErrUnavailable
		}
		if !decision.Allowed {
			return appsec.PrincipalIdentity{}, nil, ErrBudgetExceeded
		}
	}
	return appsec.PrincipalIdentity{ID: callerID}, append([]int64(nil), quota.GroupIDs...), nil
}
