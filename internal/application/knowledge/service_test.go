package knowledge

import (
	"context"
	"errors"
	"io"
	"math"
	"strings"
	"testing"
	"time"

	appsec "github.com/zentrola/zentrola/internal/application/security"
	"github.com/zentrola/zentrola/internal/domain/admin"
	"github.com/zentrola/zentrola/internal/domain/operation"
)

type fakeIDs struct{ next int64 }

func (f *fakeIDs) NextID(context.Context) (int64, error) {
	f.next++
	return f.next, nil
}

type fakeStore struct {
	bases        map[int64]*KnowledgeBaseRecord
	models       map[int64]EmbeddingModel
	rerankModels map[int64]RerankModel
	visionModels map[int64]VisionModel
	// visionUpdates 统计视觉模型的写入次数。
	visionUpdates int
	// reparsed 记录每次重新解析是否只重做失败的页面。
	reparsed []bool
	// retrievalUpdates 统计检索设置的写入次数。
	retrievalUpdates int
	estimate         ReindexEstimate
	audits           []Audit
	writes           int
	reads            int
	reconfigs        []KnowledgeBaseRecord
	deleted          []int64
	deleteKeys       []string
	// 分类与文章（content_test.go）。
	categories    map[int64]*CategoryRecord
	articles      map[int64]*ArticleRecord
	contents      map[int64]string
	chunkMoves    []int64
	contentWrites int
	// referenced 是仍被其他文件记录引用的原件路径；locked 记录加锁清理过的路径。
	referenced map[string]bool
	locked     []string
	// 文件（file_test.go）。
	files      map[int64]FileRecord
	fileStatus map[int64]string
	fileMoves  []int64
	createErr  error
}

func (f *fakeStore) LockStorageKey(_ context.Context, key string, fn func(bool) error) error {
	f.locked = append(f.locked, key)
	return fn(f.referenced[key])
}

func newFakeStore() *fakeStore {
	dimensions, maxInput := int32(1024), int32(8192)
	fixed := int32(768)
	return &fakeStore{
		bases:      map[int64]*KnowledgeBaseRecord{},
		categories: map[int64]*CategoryRecord{},
		articles:   map[int64]*ArticleRecord{},
		contents:   map[int64]string{},
		models: map[int64]EmbeddingModel{
			7: {ID: 7, Status: "ACTIVE", Type: "EMBEDDING", EmbeddingDimensions: &dimensions, SupportsCustomDimensions: true, MaxInputTokens: &maxInput, MappingCount: 1},
			8: {ID: 8, Status: "ACTIVE", Type: "EMBEDDING", EmbeddingDimensions: &fixed, MappingCount: 1},
			9: {ID: 9, Status: "ACTIVE", Type: "CHAT", MappingCount: 1},
		},
		rerankModels: map[int64]RerankModel{10: {ID: 10, Status: "ACTIVE", Type: "RERANK", MappingCount: 1}},
		visionModels: map[int64]VisionModel{20: {ID: 20, Status: "ACTIVE", Type: "CHAT", SupportsImage: true, MappingCount: 2}},
	}
}

func (f *fakeStore) IndexState(_ context.Context, id int64) (IndexState, error) {
	r, ok := f.bases[id]
	if !ok {
		return IndexState{}, appsec.ErrNotFound
	}
	return IndexState{EmbeddingVersion: r.EmbeddingVersion, EmbeddingDimensions: r.EmbeddingDimensions}, nil
}

func (f *fakeStore) Read(_ context.Context, _ admin.Identity, fn func(Reader) error) error {
	f.reads++
	return fn(f)
}

func (f *fakeStore) Write(_ context.Context, _ admin.Identity, fn func(Writer) error) error {
	f.writes++
	return fn(f)
}

func (f *fakeStore) view(r KnowledgeBaseRecord) KnowledgeBase {
	return KnowledgeBase{
		ID: r.ID, Status: r.Status, Name: r.Name, Description: r.Description, EmbeddingModelID: r.EmbeddingModelID,
		RerankModelID: r.RerankModelID, MaxVectorDistance: r.MaxVectorDistance, VisionModelID: r.VisionModelID,
		EmbeddingDimensions: r.EmbeddingDimensions, EmbeddingVersion: r.EmbeddingVersion, ChunkTargetTokens: r.ChunkTargetTokens,
		ChunkMaxTokens: r.ChunkMaxTokens, ChunkOverlapTokens: r.ChunkOverlapTokens, ChunkConfigVersion: r.ChunkConfigVersion,
	}
}

