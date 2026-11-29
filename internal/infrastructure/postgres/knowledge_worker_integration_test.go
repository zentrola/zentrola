package postgres

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	kb "github.com/zentrola/zentrola/internal/application/knowledge"
)

// countingEmbedder 按输入长度生成确定的向量，并记录调用次数。
type countingEmbedder struct {
	mu     sync.Mutex
	inputs []string
}

func (e *countingEmbedder) Embed(_ context.Context, input kb.EmbedInput) ([][]float32, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.inputs = append(e.inputs, input.Inputs...)
	vectors := make([][]float32, len(input.Inputs))
	for index, text := range input.Inputs {
		vectors[index] = make([]float32, input.Dimensions)
		vectors[index][0] = float32(len([]rune(text)))
		vectors[index][input.Dimensions-1] = 1
	}
	return vectors, nil
}

func (e *countingEmbedder) count() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.inputs)
}

func TestKnowledgeProcessorIntegration(t *testing.T) {
	ctx, pool, _ := integrationDatabase(t)
	knowledgeFixture(t, ctx, pool)
	for _, statement := range []string{
		`INSERT INTO knowledge_category (id,knowledge_base_id,path,depth,name,created_by,updated_by,created_at,updated_at)
         VALUES (201,1,'/201/',1,'制度','admin:1','admin:1',now(),now())`,
		`UPDATE knowledge_article SET content='# 请假

请假需要提前三天申请。

# 考勤

每天上午九点前打卡。',content_hash=repeat('b',64),category_id=201 WHERE id=101`,
		`INSERT INTO knowledge_file (id,knowledge_base_id,title,file_name,file_type,file_size,file_hash,content,content_hash,content_size,parser_version,parsed_at,next_attempt_at,created_by,updated_by,created_at,updated_at)
         VALUES (301,1,'说明','说明.txt','TEXT',10,repeat('c',64),'Zentrola 支持 OpenAI 协议。',repeat('d',64),30,1,now(),now(),'admin:1','admin:1',now(),now())`,
		`INSERT INTO knowledge_file (id,knowledge_base_id,title,file_name,file_type,file_size,file_hash,storage_driver,storage_key,next_attempt_at,created_by,updated_by,created_at,updated_at)
         VALUES (302,1,'手册','手册.pdf','PDF',10,repeat('e',64),'LOCAL','kb/1/x.pdf',now(),'admin:1','admin:1',now(),now())`,
		`UPDATE knowledge_base SET status='DISABLED' WHERE id=12`,
		`INSERT INTO knowledge_article (id,knowledge_base_id,title,content,content_hash,byte_size,next_attempt_at,created_by,updated_by,created_at,updated_at)
         VALUES (102,12,'停用库文章','内容',repeat('f',64),6,now(),'admin:1','admin:1',now(),now())`,
	} {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	store := NewKnowledgeWorkerStore(pool)
	embedder := &countingEmbedder{}
	processor, err := kb.NewProcessor(store, embedder, NewKnowledgeVectorIndexes(pool), nil, kb.ProcessorOptions{
		Owner: "it:1", Interval: time.Second, Batch: 4, LockTTL: time.Minute, EmbedTimeout: 10 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	status := func(table string, id int64) (string, int32) {
		t.Helper()
		var value string
		var chunks int32
		if err := pool.QueryRow(ctx, `SELECT status,chunk_count FROM `+table+` WHERE id=$1`, id).Scan(&value, &chunks); err != nil {
			t.Fatal(err)
		}
		return value, chunks
	}

	if claimed := processor.RunOnce(ctx); claimed != 2 {
		t.Fatalf("claimed = %d, want article and text file only", claimed)
	}
	if s, n := status("knowledge_article", 101); s != "READY" || n != 2 {
		t.Fatalf("article status=%s chunks=%d", s, n)
	}
	if s, n := status("knowledge_file", 301); s != "READY" || n != 1 {
		t.Fatalf("text file status=%s chunks=%d", s, n)
	}
	if s, _ := status("knowledge_file", 302); s != "PENDING" {
		t.Fatalf("unparsed pdf status = %s", s)
	}
	if s, _ := status("knowledge_article", 102); s != "PENDING" {
		t.Fatalf("disabled knowledge base article status = %s", s)
	}
	var heading, lower, embedding string
	var category *int64
	var version int32
	if err := pool.QueryRow(ctx, `SELECT heading_path,content_lower,embedding::text,embedding_version,category_id FROM knowledge_chunk
WHERE knowledge_article_id=101 AND seq=0`).Scan(&heading, &lower, &embedding, &version, &category); err != nil {
		t.Fatal(err)
	}
	if heading != "请假" || lower != "请假需要提前三天申请。" || version != 1 || category == nil || *category != 201 || !strings.HasPrefix(embedding, "[") {
		t.Fatalf("chunk heading=%q lower=%q version=%d category=%v embedding=%s", heading, lower, version, category, embedding)
	}
	if err := pool.QueryRow(ctx, `SELECT content_lower FROM knowledge_chunk WHERE knowledge_file_id=301`).Scan(&lower); err != nil || lower != "zentrola 支持 openai 协议。" {
		t.Fatalf("file chunk lower = %q err=%v", lower, err)
	}
	var indexExists bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
WHERE n.nspname=current_schema() AND c.relname=$1)`, knowledgeVectorIndexName(1, 1)).Scan(&indexExists); err != nil || !indexExists {
		t.Fatalf("vector index ensured = %v err=%v", indexExists, err)
	}

	// 编辑正文：未改动的段落复用已有向量，只向量化新内容。
	before := embedder.count()
	if _, err := pool.Exec(ctx, `UPDATE knowledge_article SET content=content||'

# 加班

加班需要审批。',content_hash=repeat('9',64),status='PENDING',next_attempt_at=now() WHERE id=101`); err != nil {
		t.Fatal(err)
	}
	processor.RunOnce(ctx)
	if s, n := status("knowledge_article", 101); s != "READY" || n != 3 || embedder.count()-before != 1 {
		t.Fatalf("edited article status=%s chunks=%d new embeddings=%d", s, n, embedder.count()-before)
	}

	// 处理期间知识库进入新代次：结果作废，不写入切块。
	if _, err := pool.Exec(ctx, `DELETE FROM knowledge_file WHERE id=302`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE knowledge_file SET status='PENDING',next_attempt_at=now() WHERE id=301`); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	items, err := store.Claim(ctx, "it:1", 4, false, now, now.Add(time.Minute))
	if err != nil || len(items) != 1 || items[0].ID != 301 {
		t.Fatalf("claim = %+v err=%v", items, err)
	}
	// 只有持有者能续期处理锁；续期后 locked_until 更新为新的期限。
	extendedUntil := now.Add(time.Hour).Truncate(time.Microsecond)
	if held, err := store.ExtendLock(ctx, "other:1", items[0], extendedUntil); err != nil || held {
		t.Fatalf("non-owner extended lock: held=%v err=%v", held, err)
	}
	if held, err := store.ExtendLock(ctx, "it:1", items[0], extendedUntil); err != nil || !held {
		t.Fatalf("owner lock renewal: held=%v err=%v", held, err)
	}
	var lockedUntil time.Time
	if err := pool.QueryRow(ctx, `SELECT locked_until FROM knowledge_file WHERE id=301`).Scan(&lockedUntil); err != nil || !lockedUntil.Equal(extendedUntil) {
		t.Fatalf("locked_until = %v, want %v (err=%v)", lockedUntil, extendedUntil, err)
	}
	config, err := store.ProcessingConfig(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE knowledge_base SET embedding_version=2 WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	applied, err := store.Complete(ctx, "it:1", kb.ItemOutcome{Item: items[0], Config: config}, now)
	if err != nil || applied {
		t.Fatalf("stale version complete applied=%v err=%v", applied, err)
	}
	// 其他实例接手后，原持有者既不能写回也不能改状态。
	if err := store.RetryLater(ctx, "other:1", items[0], "FAILED", now, "x"); err != nil {
		t.Fatal(err)
	}
	if s, _ := status("knowledge_file", 301); s != "PROCESSING" {
		t.Fatalf("non-owner changed status to %s", s)
	}
	if err := store.Release(ctx, "it:1", items[0], now); err != nil {
		t.Fatal(err)
	}
	var attempts int32
	// 第一轮成功处理时计了 1 次；这次领取计入的 1 次随归还退回。
	if err := pool.QueryRow(ctx, `SELECT status,attempt_count FROM knowledge_file WHERE id=301`).Scan(new(string), &attempts); err != nil || attempts != 1 {
		t.Fatalf("released attempts = %d err=%v", attempts, err)
	}

	// 重新处理：模拟确认重新处理后，处理完全部项即恢复 READY。
	for _, statement := range []string{
		`UPDATE knowledge_base SET status='REINDEXING',reindex_started_at=now(),embedding_version=3 WHERE id=1`,
		`DELETE FROM knowledge_chunk WHERE knowledge_base_id=1`,
		`UPDATE knowledge_article SET status='PENDING',next_attempt_at=now() WHERE id=101`,
		`UPDATE knowledge_file SET status='PENDING',next_attempt_at=now() WHERE id=301`,
	} {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	processor.RunOnce(ctx)
	var baseStatus string
	if err := pool.QueryRow(ctx, `SELECT status FROM knowledge_base WHERE id=1`).Scan(&baseStatus); err != nil || baseStatus != "READY" {
		t.Fatalf("knowledge base status after reindex = %s err=%v", baseStatus, err)
	}
	var stale int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM knowledge_chunk WHERE knowledge_base_id=1 AND embedding_version<>3`).Scan(&stale); err != nil || stale != 0 {
		t.Fatalf("chunks from old versions = %d err=%v", stale, err)
	}

	// 锁过期且尝试次数用完：直接标记失败。
	if _, err := pool.Exec(ctx, `UPDATE knowledge_file SET status='PROCESSING',locked_by='dead:1',locked_until=now()-interval '1 minute',attempt_count=5 WHERE id=301`); err != nil {
		t.Fatal(err)
	}
	if err := store.FailStale(ctx, time.Now().UTC(), kb.MaxProcessAttempts, "处理多次超时，已停止重试"); err != nil {
		t.Fatal(err)
	}
	var lastError *string
	if err := pool.QueryRow(ctx, `SELECT status,last_error FROM knowledge_file WHERE id=301`).Scan(&baseStatus, &lastError); err != nil ||
		baseStatus != "FAILED" || lastError == nil || *lastError != "处理多次超时，已停止重试" {
		t.Fatalf("stale file status=%s error=%v err=%v", baseStatus, lastError, err)
	}
}
