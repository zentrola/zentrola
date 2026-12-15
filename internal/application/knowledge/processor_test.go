package knowledge

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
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
	// transcribed 是已转写成功、可以复用的页面；savedPages 记录逐页写回的页面，pageSaveLost 为 true 时逐页写回报告文件已被接手。
	transcribed  map[int]ParsedPage
	savedPages   []ParsedPage
	pageSaveLost bool
}

func (f *fakeProcessingStore) TranscribedPages(context.Context, int64, int) (map[int]ParsedPage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.transcribed, nil
}

func (f *fakeProcessingStore) SaveTranscribedPage(_ context.Context, _ string, _ WorkItem, page ParsedPage, _ int, _ time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.pageSaveLost {
		return false, nil
	}
	f.savedPages = append(f.savedPages, page)
	return true, nil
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
	if scan.Source != domain.PageVision || scan.Status != PageStatusFailed || scan.LastError == nil || *scan.LastError != visionNoModelMessage ||
		scan.Metrics.ImageCoverage != 1 || scan.Content != "" {
		t.Fatalf("scan page = %+v", scan)
	}
	if slide := parsed.Pages[4]; slide.Source != domain.PageVision || slide.Status != PageStatusFailed || slide.Content != "04 案例" ||
		slide.LastError == nil || *slide.LastError != visionNoModelPartial {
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
		{"scanned", []domain.PDFPageInput{{ImageCoverage: 1}, {Text: "1", ImageCoverage: 0.95}}, nil, ItemFailed, "未识别到文字"},
		{"blank", []domain.PDFPageInput{{}, {Text: " "}}, nil, ItemFailed, "未识别到文字"},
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

type fakeRenderer struct {
	mu    sync.Mutex
	edges []int
	err   error
}

func (f *fakeRenderer) RenderPage(_ context.Context, _ []byte, pageNo int, maxEdge int) (PageImage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.edges = append(f.edges, maxEdge)
	if f.err != nil {
		return PageImage{}, f.err
	}
	return PageImage{Data: []byte{byte(pageNo)}, MediaType: "image/png", Width: maxEdge, Height: maxEdge}, nil
}

// fakeTranscriber 按页码返回脚本化的结果：results 依次消费，没有脚本的页面返回“第 N 页正文”。
type fakeTranscriber struct {
	mu      sync.Mutex
	results map[int][]transcribeResult
	calls   []TranscribeInput
}

type transcribeResult struct {
	result Transcription
	err    error
}

func (f *fakeTranscriber) Transcribe(_ context.Context, input TranscribeInput) (Transcription, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, input)
	pageNo := int(input.Image.Data[0])
	if queue := f.results[pageNo]; len(queue) > 0 {
		f.results[pageNo] = queue[1:]
		return queue[0].result, queue[0].err
	}
	tokens := int64(100)
	return Transcription{Text: fmt.Sprintf("第 %d 页正文：扫描件里的文字由模型逐字转写。", pageNo), InputTokens: &tokens, OutputTokens: &tokens}, nil
}

func visionProcessor(t *testing.T, inputs []domain.PDFPageInput) (*Processor, *fakeProcessingStore, *fakeRenderer, *fakeTranscriber) {
	t.Helper()
	processor, store, _ := pdfProcessor(t, &fakeExtractor{inputs: inputs})
	renderer, transcriber := &fakeRenderer{}, &fakeTranscriber{results: map[int][]transcribeResult{}}
	WithPDFVision(renderer, transcriber, 3, time.Second, 2000)(processor)
	model := int64(20)
	store.config.VisionModelID = &model
	store.items = []WorkItem{pdfItem(1)}
	return processor, store, renderer, transcriber
}

func failedMessage(page ParsedPage) string {
	if page.LastError == nil {
		return ""
	}
	return *page.LastError
}

func TestProcessorTranscribesVisionPages(t *testing.T) {
	text := "这一页有正常的文字层，按文字层处理，不需要多模态模型转写。"
	inputs := []domain.PDFPageInput{{Text: text}, {ImageCoverage: 1}, {ImageCoverage: 1}, {}}
	processor, store, renderer, transcriber := visionProcessor(t, inputs)
	transcriber.results[3] = []transcribeResult{{result: Transcription{Text: "```markdown\n" + domain.EmptyPageMarker + "\n```"}}}
	processor.RunOnce(context.Background())
	if len(store.parsed) != 1 || len(store.completed) != 1 || len(store.retries) != 0 {
		t.Fatalf("parsed=%d completed=%d retries=%+v", len(store.parsed), len(store.completed), store.retries)
	}
	parsed := store.parsed[0]
	want := strings.Join([]string{text, "第 2 页正文：扫描件里的文字由模型逐字转写。", "", ""}, "\f")
	if parsed.Content != want || parsed.FailedPageCount != 0 || parsed.ContentHash != contentHash(want) {
		t.Fatalf("parsed = %+v", parsed)
	}
	scan := parsed.Pages[1]
	if scan.Status != PageStatusDone || scan.ModelID == nil || *scan.ModelID != 20 || scan.InputTokens == nil || *scan.InputTokens != 100 {
		t.Fatalf("scan page = %+v", scan)
	}
	// 空页标记：成功、没有文字，同样记录模型。
	if empty := parsed.Pages[2]; empty.Status != PageStatusDone || empty.Content != "" || empty.ModelID == nil {
		t.Fatalf("empty page = %+v", empty)
	}
	if len(store.savedPages) != 2 || store.savedPages[0].PageNo != 2 || store.savedPages[1].PageNo != 3 {
		t.Fatalf("saved pages = %+v", store.savedPages)
	}
	call := transcriber.calls[0]
	if len(transcriber.calls) != 2 || call.ModelID != 20 || call.KnowledgeBaseID != 1 || call.MaxOutputTokens != visionMaxOutputTokens ||
		call.System != visionSystemPrompt || !strings.Contains(call.Prompt, domain.EmptyPageMarker) || len(renderer.edges) != 2 || renderer.edges[0] != 2000 {
		t.Fatalf("calls = %+v edges=%v", transcriber.calls, renderer.edges)
	}
}

func TestProcessorTranscriptionPageFailures(t *testing.T) {
	inputs := []domain.PDFPageInput{{ImageCoverage: 1}, {Text: "04 案例", ImageCoverage: 1}, {ImageCoverage: 1}}
	processor, store, renderer, transcriber := visionProcessor(t, inputs)
	transcriber.results[1] = []transcribeResult{{err: ErrVisionInputRejected}, {err: ErrVisionInputRejected}}
	transcriber.results[2] = []transcribeResult{{result: Transcription{Text: "部分文字", Truncated: true}}}
	transcriber.results[3] = []transcribeResult{{result: Transcription{Text: "抱歉，我无法识别这张图片中的文字。"}}}
	processor.RunOnce(context.Background())
	if len(store.parsed) != 1 || len(store.retries) != 0 {
		t.Fatalf("parsed=%d retries=%+v", len(store.parsed), store.retries)
	}
	parsed := store.parsed[0]
	// 第 2 页截断，保留文字层里的兜底文字，正文因此不为空。
	if parsed.FailedPageCount != 3 || parsed.Content != "\f04 案例\f" {
		t.Fatalf("parsed = %+v", parsed)
	}
	for index, want := range []string{visionRejectedMessage, visionTruncatedMessage, visionRefusalMessage} {
		if page := parsed.Pages[index]; page.Status != PageStatusFailed || failedMessage(page) != want {
			t.Errorf("page %d = %+v", index+1, page)
		}
	}
	// 被拒绝后缩小一级分辨率再试一次。
	if renderer.edges[0] != 2000 || renderer.edges[1] != 1400 || len(transcriber.calls) != 4 || len(store.savedPages) != 0 {
		t.Fatalf("edges=%v calls=%d saved=%d", renderer.edges, len(transcriber.calls), len(store.savedPages))
	}
}

// 模型在表格中途停止输出（没有报告截断）时记为失败页，不写回逐页结果，留给“只重做失败的页面”补上。
func TestProcessorTranscriptionIncompleteTable(t *testing.T) {
	inputs := []domain.PDFPageInput{{Text: "04 案例", ImageCoverage: 1}, {ImageCoverage: 1}}
	processor, store, _, transcriber := visionProcessor(t, inputs)
	transcriber.results[1] = []transcribeResult{{result: Transcription{Text: "# 指标\n\n| 分类   | 名称     |\n|--------|---------"}}}
	transcriber.results[2] = []transcribeResult{{result: Transcription{Text: "| a | b |\n|---|---|\n| 1 | 2 |"}}}
	processor.RunOnce(context.Background())
	if len(store.parsed) != 1 {
		t.Fatalf("parsed = %d", len(store.parsed))
	}
	parsed := store.parsed[0]
	if page := parsed.Pages[0]; parsed.FailedPageCount != 1 || page.Status != PageStatusFailed ||
		failedMessage(page) != visionIncompleteMessage || page.Content != "04 案例" {
		t.Fatalf("parsed = %+v", parsed)
	}
	if page := parsed.Pages[1]; page.Status != PageStatusDone || page.Content != "| a | b |\n|---|---|\n| 1 | 2 |" {
		t.Fatalf("page 2 = %+v", page)
	}
	if len(store.savedPages) != 1 || store.savedPages[0].PageNo != 2 {
		t.Fatalf("saved pages = %+v", store.savedPages)
	}
}

func TestProcessorTranscriptionResumes(t *testing.T) {
	inputs := []domain.PDFPageInput{{ImageCoverage: 1}, {ImageCoverage: 1}}
	processor, store, _, transcriber := visionProcessor(t, inputs)
	model, tokens := int64(19), int64(50)
	store.transcribed = map[int]ParsedPage{1: {PageNo: 1, Content: "上一轮已转写的文字", ModelID: &model, InputTokens: &tokens}}
	processor.RunOnce(context.Background())
	if len(transcriber.calls) != 1 || int(transcriber.calls[0].Image.Data[0]) != 2 {
		t.Fatalf("calls = %+v", transcriber.calls)
	}
	first := store.parsed[0].Pages[0]
	if first.Content != "上一轮已转写的文字" || first.ModelID == nil || *first.ModelID != 19 || *first.InputTokens != 50 {
		t.Fatalf("reused page = %+v", first)
	}
}

func TestProcessorTranscriptionFileFailures(t *testing.T) {
	scans := []domain.PDFPageInput{{ImageCoverage: 1}, {ImageCoverage: 1}}
	// 临时失败：整个文件退避重试，已转写的页面已经写回。
	processor, store, _, transcriber := visionProcessor(t, scans)
	transcriber.results[2] = []transcribeResult{{err: ErrVisionCallFailed}}
	processor.RunOnce(context.Background())
	if len(store.retries) != 1 || store.retries[0].status != ItemPending || store.retries[0].message != "调用视觉模型失败，稍后重试" ||
		len(store.savedPages) != 1 || len(store.parsed) != 0 {
		t.Fatalf("temporary failure: retries=%+v saved=%d parsed=%d", store.retries, len(store.savedPages), len(store.parsed))
	}
	// 带网关错误码的临时失败：失败原因显示错误码，日志记下错误码和请求号，便于在网关日志里找到具体原因。
	processor, store, _, transcriber = visionProcessor(t, scans)
	var logs bytes.Buffer
	processor.logger = slog.New(slog.NewTextHandler(&logs, nil))
	transcriber.results[1] = []transcribeResult{{err: &VisionCallError{Code: "UPSTREAM_UNAVAILABLE", RequestID: "kb_test", Err: errors.New("upstream detail")}}}
	processor.RunOnce(context.Background())
	if len(store.retries) != 1 || store.retries[0].status != ItemPending ||
		store.retries[0].message != "调用视觉模型失败（UPSTREAM_UNAVAILABLE），稍后重试" {
		t.Fatalf("coded failure: retries=%+v", store.retries)
	}
	if line := logs.String(); !strings.Contains(line, "cause_code=UPSTREAM_UNAVAILABLE") || !strings.Contains(line, "upstream_request_id=kb_test") ||
		!strings.Contains(line, "cause_type=*errors.errorString") || strings.Contains(line, "upstream detail") {
		t.Fatalf("failure log = %s", line)
	}
	// 页数超过上限：不调用模型，直接失败。
	processor, store, _, transcriber = visionProcessor(t, []domain.PDFPageInput{{ImageCoverage: 1}, {ImageCoverage: 1}, {ImageCoverage: 1}, {ImageCoverage: 1}})
	processor.RunOnce(context.Background())
	if len(store.retries) != 1 || store.retries[0].status != ItemFailed || store.retries[0].message != "需要模型转写的页面有 4 页，超过上限 3" ||
		len(transcriber.calls) != 0 {
		t.Fatalf("page limit: retries=%+v calls=%d", store.retries, len(transcriber.calls))
	}
	// 视觉模型不可用：这一页及之后的页面都记为失败，不再调用；正文为空时文件失败。
	processor, store, _, transcriber = visionProcessor(t, scans)
	transcriber.results[1] = []transcribeResult{{err: ErrVisionModelUnavailable}}
	processor.RunOnce(context.Background())
	if len(transcriber.calls) != 1 || len(store.retries) != 1 || store.retries[0].status != ItemFailed || store.retries[0].message != "未识别到文字" {
		t.Fatalf("model gone: calls=%d retries=%+v", len(transcriber.calls), store.retries)
	}
	// 逐页写回时发现文件已被接手：结果作废，不记失败。
	processor, store, _, _ = visionProcessor(t, scans)
	store.pageSaveLost = true
	processor.RunOnce(context.Background())
	if len(store.retries) != 0 || len(store.parsed) != 0 || len(store.completed) != 0 {
		t.Fatalf("lost file: retries=%+v parsed=%d", store.retries, len(store.parsed))
	}
	// 没有绑定视觉模型的扫描件提示绑定后重新解析。
	processor, store, _, transcriber = visionProcessor(t, scans)
	store.config.VisionModelID = nil
	processor.RunOnce(context.Background())
	if len(store.retries) != 1 || store.retries[0].message != "未识别到文字；可在知识库设置里绑定视觉模型后重新解析" || len(transcriber.calls) != 0 {
		t.Fatalf("no model: retries=%+v", store.retries)
	}
}