func (f *fakeStore) KnowledgeBases(context.Context, Page, BaseFilter) ([]KnowledgeBase, error) {
	result := make([]KnowledgeBase, 0)
	for _, r := range f.bases {
		result = append(result, f.view(*r))
	}
	return result, nil
}
func (f *fakeStore) CountKnowledgeBases(context.Context, BaseFilter) (int64, error) {
	return int64(len(f.bases)), nil
}
func (f *fakeStore) KnowledgeBase(_ context.Context, id int64) (KnowledgeBase, error) {
	r, ok := f.bases[id]
	if !ok {
		return KnowledgeBase{}, appsec.ErrNotFound
	}
	return f.view(*r), nil
}
func (f *fakeStore) EmbeddingModel(_ context.Context, id int64) (EmbeddingModel, error) {
	m, ok := f.models[id]
	if !ok {
		return EmbeddingModel{}, appsec.ErrNotFound
	}
	return m, nil
}
func (f *fakeStore) RerankModel(_ context.Context, id int64) (RerankModel, error) {
	m, ok := f.rerankModels[id]
	if !ok {
		return RerankModel{}, appsec.ErrNotFound
	}
	return m, nil
}
func (f *fakeStore) VisionModel(_ context.Context, id int64) (VisionModel, error) {
	m, ok := f.visionModels[id]
	if !ok {
		return VisionModel{}, appsec.ErrNotFound
	}
	return m, nil
}
func (f *fakeStore) ReindexEstimate(context.Context, int64) (ReindexEstimate, error) {
	return f.estimate, nil
}
func (f *fakeStore) LockKnowledgeBase(_ context.Context, id int64) (KnowledgeBaseRecord, error) {
	r, ok := f.bases[id]
	if !ok {
		return KnowledgeBaseRecord{}, appsec.ErrNotFound
	}
	return *r, nil
}
func (f *fakeStore) CreateKnowledgeBase(_ context.Context, r KnowledgeBaseRecord, _ time.Time) error {
	f.bases[r.ID] = &r
	return nil
}
func (f *fakeStore) UpdateKnowledgeBaseRetrieval(_ context.Context, id int64, c RetrievalConfig, _ time.Time) error {
	f.bases[id].RerankModelID, f.bases[id].MaxVectorDistance = c.RerankModelID, c.MaxVectorDistance
	f.retrievalUpdates++
	return nil
}
func (f *fakeStore) UpdateKnowledgeBaseVision(_ context.Context, id int64, modelID *int64, _ time.Time) error {
	f.bases[id].VisionModelID = modelID
	f.visionUpdates++
	return nil
}
func (f *fakeStore) UpdateKnowledgeBaseInfo(_ context.Context, id int64, name, description string, _ time.Time) error {
	f.bases[id].Name, f.bases[id].Description = name, description
	return nil
}
func (f *fakeStore) SetKnowledgeBaseStatus(_ context.Context, id int64, status string, _ time.Time) error {
	f.bases[id].Status = status
	return nil
}
func (f *fakeStore) ReconfigureKnowledgeBase(_ context.Context, r KnowledgeBaseRecord, _ time.Time) error {
	f.reconfigs = append(f.reconfigs, r)
	*f.bases[r.ID] = r
	return nil
}
func (f *fakeStore) DeleteKnowledgeBase(_ context.Context, id int64, _ time.Time) ([]string, error) {
	f.deleted = append(f.deleted, id)
	delete(f.bases, id)
	return f.deleteKeys, nil
}
func (f *fakeStore) Audit(_ context.Context, a Audit, _ appsec.RequestMeta) error {
	f.audits = append(f.audits, a)
	return nil
}

type indexCall struct {
	op      string
	id      int64
	version int32
	dims    int
}

