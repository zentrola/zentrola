package postgres

import (
	"context"
	"io/fs"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/zentrola/zentrola/internal/infrastructure/idgen"
)

// insertSharedPDF 插入一条 PDF 文件记录，storage_key 按文件哈希生成，可与其他记录共用。
func insertSharedPDF(t *testing.T, ctx context.Context, pool *pgxpool.Pool, id int64, hash string) {
	t.Helper()
	if _, err := pool.Exec(ctx, `INSERT INTO knowledge_file (id,knowledge_base_id,title,file_name,file_type,file_size,file_hash,storage_driver,storage_key,next_attempt_at,created_by,updated_by,created_at,updated_at)
VALUES ($1,1,'手册','手册.pdf','PDF',10,$2::text,'LOCAL','kb/1/'||$2::text||'.pdf',now(),'admin:1','admin:1',now(),now())`, id, hash); err != nil {
		t.Fatal(err)
	}
}

func TestKnowledgeFilesShareOriginalByHash(t *testing.T) {
	ctx, pool, _ := integrationDatabase(t)
	knowledgeFixture(t, ctx, pool)
	hash := strings.Repeat("d", 64)
	insertSharedPDF(t, ctx, pool, 3101, hash)
	insertSharedPDF(t, ctx, pool, 3102, hash)

	store := NewKnowledgeStore(pool, idgen.New(pool))
	key := "kb/1/" + hash + ".pdf"
	referenced := func() bool {
		t.Helper()
		var result bool
		if err := store.LockStorageKey(ctx, key, func(r bool) error { result = r; return nil }); err != nil {
			t.Fatal(err)
		}
		return result
	}
	if _, err := pool.Exec(ctx, `DELETE FROM knowledge_file WHERE id=3101`); err != nil {
		t.Fatal(err)
	}
	if !referenced() {
		t.Fatal("shared original reported unreferenced while another file uses it")
	}
	if _, err := pool.Exec(ctx, `DELETE FROM knowledge_file WHERE id=3102`); err != nil {
		t.Fatal(err)
	}
	if referenced() {
		t.Fatal("original still reported referenced after the last file was deleted")
	}
}

func TestKnowledgeFileSharedStorageMigrationRoundTrip(t *testing.T) {
	ctx, pool, _ := isolatedDatabase(t)
	db := stdlib.OpenDBFromPool(pool)
	defer db.Close()
	source, _ := fs.Sub(migrations, "migrations")
	provider, err := goose.NewProvider(goose.DialectPostgres, db, source, goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 72); err != nil {
		t.Fatal(err)
	}
	knowledgeFixture(t, ctx, pool)
	hash := strings.Repeat("e", 64)
	insertSharedPDF(t, ctx, pool, 3201, hash)
	insertSharedPDF(t, ctx, pool, 3202, hash)
	if _, err := provider.DownTo(ctx, 71); err == nil || !strings.Contains(err.Error(), "Cannot restore unique knowledge file storage keys") {
		t.Fatal("down migration restored the unique index over shared originals", err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM knowledge_file WHERE id=3202`); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.DownTo(ctx, 71); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO knowledge_file (id,knowledge_base_id,title,file_name,file_type,file_size,file_hash,storage_driver,storage_key,next_attempt_at,created_by,updated_by,created_at,updated_at)
VALUES (3203,1,'手册','手册.pdf','PDF',10,$1::text,'LOCAL','kb/1/'||$1::text||'.pdf',now(),'admin:1','admin:1',now(),now())`, hash); err == nil {
		t.Fatal("unique storage key index was not restored")
	}
	if _, err := provider.UpTo(ctx, 72); err != nil {
		t.Fatal("repeated migration failed", err)
	}
}
