package postgres

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/zentrola/zentrola/internal/infrastructure/postgres/dbgen"
)

// TestGatewayCandidatesFilterByGroupProviderPermission 是这个特性的主用例：同一个模型映射到两个服务商时，
// 不同分组的调用方只拿到自己分组授权的那一个，从而让 A 组走官方、B 组走中转。
// 过滤写在 GatewayCandidates / GatewayRouteExists / 模型发现三处 SQL 里，这里逐一覆盖，
// 免得哪天谁把那条谓词删掉而测试仍然全绿。
func TestGatewayCandidatesFilterByGroupProviderPermission(t *testing.T) {
	ctx, pool, _ := integrationDatabase(t)
	withFixture(t, ctx, pool, func(tx pgx.Tx) {
		seedTwoProviderRouting(t, ctx, tx)
		query := dbgen.New(tx)

		candidates := func(principalID int64) []int64 {
			t.Helper()
			rows, err := query.GatewayCandidates(ctx, dbgen.GatewayCandidatesParams{
				ModelID: 30, PrincipalID: principalID, PreferredProtocol: "ANTHROPIC",
			})
			if err != nil {
				t.Fatal(err)
			}
			providers := make([]int64, len(rows))
			for index, row := range rows {
				providers[index] = row.ProviderID
			}
			return providers
		}
		routeExists := func(principalID int64) bool {
			t.Helper()
			exists, err := query.GatewayRouteExists(ctx, dbgen.GatewayRouteExistsParams{ModelID: 30, PrincipalID: principalID})
			if err != nil {
				t.Fatal(err)
			}
			return exists
		}

		// 官方组的成员只看得到官方服务商，中转组的成员只看得到中转服务商。
		if got := candidates(10); len(got) != 1 || got[0] != 40 {
			t.Fatalf("official group candidates = %v, want [40]", got)
		}
		if got := candidates(11); len(got) != 1 || got[0] != 41 {
			t.Fatalf("relay group candidates = %v, want [41]", got)
		}
		// principal_id 传 0 表示知识库向量化等内部调用，不做分组过滤，两个服务商都要在。
		if got := candidates(0); len(got) != 2 {
			t.Fatalf("internal caller candidates = %v, want both providers", got)
		}
		if !routeExists(10) || !routeExists(11) || !routeExists(0) {
			t.Fatal("route must exist while both groups are authorized")
		}

		// 模型发现与实际可路由一致：官方组只列出官方服务商的编码。
		discovered, err := query.OpenAIModels(ctx, 10)
		if err != nil || len(discovered) != 1 || discovered[0].ModelCode != "sonnet" || discovered[0].ProviderCode != "anthropic" {
			t.Fatalf("official group model discovery = %+v err=%v", discovered, err)
		}
		if discovered, err := query.OpenAIModels(ctx, 11); err != nil || len(discovered) != 1 || discovered[0].ProviderCode != "relay" {
			t.Fatalf("relay group model discovery = %+v err=%v", discovered, err)
		}
		if anthropic, err := query.AnthropicModels(ctx, 10); err != nil || len(anthropic) != 1 || anthropic[0].ModelCode != "sonnet" {
			t.Fatalf("anthropic model discovery = %+v err=%v", anthropic, err)
		}

		// 撤销中转组的服务商授权：没有候选、没有可用路由，模型也不再列出。
		mustExec(t, ctx, tx, `UPDATE principal_group_provider_permission SET is_deleted=true WHERE group_id=21`)
		if got := candidates(11); len(got) != 0 {
			t.Fatalf("revoked group still has candidates: %v", got)
		}
		if routeExists(11) {
			t.Fatal("revoked group must not report an available route")
		}
		if discovered, err := query.OpenAIModels(ctx, 11); err != nil || len(discovered) != 0 {
			t.Fatalf("revoked group still discovers models: %+v err=%v", discovered, err)
		}
		if anthropic, err := query.AnthropicModels(ctx, 11); err != nil || len(anthropic) != 0 {
			t.Fatalf("revoked group still discovers anthropic models: %+v err=%v", anthropic, err)
		}
		// 官方组不受影响，撤销只作用于那一个分组。
		if got := candidates(10); len(got) != 1 || got[0] != 40 {
			t.Fatalf("official group candidates changed after revoking another group: %v", got)
		}

		// 分组被停用时授权也不生效：与模型授权、知识库授权的判定一致。
		mustExec(t, ctx, tx, `UPDATE principal_group SET status='DISABLED' WHERE id=20`)
		if got := candidates(10); len(got) != 0 {
			t.Fatalf("disabled group still has candidates: %v", got)
		}
		if routeExists(10) {
			t.Fatal("disabled group must not report an available route")
		}
	})
}

// seedTwoProviderRouting 在通用夹具之上补出两条上游：官方 provider 40（夹具已建）与中转 provider 41，
// 同一个模型 30 映射到两者；成员 10 属于官方组 20，成员 11 属于中转组 21，两组都授权了模型 30。
func seedTwoProviderRouting(t *testing.T, ctx context.Context, tx pgx.Tx) {
	t.Helper()
	mustExec(t, ctx, tx, `
INSERT INTO principal (id,principal_type,name,status,created_by,updated_by,created_at,updated_at)
VALUES (11,'MEMBER','Relay Member','ACTIVE','system','system',now(),now());
INSERT INTO provider (id,provider_code,provider_name,provider_type,status,created_by,updated_by,created_at,updated_at)
VALUES (41,'relay','中转','CUSTOM','ACTIVE','system','system',now(),now());
INSERT INTO provider_endpoint (provider_id,protocol_type,base_url,created_by,updated_by,created_at,updated_at)
VALUES (41,'ANTHROPIC','https://relay.example.com','system','system',now(),now());
INSERT INTO provider_model (id,provider_id,model_id,upstream_model_code,priority,created_by,updated_by,created_at,updated_at)
VALUES (52,41,30,'sonnet-upstream',100,'system','system',now(),now());
INSERT INTO provider_credential (id,provider_id,resource_name,credential_ciphertext,credential_nonce,key_version,created_by,updated_by,created_at,updated_at)
VALUES (60,40,'Official Key',decode(repeat('00',32),'hex'),decode(repeat('00',12),'hex'),1,'system','system',now(),now()),
       (61,41,'Relay Key',decode(repeat('00',32),'hex'),decode(repeat('00',12),'hex'),1,'system','system',now(),now());
INSERT INTO principal_group_membership (id,principal_id,group_id,created_by,updated_by,created_at,updated_at)
VALUES (80,10,20,'system','system',now(),now()),(81,11,21,'system','system',now(),now());
INSERT INTO principal_group_model_permission (id,group_id,model_id,created_by,updated_by,created_at,updated_at)
VALUES (90,20,30,'system','system',now(),now()),(91,21,30,'system','system',now(),now());
INSERT INTO principal_group_provider_permission (id,group_id,provider_id,created_by,updated_by,created_at,updated_at)
VALUES (95,20,40,'system','system',now(),now()),(96,21,41,'system','system',now(),now());`)
}
