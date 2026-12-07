package knowledge

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	domain "github.com/zentrola/zentrola/internal/domain/knowledge"
)

type retryCall struct {
	id      int64
	status  string
	next    time.Time
	message string
}

type fakeProcessingStore struct {
	mu        sync.Mutex
	items     []WorkItem
	config    ProcessingConfig
	reusable  map[string][]float32
	applied   bool
	completed []ItemOutcome
	retries   []retryCall
	released  []int64
	finished  int
	claimArgs []bool
	parsed    []ParsedPDF
	saveOK    bool
	// lockLost 为 true 时续期报告该项已不由本实例持有；extended 记录续期次数。
	lockLost bool
	extended int
}

func (f *fakeProcessingStore) ExtendLock(context.Context, string, WorkItem, time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.extended++
	return !f.lockLost, nil
}

func (f *fakeProcessingStore) SaveParsedPDF(_ context.Context, _ string, _ WorkItem, parsed ParsedPDF, _ time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.parsed = append(f.parsed, parsed)
	return f.saveOK, nil
}

func (f *fakeProcessingStore) FailStale(context.Context, time.Time, int, string) error { return nil }

func (f *fakeProcessingStore) Claim(_ context.Context, _ string, limit int, includeUnparsed bool, _, _ time.Time) ([]WorkItem, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.claimArgs = append(f.claimArgs, includeUnparsed)
	items := f.items
	if len(items) > limit {
		items = items[:limit]
	}
	f.items = f.items[len(items):]
	return items, nil
}

func (f *fakeProcessingStore) ProcessingConfig(context.Context, int64) (ProcessingConfig, error) {
	return f.config, nil
}

func (f *fakeProcessingStore) ReusableEmbeddings(context.Context, int64, int, []string) (map[string][]float32, error) {
	return f.reusable, nil
}

func (f *fakeProcessingStore) Complete(_ context.Context, _ string, outcome ItemOutcome, _ time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.completed = append(f.completed, outcome)
	return f.applied, nil
}

func (f *fakeProcessingStore) RetryLater(_ context.Context, _ string, item WorkItem, status string, next time.Time, message string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.retries = append(f.retries, retryCall{item.ID, status, next, message})
	return nil
}

func (f *fakeProcessingStore) Release(_ context.Context, _ string, item WorkItem, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.released = append(f.released, item.ID)
	return nil
}

func (f *fakeProcessingStore) FinishReindexing(context.Context) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.finished++
	return 0, nil
}

type fakeEmbedder struct {
	mu     sync.Mutex
	calls  [][]string
	err    error
	cancel context.CancelFunc
}

func (f *fakeEmbedder) Embed(_ context.Context, input EmbedInput) ([][]float32, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, input.Inputs)
	if f.cancel != nil {
		f.cancel()
		return nil, context.Canceled
	}
	if f.err != nil {
		return nil, f.err
	}
	vectors := make([][]float32, len(input.Inputs))
	for index := range vectors {
		vectors[index] = make([]float32, input.Dimensions)
		vectors[index][0] = float32(len(input.Inputs[index]))
	}
	return vectors, nil
}

var processorNow = time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)

func newTestProcessor(t *testing.T, store *fakeProcessingStore, embedder *fakeEmbedder) *Processor {
	t.Helper()
	store.config = ProcessingConfig{
		KnowledgeBaseID: 1, EmbeddingModelID: 7, Dimensions: 4, EmbeddingVersion: 2, ChunkConfigVersion: 1,
		Chunk: domain.ChunkConfig{TargetTokens: 50, MaxTokens: 80, OverlapTokens: 0},
	}
	store.applied = true
	processor, err := NewProcessor(store, embedder, nil, nil, ProcessorOptions{
		Owner: "test:1", Interval: time.Second, Batch: 4, LockTTL: time.Minute, EmbedTimeout: time.Second,
	}, WithProcessorClock(func() time.Time { return processorNow }))
	if err != nil {
		t.Fatal(err)
	}
	return processor
}

