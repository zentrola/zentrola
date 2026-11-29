package knowledge

import (
	"context"
	"reflect"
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

	// 删除后的维护删除全部索引；维护读取状态不经过需要复核管理员的管理事务。
	indexes.calls, tasks = nil, nil
	if err := service.DeleteKnowledgeBase(context.Background(), actor, created.ID, appsec.RequestMeta{}); err != nil {
		t.Fatal(err)
	}
	reads := store.reads
	tasks[0]()
	if store.reads != reads {
		t.Fatalf("index maintenance used the admin read transaction: reads %d -> %d", reads, store.reads)
	}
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

// versionChangingStore 在第 changeAfter 次读取配置之后返回新的代次，模拟处理期间确认了重新处理。
type versionChangingStore struct {
	*fakeProcessingStore
	reads, changeAfter, nextVersion int
}

func (s *versionChangingStore) ProcessingConfig(ctx context.Context, id int64) (ProcessingConfig, error) {
	config, err := s.fakeProcessingStore.ProcessingConfig(ctx, id)
	s.reads++
	if s.reads > s.changeAfter {
		config.EmbeddingVersion = s.nextVersion
	}
	return config, err
}

func TestProcessorDoesNotLeaveStaleIndexes(t *testing.T) {
	for name, tc := range map[string]struct {
		changeAfter int
		want        []indexCall
	}{
		// 建索引前就发现代次已变：不建旧代次的索引，只按当前代次清理。
		"changed before building": {1, []indexCall{{"drop", 1, 3, 0}}},
		// 建好之后才发现代次已变：删除刚建的旧代次索引。
		"changed after building": {2, []indexCall{{"ensure", 1, 2, 4}, {"drop", 1, 3, 0}}},
		// 代次没变：只建索引。
		"unchanged": {100, []indexCall{{"ensure", 1, 2, 4}}},
	} {
		base := &fakeProcessingStore{}
		indexes := &fakeIndexes{}
		processor := newTestProcessor(t, base, &fakeEmbedder{})
		processor.store = &versionChangingStore{fakeProcessingStore: base, changeAfter: tc.changeAfter, nextVersion: 3}
		processor.indexes = indexes
		base.items = []WorkItem{article(90, "正文内容", 1)}
		processor.RunOnce(context.Background())
		if !reflect.DeepEqual(indexes.calls, tc.want) {
			t.Errorf("%s: index calls = %+v, want %+v", name, indexes.calls, tc.want)
		}
	}
}
