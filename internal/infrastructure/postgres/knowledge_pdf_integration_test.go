package postgres

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	kb "github.com/zentrola/zentrola/internal/application/knowledge"
	knowledgedomain "github.com/zentrola/zentrola/internal/domain/knowledge"
	localfiles "github.com/zentrola/zentrola/internal/infrastructure/filestore/local"
)

// pagesByContent 按原件内容返回预设的逐页文字，模拟 PDF 提取器。
type pagesByContent map[string][]string

func (p pagesByContent) Extract(_ context.Context, data []byte, _ int) ([]string, error) {
	pages, ok := p[string(data)]
	if !ok {
		return nil, kb.ErrPDFInvalid
	}
	return pages, nil
}

func TestKnowledgeProcessorParsesPDFIntegration(t *testing.T) {
	ctx, pool, _ := integrationDatabase(t)
	knowledgeFixture(t, ctx, pool)
	files, err := localfiles.New(filepath.Join(t.TempDir(), "knowledge"))
	if err != nil {
		t.Fatal(err)
	}
	if err := files.Check(ctx); err != nil {
		t.Fatal(err)
	}
	page := strings.Repeat("知识库检索需要准确的页码。", 4)
	originals := map[int64]string{401: "%PDF-text", 402: "%PDF-scan"}
	for id, content := range originals {
		key := "kb/1/" + strings.Repeat(string(rune('a'+id-401)), 64) + ".pdf"
		if err := files.Put(ctx, key, bytes.NewReader([]byte(content)), int64(len(content))); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO knowledge_file (id,knowledge_base_id,title,file_name,file_type,file_size,file_hash,storage_driver,storage_key,next_attempt_at,created_by,updated_by,created_at,updated_at)
VALUES ($1,1,'手册','手册.pdf','PDF',$2,$3,'LOCAL',$4,now(),'admin:1','admin:1',now(),now())`,
			id, len(content), strings.Repeat(string(rune('a'+id-401)), 64), key); err != nil {
			t.Fatal(err)
		}
	}
	// 文章已处理完，只留下两个 PDF 待处理。
	if _, err := pool.Exec(ctx, `UPDATE knowledge_article SET status='READY' WHERE id=101`); err != nil {
		t.Fatal(err)
	}
	extractor := pagesByContent{"%PDF-text": {"1\n" + page, page + "\n2"}, "%PDF-scan": {"", "", "3"}}
	processor, err := kb.NewProcessor(NewKnowledgeWorkerStore(pool), &countingEmbedder{}, nil, nil, kb.ProcessorOptions{
		Owner: "it:pdf", Interval: time.Second, Batch: 4, LockTTL: time.Minute, EmbedTimeout: 10 * time.Second,
	}, kb.WithPDFParsing(files, extractor, 10, time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if claimed := processor.RunOnce(ctx); claimed != 2 {
		t.Fatalf("claimed = %d", claimed)
	}
	var status string
	var content *string
	var pageCount, parserVersion *int32
	var chunks int32
	if err := pool.QueryRow(ctx, `SELECT status,content,page_count,parser_version,chunk_count FROM knowledge_file WHERE id=401`).
		Scan(&status, &content, &pageCount, &parserVersion, &chunks); err != nil {
		t.Fatal(err)
	}
	if status != "READY" || content == nil || *content != page+"\f"+page || pageCount == nil || *pageCount != 2 ||
		parserVersion == nil || *parserVersion != knowledgedomain.PDFParserVersion || chunks < 1 {
		t.Fatalf("parsed pdf status=%s content=%v pages=%v version=%v chunks=%d", status, content, pageCount, parserVersion, chunks)
	}
	var first, last int32
	if err := pool.QueryRow(ctx, `SELECT min(page_start),max(page_end) FROM knowledge_chunk WHERE knowledge_file_id=401`).Scan(&first, &last); err != nil ||
		first != 1 || last != 2 {
		t.Fatalf("chunk pages %d-%d err=%v", first, last, err)
	}
	var lastError *string
	var attempts int32
	if err := pool.QueryRow(ctx, `SELECT status,last_error,attempt_count,content FROM knowledge_file WHERE id=402`).
		Scan(&status, &lastError, &attempts, &content); err != nil {
		t.Fatal(err)
	}
	if status != "FAILED" || lastError == nil || *lastError != "未识别到文字，暂不支持扫描件" || attempts != 1 || content != nil {
		t.Fatalf("scanned pdf status=%s error=%v attempts=%d content=%v", status, lastError, attempts, content)
	}

	// 重新处理只重新切块，不再读取原件：删掉原件后仍能处理完。
	if err := files.Delete(ctx, "kb/1/"+strings.Repeat("a", 64)+".pdf"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE knowledge_file SET status='PENDING',next_attempt_at=now() WHERE id=401`); err != nil {
		t.Fatal(err)
	}
	processor.RunOnce(ctx)
	if err := pool.QueryRow(ctx, `SELECT status FROM knowledge_file WHERE id=401`).Scan(&status); err != nil || status != "READY" {
		t.Fatalf("reprocessed pdf status = %s err=%v", status, err)
	}
}
