package knowledge

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	appsec "github.com/zentrola/zentrola/internal/application/security"
)

func (f *fakeStore) CategorySubtreeIDs(_ context.Context, kbID int64, path string) ([]int64, error) {
	var ids []int64
	for _, r := range f.categories {
		if r.KnowledgeBaseID == kbID && strings.HasPrefix(r.Path, path) {
			ids = append(ids, r.ID)
		}
	}
	return ids, nil
}

type fakeSearchStore struct {
	vector       []VectorMatch
	keyword      []int64
	chunks       map[int64]SearchChunk
	vectorQuery  *VectorQuery
	keywordQuery *KeywordQuery
	keywordErr   error
}

type fakeReranker struct {
	items     []RerankResult
	err       error
	calls     int
	documents []string
}

func (f *fakeReranker) Rerank(_ context.Context, input RerankInput) ([]RerankResult, error) {
	documents := input.Documents
	f.calls++
	f.documents = documents
	if len(documents) != 2 {
		return nil, errors.New("unexpected candidate count")
	}
	return f.items, f.err
}

func (f *fakeSearchStore) VectorSearch(_ context.Context, q VectorQuery) ([]VectorMatch, error) {
	f.vectorQuery = &q
	return f.vector, nil
}

func (f *fakeSearchStore) KeywordSearch(_ context.Context, q KeywordQuery) ([]int64, error) {
	f.keywordQuery = &q
	return f.keyword, f.keywordErr
}

func (f *fakeSearchStore) SearchChunks(_ context.Context, ids []int64) ([]SearchChunk, error) {
	var result []SearchChunk
	for _, id := range ids {
		if chunk, ok := f.chunks[id]; ok {
			result = append(result, chunk)
		}
	}
	return result, nil
}

func searchService(t *testing.T, embedder *fakeEmbedder) (*Service, *fakeStore, *fakeSearchStore, int64) {
	t.Helper()
	store, search := newFakeStore(), &fakeSearchStore{chunks: map[int64]SearchChunk{}}
	_, kbID := createdBase(t, store, &fakeIndexes{})
	service := New(store, &fakeIDs{next: 500}, &fakeIndexes{}, WithSearch(search, embedder), syncIndexTasks)
	parent := &CategoryRecord{ID: 201, KnowledgeBaseID: kbID, Path: "/201/", Depth: 1, Name: "产品"}
	child := &CategoryRecord{ID: 202, KnowledgeBaseID: kbID, ParentID: ptr(201), Path: "/201/202/", Depth: 2, Name: "概览"}
	store.categories[201], store.categories[202] = parent, child
	article, file := int64(301), int64(302)
	page := 3
	fileName := "intro.pdf"
	search.chunks[11] = SearchChunk{ID: 11, ArticleID: &article, CategoryID: ptr(202), HeadingPath: "请假", Content: "请假需要提前申请", Title: "制度"}
	search.chunks[12] = SearchChunk{ID: 12, FileID: &file, PageStart: &page, PageEnd: &page, Content: "Zentrola 介绍", Title: "介绍", FileName: &fileName}
	search.chunks[13] = SearchChunk{ID: 13, ArticleID: &article, Content: "其他", Title: "制度"}
	return service, store, search, kbID
}

func (f *fakeStore) setBaseStatus(id int64, status string) { f.bases[id].Status = status }

func TestSearchFusesBothPaths(t *testing.T) {
	embedder := &fakeEmbedder{}
	service, _, search, kbID := searchService(t, embedder)
	search.vector = []VectorMatch{{ID: 13, Distance: 0.1}, {ID: 11, Distance: 0.2}}
	search.keyword = []int64{11, 12}
	result, err := service.Search(context.Background(), actor, kbID, SearchInput{Query: "请假 Zentrola", CategoryID: 201, TopK: 2})
	if err != nil {
		t.Fatal(err)
	}
	if result.Mode != SearchHybrid || len(result.Results) != 2 || result.Reindexing || result.Progress != nil {
		t.Fatalf("result = %+v", result)
	}
	first := result.Results[0]
	if first.ChunkID != 11 || first.SourceType != SourceArticle || first.SourceID != 301 || *first.VectorRank != 2 || *first.KeywordRank != 1 ||
		*first.VectorDistance != 0.2 || strings.Join(first.CategoryPath, "/") != "产品/概览" {
		t.Fatalf("first = %+v", first)
	}
	if len(search.vectorQuery.CategoryIDs) != 2 || len(search.keywordQuery.CategoryIDs) != 2 || search.vectorQuery.Dimensions != 1024 {
		t.Fatalf("queries vector=%+v keyword=%+v", search.vectorQuery, search.keywordQuery)
	}
	if len(embedder.calls) != 1 || embedder.calls[0][0] != "请假 Zentrola" {
		t.Fatalf("embed calls = %q", embedder.calls)
	}
}