type fakeIndexes struct {
	calls []indexCall
	err   error
}

func (f *fakeIndexes) Ensure(_ context.Context, id int64, version int32, dims int) error {
	f.calls = append(f.calls, indexCall{"ensure", id, version, dims})
	return f.err
}
func (f *fakeIndexes) DropExcept(_ context.Context, id int64, keep int32) error {
	f.calls = append(f.calls, indexCall{"drop", id, keep, 0})
	return f.err
}

type fakeFiles struct{ removed []string }

func (f *fakeFiles) Put(context.Context, string, io.Reader, int64) error { return nil }

func (f *fakeFiles) Open(context.Context, string) (io.ReadCloser, error) {
	return nil, ErrStoredFileMissing
}

func (f *fakeFiles) Delete(_ context.Context, key string) error {
	f.removed = append(f.removed, key)
	return nil
}

var actor = admin.Identity{ID: 1}

func validInput() KnowledgeBaseInput {
	return KnowledgeBaseInput{Name: "制度库", RetrievalConfig: RetrievalConfig{MaxVectorDistance: DefaultMaxVectorDistance},
		VectorConfig: VectorConfig{
			EmbeddingModelID: 7, EmbeddingDimensions: 1024, ChunkTargetTokens: 400, ChunkMaxTokens: 800, ChunkOverlapTokens: 50,
		}}
}

func TestKnowledgeBaseRerankConfigDoesNotReindex(t *testing.T) {
	store := newFakeStore()
	service := New(store, &fakeIDs{next: 100}, &fakeIndexes{}, syncIndexTasks)
	input := validInput()
	input.RerankModelID = ptr(10)
	base, err := service.CreateKnowledgeBase(context.Background(), actor, input, appsec.RequestMeta{})
	if err != nil || base.RerankModelID == nil || *base.RerankModelID != 10 {
		t.Fatalf("created base = %+v, %v", base, err)
	}
	store.bases[base.ID].Status = StatusDisabled
	info := BaseInfo{Name: base.Name}
	retrieval := func(modelID *int64, distance float64) (KnowledgeBase, error) {
		return service.UpdateKnowledgeBase(context.Background(), actor, base.ID, info,
			&RetrievalConfig{RerankModelID: modelID, MaxVectorDistance: distance}, nil, appsec.RequestMeta{})
	}
	updated, err := retrieval(nil, 0.65)
	if err != nil || updated.RerankModelID != nil || updated.MaxVectorDistance != 0.65 || updated.EmbeddingVersion != 1 || len(store.reconfigs) != 0 {
		t.Fatalf("updated base = %+v, %v; reconfigs=%d", updated, err, len(store.reconfigs))
	}
	// 配置没有变化时不写入。
	writes := store.retrievalUpdates
	if _, err := retrieval(nil, 0.65); err != nil || store.retrievalUpdates != writes {
		t.Fatalf("unchanged retrieval wrote again: %v, updates=%d", err, store.retrievalUpdates)
	}
	for _, distance := range []float64{0, -0.1, 2.01, math.NaN()} {
		if _, err := retrieval(nil, distance); !errors.Is(err, appsec.ErrInvalidArgument) {
			t.Fatalf("distance %v error = %v", distance, err)
		}
	}
	if _, err := retrieval(ptr(7), 0.65); !errors.Is(err, appsec.ErrNotFound) {
		t.Fatalf("wrong model error = %v", err)
	}
	wrong := store.rerankModels[10]
	wrong.Type = "CHAT"
	store.rerankModels[10] = wrong
	if _, err := retrieval(ptr(10), 0.65); !errors.Is(err, ErrRerankModelUnavailable) {
		t.Fatalf("wrong type error = %v", err)
	}
	// 名称与检索设置在同一次修改中保存，各记一条审计；不传检索设置时保持原值。
	audits := len(store.audits)
	info.Name = "检索调优库"
	updated, err = retrieval(nil, 0.4)
	if err != nil || updated.Name != "检索调优库" || updated.MaxVectorDistance != 0.4 || len(store.audits) != audits+2 {
		t.Fatalf("combined update = %+v, %v; audits=%d", updated, err, len(store.audits)-audits)
	}
	updated, err = service.UpdateKnowledgeBase(context.Background(), actor, base.ID, BaseInfo{Name: "检索调优库", Description: "说明"}, nil, nil, appsec.RequestMeta{})
	if err != nil || updated.MaxVectorDistance != 0.4 || updated.Description != "说明" {
		t.Fatalf("info-only update = %+v, %v", updated, err)
	}
}