func article(id int64, content string, attempt int) WorkItem {
	hash := contentHash(content)
	return WorkItem{Source: SourceArticle, ID: id, KnowledgeBaseID: 1, Content: &content, ContentHash: &hash, Attempt: attempt}
}

func TestNewProcessorValidatesOptions(t *testing.T) {
	valid := ProcessorOptions{Owner: "a", Interval: time.Second, Batch: 1, LockTTL: time.Minute, EmbedTimeout: time.Second}
	for name, mutate := range map[string]func(*ProcessorOptions){
		"owner": func(o *ProcessorOptions) { o.Owner = "" }, "long owner": func(o *ProcessorOptions) { o.Owner = strings.Repeat("a", 129) },
		"interval": func(o *ProcessorOptions) { o.Interval = 0 }, "batch": func(o *ProcessorOptions) { o.Batch = 0 },
		"lock": func(o *ProcessorOptions) { o.LockTTL = 0 }, "embed": func(o *ProcessorOptions) { o.EmbedTimeout = 0 },
	} {
		options := valid
		mutate(&options)
		if _, err := NewProcessor(&fakeProcessingStore{}, &fakeEmbedder{}, nil, nil, options); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestProcessorEmbedsAndCompletes(t *testing.T) {
	store, embedder := &fakeProcessingStore{}, &fakeEmbedder{}
	processor := newTestProcessor(t, store, embedder)
	store.items = []WorkItem{article(10, "# 请假\n\n请假需要提前申请。\n\n# 考勤\n\n每天打卡。", 1)}
	if claimed := processor.RunOnce(context.Background()); claimed != 1 {
		t.Fatalf("claimed = %d", claimed)
	}
	if len(store.completed) != 1 || len(store.retries) != 0 || store.finished != 1 {
		t.Fatalf("completed=%d retries=%+v finished=%d", len(store.completed), store.retries, store.finished)
	}
	outcome := store.completed[0]
	if len(outcome.Chunks) != 2 || outcome.Chunks[0].HeadingPath != "请假" || len(outcome.Chunks[1].Embedding) != 4 {
		t.Fatalf("outcome = %+v", outcome)
	}
	if len(embedder.calls) != 1 || len(embedder.calls[0]) != 2 || embedder.calls[0][0] != "请假\n请假需要提前申请。" {
		t.Fatalf("embed calls = %q", embedder.calls)
	}
	if store.claimArgs[0] {
		t.Fatal("processor claimed unparsed PDFs without a PDF parser")
	}
}

func TestProcessorReusesAndBatchesEmbeddings(t *testing.T) {
	store, embedder := &fakeProcessingStore{}, &fakeEmbedder{}
	processor := newTestProcessor(t, store, embedder)
	var paragraphs []string
	for index := 0; index < 40; index++ {
		paragraphs = append(paragraphs, fmt.Sprintf("第 %d 段内容，用于测试分批向量化，长度足够单独成块，避免与相邻段落合并。", index))
	}
	// 重复的段落只向量化一次；已有向量的哈希直接复用。
	paragraphs = append(paragraphs, paragraphs[0])
	content := strings.Join(paragraphs, "\n\n")
	chunks, err := domain.Split(content, domain.FormatText, store.config.Chunk)
	if err != nil {
		t.Fatal(err)
	}
	store.reusable = map[string][]float32{chunks[1].ContentHash: {9, 9, 9, 9}, chunks[2].ContentHash: {1}}
	file := WorkItem{Source: SourceFile, ID: 20, KnowledgeBaseID: 1, FileType: FileTypeText, Content: &content, ContentHash: new(string), Attempt: 1}
	store.items = []WorkItem{file}
	processor.RunOnce(context.Background())
	unique := map[string]bool{}
	for _, chunk := range chunks {
		unique[chunk.ContentHash] = true
	}
	embedded := 0
	for _, call := range embedder.calls {
		if len(call) > MaxEmbedBatch {
			t.Fatalf("batch of %d exceeds %d", len(call), MaxEmbedBatch)
		}
		embedded += len(call)
	}
	// 维度不符的复用向量（chunks[2]）重新向量化。
	if embedded != len(unique)-1 || len(embedder.calls) < 2 {
		t.Fatalf("embedded %d of %d unique chunks in %d calls", embedded, len(unique), len(embedder.calls))
	}
	if got := store.completed[0].Chunks[1].Embedding; got[0] != 9 {
		t.Fatalf("reused vector not used: %v", got)
	}
}

func TestProcessorRetriesWithBackoffAndFails(t *testing.T) {
	for _, tc := range []struct {
		attempt int
		status  string
		next    time.Duration
	}{
		{1, ItemPending, time.Minute}, {2, ItemPending, 5 * time.Minute}, {4, ItemPending, time.Hour}, {5, ItemFailed, 0},
	} {
		store := &fakeProcessingStore{}
		embedder := &fakeEmbedder{err: &EmbedError{Message: "向量化失败：UPSTREAM_TIMEOUT"}}
		processor := newTestProcessor(t, store, embedder)
		store.items = []WorkItem{article(30, "正文内容", tc.attempt)}
		processor.RunOnce(context.Background())
		if len(store.retries) != 1 || store.retries[0].status != tc.status || !store.retries[0].next.Equal(processorNow.Add(tc.next)) ||
			store.retries[0].message != "向量化失败：UPSTREAM_TIMEOUT" || len(store.completed) != 0 {
			t.Errorf("attempt %d: retries = %+v", tc.attempt, store.retries)
		}
	}
	// 其他错误不向管理员暴露原文。
	store := &fakeProcessingStore{}
	processor := newTestProcessor(t, store, &fakeEmbedder{err: errors.New("dial tcp 10.0.0.1: secret")})
	store.items = []WorkItem{article(31, "正文内容", 1)}
	processor.RunOnce(context.Background())
	if store.retries[0].message != unavailableMessage {
		t.Fatalf("message = %q", store.retries[0].message)
	}
}

func TestProcessorHandlesUnparsedDiscardedAndShutdown(t *testing.T) {
	store, embedder := &fakeProcessingStore{}, &fakeEmbedder{}
	processor := newTestProcessor(t, store, embedder)
	store.items = []WorkItem{{Source: SourceFile, ID: 40, KnowledgeBaseID: 1, FileType: FileTypePDF, Attempt: 1}}
	processor.RunOnce(context.Background())
	if len(store.retries) != 1 || store.retries[0].message != unparsedPDFMessage {
		t.Fatalf("unparsed pdf retries = %+v", store.retries)
	}

	// 结果作废（期间被编辑或重新处理）不算失败。
	store, embedder = &fakeProcessingStore{}, &fakeEmbedder{}
	processor = newTestProcessor(t, store, embedder)
	store.applied = false
	store.items = []WorkItem{article(41, "正文内容", 1)}
	processor.RunOnce(context.Background())
	if len(store.completed) != 1 || len(store.retries) != 0 {
		t.Fatalf("discarded result: completed=%d retries=%+v", len(store.completed), store.retries)
	}

	// 进程退出时归还，不记失败，也不做完成判定。
	store = &fakeProcessingStore{}
	ctx, cancel := context.WithCancel(context.Background())
	processor = newTestProcessor(t, store, &fakeEmbedder{cancel: cancel})
	store.items = []WorkItem{article(42, "正文内容", 1)}
	processor.RunOnce(ctx)
	if len(store.released) != 1 || len(store.retries) != 0 || store.finished != 0 {
		t.Fatalf("shutdown: released=%v retries=%+v finished=%d", store.released, store.retries, store.finished)
	}
}

func TestProcessorStartAndClose(t *testing.T) {
	store := &fakeProcessingStore{}
	processor := newTestProcessor(t, store, &fakeEmbedder{})
	if err := processor.Close(context.Background()); err != nil {
		t.Fatalf("close before start = %v", err)
	}
	processor.Start()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := processor.Close(ctx); err != nil {
		t.Fatal(err)
	}
}

// fakeExtractor 返回 inputs；inputs 为空时把 pages 当作只有文字层的页面。
type fakeExtractor struct {
	pages  []string
	inputs []domain.PDFPageInput
	err    error
	calls  int
}

func (f *fakeExtractor) Extract(_ context.Context, data []byte, maxPages int) ([]domain.PDFPageInput, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	inputs := f.inputs
	if inputs == nil {
		for _, page := range f.pages {
			inputs = append(inputs, domain.PDFPageInput{Text: page})
		}
	}
	if len(inputs) > maxPages {
		return nil, ErrPDFTooManyPages
	}
	return inputs, nil
}

func pdfProcessor(t *testing.T, extractor *fakeExtractor) (*Processor, *fakeProcessingStore, *memoryFiles) {
	t.Helper()
	store, files := &fakeProcessingStore{saveOK: true}, &memoryFiles{objects: map[string][]byte{"kb/1/a.pdf": []byte("%PDF-1")}}
	processor := newTestProcessor(t, store, &fakeEmbedder{})
	WithPDFParsing(files, extractor, 10, time.Second)(processor)
	return processor, store, files
}

func pdfItem(attempt int) WorkItem {
	key := "kb/1/a.pdf"
	return WorkItem{Source: SourceFile, ID: 50, KnowledgeBaseID: 1, FileType: FileTypePDF, StorageKey: &key, Attempt: attempt}
}

func TestProcessorParsesPDF(t *testing.T) {
	page := strings.Repeat("知识库检索需要准确的页码。", 3)
	extractor := &fakeExtractor{pages: []string{"1\n" + page, page + "\n2"}}
	processor, store, _ := pdfProcessor(t, extractor)
	store.items = []WorkItem{pdfItem(1)}
	processor.RunOnce(context.Background())
	if !store.claimArgs[0] {
		t.Fatal("processor with a PDF parser did not claim unparsed PDFs")
	}
	if len(store.parsed) != 1 || store.parsed[0].PageCount != 2 || store.parsed[0].ParserVersion != domain.PDFParserVersion ||
		store.parsed[0].Content != page+"\f"+page || store.parsed[0].ContentHash != contentHash(page+"\f"+page) {
		t.Fatalf("parsed = %+v", store.parsed)
	}
	if pages := store.parsed[0].Pages; len(pages) != 2 || store.parsed[0].FailedPageCount != 0 ||
		pages[0].PageNo != 1 || pages[0].Source != domain.PageTextLayer || pages[0].Status != PageStatusDone || pages[0].Content != page ||
		pages[1].PageNo != 2 || pages[1].Content != page {
		t.Fatalf("parsed pages = %+v", store.parsed[0].Pages)
	}
	if len(store.completed) != 1 || len(store.retries) != 0 {
		t.Fatalf("completed=%d retries=%+v", len(store.completed), store.retries)
	}
	chunks := store.completed[0].Chunks
	if len(chunks) == 0 || chunks[0].PageStart != 1 || chunks[len(chunks)-1].PageEnd != 2 {
		t.Fatalf("chunk pages = %+v", chunks)
	}
	// 解析结果被作废（文件已被其他实例接手）时不再切块。
	processor, store, _ = pdfProcessor(t, &fakeExtractor{pages: []string{page}})
	store.saveOK = false
	store.items = []WorkItem{pdfItem(1)}
	processor.RunOnce(context.Background())
	if len(store.completed) != 0 || len(store.retries) != 0 {
		t.Fatalf("discarded parse: completed=%d retries=%+v", len(store.completed), store.retries)
	}
}

func TestProcessorPDFMixedPages(t *testing.T) {
	page := "这一页有正常的文字层，按文字层处理，不需要多模态模型转写。"
	extractor := &fakeExtractor{inputs: []domain.PDFPageInput{
		{Text: page}, {ImageCoverage: 1}, {Text: ""}, {Text: page}, {Text: "04 案例", ImageCoverage: 1},
	}}
	processor, store, _ := pdfProcessor(t, extractor)
	store.items = []WorkItem{pdfItem(1)}
	processor.RunOnce(context.Background())
	if len(store.parsed) != 1 || len(store.completed) != 1 || len(store.retries) != 0 {
		t.Fatalf("parsed=%d completed=%d retries=%+v", len(store.parsed), len(store.completed), store.retries)
	}
	parsed := store.parsed[0]
	if parsed.FailedPageCount != 2 || parsed.PageCount != 5 || parsed.Content != strings.Join([]string{page, "", "", page, "04 案例"}, "\f") {
		t.Fatalf("parsed = %+v", parsed)
	}
	scan, blank := parsed.Pages[1], parsed.Pages[2]
	if scan.Source != domain.PageVision || scan.Status != PageStatusFailed || scan.LastError == nil || *scan.LastError != visionPendingMessage ||
		scan.Metrics.ImageCoverage != 1 || scan.Content != "" {
		t.Fatalf("scan page = %+v", scan)
	}
	if slide := parsed.Pages[4]; slide.Source != domain.PageVision || slide.Status != PageStatusFailed || slide.Content != "04 案例" ||
		slide.LastError == nil || *slide.LastError != visionPartialMessage {
		t.Fatalf("slide page = %+v", slide)
	}
	if blank.Source != domain.PageSkipped || blank.Status != PageStatusDone || blank.LastError != nil {
		t.Fatalf("blank page = %+v", blank)
	}
}

func TestProcessorPDFFailures(t *testing.T) {
	for _, tc := range []struct {
		name    string
		inputs  []domain.PDFPageInput
		err     error
		status  string
		message string
	}{
		{"scanned", []domain.PDFPageInput{{ImageCoverage: 1}, {Text: "1", ImageCoverage: 0.95}}, nil, ItemFailed, "未识别到文字，暂不支持扫描件"},
		{"blank", []domain.PDFPageInput{{}, {Text: " "}}, nil, ItemFailed, "未识别到文字，暂不支持扫描件"},
		{"encrypted", nil, ErrPDFEncrypted, ItemFailed, "PDF 已加密，暂不支持"},
		{"damaged", nil, ErrPDFInvalid, ItemFailed, "PDF 文件损坏或格式不受支持"},
		{"too many pages", make([]domain.PDFPageInput, 11), nil, ItemFailed, "PDF 页数超过上限"},
		{"timeout", nil, ErrPDFParseTimeout, ItemPending, "PDF 解析超时"},
	} {
		processor, store, _ := pdfProcessor(t, &fakeExtractor{inputs: tc.inputs, err: tc.err})
		store.items = []WorkItem{pdfItem(1)}
		processor.RunOnce(context.Background())
		if len(store.retries) != 1 || store.retries[0].status != tc.status || store.retries[0].message != tc.message || len(store.parsed) != 0 {
			t.Errorf("%s: retries = %+v parsed=%d", tc.name, store.retries, len(store.parsed))
		}
	}
	// 原件不存在：可能是共享目录未挂载，按退避重试。
	extractor := &fakeExtractor{pages: []string{"x"}}
	processor, store, files := pdfProcessor(t, extractor)
	files.objects = map[string][]byte{}
	store.items = []WorkItem{pdfItem(1)}
	processor.RunOnce(context.Background())
	if len(store.retries) != 1 || store.retries[0].status != ItemPending || !strings.Contains(store.retries[0].message, "KNOWLEDGE_FILE_DIR") || extractor.calls != 0 {
		t.Fatalf("missing original retries = %+v", store.retries)
	}
}