func TestSearchExcludesUnrelatedVectorCandidates(t *testing.T) {
	service, store, search, kbID := searchService(t, &fakeEmbedder{})
	store.bases[kbID].RerankModelID = ptr(10)
	service.reranker = &fakeReranker{err: errors.New("rerank unavailable")}
	search.vector = []VectorMatch{{ID: 11, Distance: 0.8}, {ID: 12, Distance: 0.6}}
	result, err := service.Search(context.Background(), actor, kbID, SearchInput{Query: "ai应该如何转型"})
	if err != nil || len(result.Results) != 0 || result.Mode != SearchHybrid {
		t.Fatalf("unrelated result = %+v, %v", result, err)
	}
	search.vector = []VectorMatch{{ID: 11, Distance: 0.49}, {ID: 12, Distance: 0.51}}
	result, err = service.Search(context.Background(), actor, kbID, SearchInput{Query: "ai应该如何转型"})
	if err != nil || len(result.Results) != 1 || result.Results[0].ChunkID != 11 {
		t.Fatalf("relevant vector result = %+v, %v", result, err)
	}
	search.keyword = []int64{12}
	result, err = service.Search(context.Background(), actor, kbID, SearchInput{Query: "ai应该如何转型"})
	if err != nil || len(result.Results) != 2 || result.Results[1].ChunkID != 12 || result.Results[1].KeywordRank == nil ||
		result.RerankErrorCode != "RERANK_UNAVAILABLE" {
		t.Fatalf("keyword result = %+v, %v", result, err)
	}
}

func TestSearchUsesKnowledgeBaseVectorDistance(t *testing.T) {
	service, store, search, kbID := searchService(t, &fakeEmbedder{})
	search.vector = []VectorMatch{{ID: 11, Distance: 0.6}, {ID: 12, Distance: 0.75}}
	store.bases[kbID].MaxVectorDistance = 0.7
	result, err := service.Search(context.Background(), actor, kbID, SearchInput{Query: "ai应该如何转型"})
	if err != nil || len(result.Results) != 1 || result.Results[0].ChunkID != 11 {
		t.Fatalf("result = %+v, %v", result, err)
	}
	store.bases[kbID].MaxVectorDistance = 0.8
	result, err = service.Search(context.Background(), actor, kbID, SearchInput{Query: "ai应该如何转型"})
	if err != nil || len(result.Results) != 2 {
		t.Fatalf("looser result = %+v, %v", result, err)
	}
}

func TestRerankCandidateLimit(t *testing.T) {
	for topK, want := range map[int]int{1: 20, 5: 20, 6: 24, 12: 48, 13: 50, MaxSearchTopK: 50} {
		if got := rerankCandidateLimit(topK); got != want {
			t.Errorf("rerankCandidateLimit(%d) = %d, want %d", topK, got, want)
		}
	}
}

func TestSearchTruncatesLongRerankDocuments(t *testing.T) {
	service, store, search, kbID := searchService(t, &fakeEmbedder{})
	store.bases[kbID].RerankModelID = ptr(10)
	long := strings.Repeat("知", maxRerankDocumentRunes+10)
	chunk := search.chunks[12]
	chunk.Content = long
	search.chunks[12] = chunk
	search.vector = []VectorMatch{{ID: 11, Distance: 0.1}, {ID: 12, Distance: 0.2}}
	reranker := &fakeReranker{items: []RerankResult{{Index: 1, Score: 0.9}, {Index: 0, Score: 0.2}}}
	service.reranker = reranker
	result, err := service.Search(context.Background(), actor, kbID, SearchInput{Query: "是什么"})
	if err != nil || !result.RerankApplied || len(reranker.documents) != 2 ||
		utf8.RuneCountInString(reranker.documents[1]) != maxRerankDocumentRunes || reranker.documents[0] != search.chunks[11].Content {
		t.Fatalf("documents = %d runes, result = %+v, %v", utf8.RuneCountInString(reranker.documents[1]), result, err)
	}
	// 返回给调用方的是完整正文。
	if result.Results[0].ChunkID != 12 || result.Results[0].Content != long {
		t.Fatal("search hit content was truncated")
	}
}

func TestSearchReranksCandidatesAndFallsBack(t *testing.T) {
	service, store, search, kbID := searchService(t, &fakeEmbedder{})
	store.bases[kbID].RerankModelID = ptr(10)
	search.vector = []VectorMatch{{ID: 11, Distance: 0.1}, {ID: 12, Distance: 0.2}}
	reranker := &fakeReranker{items: []RerankResult{{Index: 1, Score: 0.9}, {Index: 0, Score: 0.2}}}
	service.reranker = reranker
	result, err := service.Search(context.Background(), actor, kbID, SearchInput{Query: "是什么", TopK: 1})
	if err != nil || !result.RerankApplied || result.RerankErrorCode != "" || len(result.Results) != 1 ||
		result.Results[0].ChunkID != 12 || result.Results[0].RerankScore == nil || *result.Results[0].RerankScore != 0.9 {
		t.Fatalf("reranked result = %+v, %v", result, err)
	}
	reranker.err = errors.New("provider unavailable")
	result, err = service.Search(context.Background(), actor, kbID, SearchInput{Query: "是什么", TopK: 1})
	if err != nil || result.RerankApplied || result.RerankErrorCode != "RERANK_UNAVAILABLE" ||
		len(result.Results) != 1 || result.Results[0].ChunkID != 11 || reranker.calls != 2 {
		t.Fatalf("fallback result = %+v, %v; calls=%d", result, err, reranker.calls)
	}
}