func TestVisionModelBinding(t *testing.T) {
	store, indexes := newFakeStore(), &fakeIndexes{}
	service := newTestService(store, indexes)
	input := validInput()
	input.VisionModelID = ptr(20)
	created, err := service.CreateKnowledgeBase(context.Background(), actor, input, appsec.RequestMeta{})
	if err != nil || created.VisionModelID == nil || *created.VisionModelID != 20 {
		t.Fatalf("created = %+v, %v", created, err)
	}
	parsing := func(modelID *int64) (KnowledgeBase, error) {
		return service.UpdateKnowledgeBase(context.Background(), actor, created.ID, BaseInfo{Name: created.Name}, nil,
			&ParsingConfig{VisionModelID: modelID}, appsec.RequestMeta{})
	}
	// 没有变化时不写入、不记审计。
	audits := len(store.audits)
	if _, err := parsing(ptr(20)); err != nil || store.visionUpdates != 0 || len(store.audits) != audits {
		t.Fatalf("unchanged vision model: %v, updates=%d audits=%d", err, store.visionUpdates, len(store.audits)-audits)
	}
	updated, err := parsing(nil)
	if err != nil || updated.VisionModelID != nil || store.visionUpdates != 1 || len(store.audits) != audits+1 {
		t.Fatalf("cleared = %+v, %v; audits=%d", updated, err, len(store.audits)-audits)
	}
	if _, err := parsing(ptr(0)); !errors.Is(err, appsec.ErrInvalidArgument) {
		t.Fatalf("zero id error = %v", err)
	}
	if _, err := parsing(ptr(21)); !errors.Is(err, appsec.ErrNotFound) {
		t.Fatalf("missing model error = %v", err)
	}
	for name, mutate := range map[string]func(*VisionModel){
		"no image": func(m *VisionModel) { m.SupportsImage = false },
		"disabled": func(m *VisionModel) { m.Status = "DISABLED" },
		"rerank":   func(m *VisionModel) { m.Type = "RERANK" },
		"unmapped": func(m *VisionModel) { m.MappingCount = 0 },
	} {
		model := VisionModel{ID: 22, Status: "ACTIVE", Type: "CHAT", SupportsImage: true, MappingCount: 1}
		mutate(&model)
		store.visionModels[22] = model
		if _, err := parsing(ptr(22)); !errors.Is(err, ErrVisionModelUnavailable) {
			t.Fatalf("%s error = %v", name, err)
		}
	}
	// 重新处理时可一并修改解析设置。
	result, err := service.ReconfigureWithInfo(context.Background(), actor, created.ID, input.VectorConfig, nil, nil,
		&ParsingConfig{VisionModelID: ptr(20)}, appsec.RequestMeta{})
	if err != nil || result.VisionModelID == nil || *result.VisionModelID != 20 {
		t.Fatalf("reconfigure parsing = %+v, %v", result, err)
	}
}

func TestReconfigureSavesRetrievalInSameCall(t *testing.T) {
	store, indexes := newFakeStore(), &fakeIndexes{}
	service, id := createdBase(t, store, indexes)
	config := validInput().VectorConfig
	retrieval := &RetrievalConfig{MaxVectorDistance: 0.7}
	// 向量配置没有变化时仍保存检索设置，不进入重新处理。
	result, err := service.ReconfigureWithInfo(context.Background(), actor, id, config, nil, retrieval, nil, appsec.RequestMeta{})
	if err != nil || result.MaxVectorDistance != 0.7 || result.Status != StatusReady || len(store.reconfigs) != 0 {
		t.Fatalf("unchanged config = %+v, %v; reconfigs=%d", result, err, len(store.reconfigs))
	}
	config.EmbeddingDimensions = 512
	retrieval.MaxVectorDistance = 0.6
	result, err = service.ReconfigureWithInfo(context.Background(), actor, id, config, &BaseInfo{Name: "新名称"}, retrieval, nil, appsec.RequestMeta{})
	if err != nil || result.MaxVectorDistance != 0.6 || result.Name != "新名称" || result.Status != StatusReindexing || len(store.reconfigs) != 1 {
		t.Fatalf("reconfigured = %+v, %v; reconfigs=%d", result, err, len(store.reconfigs))
	}
	if _, err := service.ReconfigureWithInfo(context.Background(), actor, id, config, nil, &RetrievalConfig{MaxVectorDistance: 3}, nil, appsec.RequestMeta{}); !errors.Is(err, appsec.ErrInvalidArgument) {
		t.Fatalf("invalid retrieval error = %v", err)
	}
}

