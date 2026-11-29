package knowledge

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"
)

// rejectingEmbedder 拒绝包含 reject 的输入（模拟上游判定输入过长），其余正常返回。
type rejectingEmbedder struct {
	mu    sync.Mutex
	calls [][]string
}

func (e *rejectingEmbedder) Embed(_ context.Context, input EmbedInput) ([][]float32, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.calls = append(e.calls, input.Inputs)
	for _, text := range input.Inputs {
		if strings.Contains(text, "reject") {
			return nil, &EmbedError{Message: "向量化失败：UPSTREAM_REJECTED_INPUT", Err: ErrEmbedInputRejected}
		}
	}
	vectors := make([][]float32, len(input.Inputs))
	for index := range vectors {
		vectors[index] = make([]float32, input.Dimensions)
	}
	return vectors, nil
}

func paragraphs(count int, mark func(int) string) string {
	parts := make([]string, count)
	for index := range parts {
		parts[index] = mark(index) + " 段落内容足够长，可以单独成块，避免与相邻段落合并在一起处理。"
	}
	return strings.Join(parts, "\n\n")
}

func TestProcessorSplitsRejectedBatches(t *testing.T) {
	// 被拒绝的批次对半拆开重试，其余切块照常向量化；找出单个被拒绝的切块后直接失败，不再退避重试。
	store, embedder := &fakeProcessingStore{}, &rejectingEmbedder{}
	processor := newTestProcessor(t, store, &fakeEmbedder{})
	processor.embedder = embedder
	content := paragraphs(8, func(index int) string {
		if index == 5 {
			return "reject"
		}
		return "ok" + string(rune('a'+index))
	})
	store.items = []WorkItem{article(60, content, 1)}
	processor.RunOnce(context.Background())
	if len(store.completed) != 0 || len(store.retries) != 1 || store.retries[0].status != ItemFailed ||
		store.retries[0].message != rejectedInputMessage {
		t.Fatalf("completed=%d retries=%+v", len(store.completed), store.retries)
	}
	last := embedder.calls[len(embedder.calls)-1]
	if len(last) != 1 || !strings.Contains(last[0], "reject") || len(embedder.calls) < 3 {
		t.Fatalf("batch was not narrowed down to the rejected chunk: %q", embedder.calls)
	}

	// 没有被拒绝的切块时一次完成。
	store, embedder = &fakeProcessingStore{}, &rejectingEmbedder{}
	processor = newTestProcessor(t, store, &fakeEmbedder{})
	processor.embedder = embedder
	store.items = []WorkItem{article(61, paragraphs(8, func(int) string { return "ok" }), 1)}
	processor.RunOnce(context.Background())
	if len(store.completed) != 1 || len(embedder.calls) != 1 {
		t.Fatalf("completed=%d calls=%d", len(store.completed), len(embedder.calls))
	}
}

// slowEmbedder 在 release 关闭前阻塞包含 slow 的输入，ctx 取消时返回 ctx 的错误。
type slowEmbedder struct {
	release chan struct{}
	mu      sync.Mutex
	done    []string
}

func (e *slowEmbedder) Embed(ctx context.Context, input EmbedInput) ([][]float32, error) {
	if strings.Contains(strings.Join(input.Inputs, ""), "slow") {
		select {
		case <-e.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	e.mu.Lock()
	e.done = append(e.done, input.Inputs[0])
	e.mu.Unlock()
	vectors := make([][]float32, len(input.Inputs))
	for index := range vectors {
		vectors[index] = make([]float32, input.Dimensions)
	}
	return vectors, nil
}

func (e *slowEmbedder) finished() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.done)
}

func TestProcessorRenewsLockWhileProcessing(t *testing.T) {
	store, embedder := &fakeProcessingStore{}, &slowEmbedder{release: make(chan struct{})}
	processor := newTestProcessor(t, store, &fakeEmbedder{})
	processor.embedder, processor.options.LockTTL = embedder, 60*time.Millisecond
	store.items = []WorkItem{article(70, "slow 正文", 1)}
	time.AfterFunc(200*time.Millisecond, func() { close(embedder.release) })
	processor.RunOnce(context.Background())
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.extended < 2 || len(store.completed) != 1 {
		t.Fatalf("extended=%d completed=%d", store.extended, len(store.completed))
	}
}

func TestProcessorStopsWhenLockIsLost(t *testing.T) {
	// 续期发现该项已不由本实例持有（被编辑、重新处理或被其他实例接手）时停止处理，不记录失败也不归还。
	store, embedder := &fakeProcessingStore{lockLost: true}, &slowEmbedder{release: make(chan struct{})}
	defer close(embedder.release)
	processor := newTestProcessor(t, store, &fakeEmbedder{})
	processor.embedder, processor.options.LockTTL = embedder, 60*time.Millisecond
	store.items = []WorkItem{article(71, "slow 正文", 1)}
	done := make(chan struct{})
	go func() {
		processor.RunOnce(context.Background())
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("processing did not stop after the lock was lost")
	}
	if len(store.completed) != 0 || len(store.retries) != 0 || len(store.released) != 0 {
		t.Fatalf("completed=%d retries=%+v released=%v", len(store.completed), store.retries, store.released)
	}
}

func TestProcessorStartClaimsFreeSlotsWithoutWaitingForSlowItems(t *testing.T) {
	// 一个慢项占着槽位时，其他槽位处理完就继续领取后面的内容，不必等这一轮全部结束。
	store, embedder := &fakeProcessingStore{}, &slowEmbedder{release: make(chan struct{})}
	processor := newTestProcessor(t, store, &fakeEmbedder{})
	processor.embedder, processor.options.Batch, processor.options.Interval = embedder, 2, time.Hour
	store.items = []WorkItem{article(80, "slow 正文", 1), article(81, "快速正文一", 1), article(82, "快速正文二", 1), article(83, "快速正文三", 1)}
	processor.Start()
	deadline := time.Now().Add(5 * time.Second)
	for embedder.finished() < 3 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	got := embedder.finished()
	close(embedder.release)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := processor.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if got < 3 {
		t.Fatalf("only %d quick items finished while the slow item was running", got)
	}
}
