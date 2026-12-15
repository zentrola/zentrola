package postgres

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	kb "github.com/zentrola/zentrola/internal/application/knowledge"
)

func TestKnowledgeSearchStoreIntegration(t *testing.T) {
	ctx, pool, _ := integrationDatabase(t)
	knowledgeFixture(t, ctx, pool)
	for _, statement := range []string{
		`INSERT INTO knowledge_category (id,knowledge_base_id,path,depth,name,created_by,updated_by,created_at,updated_at)
         VALUES (201,1,'/201/',1,'制度','admin:1','admin:1',now(),now()),(202,1,'/202/',1,'产品','admin:1','admin:1',now(),now())`,
		`INSERT INTO knowledge_file (id,knowledge_base_id,category_id,title,file_name,file_type,file_size,file_hash,storage_driver,storage_key,page_count,content,content_hash,content_size,parser_version,parsed_at,next_attempt_at,created_by,updated_by,created_at,updated_at)
         VALUES (301,1,202,'介绍','介绍.pdf','PDF',10,repeat('c',64),'LOCAL','kb/1/c.pdf',3,'x',repeat('d',64),1,1,now(),now(),'admin:1','admin:1',now(),now())`,
	} {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	// 未经代码路径写入的切块：直接插入，向量手工指定。
	for _, chunk := range []struct {
		id       int64
		article  *int64
		file     *int64
		category int64
		seq      int
		content  string
		vector   string
		page     *int
	}{
		{1001, ptr64(101), nil, 201, 0, "请假需要提前三天申请", "[1,0,0]", nil},
		{1002, ptr64(101), nil, 201, 1, "加班需要部门审批", "[0,1,0]", nil},
		{1003, nil, ptr64(301), 202, 0, "Zentrola 支持 OpenAI 协议，请假系统可以接入", "[0,0,1]", ptrInt(3)},
		{1004, ptr64(101), nil, 201, 2, "100%_通配符 测试", "[0.5,0.5,0]", nil},
	} {
		if _, err := pool.Exec(ctx, `INSERT INTO knowledge_chunk (id,knowledge_base_id,knowledge_article_id,knowledge_file_id,category_id,seq,page_start,page_end,
content,content_lower,content_hash,token_count,embedding,embedding_version,embedding_model_id,created_at,updated_at)
VALUES ($1,1,$2,$3,$4,$5,$6,$6,$7,lower($7),repeat('e',64),5,$8::vector,1,601,now(),now())`,
			chunk.id, chunk.article, chunk.file, chunk.category, chunk.seq, chunk.page, chunk.content, chunk.vector); err != nil {
			t.Fatal(err)
		}
	}
	if err := NewKnowledgeVectorIndexes(pool).Ensure(ctx, 1, 1, 3); err != nil {
		t.Fatal(err)
	}
	store := NewKnowledgeSearchStore(pool)

	matches, err := store.VectorSearch(ctx, kb.VectorQuery{KnowledgeBaseID: 1, EmbeddingVersion: 1, Dimensions: 3, Vector: []float32{0.9, 0.1, 0}, Limit: 3})
	if err != nil || len(matches) != 3 || matches[0].ID != 1001 || matches[1].ID != 1004 || matches[0].Distance > matches[1].Distance {
		t.Fatalf("vector matches = %+v err=%v", matches, err)
	}
	matches, err = store.VectorSearch(ctx, kb.VectorQuery{KnowledgeBaseID: 1, EmbeddingVersion: 1, Dimensions: 3, Vector: []float32{1, 0, 0}, CategoryIDs: []int64{202}, Limit: 10})
	if err != nil || len(matches) != 1 || matches[0].ID != 1003 {
		t.Fatalf("filtered vector matches = %+v err=%v", matches, err)
	}
	if _, err := store.VectorSearch(ctx, kb.VectorQuery{KnowledgeBaseID: 1, EmbeddingVersion: 1, Dimensions: 3, Vector: []float32{1}, Limit: 3}); err == nil {
		t.Fatal("vector with wrong dimensions accepted")
	}

	ids, err := store.KeywordSearch(ctx, kb.KeywordQuery{KnowledgeBaseID: 1, Keywords: []string{"openai"}, Limit: 10})
	if err != nil || len(ids) != 1 || ids[0] != 1003 {
		t.Fatalf("case-insensitive keyword ids = %v err=%v", ids, err)
	}
	// 命中两个关键词的切块排在只命中一个的前面。
	ids, err = store.KeywordSearch(ctx, kb.KeywordQuery{KnowledgeBaseID: 1, Keywords: []string{"请假", "提前"}, Limit: 10})
	if err != nil || len(ids) != 2 || ids[0] != 1001 || ids[1] != 1003 {
		t.Fatalf("ranked keyword ids = %v err=%v", ids, err)
	}
	ids, err = store.KeywordSearch(ctx, kb.KeywordQuery{KnowledgeBaseID: 1, Keywords: []string{"请假"}, CategoryIDs: []int64{201}, Limit: 10})
	if err != nil || len(ids) != 1 || ids[0] != 1001 {
		t.Fatalf("filtered keyword ids = %v err=%v", ids, err)
	}
	// % 与 _ 按字面匹配。
	ids, err = store.KeywordSearch(ctx, kb.KeywordQuery{KnowledgeBaseID: 1, Keywords: []string{"%_"}, Limit: 10})
	if err != nil || len(ids) != 1 || ids[0] != 1004 {
		t.Fatalf("wildcard keyword ids = %v err=%v", ids, err)
	}

	chunks, err := store.SearchChunks(ctx, []int64{1003, 1001})
	if err != nil || len(chunks) != 2 {
		t.Fatalf("chunks = %+v err=%v", chunks, err)
	}
	for _, chunk := range chunks {
		switch chunk.ID {
		case 1003:
			if chunk.FileID == nil || chunk.Title != "介绍" || chunk.FileName == nil || *chunk.FileName != "介绍.pdf" || chunk.PageStart == nil || *chunk.PageStart != 3 {
				t.Fatalf("file chunk = %+v", chunk)
			}
		case 1001:
			if chunk.ArticleID == nil || chunk.Title != "请假制度" || chunk.FileName != nil || chunk.PageStart != nil {
				t.Fatalf("article chunk = %+v", chunk)
			}
		}
	}

	// 查询条件与索引一致：向量检索可走 HNSW 部分索引，关键词检索可走组合 bigm 索引。
	// 数据很少时优化器会改用按知识库过滤的 B 树索引；在回滚的事务里删掉它们，只验证目标索引可用。
	plan := func(statement string, args ...any) string {
		t.Helper()
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(context.Background())
		for _, setup := range []string{"SET LOCAL enable_seqscan = off", "DROP INDEX ix_knowledge_chunk_base_hash", "DROP INDEX ix_knowledge_chunk_base_category"} {
			if _, err := tx.Exec(ctx, setup); err != nil {
				t.Fatal(err)
			}
		}
		rows, err := tx.Query(ctx, "EXPLAIN "+statement, args...)
		if err != nil {
			t.Fatal(err)
		}
		lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(lines, "\n")
	}
	if got := plan(`SELECT id FROM knowledge_chunk WHERE knowledge_base_id = 1 AND embedding_version = 1 AND embedding IS NOT NULL
ORDER BY embedding::vector(3) <=> $1::vector(3) LIMIT 5`, "[1,0,0]"); !strings.Contains(got, knowledgeVectorIndexName(1, 1)) {
		t.Fatalf("vector search does not use the HNSW index:\n%s", got)
	}
	if got := plan(`SELECT id FROM knowledge_chunk WHERE knowledge_base_id = $1 AND (content_lower LIKE likequery(lower($2::text)))`, int64(1), "请假"); !strings.Contains(got, "ix_knowledge_chunk_content_bigm") {
		t.Fatalf("keyword search does not use the bigm index:\n%s", got)
	}
}

func ptr64(v int64) *int64 { return &v }

func ptrInt(v int) *int { return &v }