// syncIndexTasks 让索引维护任务同步执行，测试可以直接断言调用。
var syncIndexTasks = WithIndexTaskRunner(func(task func()) { task() })

func newTestService(store *fakeStore, indexes *fakeIndexes, options ...Option) *Service {
	return New(store, &fakeIDs{next: 100}, indexes, append([]Option{syncIndexTasks}, options...)...)
}

func TestCreateKnowledgeBaseValidatesBeforeStore(t *testing.T) {
	for name, mutate := range map[string]func(*KnowledgeBaseInput){
		"blank name":        func(i *KnowledgeBaseInput) { i.Name = " " },
		"untrimmed name":    func(i *KnowledgeBaseInput) { i.Name = " 库" },
		"long description":  func(i *KnowledgeBaseInput) { i.Description = string(make([]byte, 2001)) },
		"no model":          func(i *KnowledgeBaseInput) { i.EmbeddingModelID = 0 },
		"too many dims":     func(i *KnowledgeBaseInput) { i.EmbeddingDimensions = 2001 },
		"target too small":  func(i *KnowledgeBaseInput) { i.ChunkTargetTokens = 49 },
		"max too large":     func(i *KnowledgeBaseInput) { i.ChunkMaxTokens = 8001 },
		"target above max":  func(i *KnowledgeBaseInput) { i.ChunkTargetTokens, i.ChunkMaxTokens = 900, 800 },
		"overlap too large": func(i *KnowledgeBaseInput) { i.ChunkOverlapTokens = 400 },
		"negative overlap":  func(i *KnowledgeBaseInput) { i.ChunkOverlapTokens = -1 },
	} {
		store := newFakeStore()
		input := validInput()
		mutate(&input)
		if _, err := newTestService(store, &fakeIndexes{}).CreateKnowledgeBase(context.Background(), actor, input, appsec.RequestMeta{}); !errors.Is(err, appsec.ErrInvalidArgument) {
			t.Errorf("%s: error = %v", name, err)
		}
		if store.writes != 0 {
			t.Errorf("%s: invalid input reached the store", name)
		}
	}
}

