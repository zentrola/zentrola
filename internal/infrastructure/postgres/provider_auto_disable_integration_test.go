package postgres

import (
	"testing"

	mgmt "github.com/zentrola/zentrola/internal/application/management"
	appsec "github.com/zentrola/zentrola/internal/application/security"
	"github.com/zentrola/zentrola/internal/domain/admin"
	"github.com/zentrola/zentrola/internal/infrastructure/idgen"
)

func TestDeleteLastResourceDisablesProviderIntegration(t *testing.T) {
	ctx, pool, _ := integrationDatabase(t)
	for _, statement := range []string{
		`INSERT INTO provider (id,provider_code,provider_name,provider_type,status,created_by,updated_by,created_at,updated_at)
		 VALUES (4401,'auto-disable-provider','Auto Disable Provider','OFFICIAL','ACTIVE','system','system',now(),now())`,
		`INSERT INTO provider_credential
		 (id,provider_id,resource_name,credential_ciphertext,credential_nonce,key_version,auth_type,auth_adapter,subscription_type,quota_status,is_enabled,created_by,updated_by,created_at,updated_at)
		 VALUES
		 (5501,4401,'enabled-credential',decode(repeat('51',32),'hex'),decode(repeat('51',12),'hex'),1,'SUBSCRIPTION','OPENAI_CODEX','PERSONAL','AVAILABLE',true,'system','system',now(),now()),
		 (5502,4401,'disabled-credential',decode(repeat('52',32),'hex'),decode(repeat('52',12),'hex'),1,'SUBSCRIPTION','OPENAI_CODEX','PERSONAL','AVAILABLE',false,'system','system',now(),now())`,
	} {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	ids := idgen.New(pool)
	service := mgmt.New(NewManagementStore(pool, ids), ids, nil, nil)
	actor := admin.Identity{System: true, DisplayName: "test"}
	providerStatus := func() string {
		t.Helper()
		var status string
		if err := pool.QueryRow(ctx, `SELECT status FROM provider WHERE id=4401`).Scan(&status); err != nil {
			t.Fatal(err)
		}
		return status
	}
	providerStatusAudits := func() int {
		t.Helper()
		var count int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM operation_log
			WHERE operation_type='PROVIDER_STATUS_CHANGE' AND target_id=4401`).Scan(&count); err != nil {
			t.Fatal(err)
		}
		return count
	}

	if err := service.DeleteResource(ctx, actor, 5501, appsec.RequestMeta{}); err != nil {
		t.Fatal(err)
	}
	if status := providerStatus(); status != "ACTIVE" {
		t.Fatalf("provider status after deleting one of two credentials=%s, want ACTIVE", status)
	}
	if count := providerStatusAudits(); count != 0 {
		t.Fatalf("provider status audit count after deleting one credential=%d, want 0", count)
	}

	if err := service.DeleteResource(ctx, actor, 5502, appsec.RequestMeta{}); err != nil {
		t.Fatal(err)
	}
	if status := providerStatus(); status != "DISABLED" {
		t.Fatalf("provider status after deleting last credential=%s, want DISABLED", status)
	}
	if count := providerStatusAudits(); count != 1 {
		t.Fatalf("provider status audit count after deleting last credential=%d, want 1", count)
	}
}
