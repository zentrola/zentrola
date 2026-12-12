package postgres

import (
	"errors"
	"slices"
	"testing"

	kb "github.com/zentrola/zentrola/internal/application/knowledge"
	mgmt "github.com/zentrola/zentrola/internal/application/management"
	appsec "github.com/zentrola/zentrola/internal/application/security"
	"github.com/zentrola/zentrola/internal/domain/admin"
	domainquota "github.com/zentrola/zentrola/internal/domain/quota"
	"github.com/zentrola/zentrola/internal/infrastructure/idgen"
)

// 分组知识库授权：成员与应用都通过所在的启用分组获得权限，默认拒绝，多组取并集；
// 删除分组或知识库时授权一并失效，检索额度只计入授权了该知识库的分组。
func TestGroupKnowledgeBaseAccessIntegration(t *testing.T) {
	ctx, pool, _ := integrationDatabase(t)
	knowledgeFixture(t, ctx, pool)
	for _, statement := range []string{
		`INSERT INTO admin_user (id,username,password_hash,display_name,status,created_by,updated_by,created_at,updated_at)
         VALUES (9801,'kb-access-admin','test-hash','KB Access Admin','ACTIVE','system','system',now(),now())`,
		`INSERT INTO knowledge_base (id,name,embedding_model_id,embedding_dimensions,status,created_by,updated_by,created_at,updated_at)
         VALUES (13,'停用库',601,3,'DISABLED','admin:1','admin:1',now(),now())`,
		`INSERT INTO principal (id,principal_type,name,status,monthly_token_limit,created_by,updated_by,created_at,updated_at)
         VALUES (701,'MEMBER','成员甲','ACTIVE',1000,'system','system',now(),now()),
                (702,'APPLICATION','应用乙','ACTIVE',NULL,'system','system',now(),now()),
                (703,'MEMBER','未分组成员','ACTIVE',NULL,'system','system',now(),now()),
                (704,'MEMBER','停用成员','DISABLED',NULL,'system','system',now(),now())`,
		`INSERT INTO principal_group (id,group_code,group_name,status,monthly_token_limit,created_by,updated_by,created_at,updated_at)
         VALUES (801,'hr','人事组','ACTIVE',500,'system','system',now(),now()),
                (802,'sales','销售组','ACTIVE',NULL,'system','system',now(),now()),
                (803,'off','停用组','DISABLED',NULL,'system','system',now(),now())`,
		`INSERT INTO principal_group_membership (id,group_id,principal_id,created_by,updated_by,created_at,updated_at)
         VALUES (811,801,701,'system','system',now(),now()),(812,802,701,'system','system',now(),now()),
                (813,802,702,'system','system',now(),now()),(814,801,704,'system','system',now(),now()),
                (815,803,703,'system','system',now(),now())`,
	} {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	ids := idgen.New(pool)
	actor := admin.Identity{ID: 9801, Username: "kb-access-admin", DisplayName: "KB Access Admin"}
	groups := mgmt.New(NewManagementStore(pool, ids), ids, nil, nil)
	knowledgeStore := NewKnowledgeStore(pool, ids)
	service := kb.New(knowledgeStore, ids, nil, kb.WithCallerStore(knowledgeStore))

	// 停用的知识库不能新授予；停用分组不能新授予。
	if err := groups.SetGroupKnowledgeBase(ctx, actor, 801, 13, true, appsec.RequestMeta{}); !errors.Is(err, mgmt.ErrConflict) {
		t.Fatalf("grant disabled knowledge base: %v", err)
	}
	if err := groups.SetGroupKnowledgeBase(ctx, actor, 803, 1, true, appsec.RequestMeta{}); !errors.Is(err, mgmt.ErrConflict) {
		t.Fatalf("grant on disabled group: %v", err)
	}
	if err := groups.SetGroupKnowledgeBase(ctx, actor, 801, 999, true, appsec.RequestMeta{}); !errors.Is(err, appsec.ErrNotFound) {
		t.Fatalf("grant missing knowledge base: %v", err)
	}
	if err := groups.SetGroupKnowledgeBase(ctx, actor, 801, 1, true, appsec.RequestMeta{}); err != nil {
		t.Fatal(err)
	}
	// 重复授予保持幂等，不写操作日志。
	if err := groups.SetGroupKnowledgeBase(ctx, actor, 801, 1, true, appsec.RequestMeta{}); err != nil {
		t.Fatal(err)
	}
	if _, err := groups.UpdateGroupWithModels(ctx, actor, 802, "销售组", "", nil, []int64{1, 12}, nil, appsec.RequestMeta{}); err != nil {
		t.Fatal(err)
	}
	var grants int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM operation_log WHERE operation_type='GROUP_KNOWLEDGE_BASE_GRANT'`).Scan(&grants); err != nil || grants != 3 {
		t.Fatalf("grant audits=%d err=%v", grants, err)
	}
	authorized := func(id int64) []int64 {
		t.Helper()
		base, err := service.KnowledgeBase(ctx, actor, id)
		if err != nil {
			t.Fatal(err)
		}
		result := make([]int64, len(base.AuthorizedGroups))
		for index, group := range base.AuthorizedGroups {
			result[index] = group.ID
		}
		return result
	}
	if got := authorized(1); !slices.Equal(got, []int64{802, 801}) {
		t.Fatalf("authorized groups of base 1: %v", got)
	}
	listed, err := service.KnowledgeBases(ctx, actor, kb.Page{Limit: 10}, kb.BaseFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, base := range listed.Items {
		if base.ID == 13 && len(base.AuthorizedGroups) != 0 {
			t.Fatalf("ungranted base lists groups: %+v", base.AuthorizedGroups)
		}
		if base.ID == 12 && (len(base.AuthorizedGroups) != 1 || base.AuthorizedGroups[0].Name != "销售组") {
			t.Fatalf("base 12 groups in list: %+v", base.AuthorizedGroups)
		}
	}
	page, err := groups.GroupKnowledgeBases(ctx, actor, 802, mgmt.Page{Limit: 1})
	if err != nil || page.Total != 2 || len(page.Items) != 1 || page.Items[0].ID != 12 {
		t.Fatalf("group knowledge bases page: %+v err=%v", page, err)
	}

	accessible := func(principalID int64) []int64 {
		t.Helper()
		bases, err := service.AccessibleKnowledgeBases(ctx, kb.Caller{PrincipalID: principalID})
		if err != nil {
			t.Fatal(err)
		}
		result := make([]int64, len(bases))
		for index, base := range bases {
			result[index] = base.ID
		}
		return result
	}
	for _, tc := range []struct {
		name      string
		principal int64
		want      []int64
	}{
		{"member union across groups", 701, []int64{12, 1}},
		{"application through group", 702, []int64{12, 1}},
		{"member only in disabled group", 703, []int64{}},
		{"disabled member", 704, []int64{}},
	} {
		if got := accessible(tc.principal); !slices.Equal(got, tc.want) {
			t.Fatalf("%s: got %v want %v", tc.name, got, tc.want)
		}
	}
	if _, err := service.AccessibleCategories(ctx, kb.Caller{PrincipalID: 703}, 1); !errors.Is(err, appsec.ErrNotFound) {
		t.Fatalf("categories without access: %v", err)
	}
	if categories, err := service.AccessibleCategories(ctx, kb.Caller{PrincipalID: 702}, 1); err != nil || len(categories) != 0 {
		t.Fatalf("categories for application: %+v err=%v", categories, err)
	}

	// 额度只计入授权了该知识库的启用分组：知识库 1 由 801、802 授权，知识库 12 只由 802 授权。
	gateway := NewGatewayStore(pool)
	quota, err := gateway.ResolveKnowledgeQuota(ctx, 701, 1)
	slices.Sort(quota.GroupIDs)
	if err != nil || !slices.Equal(quota.GroupIDs, []int64{801, 802}) ||
		!slices.ContainsFunc(quota.Scopes, func(s domainquota.Scope) bool { return s.Type == domainquota.Principal && s.Limit == 1000 }) ||
		!slices.ContainsFunc(quota.Scopes, func(s domainquota.Scope) bool { return s.Type == domainquota.Group && s.ID == 801 && s.Limit == 500 }) {
		t.Fatalf("quota for base 1: %+v err=%v", quota, err)
	}
	if quota, err = gateway.ResolveKnowledgeQuota(ctx, 701, 12); err != nil || !slices.Equal(quota.GroupIDs, []int64{802}) || len(quota.Scopes) != 1 {
		t.Fatalf("quota for base 12: %+v err=%v", quota, err)
	}

	// 停用知识库后不再可检索；撤销后不再可检索；删除分组与知识库时授权一并删除。
	if _, err := pool.Exec(ctx, `UPDATE knowledge_base SET status='DISABLED' WHERE id=12`); err != nil {
		t.Fatal(err)
	}
	if got := accessible(702); !slices.Equal(got, []int64{1}) {
		t.Fatalf("disabled base still listed: %v", got)
	}
	if _, err := groups.UpdateGroupWithModels(ctx, actor, 802, "销售组", "", nil, []int64{12}, nil, appsec.RequestMeta{}); err != nil {
		t.Fatal("keeping an existing grant on a disabled base must succeed:", err)
	}
	if got := accessible(702); len(got) != 0 {
		t.Fatalf("revoked base still listed: %v", got)
	}
	if err := groups.DeleteGroup(ctx, actor, 801, appsec.RequestMeta{}); err != nil {
		t.Fatal(err)
	}
	if got := authorized(1); len(got) != 0 {
		t.Fatalf("deleted or revoked groups still listed: %v", got)
	}
	if err := service.DeleteKnowledgeBase(ctx, actor, 12, appsec.RequestMeta{}); err != nil {
		t.Fatal(err)
	}
	var active int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM principal_group_knowledge_base_permission WHERE NOT is_deleted`).Scan(&active); err != nil || active != 0 {
		t.Fatalf("active permissions after deletes=%d err=%v", active, err)
	}
	if got := accessible(701); len(got) != 0 {
		t.Fatalf("member still has access: %v", got)
	}
}