func TestCreateKnowledgeBaseChecksEmbeddingModel(t *testing.T) {
	for name, tc := range map[string]struct {
		mutate func(*fakeStore, *KnowledgeBaseInput)
		want   error
	}{
		"chat model":               {func(_ *fakeStore, i *KnowledgeBaseInput) { i.EmbeddingModelID = 9 }, ErrEmbeddingModelUnavailable},
		"missing model":            {func(_ *fakeStore, i *KnowledgeBaseInput) { i.EmbeddingModelID = 404 }, appsec.ErrNotFound},
		"disabled model":           {func(s *fakeStore, _ *KnowledgeBaseInput) { m := s.models[7]; m.Status = "DISABLED"; s.models[7] = m }, ErrEmbeddingModelUnavailable},
		"two providers":            {func(s *fakeStore, _ *KnowledgeBaseInput) { m := s.models[7]; m.MappingCount = 2; s.models[7] = m }, ErrEmbeddingModelUnavailable},
		"no provider":              {func(s *fakeStore, _ *KnowledgeBaseInput) { m := s.models[7]; m.MappingCount = 0; s.models[7] = m }, ErrEmbeddingModelUnavailable},
		"above default dimensions": {func(_ *fakeStore, i *KnowledgeBaseInput) { i.EmbeddingDimensions = 1536 }, appsec.ErrInvalidArgument},
		"fixed dimensions differ":  {func(_ *fakeStore, i *KnowledgeBaseInput) { i.EmbeddingModelID, i.EmbeddingDimensions = 8, 512 }, appsec.ErrInvalidArgument},
	} {
		store := newFakeStore()
		input := validInput()
		tc.mutate(store, &input)
		_, err := newTestService(store, &fakeIndexes{}).CreateKnowledgeBase(context.Background(), actor, input, appsec.RequestMeta{})
		if !errors.Is(err, tc.want) {
			t.Errorf("%s: error = %v, want %v", name, err, tc.want)
		}
		if len(store.bases) != 0 || len(store.audits) != 0 {
			t.Errorf("%s: rejected knowledge base was persisted", name)
		}
	}
	// 切块上限超过模型单次输入上限时拒绝。
	store := newFakeStore()
	limit := int32(512)
	m := store.models[7]
	m.MaxInputTokens = &limit
	store.models[7] = m
	if _, err := newTestService(store, &fakeIndexes{}).CreateKnowledgeBase(context.Background(), actor, validInput(), appsec.RequestMeta{}); !errors.Is(err, appsec.ErrInvalidArgument) {
		t.Fatalf("chunk max above model input error = %v", err)
	}
}

func TestCreateKnowledgeBaseAuditsAndBuildsIndex(t *testing.T) {
	store, indexes := newFakeStore(), &fakeIndexes{}
	created, err := newTestService(store, indexes).CreateKnowledgeBase(context.Background(), actor, validInput(), appsec.RequestMeta{})
	if err != nil {
		t.Fatal(err)
	}
	if created.ID != 101 || created.Status != StatusReady || created.EmbeddingVersion != 1 || created.ChunkConfigVersion != 1 {
		t.Fatalf("created = %+v", created)
	}
	if len(store.audits) != 1 || store.audits[0].Event != operation.KnowledgeBaseCreate || store.audits[0].Target != TargetKnowledgeBase {
		t.Fatalf("audits = %+v", store.audits)
	}
	// 索引维护按当前状态对齐：先删除其他代次（新库没有），再补建当前代次。
	if len(indexes.calls) != 2 || indexes.calls[0] != (indexCall{"drop", 101, 1, 0}) || indexes.calls[1] != (indexCall{"ensure", 101, 1, 1024}) {
		t.Fatalf("index calls = %+v", indexes.calls)
	}
	// 索引创建失败不影响创建结果，由后台任务补建。
	failing := &fakeIndexes{err: errors.New("index failed")}
	if _, err := newTestService(newFakeStore(), failing).CreateKnowledgeBase(context.Background(), actor, validInput(), appsec.RequestMeta{}); err != nil {
		t.Fatalf("index failure failed creation: %v", err)
	}
}

func createdBase(t *testing.T, store *fakeStore, indexes *fakeIndexes) (*Service, int64) {
	t.Helper()
	service := newTestService(store, indexes)
	created, err := service.CreateKnowledgeBase(context.Background(), actor, validInput(), appsec.RequestMeta{})
	if err != nil {
		t.Fatal(err)
	}
	indexes.calls = nil
	store.audits = nil
	return service, created.ID
}

