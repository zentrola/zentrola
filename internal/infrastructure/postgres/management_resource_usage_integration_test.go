package postgres

import (
	"testing"
	"time"

	mgmt "github.com/zentrola/zentrola/internal/application/management"
	"github.com/zentrola/zentrola/internal/infrastructure/postgres/dbgen"
)

func TestManageResourcesRecentSuccessfulUsage(t *testing.T) {
	ctx, pool, _ := integrationDatabase(t)
	now := time.Now().UTC().Truncate(time.Second)
	for _, statement := range []string{
		`INSERT INTO provider (id,provider_code,provider_name,provider_type,status,created_by,updated_by,created_at,updated_at)
         VALUES (6400,'usage-status-provider','Usage Status Provider','OFFICIAL','ACTIVE','system','system',$1,$1)`,
		`INSERT INTO model (id,model_code,display_name,input_modalities,status,created_by,updated_by,created_at,updated_at)
         VALUES (6300,'usage-status-model','Usage Status Model','["TEXT"]','ACTIVE','system','system',$1,$1)`,
		`INSERT INTO provider_model (id,provider_id,model_id,upstream_model_code,priority,created_by,updated_by,created_at,updated_at)
         VALUES (6500,6400,6300,'usage-status-model',100,'system','system',$1,$1)`,
		`INSERT INTO provider_credential (id,provider_id,resource_name,credential_ciphertext,credential_nonce,key_version,created_by,updated_by,created_at,updated_at)
         VALUES (6600,6400,'Recently Used',decode(repeat('11',32),'hex'),decode(repeat('22',12),'hex'),1,'system','system',$1,$1),
                (6601,6400,'Old or Failed',decode(repeat('33',32),'hex'),decode(repeat('44',12),'hex'),1,'system','system',$1,$1)`,
	} {
		if _, err := pool.Exec(ctx, statement, now); err != nil {
			t.Fatal(err)
		}
	}
	var principalID int64
	if err := pool.QueryRow(ctx, `SELECT id FROM principal WHERE principal_type='SYSTEM' AND NOT is_deleted`).Scan(&principalID); err != nil {
		t.Fatal(err)
	}
	failedError := "UPSTREAM_ERROR"
	for _, row := range []struct {
		id, resourceID    int64
		requestID, status string
		at                time.Time
		errorType         *string
	}{
		{6800, 6600, "usage-status-recent", "SUCCESS", now.Add(-5 * time.Minute), nil},
		{6801, 6601, "usage-status-old", "SUCCESS", now.Add(-25 * time.Hour), nil},
		{6802, 6601, "usage-status-failed", "FAILED", now.Add(-time.Minute), &failedError},
	} {
		_, err := pool.Exec(ctx, `INSERT INTO usage_record (
            id,request_id,attempt_no,principal_id,provider_id,provider_model_id,provider_credential_id,model_id,
            usage_scene,client_protocol,started_at,completed_at,latency_ms,status,error_type,created_at
        ) VALUES ($1,$2,1,$3,6400,6500,$4,6300,'MODEL_GATEWAY','OPENAI_RESPONSES',$5,$5,0,$6,$7,$5)`,
			row.id, row.requestID, principalID, row.resourceID, row.at, row.status, row.errorType)
		if err != nil {
			t.Fatal(err)
		}
	}
	session := &managementSession{q: dbgen.New(pool), readAt: now}
	resources, err := session.Resources(ctx, mgmt.Page{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, resource := range resources {
		switch resource.ID {
		case 6600:
			found++
			if resource.LastSuccessAt == nil || !resource.LastSuccessAt.Equal(now.Add(-5*time.Minute)) {
				t.Fatalf("recent success timestamp = %v", resource.LastSuccessAt)
			}
		case 6601:
			found++
			if resource.LastSuccessAt != nil {
				t.Fatalf("old success or recent failure treated as recent success: %v", resource.LastSuccessAt)
			}
		}
	}
	if found != 2 {
		t.Fatalf("found %d test resources", found)
	}
}
