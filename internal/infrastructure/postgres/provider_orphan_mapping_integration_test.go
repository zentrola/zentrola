package postgres

import (
	"testing"

	mgmt "github.com/zentrola/zentrola/internal/application/management"
	appsec "github.com/zentrola/zentrola/internal/application/security"
	"github.com/zentrola/zentrola/internal/domain/admin"
	"github.com/zentrola/zentrola/internal/infrastructure/idgen"
)

func TestUpdateProviderCleansDeletedModelMapping(t *testing.T) {
	ctx, pool, _ := integrationDatabase(t)
	for _, statement := range []string{
		`INSERT INTO model (id,model_code,display_name,input_modalities,status,is_deleted,created_by,updated_by,created_at,updated_at)
		 VALUES (9301,'active-model','Active Model','["TEXT"]','ACTIVE',false,'system','system',now(),now()),
		        (9302,'deleted-model','Deleted Model','["TEXT"]','ACTIVE',true,'system','system',now(),now())`,
		`INSERT INTO provider (id,provider_code,provider_name,provider_type,status,created_by,updated_by,created_at,updated_at)
		 VALUES (9401,'orphan-mapping-provider','Orphan Mapping Provider','CUSTOM','DISABLED','system','system',now(),now())`,
		`INSERT INTO provider_endpoint (provider_id,protocol_type,base_url,created_by,updated_by,created_at,updated_at)
		 VALUES (9401,'OPENAI','https://dashscope.aliyuncs.com/compatible-mode/v1','system','system',now(),now()),
		        (9401,'ANTHROPIC','https://dashscope.aliyuncs.com/apps/anthropic','system','system',now(),now())`,
		`INSERT INTO provider_model (id,provider_id,model_id,upstream_model_code,priority,created_by,updated_by,created_at,updated_at)
		 VALUES (9501,9401,9301,'active-model',100,'system','system',now(),now()),
		        (9502,9401,9302,'deleted-model',100,'system','system',now(),now())`,
	} {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}

	ids := idgen.New(pool)
	service := mgmt.New(NewManagementStore(pool, ids), ids, nil, nil)
	const newURL = "https://llm-wy20meknu91is513.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"
	updated, err := service.UpdateProvider(ctx, admin.Identity{System: true, DisplayName: "Integration Test"}, 9401, mgmt.ProviderInput{
		Name:      "Orphan Mapping Provider",
		Endpoints: []mgmt.ProviderEndpoint{{ProtocolType: "OPENAI", BaseURL: newURL}},
		Mappings:  []mgmt.ProviderMappingInput{{ModelID: 9301, UpstreamModelCode: "active-model"}},
	}, appsec.RequestMeta{})
	if err != nil {
		t.Fatalf("update provider with deleted model mapping: %v", err)
	}
	if len(updated.Endpoints) != 1 || updated.Endpoints[0].ProtocolType != "OPENAI" || updated.Endpoints[0].BaseURL != newURL {
		t.Fatalf("updated endpoints = %+v", updated.Endpoints)
	}

	var baseURL string
	if err := pool.QueryRow(ctx, `SELECT base_url FROM provider_endpoint WHERE provider_id=9401 AND protocol_type='OPENAI'`).Scan(&baseURL); err != nil || baseURL != newURL {
		t.Fatalf("stored OpenAI endpoint = %q, err = %v", baseURL, err)
	}
	var anthropicCount, activeMappingCount, deletedMappingCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM provider_endpoint WHERE provider_id=9401 AND protocol_type='ANTHROPIC'`).Scan(&anthropicCount); err != nil || anthropicCount != 0 {
		t.Fatalf("Anthropic endpoint count = %d, err = %v", anthropicCount, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM provider_model WHERE id=9501 AND NOT is_deleted`).Scan(&activeMappingCount); err != nil || activeMappingCount != 1 {
		t.Fatalf("active model mapping count = %d, err = %v", activeMappingCount, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM provider_model WHERE id=9502 AND is_deleted`).Scan(&deletedMappingCount); err != nil || deletedMappingCount != 1 {
		t.Fatalf("deleted model mapping cleanup count = %d, err = %v", deletedMappingCount, err)
	}
}