func TestReconfigureBumpsVersionsAndRebuildsIndexes(t *testing.T) {
	store, indexes := newFakeStore(), &fakeIndexes{}
	service, id := createdBase(t, store, indexes)

	// 只改维度：只递增向量代次。
	config := validInput().VectorConfig
	config.EmbeddingDimensions = 512
	result, err := service.Reconfigure(context.Background(), actor, id, config, appsec.RequestMeta{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != StatusReindexing || result.EmbeddingVersion != 2 || result.ChunkConfigVersion != 1 || result.EmbeddingDimensions != 512 {
		t.Fatalf("dimension change result = %+v", result)
	}
	if len(indexes.calls) != 2 || indexes.calls[0] != (indexCall{"drop", id, 2, 0}) || indexes.calls[1] != (indexCall{"ensure", id, 2, 512}) {
		t.Fatalf("index calls = %+v", indexes.calls)
	}
	if len(store.audits) != 1 || store.audits[0].Event != operation.KnowledgeBaseReconfigure {
		t.Fatalf("audits = %+v", store.audits)
	}

	// 改切块参数：两个代次都递增。
	config.ChunkTargetTokens = 300
	if result, err = service.Reconfigure(context.Background(), actor, id, config, appsec.RequestMeta{}); err != nil || result.EmbeddingVersion != 3 || result.ChunkConfigVersion != 2 {
		t.Fatalf("chunking change result = %+v err=%v", result, err)
	}

	// 配置没有变化：不改代次、不写审计、不动索引。
	indexes.calls, store.audits = nil, nil
	if result, err = service.Reconfigure(context.Background(), actor, id, config, appsec.RequestMeta{}); err != nil || result.EmbeddingVersion != 3 {
		t.Fatalf("no-op result = %+v err=%v", result, err)
	}
	if len(indexes.calls) != 0 || len(store.audits) != 0 || len(store.reconfigs) != 2 {
		t.Fatalf("no-op reconfigure had side effects: indexes=%+v audits=%+v", indexes.calls, store.audits)
	}
}

func TestReconfigureRejectsDisabledAndInvalidModel(t *testing.T) {
	store, indexes := newFakeStore(), &fakeIndexes{}
	service, id := createdBase(t, store, indexes)
	config := validInput().VectorConfig
	config.EmbeddingModelID = 9
	if _, err := service.Reconfigure(context.Background(), actor, id, config, appsec.RequestMeta{}); !errors.Is(err, ErrEmbeddingModelUnavailable) {
		t.Fatalf("chat model error = %v", err)
	}
	store.bases[id].Status = StatusDisabled
	config.EmbeddingModelID, config.EmbeddingDimensions = 7, 512
	if _, err := service.Reconfigure(context.Background(), actor, id, config, appsec.RequestMeta{}); !errors.Is(err, ErrStateConflict) {
		t.Fatalf("disabled knowledge base error = %v", err)
	}
	if len(store.reconfigs) != 0 || len(indexes.calls) != 0 {
		t.Fatal("rejected reconfigure had side effects")
	}
}

func TestEstimateReindexReportsChangesWithoutWriting(t *testing.T) {
	store, indexes := newFakeStore(), &fakeIndexes{}
	service, id := createdBase(t, store, indexes)
	store.estimate = ReindexEstimate{ArticleCount: 3, FileCount: 2, ChunkCount: 40, EstimatedTokens: 12000}
	writes := store.writes
	config := validInput().VectorConfig
	config.ChunkOverlapTokens = 20
	estimate, err := service.EstimateReindex(context.Background(), actor, id, config)
	if err != nil {
		t.Fatal(err)
	}
	if !estimate.EmbeddingChanged || !estimate.ChunkingChanged || estimate.ChunkCount != 40 || estimate.EstimatedTokens != 12000 {
		t.Fatalf("estimate = %+v", estimate)
	}
	if store.writes != writes || len(store.reconfigs) != 0 {
		t.Fatal("estimate wrote to the store")
	}
	config = validInput().VectorConfig
	if estimate, err = service.EstimateReindex(context.Background(), actor, id, config); err != nil || estimate.EmbeddingChanged || estimate.ChunkingChanged {
		t.Fatalf("unchanged estimate = %+v err=%v", estimate, err)
	}
}

func TestKnowledgeBaseStatusTransitions(t *testing.T) {
	store, indexes := newFakeStore(), &fakeIndexes{}
	service, id := createdBase(t, store, indexes)
	if result, err := service.SetKnowledgeBaseStatus(context.Background(), actor, id, false, appsec.RequestMeta{}); err != nil || result.Status != StatusDisabled {
		t.Fatalf("disable = %+v err=%v", result, err)
	}
	if result, err := service.SetKnowledgeBaseStatus(context.Background(), actor, id, false, appsec.RequestMeta{}); err != nil || result.Status != StatusDisabled || len(store.audits) != 1 {
		t.Fatalf("repeated disable was not idempotent: %+v err=%v audits=%d", result, err, len(store.audits))
	}
	if result, err := service.SetKnowledgeBaseStatus(context.Background(), actor, id, true, appsec.RequestMeta{}); err != nil || result.Status != StatusReady {
		t.Fatalf("enable = %+v err=%v", result, err)
	}
	store.bases[id].Status = StatusReindexing
	if _, err := service.SetKnowledgeBaseStatus(context.Background(), actor, id, false, appsec.RequestMeta{}); !errors.Is(err, ErrStateConflict) {
		t.Fatalf("disable while reindexing error = %v", err)
	}
	if result, err := service.SetKnowledgeBaseStatus(context.Background(), actor, id, true, appsec.RequestMeta{}); err != nil || result.Status != StatusReindexing {
		t.Fatalf("enable while reindexing changed status: %+v err=%v", result, err)
	}
}

func TestUpdateKnowledgeBaseIsIdempotent(t *testing.T) {
	store, indexes := newFakeStore(), &fakeIndexes{}
	service, id := createdBase(t, store, indexes)
	if _, err := service.UpdateKnowledgeBase(context.Background(), actor, id, BaseInfo{Name: "制度库"}, nil, nil, appsec.RequestMeta{}); err != nil || len(store.audits) != 0 {
		t.Fatalf("unchanged update audited: err=%v audits=%d", err, len(store.audits))
	}
	result, err := service.UpdateKnowledgeBase(context.Background(), actor, id, BaseInfo{Name: "人事制度库", Description: "公司制度"}, nil, nil, appsec.RequestMeta{})
	if err != nil || result.Name != "人事制度库" || result.Description != "公司制度" || len(store.audits) != 1 {
		t.Fatalf("update = %+v err=%v audits=%d", result, err, len(store.audits))
	}
}

func TestDeleteKnowledgeBaseDropsIndexesAndFiles(t *testing.T) {
	store, indexes := newFakeStore(), &fakeIndexes{}
	files := &fakeFiles{}
	service := newTestService(store, indexes, WithFileStore(files))
	created, err := service.CreateKnowledgeBase(context.Background(), actor, validInput(), appsec.RequestMeta{})
	if err != nil {
		t.Fatal(err)
	}
	indexes.calls = nil
	shared, unique, kept := StorageKey(101, strings.Repeat("a", 64), "pdf"), StorageKey(101, strings.Repeat("b", 64), "pdf"), StorageKey(101, strings.Repeat("c", 64), "pdf")
	// 两条记录共用同一原件时路径重复返回；仍被引用的路径不删除。
	store.deleteKeys = []string{shared, unique, shared, kept}
	store.referenced = map[string]bool{kept: true}
	if err := service.DeleteKnowledgeBase(context.Background(), actor, created.ID, appsec.RequestMeta{}); err != nil {
		t.Fatal(err)
	}
	if len(store.deleted) != 1 || len(indexes.calls) != 1 || indexes.calls[0] != (indexCall{"drop", created.ID, 0, 0}) {
		t.Fatalf("delete side effects: deleted=%v indexes=%+v", store.deleted, indexes.calls)
	}
	if len(files.removed) != 2 || files.removed[0] != shared || files.removed[1] != unique {
		t.Fatalf("files removed = %v", files.removed)
	}
	if len(store.locked) != 3 {
		t.Fatalf("locked keys = %v", store.locked)
	}
	if err := service.DeleteKnowledgeBase(context.Background(), actor, created.ID, appsec.RequestMeta{}); !errors.Is(err, appsec.ErrNotFound) {
		t.Fatalf("second delete error = %v", err)
	}
}

func TestListRejectsInvalidBaseFilter(t *testing.T) {
	for _, filter := range []BaseFilter{{Status: "UNKNOWN"}, {Keyword: strings.Repeat("x", 513)}, {Keyword: "a\x00b"}} {
		store := newFakeStore()
		service := newTestService(store, &fakeIndexes{})
		if _, err := service.KnowledgeBases(context.Background(), actor, Page{Limit: 10}, filter); !errors.Is(err, appsec.ErrInvalidArgument) || store.reads != 0 {
			t.Fatalf("invalid filter error = %v reads=%d", err, store.reads)
		}
	}
}
