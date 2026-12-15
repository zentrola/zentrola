package postgres

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	kb "github.com/zentrola/zentrola/internal/application/knowledge"
	"github.com/zentrola/zentrola/internal/domain/admin"
	knowledgedomain "github.com/zentrola/zentrola/internal/domain/knowledge"
	localfiles "github.com/zentrola/zentrola/internal/infrastructure/filestore/local"
	"github.com/zentrola/zentrola/internal/infrastructure/postgres/dbgen"
)

// stubRenderer 把页码写进图片数据，供 stubTranscriber 识别。
type stubRenderer struct{}

func (stubRenderer) RenderPage(_ context.Context, _ []byte, pageNo int, maxEdge int) (kb.PageImage, error) {
	return kb.PageImage{Data: []byte{byte(pageNo)}, MediaType: "image/png", Width: maxEdge, Height: maxEdge}, nil
}

// stubTranscriber 对 rejected 里的页面拒绝图片，其余页面返回固定的转写文字；calls 记录每次调用的页码。
type stubTranscriber struct {
	mu       sync.Mutex
	rejected map[int]bool
	calls    []int
}

func (s *stubTranscriber) Transcribe(_ context.Context, input kb.TranscribeInput) (kb.Transcription, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	pageNo := int(input.Image.Data[0])
	s.calls = append(s.calls, pageNo)
	if s.rejected[pageNo] {
		return kb.Transcription{}, kb.ErrVisionInputRejected
	}
	input64, output64 := int64(1200), int64(80)
	return kb.Transcription{Text: fmt.Sprintf("第 %d 页：扫描件上的制度条文由视觉模型逐字转写。", pageNo), InputTokens: &input64, OutputTokens: &output64}, nil
}

func (s *stubTranscriber) take() []int {
	s.mu.Lock()
	defer s.mu.Unlock()
	calls := s.calls
	s.calls = nil
	return calls
}

