package postgres

import (
	"context"
	"io/fs"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	app "github.com/zentrola/zentrola/internal/application/billing"
	"github.com/zentrola/zentrola/internal/domain/usage"
	"github.com/zentrola/zentrola/internal/infrastructure/idgen"
	"github.com/zentrola/zentrola/internal/infrastructure/postgres/dbgen"
)

// 知识库后台调用记在内置 SYSTEM 主体名下，额度汇总、API Key 计费核算和用量查询照常覆盖。
func TestKnowledgeBaseUsageIsRatedUnderSystemPrincipal(t *testing.T) {
	ctx, pool, _ := integrationDatabase(t)
	var systemID int64
	var systemName string
	if err := pool.QueryRow(ctx, `SELECT id,name FROM principal WHERE principal_type='SYSTEM' AND NOT is_deleted`).Scan(&systemID, &systemName); err != nil || systemName != "知识库" {
		t.Fatalf("built-in system principal missing: id=%d name=%q err=%v", systemID, systemName, err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO principal (id,principal_type,name,status,created_by,updated_by,created_at,updated_at)
VALUES (9299,'SYSTEM','另一个系统主体','ACTIVE','system','system',now(),now())`); err == nil || !strings.Contains(err.Error(), "uk_principal_system") {
		t.Fatalf("second system principal accepted: %v", err)
	}

	usageAt := time.Date(2026, 9, 1, 1, 0, 0, 0, time.UTC)
	for _, statement := range []string{
		`INSERT INTO model (id,model_code,display_name,model_type,embedding_dimensions,max_input_tokens,status,created_by,updated_by,created_at,updated_at)
         VALUES (9201,'kb-embedding','KB Embedding','EMBEDDING',1024,8192,'ACTIVE','system','system',$1,$1)`,
		`INSERT INTO provider (id,provider_code,provider_name,provider_type,status,created_by,updated_by,created_at,updated_at)
         VALUES (9202,'kb-provider','KB Provider','OFFICIAL','ACTIVE','system','system',$1,$1)`,
		`INSERT INTO provider_model (id,provider_id,model_id,upstream_model_code,priority,created_by,updated_by,created_at,updated_at)
         VALUES (9203,9202,9201,'kb-upstream',100,'system','system',$1,$1)`,
		`INSERT INTO provider_credential (
             id,provider_id,resource_name,credential_ciphertext,credential_nonce,key_version,
             auth_type,auth_adapter,created_by,updated_by,created_at,updated_at
         ) VALUES (
             9204,9202,'KB API Key',decode(repeat('22',32),'hex'),decode(repeat('22',12),'hex'),1,
             'API_KEY','TEST','system','system',$1,$1
         )`,
		`INSERT INTO provider_credential_model_price (
             id,provider_credential_id,provider_model_id,currency,input_price,output_price,cached_input_price,
             effective_at,created_by,created_at
         ) VALUES (9205,9204,9203,'CNY',2,0,0,$1,'system',$1)`,
	} {
		if _, err := pool.Exec(ctx, statement, usageAt.Add(-time.Hour)); err != nil {
			t.Fatal(err)
		}
	}

	input, output, cached := int64(1000), int64(0), int64(0)
	store := NewUsageStore(pool)
	if err := store.WriteBatch(ctx, []usage.Event{{
		RequestID: "kb-embed-1", ClientProtocol: "OPENAI_EMBEDDINGS",
		Scene: usage.SceneKnowledgeBase, KnowledgeBaseID: 88, PrincipalID: systemID,
		ModelID: 9201, RequestAt: usageAt, CompletedAt: usageAt, Status: usage.Success,
		Attempt: &usage.Attempt{
			AttemptNo: 1, ProviderID: 9202, ProviderModelID: 9203, ResourceID: 9204, ModelID: 9201,
			StartedAt: usageAt, CompletedAt: usageAt, Status: usage.Success,
			InputTokens: &input, OutputTokens: &output, CachedInputTokens: &cached,
		},
	}}); err != nil {
		t.Fatal(err)
	}
	var scene string
	var knowledgeBaseID *int64
	var accessKeyNull bool
	if err := pool.QueryRow(ctx, `SELECT usage_scene,knowledge_base_id,access_key_id IS NULL FROM usage_record WHERE request_id='kb-embed-1'`).Scan(&scene, &knowledgeBaseID, &accessKeyNull); err != nil ||
		scene != "KNOWLEDGE_BASE" || knowledgeBaseID == nil || *knowledgeBaseID != 88 || !accessKeyNull {
		t.Fatalf("knowledge base usage stored incorrectly: scene=%q kb=%v accessKeyNull=%v err=%v", scene, knowledgeBaseID, accessKeyNull, err)
	}

	// 场景与知识库 ID 必须成对出现。
	for _, statement := range []string{
		`INSERT INTO usage_record (id,request_id,attempt_no,principal_id,provider_id,provider_model_id,provider_credential_id,model_id,usage_scene,client_protocol,started_at,completed_at,latency_ms,status,created_at)
         VALUES (9301,'kb-missing-id',1,$1,9202,9203,9204,9201,'KNOWLEDGE_BASE','OPENAI_EMBEDDINGS',now(),now(),0,'SUCCESS',now())`,
		`INSERT INTO usage_record (id,request_id,attempt_no,principal_id,provider_id,provider_model_id,provider_credential_id,model_id,usage_scene,knowledge_base_id,client_protocol,started_at,completed_at,latency_ms,status,created_at)
         VALUES (9302,'gateway-with-kb',1,$1,9202,9203,9204,9201,'MODEL_GATEWAY',88,'OPENAI_EMBEDDINGS',now(),now(),0,'SUCCESS',now())`,
	} {
		if _, err := pool.Exec(ctx, statement, systemID); err == nil || !strings.Contains(err.Error(), "ck_usage_record_scene_knowledge_base") {
			t.Fatalf("scene and knowledge base mismatch accepted: %v", err)
		}
	}

	var tallied int64
	if err := pool.QueryRow(ctx, `SELECT used_tokens FROM monthly_token_usage WHERE scope_type='PRINCIPAL' AND scope_id=$1`, systemID).Scan(&tallied); err != nil || tallied != 1000 {
		t.Fatalf("monthly usage was not tallied for the system principal: tokens=%d err=%v", tallied, err)
	}

	billingStore := NewBillingStore(pool)
	service := app.New(billingStore, idgen.New(pool))
	summary, err := service.RatePendingAPIKeyUsage(ctx, 100)
	if err != nil || summary.Created != 1 {
		t.Fatalf("knowledge base usage was not rated: summary=%+v err=%v", summary, err)
	}
	var ratedPrincipal int64
	var cost string
	if err := pool.QueryRow(ctx, `SELECT r.principal_id,r.total_cost::text FROM usage_rating r JOIN usage_record u ON u.id=r.usage_record_id WHERE u.request_id='kb-embed-1'`).Scan(&ratedPrincipal, &cost); err != nil ||
		ratedPrincipal != systemID || cost != "0.00200000000000" {
		t.Fatalf("rating principal=%d cost=%q err=%v", ratedPrincipal, cost, err)
	}
	attribution, err := billingStore.CurrentAPIKeyAttribution(ctx, usageAt.Add(-time.Hour), usageAt.Add(time.Hour))
	if err != nil || len(attribution) != 1 || attribution[0].PrincipalID != systemID || attribution[0].Tokens != 1000 {
		t.Fatalf("cost attribution omitted knowledge base usage: %+v err=%v", attribution, err)
	}

	rows, err := dbgen.New(pool).QueryUsage(ctx, dbgen.QueryUsageParams{
		FromTime: pgTime(usageAt.Add(-time.Hour)), ToTime: pgTime(usageAt.Add(time.Hour)),
		PrincipalType: "SYSTEM", PageLimit: 10,
	})
	if err != nil || len(rows) != 1 || rows[0].RequestID != "kb-embed-1" || rows[0].PrincipalName != "知识库" {
		t.Fatalf("usage query for system principal = %+v err=%v", rows, err)
	}
	var listedMembers int64
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM principal WHERE principal_type IN ('MEMBER','APPLICATION') AND id=$1`, systemID).Scan(&listedMembers); err != nil || listedMembers != 0 {
		t.Fatal("system principal leaked into member or application lists")
	}
}

func TestKnowledgeUsageMigrationRoundTrip(t *testing.T) {
	ctx, pool, _ := isolatedDatabase(t)
	db := stdlib.OpenDBFromPool(pool)
	defer db.Close()
	source, _ := fs.Sub(migrations, "migrations")
	provider, err := goose.NewProvider(goose.DialectPostgres, db, source, goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 69); err != nil {
		t.Fatal(err)
	}
	countSystem := func() int64 {
		t.Helper()
		var count int64
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM principal WHERE principal_type='SYSTEM'`).Scan(&count); err != nil {
			t.Fatal(err)
		}
		return count
	}
	if countSystem() != 1 {
		t.Fatal("system principal was not created")
	}
	var systemID int64
	if err := pool.QueryRow(ctx, `SELECT id FROM principal WHERE principal_type='SYSTEM'`).Scan(&systemID); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`INSERT INTO model (id,model_code,display_name,input_modalities,status,created_by,updated_by,created_at,updated_at)
         VALUES (30,'kb-model','KB Model','["TEXT"]','ACTIVE','system','system',now(),now())`,
		`INSERT INTO provider (id,provider_code,provider_name,provider_type,status,created_by,updated_by,created_at,updated_at)
         VALUES (40,'kb-provider','KB Provider','OFFICIAL','ACTIVE','system','system',now(),now())`,
		`INSERT INTO provider_model (id,provider_id,model_id,upstream_model_code,priority,created_by,updated_by,created_at,updated_at)
         VALUES (50,40,30,'kb-upstream',100,'system','system',now(),now())`,
		`INSERT INTO provider_credential (id,provider_id,resource_name,credential_ciphertext,credential_nonce,key_version,created_by,updated_by,created_at,updated_at)
         VALUES (60,40,'KB',decode(repeat('00',32),'hex'),decode(repeat('00',12),'hex'),1,'system','system',now(),now())`,
	} {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO usage_record (id,request_id,attempt_no,principal_id,provider_id,provider_model_id,provider_credential_id,model_id,usage_scene,knowledge_base_id,client_protocol,input_tokens,started_at,completed_at,latency_ms,status,created_at)
VALUES (70,'kb-usage',1,$1,40,50,60,30,'KNOWLEDGE_BASE',88,'OPENAI_EMBEDDINGS',10,now(),now(),0,'SUCCESS',now())`, systemID); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.DownTo(ctx, 67); err == nil || !strings.Contains(err.Error(), "Cannot remove knowledge base usage") {
		t.Fatal("down migration dropped knowledge base usage", err)
	}
	if _, err := pool.Exec(context.Background(), "DELETE FROM usage_record WHERE id=70"); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.DownTo(ctx, 67); err != nil {
		t.Fatal(err)
	}
	if countSystem() != 0 {
		t.Fatal("down migration kept the system principal")
	}
	if _, err := provider.UpTo(ctx, 69); err != nil {
		t.Fatal("repeated migration failed", err)
	}
	if countSystem() != 1 {
		t.Fatal("repeated migration did not recreate the system principal")
	}
}
