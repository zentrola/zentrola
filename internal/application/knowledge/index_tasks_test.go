package knowledge

import (
	"context"
	"testing"
	"time"

	appsec "github.com/zentrola/zentrola/internal/application/security"
)

func TestIndexMaintenanceFollowsCurrentStateRegardlessOfOrder(t *testing.T) {
	// 连续两次重新处理产生两个后台任务；任务按相反顺序执行时，也只保留并补建当前代次的索引。
	store, indexes := newFakeStore(), &fakeIndexes{}
	var tasks []func()
	deferred := WithIndexTaskRunner(func(task func()) { tasks = append(tasks, task) })
	service := New(store, &fakeIDs{next: 100}, indexes, deferred)
	created, err := service.CreateKnowledgeBase(context.Background(), actor, validInput(), appsec.RequestMeta{})
	if err != nil {
		t.Fatal(err)
	}
	if len(indexes.calls) != 0 {
		t.Fatalf("index maintenance ran inside the request: %+v", indexes.calls)
	}
	config := validInput().VectorConfig
	for _, dims := range []int{512, 256} {
		config.EmbeddingDimensions = dims
		if _, err := service.Reconfigure(context.Background(), actor, created.ID, config, appsec.RequestMeta{}); err != nil {
			t.Fatal(err)
		}
	}
	for index := len(tasks) - 1; index >= 0; index-- {
		tasks[index]()
	}
	for _, call := range indexes.calls {
		if call.op == "ensure" && (call.version != 3 || call.dims != 256) {
			t.Fatalf("stale index was created: %+v", indexes.calls)
		}
		if call.op == "drop" && call.version != 3 {
			t.Fatalf("current index was dropped: %+v", indexes.calls)
		}
	}

	// 删除后的维护删除全部索引。
	indexes.calls, tasks = nil, nil
	if err := service.DeleteKnowledgeBase(context.Background(), actor, created.ID, appsec.RequestMeta{}); err != nil {
		t.Fatal(err)
	}
	tasks[0]()
	if len(indexes.calls) != 1 || indexes.calls[0] != (indexCall{"drop", created.ID, 0, 0}) {
		t.Fatalf("delete index calls = %+v", indexes.calls)
	}
}

func TestCloseWaitsForBackgroundIndexTasks(t *testing.T) {
	store, indexes := newFakeStore(), &fakeIndexes{}
	service := New(store, &fakeIDs{next: 100}, indexes)
	if _, err := service.CreateKnowledgeBase(context.Background(), actor, validInput(), appsec.RequestMeta{}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := service.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if len(indexes.calls) != 2 || indexes.calls[1].op != "ensure" {
		t.Fatalf("index calls after close = %+v", indexes.calls)
	}
}