func TestKnowledgeVisionTranscriptionIntegration(t *testing.T) {
	ctx, pool, _ := integrationDatabase(t)
	knowledgeFixture(t, ctx, pool)
	files, err := localfiles.New(filepath.Join(t.TempDir(), "knowledge"))
	if err != nil {
		t.Fatal(err)
	}
	page := strings.Repeat("知识库检索需要准确的页码。", 4)
	const original, key = "%PDF-mixed", "kb/1/mixed.pdf"
	if err := files.Put(ctx, key, bytes.NewReader([]byte(original)), int64(len(original))); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`INSERT INTO model (id,model_code,display_name,model_type,input_modalities,status,created_by,updated_by,created_at,updated_at)
         VALUES (602,'kb-vision','KB Vision','CHAT','["TEXT","IMAGE"]','ACTIVE','system','system',now(),now())`,
		`UPDATE knowledge_base SET vision_model_id=602 WHERE id=1`,
		`UPDATE knowledge_article SET status='READY' WHERE id=101`,
		`INSERT INTO knowledge_file (id,knowledge_base_id,title,file_name,file_type,file_size,file_hash,storage_driver,storage_key,next_attempt_at,created_by,updated_by,created_at,updated_at)
         VALUES (403,1,'扫描手册','扫描手册.pdf','PDF',10,repeat('c',64),'LOCAL','` + key + `',now(),'admin:1','admin:1',now(),now())`,
	} {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	extractor := pagesByContent{original: {{Text: page}, {ImageCoverage: 1}, {ImageCoverage: 1}}}
	transcriber := &stubTranscriber{rejected: map[int]bool{3: true}}
	store := NewKnowledgeWorkerStore(pool)
	processor, err := kb.NewProcessor(store, &countingEmbedder{}, nil, nil, kb.ProcessorOptions{
		Owner: "it:vision", Interval: time.Second, Batch: 2, LockTTL: time.Minute, EmbedTimeout: 10 * time.Second,
	}, kb.WithPDFParsing(files, extractor, 10, time.Minute), kb.WithPDFVision(stubRenderer{}, transcriber, 10, time.Minute, 2000))
	if err != nil {
		t.Fatal(err)
	}
	session := &knowledgeSession{q: dbgen.New(pool), actor: admin.Identity{ID: 1}}
	check := func(stage string, wantFailed int32, wantContent string) {
		t.Helper()
		var status string
		var content *string
		var failed int32
		if err := pool.QueryRow(ctx, `SELECT status,content,failed_page_count FROM knowledge_file WHERE id=403`).Scan(&status, &content, &failed); err != nil {
			t.Fatal(err)
		}
		if status != "READY" || content == nil || *content != wantContent || failed != wantFailed {
			t.Fatalf("%s: status=%s content=%v failed=%d", stage, status, content, failed)
		}
	}
	transcribed := func(pageNo int) string {
		return fmt.Sprintf("第 %d 页：扫描件上的制度条文由视觉模型逐字转写。", pageNo)
	}

	// 第一轮：第 2 页转写成功，第 3 页图片两次被拒绝，文件仍为 READY 并记录失败页数。
	processor.RunOnce(ctx)
	if calls := transcriber.take(); fmt.Sprint(calls) != "[2 3 3]" {
		t.Fatalf("first calls = %v", calls)
	}
	check("first", 1, page+"\f"+transcribed(2)+"\f")
	pages, err := session.FilePages(ctx, 403)
	if err != nil || len(pages) != 3 {
		t.Fatalf("pages = %+v err=%v", pages, err)
	}
	if scan := pages[1]; scan.Status != "DONE" || scan.ModelID == nil || *scan.ModelID != 602 || scan.ModelCode == nil || *scan.ModelCode != "kb-vision" ||
		scan.InputTokens == nil || *scan.InputTokens != 1200 || scan.OutputTokens == nil || *scan.OutputTokens != 80 {
		t.Fatalf("transcribed page = %+v", scan)
	}
	if rejected := pages[2]; rejected.Status != "FAILED" || rejected.LastError == nil || rejected.ModelID != nil {
		t.Fatalf("rejected page = %+v", rejected)
	}
	if pages[0].ModelID != nil || pages[0].InputTokens != nil {
		t.Fatalf("text layer page = %+v", pages[0])
	}

	// 文件不由本实例持有时，逐页写回不生效。
	if saved, err := store.SaveTranscribedPage(ctx, "it:other", kb.WorkItem{ID: 403}, kb.ParsedPage{PageNo: 3, Content: "x"},
		knowledgedomain.PDFParserVersion, time.Now().UTC()); err != nil || saved {
		t.Fatalf("save by other owner = %v err=%v", saved, err)
	}

	// 只重做失败的页面：复用第 2 页，只调用第 3 页。
	transcriber.rejected = nil
	write := func(onlyFailed bool) {
		t.Helper()
		if err := session.ReparseFile(ctx, 403, onlyFailed, time.Now().UTC()); err != nil {
			t.Fatal(err)
		}
	}
	write(true)
	var status string
	var content *string
	if err := pool.QueryRow(ctx, `SELECT status,content FROM knowledge_file WHERE id=403`).Scan(&status, &content); err != nil ||
		status != "PENDING" || content != nil {
		t.Fatalf("after reparse status=%s content=%v err=%v", status, content, err)
	}
	var chunks int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM knowledge_chunk WHERE knowledge_file_id=403`).Scan(&chunks); err != nil || chunks == 0 {
		t.Fatalf("old chunks should be kept until replaced: %d err=%v", chunks, err)
	}
	processor.RunOnce(ctx)
	if calls := transcriber.take(); fmt.Sprint(calls) != "[3]" {
		t.Fatalf("only failed pages calls = %v", calls)
	}
	check("only failed pages", 0, page+"\f"+transcribed(2)+"\f"+transcribed(3))

	// 全部重新解析：逐页记录被清空，所有扫描页重新转写。
	write(false)
	var remaining int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM knowledge_file_page WHERE knowledge_file_id=403`).Scan(&remaining); err != nil || remaining != 0 {
		t.Fatalf("pages after full reparse = %d err=%v", remaining, err)
	}
	processor.RunOnce(ctx)
	if calls := transcriber.take(); fmt.Sprint(calls) != "[2 3]" {
		t.Fatalf("full reparse calls = %v", calls)
	}
	check("full reparse", 0, page+"\f"+transcribed(2)+"\f"+transcribed(3))

	// 处理中的文件不会被重新解析语句改动。
	if _, err := pool.Exec(ctx, `UPDATE knowledge_file SET status='PROCESSING',locked_by='it:vision',locked_until=now()+interval '1 minute' WHERE id=403`); err != nil {
		t.Fatal(err)
	}
	write(false)
	if err := pool.QueryRow(ctx, `SELECT status,content FROM knowledge_file WHERE id=403`).Scan(&status, &content); err != nil ||
		status != "PROCESSING" || content == nil {
		t.Fatalf("processing file changed by reparse: status=%s content=%v err=%v", status, content, err)
	}
}
