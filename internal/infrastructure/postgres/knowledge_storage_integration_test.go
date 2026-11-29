package postgres

import (
	"context"
	"io/fs"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

func knowledgeFixture(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	for _, statement := range []string{
		`INSERT INTO model (id,model_code,display_name,model_type,embedding_dimensions,max_input_tokens,status,created_by,updated_by,created_at,updated_at)
         VALUES (601,'kb-store-embedding','KB Store Embedding','EMBEDDING',3,8192,'ACTIVE','system','system',now(),now())`,
		`INSERT INTO knowledge_base (id,name,embedding_model_id,embedding_dimensions,created_by,updated_by,created_at,updated_at)
         VALUES (1,'制度库',601,3,'admin:1','admin:1',now(),now()),(12,'产品库',601,3,'admin:1','admin:1',now(),now())`,
		`INSERT INTO knowledge_article (id,knowledge_base_id,title,content,content_hash,byte_size,next_attempt_at,created_by,updated_by,created_at,updated_at)
         VALUES (101,1,'请假制度','请假需要提前申请',repeat('a',64),24,now(),'admin:1','admin:1',now(),now())`,
	} {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
}

func insertKnowledgeChunk(t *testing.T, ctx context.Context, pool *pgxpool.Pool, id int64, seq int, content string, vector []float32) {
	t.Helper()
	encoded, err := encodeVector(vector)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO knowledge_chunk
(id,knowledge_base_id,knowledge_article_id,seq,content,content_lower,content_hash,token_count,embedding,embedding_version,embedding_model_id,created_at,updated_at)
VALUES ($1,1,101,$2,$3,lower($3),repeat('c',64),10,$4::vector,1,601,now(),now())`, id, seq, content, encoded); err != nil {
		t.Fatal(err)
	}
}

// explain 在关闭顺序扫描的事务里取查询计划，验证检索 SQL 能命中预期索引。
func explain(t *testing.T, ctx context.Context, pool *pgxpool.Pool, query string, args ...any) string {
	t.Helper()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	if _, err := tx.Exec(ctx, "SET LOCAL enable_seqscan = off"); err != nil {
		t.Fatal(err)
	}
	rows, err := tx.Query(ctx, "EXPLAIN "+query, args...)
	if err != nil {
		t.Fatal(err)
	}
	lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(lines, "\n")
}

func TestKnowledgeVectorStorageAndIndexes(t *testing.T) {
	ctx, pool, _ := integrationDatabase(t)
	if err := checkRequiredExtensions(ctx, pool); err != nil {
		t.Fatal(err)
	}
	knowledgeFixture(t, ctx, pool)
	insertKnowledgeChunk(t, ctx, pool, 1001, 0, "请假需要提前申请", []float32{0.1, 0.2, 0.3})
	insertKnowledgeChunk(t, ctx, pool, 1002, 1, "Annual LEAVE policy", []float32{-1, 0.5, 2.25})

	var stored string
	if err := pool.QueryRow(ctx, `SELECT embedding::text FROM knowledge_chunk WHERE id=1002`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if decoded, err := decodeVector(stored); err != nil || len(decoded) != 3 || decoded[0] != -1 || decoded[2] != 2.25 {
		t.Fatalf("stored vector %q decoded to %v, %v", stored, decoded, err)
	}

	indexes := NewKnowledgeVectorIndexes(pool)
	for range 2 {
		if err := indexes.Ensure(ctx, 1, 1, 3); err != nil {
			t.Fatal("ensure vector index:", err)
		}
	}
	plan := explain(t, ctx, pool, `SELECT id FROM knowledge_chunk
WHERE knowledge_base_id = 1 AND embedding_version = 1
ORDER BY embedding::vector(3) <=> $1::vector(3) LIMIT 5`, "[0.1,0.2,0.3]")
	if !strings.Contains(plan, "ix_knowledge_chunk_hnsw_1_1") {
		t.Fatalf("vector search did not use the HNSW index:\n%s", plan)
	}
	var nearest int64
	if err := pool.QueryRow(ctx, `SELECT id FROM knowledge_chunk WHERE knowledge_base_id = 1 AND embedding_version = 1
ORDER BY embedding::vector(3) <=> $1::vector(3) LIMIT 1`, "[0.1,0.2,0.3]").Scan(&nearest); err != nil || nearest != 1001 {
		t.Fatalf("nearest chunk = %d, err = %v", nearest, err)
	}

	// 中文两个字的关键词也要走 pg_bigm 组合 GIN 索引；英文按小写列匹配，不区分大小写。
	// 只有两行时按知识库过滤的 B 树更便宜，先造足量数据并更新统计信息，模拟真实规模下的低频关键词。
	if _, err := pool.Exec(ctx, `INSERT INTO knowledge_chunk
(id,knowledge_base_id,knowledge_article_id,seq,content,content_lower,content_hash,token_count,created_at,updated_at)
SELECT 5000+n,1,101,10+n,'第 '||n||' 段：考勤与报销说明','第 '||n||' 段：考勤与报销说明',repeat('d',64),10,now(),now()
FROM generate_series(1,30000) AS n`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "ANALYZE knowledge_chunk"); err != nil {
		t.Fatal(err)
	}
	plan = explain(t, ctx, pool, `SELECT id FROM knowledge_chunk WHERE knowledge_base_id = 1 AND content_lower LIKE likequery($1)`, "请假")
	if !strings.Contains(plan, "ix_knowledge_chunk_content_bigm") {
		t.Fatalf("keyword search did not use the bigm index:\n%s", plan)
	}
	var matched int64
	if err := pool.QueryRow(ctx, `SELECT id FROM knowledge_chunk WHERE knowledge_base_id = 1 AND content_lower LIKE likequery(lower($1))`, "Leave").Scan(&matched); err != nil || matched != 1002 {
		t.Fatalf("case-insensitive keyword match = %d, err = %v", matched, err)
	}

	// 上次 CONCURRENTLY 中途失败留下的无效索引会被重建。
	if _, err := pool.Exec(ctx, `UPDATE pg_index SET indisvalid = false WHERE indexrelid = 'ix_knowledge_chunk_hnsw_1_1'::regclass`); err != nil {
		t.Logf("skip invalid index rebuild check: %v", err)
	} else {
		if err := indexes.Ensure(ctx, 1, 1, 3); err != nil {
			t.Fatal(err)
		}
		var valid bool
		if err := pool.QueryRow(ctx, `SELECT indisvalid FROM pg_index WHERE indexrelid = 'ix_knowledge_chunk_hnsw_1_1'::regclass`).Scan(&valid); err != nil || !valid {
			t.Fatalf("invalid vector index was not rebuilt: valid=%v err=%v", valid, err)
		}
	}

	if err := indexes.Ensure(ctx, 1, 2, 3); err != nil {
		t.Fatal(err)
	}
	if err := indexes.Ensure(ctx, 12, 1, 3); err != nil {
		t.Fatal(err)
	}
	if err := indexes.DropExcept(ctx, 1, 2); err != nil {
		t.Fatal(err)
	}
	listIndexes := func() map[string]bool {
		t.Helper()
		rows, err := pool.Query(ctx, `SELECT c.relname FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
WHERE n.nspname=current_schema() AND c.relkind='i' AND c.relname LIKE 'ix_knowledge_chunk_hnsw_%'`)
		if err != nil {
			t.Fatal(err)
		}
		names, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		result := map[string]bool{}
		for _, name := range names {
			result[name] = true
		}
		return result
	}
	if got := listIndexes(); len(got) != 2 || !got["ix_knowledge_chunk_hnsw_1_2"] || !got["ix_knowledge_chunk_hnsw_12_1"] {
		t.Fatalf("indexes after dropping old version = %v", got)
	}
	if err := indexes.DropExcept(ctx, 1, 0); err != nil {
		t.Fatal(err)
	}
	if got := listIndexes(); len(got) != 1 || !got["ix_knowledge_chunk_hnsw_12_1"] {
		t.Fatalf("indexes after deleting knowledge base = %v", got)
	}
	if err := indexes.Ensure(ctx, 1, 1, MaxKnowledgeVectorDimensions+1); err == nil {
		t.Fatal("oversized vector index accepted")
	}
}

func TestKnowledgeTableConstraints(t *testing.T) {
	ctx, pool, _ := integrationDatabase(t)
	knowledgeFixture(t, ctx, pool)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	mustReject(t, ctx, tx, "23514", `INSERT INTO knowledge_chunk (id,knowledge_base_id,seq,content,content_lower,content_hash,token_count,created_at,updated_at)
VALUES (2001,1,0,'t','t',repeat('c',64),1,now(),now())`)
	mustReject(t, ctx, tx, "23514", `INSERT INTO knowledge_file (id,knowledge_base_id,title,file_name,file_type,file_size,file_hash,next_attempt_at,created_by,updated_by,created_at,updated_at)
VALUES (3001,1,'c','c.md','MARKDOWN',10,repeat('a',64),now(),'admin:1','admin:1',now(),now())`)
	mustReject(t, ctx, tx, "23514", `INSERT INTO knowledge_file (id,knowledge_base_id,title,file_name,file_type,file_size,file_hash,storage_driver,storage_key,next_attempt_at,created_by,updated_by,created_at,updated_at)
VALUES (3002,1,'d','d.pdf','PDF',10,repeat('a',64),'LOCAL','kb/../x.pdf',now(),'admin:1','admin:1',now(),now())`)
	mustReject(t, ctx, tx, "23514", `INSERT INTO knowledge_category (id,knowledge_base_id,path,depth,name,created_by,updated_by,created_at,updated_at)
VALUES (4001,1,'/4001/',2,'无父级','admin:1','admin:1',now(),now())`)
	mustReject(t, ctx, tx, "23514", `INSERT INTO knowledge_base (id,name,embedding_model_id,embedding_dimensions,created_by,updated_by,created_at,updated_at)
VALUES (99,'超维',601,2001,'admin:1','admin:1',now(),now())`)
}

func TestKnowledgeBaseMigrationRoundTrip(t *testing.T) {
	ctx, pool, _ := isolatedDatabase(t)
	db := stdlib.OpenDBFromPool(pool)
	defer db.Close()
	source, _ := fs.Sub(migrations, "migrations")
	provider, err := goose.NewProvider(goose.DialectPostgres, db, source, goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 70); err != nil {
		t.Fatal(err)
	}
	knowledgeFixture(t, ctx, pool)
	if _, err := provider.DownTo(ctx, 69); err == nil || !strings.Contains(err.Error(), "Cannot remove knowledge base tables") {
		t.Fatal("down migration dropped knowledge bases", err)
	}
	for _, statement := range []string{"DELETE FROM knowledge_article", "DELETE FROM knowledge_base"} {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := provider.DownTo(ctx, 69); err != nil {
		t.Fatal(err)
	}
	var tables int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.tables WHERE table_schema=current_schema() AND table_name LIKE 'knowledge_%'`).Scan(&tables); err != nil || tables != 0 {
		t.Fatalf("knowledge tables remain after rollback: %d %v", tables, err)
	}
	if _, err := provider.UpTo(ctx, 70); err != nil {
		t.Fatal("repeated migration failed", err)
	}
}