func TestSearchDegradesAndValidates(t *testing.T) {
	// 向量化失败：只用关键词。
	service, _, search, kbID := searchService(t, &fakeEmbedder{err: &EmbedError{Message: "向量化失败：UPSTREAM_TIMEOUT"}})
	search.keyword = []int64{12}
	result, err := service.Search(context.Background(), actor, kbID, SearchInput{Query: "Zentrola 介绍"})
	if err != nil || result.Mode != SearchKeywordOnly || len(result.Results) != 1 || result.Results[0].PageStart == nil || result.Results[0].VectorRank != nil {
		t.Fatalf("keyword only = %+v err=%v", result, err)
	}
	// 向量化失败且拆不出关键词：无法检索。
	if _, err := service.Search(context.Background(), actor, kbID, SearchInput{Query: "的"}); !errors.Is(err, ErrSearchUnavailable) {
		t.Fatalf("unavailable error = %v", err)
	}
	// 拆不出关键词：只用向量。
	var store *fakeStore
	service, store, search, kbID = searchService(t, &fakeEmbedder{})
	search.vector = []VectorMatch{{ID: 13, Distance: 0.3}}
	result, err = service.Search(context.Background(), actor, kbID, SearchInput{Query: "是什么"})
	if err != nil || result.Mode != SearchVectorOnly || search.keywordQuery != nil || len(result.Results) != 1 {
		t.Fatalf("vector only = %+v err=%v", result, err)
	}
	// 关键词检索出错时不吞掉错误。
	search.keywordErr = appsec.ErrUnavailable
	if _, err := service.Search(context.Background(), actor, kbID, SearchInput{Query: "请假制度"}); !errors.Is(err, appsec.ErrUnavailable) {
		t.Fatalf("keyword failure error = %v", err)
	}
	search.keywordErr = nil
	// 重新处理中照常检索并给出进度；停用的知识库不能检索。
	store.setBaseStatus(kbID, StatusReindexing)
	if result, err = service.Search(context.Background(), actor, kbID, SearchInput{Query: "请假"}); err != nil || !result.Reindexing || result.Progress == nil {
		t.Fatalf("reindexing = %+v err=%v", result, err)
	}
	store.setBaseStatus(kbID, StatusDisabled)
	if _, err := service.Search(context.Background(), actor, kbID, SearchInput{Query: "请假"}); !errors.Is(err, ErrStateConflict) {
		t.Fatalf("disabled error = %v", err)
	}
	store.setBaseStatus(kbID, StatusReady)
	if _, err := service.Search(context.Background(), actor, kbID, SearchInput{Query: "请假", CategoryID: 999}); !errors.Is(err, ErrCategoryNotFound) {
		t.Fatalf("missing category error = %v", err)
	}
	reads := store.reads
	for name, input := range map[string]SearchInput{
		"blank": {Query: " "}, "long": {Query: strings.Repeat("a", MaxSearchQueryBytes+1)}, "topK": {Query: "a", TopK: 21},
		"negative topK": {Query: "a", TopK: -1}, "category": {Query: "a", CategoryID: -1}, "nul": {Query: "a\x00"},
	} {
		if _, err := service.Search(context.Background(), actor, kbID, input); !errors.Is(err, appsec.ErrInvalidArgument) {
			t.Errorf("%s: error = %v", name, err)
		}
	}
	if store.reads != reads {
		t.Fatal("invalid search input reached the store")
	}
	if _, err := New(store, nil, nil).Search(context.Background(), actor, kbID, SearchInput{Query: "a"}); !errors.Is(err, appsec.ErrUnavailable) {
		t.Fatalf("search without store error = %v", err)
	}
}

func TestCategoryPaths(t *testing.T) {
	paths := categoryPaths([]Category{
		{ID: 1, Name: "A"}, {ID: 2, Name: "B", ParentID: ptr(1)}, {ID: 3, Name: "C", ParentID: ptr(2)}, {ID: 4, Name: "D", ParentID: ptr(99)},
	})
	if strings.Join(paths[3], "/") != "A/B/C" || strings.Join(paths[4], "/") != "D" {
		t.Fatalf("paths = %v", paths)
	}
}
