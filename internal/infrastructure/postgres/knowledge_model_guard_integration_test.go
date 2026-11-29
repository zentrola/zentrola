package postgres

import (
	"errors"
	"io"
	"log/slog"
	"testing"

	mgmt "github.com/zentrola/zentrola/internal/application/management"
	appsec "github.com/zentrola/zentrola/internal/application/security"
	"github.com/zentrola/zentrola/internal/domain/admin"
	"github.com/zentrola/zentrola/internal/infrastructure/idgen"
)

// 被未删除知识库引用的向量模型不能停用、删除，所在服务商也不能删除；知识库删除后解除限制。
func TestEmbeddingModelUsedByKnowledgeBaseIntegration(t *testing.T) {
	ctx, pool, _ := integrationDatabase(t)
	for _, statement := range []string{
		`INSERT INTO admin_user (id,username,password_hash,display_name,status,created_by,updated_by,created_at,updated_at)
VALUES (71,'guard-admin','test-hash','Guard Admin','ACTIVE','system','system',now(),now())`,
		`INSERT INTO provider (id,provider_code,provider_name,provider_type,status,created_by,updated_by,created_at,updated_at)
VALUES (41,'guard-provider','Guard Provider','OFFICIAL','DISABLED','system','system',now(),now())`,
		`INSERT INTO model (id,model_code,display_name,model_type,embedding_dimensions,max_input_tokens,status,created_by,updated_by,created_at,updated_at)
VALUES (31,'guard-embedding','Guard Embedding','EMBEDDING',1024,8192,'ACTIVE','system','system',now(),now())`,
		`INSERT INTO provider_model (id,provider_id,model_id,upstream_model_code,priority,created_by,updated_by,created_at,updated_at)
VALUES (51,41,31,'guard-embedding',100,'system','system',now(),now())`,
		`INSERT INTO knowledge_base (id,name,embedding_model_id,embedding_dimensions,created_by,updated_by,created_at,updated_at)
VALUES (81,'在用的库',31,1024,'admin:71','admin:71',now(),now()),(82,'已删除的库',31,1024,'admin:71','admin:71',now(),now())`,
		`UPDATE knowledge_base SET is_deleted=true WHERE id=82`,
	} {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	ids := idgen.New(pool)
	store := NewManagementStore(pool, ids, slog.New(slog.NewTextHandler(io.Discard, nil)))
	service := mgmt.New(store, ids, nil, nil)
	actor := admin.Identity{ID: 71, DisplayName: "Guard Admin"}

	var count int64
	if err := store.Read(ctx, actor, func(r mgmt.Reader) error {
		var err error
		count, err = r.KnowledgeBasesUsingModel(ctx, 31)
		return err
	}); err != nil || count != 1 {
		t.Fatalf("knowledge bases using model = %d, err = %v; want 1 (deleted ones excluded)", count, err)
	}
	if err := service.SetModelStatus(ctx, actor, 31, "DISABLED", appsec.RequestMeta{}); !errors.Is(err, mgmt.ErrEmbeddingModelInUse) {
		t.Fatalf("disable error = %v, want ErrEmbeddingModelInUse", err)
	}
	if err := service.DeleteModel(ctx, actor, 31, appsec.RequestMeta{}); !errors.Is(err, mgmt.ErrEmbeddingModelInUse) {
		t.Fatalf("delete model error = %v, want ErrEmbeddingModelInUse", err)
	}
	if err := service.DeleteProvider(ctx, actor, 41, appsec.RequestMeta{}); !errors.Is(err, mgmt.ErrEmbeddingModelInUse) {
		t.Fatalf("delete provider error = %v, want ErrEmbeddingModelInUse", err)
	}
	var status string
	var mappingDeleted bool
	if err := pool.QueryRow(ctx, `SELECT m.status, pm.is_deleted FROM model m JOIN provider_model pm ON pm.model_id=m.id WHERE m.id=31`).Scan(&status, &mappingDeleted); err != nil {
		t.Fatal(err)
	}
	if status != "ACTIVE" || mappingDeleted {
		t.Fatalf("rejected changes were persisted: status=%s mappingDeleted=%v", status, mappingDeleted)
	}

	if _, err := pool.Exec(ctx, `UPDATE knowledge_base SET is_deleted=true WHERE id=81`); err != nil {
		t.Fatal(err)
	}
	if err := service.SetModelStatus(ctx, actor, 31, "DISABLED", appsec.RequestMeta{}); err != nil {
		t.Fatalf("disable unused model: %v", err)
	}
	if err := service.DeleteProvider(ctx, actor, 41, appsec.RequestMeta{}); err != nil {
		t.Fatalf("delete provider of unused model: %v", err)
	}
}
