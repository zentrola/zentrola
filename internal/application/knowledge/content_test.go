package knowledge

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	appsec "github.com/zentrola/zentrola/internal/application/security"
	"github.com/zentrola/zentrola/internal/domain/operation"
)

func (f *fakeStore) KnowledgeBaseExists(_ context.Context, id int64) (bool, error) {
	_, ok := f.bases[id]
	return ok, nil
}

func (f *fakeStore) categoryView(r CategoryRecord) Category {
	return Category{ID: r.ID, KnowledgeBaseID: r.KnowledgeBaseID, ParentID: r.ParentID, Depth: r.Depth, Name: r.Name, SortOrder: r.SortOrder}
}

func (f *fakeStore) Categories(_ context.Context, id int64) ([]Category, error) {
	result := []Category{}
	for _, r := range f.categories {
		if r.KnowledgeBaseID == id {
			result = append(result, f.categoryView(*r))
		}
	}
	return result, nil
}

func (f *fakeStore) Category(_ context.Context, id int64) (Category, error) {
	r, ok := f.categories[id]
	if !ok {
		return Category{}, appsec.ErrNotFound
	}
	return f.categoryView(*r), nil
}

func (f *fakeStore) CategoryRef(_ context.Context, id int64) (CategoryRecord, error) {
	r, ok := f.categories[id]
	if !ok {
		return CategoryRecord{}, appsec.ErrNotFound
	}
	return *r, nil
}

func (f *fakeStore) LockCategory(ctx context.Context, id int64) (CategoryRecord, error) {
	return f.CategoryRef(ctx, id)
}

func (f *fakeStore) CategorySubtreeDepth(_ context.Context, kbID int64, path string) (int, error) {
	deepest := 0
	for _, r := range f.categories {
		if r.KnowledgeBaseID == kbID && strings.HasPrefix(r.Path, path) && r.Depth > deepest {
			deepest = r.Depth
		}
	}
	return deepest, nil
}

func (f *fakeStore) CategoryUsage(_ context.Context, id int64) (CategoryUsage, error) {
	var usage CategoryUsage
	for _, r := range f.categories {
		if r.ParentID != nil && *r.ParentID == id {
			usage.ChildCount++
		}
	}
	for _, a := range f.articles {
		if a.CategoryID != nil && *a.CategoryID == id {
			usage.ArticleCount++
		}
	}
	return usage, nil
}

func (f *fakeStore) CreateCategory(_ context.Context, r CategoryRecord, _ time.Time) error {
	f.categories[r.ID] = &r
	return nil
}

func (f *fakeStore) UpdateCategory(_ context.Context, before, after CategoryRecord, _ time.Time) error {
	for _, r := range f.categories {
		if r.ID != after.ID && strings.HasPrefix(r.Path, before.Path) {
			r.Path = after.Path + strings.TrimPrefix(r.Path, before.Path)
			r.Depth += after.Depth - before.Depth
		}
	}
	*f.categories[after.ID] = after
	return nil
}

func (f *fakeStore) DeleteCategory(_ context.Context, id int64, _ time.Time) error {
	delete(f.categories, id)
	return nil
}

func (f *fakeStore) articleDetail(r ArticleRecord) ArticleDetail {
	return ArticleDetail{
		Article: Article{ID: r.ID, KnowledgeBaseID: r.KnowledgeBaseID, CategoryID: r.CategoryID, Status: r.Status, Title: r.Title, ByteSize: r.ByteSize, SortOrder: r.SortOrder},
		Content: f.contents[r.ID], ContentHash: r.ContentHash,
	}
}

func (f *fakeStore) Articles(_ context.Context, q ArticleQuery, _ Page) ([]Article, error) {
	result := []Article{}
	for _, r := range f.articles {
		if r.KnowledgeBaseID != q.KnowledgeBaseID {
			continue
		}
		if q.CategoryPath != "" && (r.CategoryID == nil || !strings.HasPrefix(f.categories[*r.CategoryID].Path, q.CategoryPath)) {
			continue
		}
		result = append(result, f.articleDetail(*r).Article)
	}
	return result, nil
}

func (f *fakeStore) CountArticles(ctx context.Context, q ArticleQuery) (int64, error) {
	items, _ := f.Articles(ctx, q, Page{})
	return int64(len(items)), nil
}

func (f *fakeStore) Article(_ context.Context, id int64) (ArticleDetail, error) {
	r, ok := f.articles[id]
	if !ok {
		return ArticleDetail{}, appsec.ErrNotFound
	}
	return f.articleDetail(*r), nil
}

func (f *fakeStore) ArticleChunks(context.Context, int64) ([]ChunkView, error) {
	return []ChunkView{}, nil
}

func (f *fakeStore) LockArticle(_ context.Context, id int64) (ArticleRecord, error) {
	r, ok := f.articles[id]
	if !ok {
		return ArticleRecord{}, appsec.ErrNotFound
	}
	return *r, nil
}

func (f *fakeStore) CreateArticle(_ context.Context, r ArticleRecord, content string, _ time.Time) error {
	f.articles[r.ID], f.contents[r.ID] = &r, content
	return nil
}

func (f *fakeStore) UpdateArticle(_ context.Context, before, after ArticleRecord, content *string, _ time.Time) error {
	if content != nil {
		f.contents[after.ID] = *content
		f.contentWrites++
	}
	if !sameID(before.CategoryID, after.CategoryID) {
		f.chunkMoves = append(f.chunkMoves, after.ID)
	}
	*f.articles[after.ID] = after
	return nil
}

func (f *fakeStore) RetryArticle(_ context.Context, id int64, _ time.Time) error {
	f.articles[id].Status = ItemPending
	return nil
}

func (f *fakeStore) DeleteArticle(_ context.Context, id int64) error {
	delete(f.articles, id)
	return nil
}

func ptr(id int64) *int64 { return &id }

func createCategory(t *testing.T, service *Service, kbID int64, name string, parent *int64) Category {
	t.Helper()
	category, err := service.CreateCategory(context.Background(), actor, kbID, CategoryInput{Name: name, ParentID: parent}, appsec.RequestMeta{})
	if err != nil {
		t.Fatalf("create category %s: %v", name, err)
	}
	return category
}

func TestCreateCategoryEnforcesDepthAndParent(t *testing.T) {
	store, indexes := newFakeStore(), &fakeIndexes{}
	service, kbID := createdBase(t, store, indexes)
	first := createCategory(t, service, kbID, "产品", nil)
	second := createCategory(t, service, kbID, "概览", &first.ID)
	third := createCategory(t, service, kbID, "细节", &second.ID)
	if third.Depth != 3 || store.categories[third.ID].Path != "/102/103/104/" {
		t.Fatalf("third = %+v path=%s", third, store.categories[third.ID].Path)
	}
	if _, err := service.CreateCategory(context.Background(), actor, kbID, CategoryInput{Name: "第四级", ParentID: &third.ID}, appsec.RequestMeta{}); !errors.Is(err, ErrCategoryTooDeep) {
		t.Fatalf("fourth level error = %v", err)
	}
	if _, err := service.CreateCategory(context.Background(), actor, kbID, CategoryInput{Name: "x", ParentID: ptr(999)}, appsec.RequestMeta{}); !errors.Is(err, ErrCategoryNotFound) {
		t.Fatalf("missing parent error = %v", err)
	}
	// 父分类属于其他知识库时视为不存在。
	store.categories[500] = &CategoryRecord{ID: 500, KnowledgeBaseID: 77, Path: "/500/", Depth: 1, Name: "外部"}
	if _, err := service.CreateCategory(context.Background(), actor, kbID, CategoryInput{Name: "x", ParentID: ptr(500)}, appsec.RequestMeta{}); !errors.Is(err, ErrCategoryNotFound) {
		t.Fatalf("foreign parent error = %v", err)
	}
	if _, err := service.CreateCategory(context.Background(), actor, 404, CategoryInput{Name: "x"}, appsec.RequestMeta{}); !errors.Is(err, appsec.ErrNotFound) {
		t.Fatalf("missing knowledge base error = %v", err)
	}
	if got := len(store.audits); got != 3 || store.audits[0].Event != operation.KnowledgeCategoryCreate {
		t.Fatalf("audits = %d", got)
	}
}

func TestCategoryInputValidatedBeforeStore(t *testing.T) {
	store := newFakeStore()
	service := newTestService(store, &fakeIndexes{})
	for name, input := range map[string]CategoryInput{
		"blank":      {Name: " "},
		"untrimmed":  {Name: " a"},
		"too long":   {Name: strings.Repeat("a", 129)},
		"bad parent": {Name: "a", ParentID: ptr(0)},
	} {
		if _, err := service.CreateCategory(context.Background(), actor, 1, input, appsec.RequestMeta{}); !errors.Is(err, appsec.ErrInvalidArgument) {
			t.Errorf("%s: create error = %v", name, err)
		}
		if _, err := service.UpdateCategory(context.Background(), actor, 1, input, appsec.RequestMeta{}); !errors.Is(err, appsec.ErrInvalidArgument) {
			t.Errorf("%s: update error = %v", name, err)
		}
	}
	if store.writes != 0 {
		t.Fatal("invalid category input reached the store")
	}
}

func TestMoveCategory(t *testing.T) {
	store, indexes := newFakeStore(), &fakeIndexes{}
	service, kbID := createdBase(t, store, indexes)
	a := createCategory(t, service, kbID, "A", nil)
	b := createCategory(t, service, kbID, "B", &a.ID)
	c := createCategory(t, service, kbID, "C", &b.ID)
	d := createCategory(t, service, kbID, "D", nil)
	store.audits = nil

	cases := []struct {
		name   string
		id     int64
		parent *int64
		want   error
	}{
		{"into itself", a.ID, &a.ID, ErrCategoryCycle},
		{"into descendant", a.ID, &c.ID, ErrCategoryCycle},
		{"into child", b.ID, &c.ID, ErrCategoryCycle},
		{"subtree exceeds depth", a.ID, &d.ID, ErrCategoryTooDeep},
		{"missing parent", b.ID, ptr(999), ErrCategoryNotFound},
	}
	for _, tc := range cases {
		current := store.categories[tc.id]
		if _, err := service.UpdateCategory(context.Background(), actor, tc.id, CategoryInput{Name: current.Name, ParentID: tc.parent}, appsec.RequestMeta{}); !errors.Is(err, tc.want) {
			t.Errorf("%s: error = %v, want %v", tc.name, err, tc.want)
		}
	}
	if len(store.audits) != 0 {
		t.Fatal("rejected moves were audited")
	}

	// B（含子分类 C）移到 D 下：子树路径与层级同步更新。
	moved, err := service.UpdateCategory(context.Background(), actor, b.ID, CategoryInput{Name: "B", ParentID: &d.ID}, appsec.RequestMeta{})
	if err != nil {
		t.Fatal(err)
	}
	if moved.Depth != 2 || store.categories[b.ID].Path != "/105/103/" || store.categories[c.ID].Path != "/105/103/104/" || store.categories[c.ID].Depth != 3 {
		t.Fatalf("moved b=%+v c=%+v", store.categories[b.ID], store.categories[c.ID])
	}
	// 移为一级分类。
	if _, err := service.UpdateCategory(context.Background(), actor, b.ID, CategoryInput{Name: "B"}, appsec.RequestMeta{}); err != nil {
		t.Fatal(err)
	}
	if store.categories[b.ID].Path != "/103/" || store.categories[b.ID].Depth != 1 || store.categories[c.ID].Depth != 2 {
		t.Fatalf("root move b=%+v c=%+v", store.categories[b.ID], store.categories[c.ID])
	}
	// 没有变化时不写入、不记日志。
	audits := len(store.audits)
	if _, err := service.UpdateCategory(context.Background(), actor, b.ID, CategoryInput{Name: "B"}, appsec.RequestMeta{}); err != nil || len(store.audits) != audits {
		t.Fatalf("no-op update err=%v audits=%d->%d", err, audits, len(store.audits))
	}
	if _, err := service.UpdateCategory(context.Background(), actor, b.ID, CategoryInput{Name: "B2", SortOrder: 3}, appsec.RequestMeta{}); err != nil ||
		store.categories[b.ID].Name != "B2" || store.categories[b.ID].SortOrder != 3 || len(store.audits) != audits+1 {
		t.Fatalf("rename err=%v record=%+v", err, store.categories[b.ID])
	}
}

func TestDeleteCategoryRejectsNonEmpty(t *testing.T) {
	store, indexes := newFakeStore(), &fakeIndexes{}
	service, kbID := createdBase(t, store, indexes)
	parent := createCategory(t, service, kbID, "A", nil)
	child := createCategory(t, service, kbID, "B", &parent.ID)
	if err := service.DeleteCategory(context.Background(), actor, parent.ID, appsec.RequestMeta{}); !errors.Is(err, ErrCategoryNotEmpty) {
		t.Fatalf("delete with child error = %v", err)
	}
	article, err := service.CreateArticle(context.Background(), actor, kbID, ArticleInput{Title: "t", Content: "c", CategoryID: &child.ID}, appsec.RequestMeta{})
	if err != nil {
		t.Fatal(err)
	}
	if err := service.DeleteCategory(context.Background(), actor, child.ID, appsec.RequestMeta{}); !errors.Is(err, ErrCategoryNotEmpty) {
		t.Fatalf("delete with article error = %v", err)
	}
	if err := service.DeleteArticle(context.Background(), actor, article.ID, appsec.RequestMeta{}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{child.ID, parent.ID} {
		if err := service.DeleteCategory(context.Background(), actor, id, appsec.RequestMeta{}); err != nil {
			t.Fatalf("delete %d: %v", id, err)
		}
	}
	if len(store.categories) != 0 {
		t.Fatal("categories remain")
	}
}

func TestArticleInputValidatedBeforeStore(t *testing.T) {
	store := newFakeStore()
	service := newTestService(store, &fakeIndexes{})
	for name, input := range map[string]ArticleInput{
		"blank title":      {Title: " ", Content: "c"},
		"long title":       {Title: strings.Repeat("a", MaxArticleTitleBytes+1), Content: "c"},
		"blank content":    {Title: "t", Content: " \n "},
		"large content":    {Title: "t", Content: strings.Repeat("a", MaxArticleBytes+1)},
		"nul content":      {Title: "t", Content: "a\x00b"},
		"invalid utf8":     {Title: "t", Content: "\xff"},
		"invalid category": {Title: "t", Content: "c", CategoryID: ptr(-1)},
	} {
		if _, err := service.CreateArticle(context.Background(), actor, 1, input, appsec.RequestMeta{}); !errors.Is(err, appsec.ErrInvalidArgument) {
			t.Errorf("%s: create error = %v", name, err)
		}
		if _, err := service.UpdateArticle(context.Background(), actor, 1, input, appsec.RequestMeta{}); !errors.Is(err, appsec.ErrInvalidArgument) {
			t.Errorf("%s: update error = %v", name, err)
		}
	}
	if _, err := service.Articles(context.Background(), actor, 1, ArticleFilter{Status: "DONE"}, Page{Limit: 10}); !errors.Is(err, appsec.ErrInvalidArgument) {
		t.Errorf("invalid status filter error = %v", err)
	}
	if store.writes != 0 || store.reads != 0 {
		t.Fatal("invalid article input reached the store")
	}
}

func TestCreateArticleNormalizesContent(t *testing.T) {
	store, indexes := newFakeStore(), &fakeIndexes{}
	service, kbID := createdBase(t, store, indexes)
	created, err := service.CreateArticle(context.Background(), actor, kbID, ArticleInput{Title: "请假", Content: "# 请假\r\n提前申请"}, appsec.RequestMeta{})
	if err != nil {
		t.Fatal(err)
	}
	if created.Content != "# 请假\n提前申请" || created.Status != ItemPending || created.ContentHash != contentHash("# 请假\n提前申请") ||
		created.ByteSize != len("# 请假\n提前申请") {
		t.Fatalf("created = %+v", created)
	}
	if _, err := service.CreateArticle(context.Background(), actor, kbID, ArticleInput{Title: "t", Content: "c", CategoryID: ptr(999)}, appsec.RequestMeta{}); !errors.Is(err, ErrCategoryNotFound) {
		t.Fatalf("missing category error = %v", err)
	}
	if len(store.audits) != 1 || store.audits[0].Event != operation.KnowledgeArticleCreate {
		t.Fatalf("audits = %+v", store.audits)
	}
	if _, ok := store.audits[0].After.(map[string]any)["content"]; ok {
		t.Fatal("audit records article content")
	}
}

func TestUpdateArticleRequeuesOnlyWhenContentChanges(t *testing.T) {
	store, indexes := newFakeStore(), &fakeIndexes{}
	service, kbID := createdBase(t, store, indexes)
	category := createCategory(t, service, kbID, "制度", nil)
	created, err := service.CreateArticle(context.Background(), actor, kbID, ArticleInput{Title: "请假", Content: "正文"}, appsec.RequestMeta{})
	if err != nil {
		t.Fatal(err)
	}
	store.articles[created.ID].Status = ItemReady
	store.audits = nil

	// 字段完全相同：不写入、不记日志。
	if _, err := service.UpdateArticle(context.Background(), actor, created.ID, ArticleInput{Title: "请假", Content: "正文"}, appsec.RequestMeta{}); err != nil || len(store.audits) != 0 {
		t.Fatalf("no-op update err=%v audits=%d", err, len(store.audits))
	}
	// 只改标题与分类：保持 READY，同步切块分类，不替换正文。
	result, err := service.UpdateArticle(context.Background(), actor, created.ID, ArticleInput{Title: "请假制度", Content: "正文", CategoryID: &category.ID, SortOrder: 2}, appsec.RequestMeta{})
	if err != nil || result.Status != ItemReady || result.Title != "请假制度" || store.contentWrites != 0 || len(store.chunkMoves) != 1 {
		t.Fatalf("info update = %+v err=%v contentWrites=%d moves=%v", result, err, store.contentWrites, store.chunkMoves)
	}
	// 改正文：重新排队。
	result, err = service.UpdateArticle(context.Background(), actor, created.ID, ArticleInput{Title: "请假制度", Content: "新正文", CategoryID: &category.ID, SortOrder: 2}, appsec.RequestMeta{})
	if err != nil || result.Status != ItemPending || result.Content != "新正文" || store.contentWrites != 1 || len(store.chunkMoves) != 1 {
		t.Fatalf("content update = %+v err=%v", result, err)
	}
	if len(store.audits) != 2 || store.audits[1].Event != operation.KnowledgeArticleUpdate {
		t.Fatalf("audits = %+v", store.audits)
	}
	// 移到其他知识库的分类：视为不存在。
	store.categories[500] = &CategoryRecord{ID: 500, KnowledgeBaseID: 77, Path: "/500/", Depth: 1, Name: "外部"}
	if _, err := service.UpdateArticle(context.Background(), actor, created.ID, ArticleInput{Title: "t", Content: "c", CategoryID: ptr(500)}, appsec.RequestMeta{}); !errors.Is(err, ErrCategoryNotFound) {
		t.Fatalf("foreign category error = %v", err)
	}
}

func TestRetryArticleOnlyFromFailed(t *testing.T) {
	store, indexes := newFakeStore(), &fakeIndexes{}
	service, kbID := createdBase(t, store, indexes)
	created, err := service.CreateArticle(context.Background(), actor, kbID, ArticleInput{Title: "t", Content: "c"}, appsec.RequestMeta{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.RetryArticle(context.Background(), actor, created.ID, appsec.RequestMeta{}); !errors.Is(err, ErrNotRetryable) {
		t.Fatalf("retry pending error = %v", err)
	}
	store.articles[created.ID].Status = ItemFailed
	result, err := service.RetryArticle(context.Background(), actor, created.ID, appsec.RequestMeta{})
	if err != nil || result.Status != ItemPending {
		t.Fatalf("retry = %+v err=%v", result, err)
	}
	if last := store.audits[len(store.audits)-1]; last.Event != operation.KnowledgeArticleRetry {
		t.Fatalf("last audit = %+v", last)
	}
}

func TestArticlesFilterByCategorySubtree(t *testing.T) {
	store, indexes := newFakeStore(), &fakeIndexes{}
	service, kbID := createdBase(t, store, indexes)
	parent := createCategory(t, service, kbID, "A", nil)
	child := createCategory(t, service, kbID, "B", &parent.ID)
	other := createCategory(t, service, kbID, "C", nil)
	for _, category := range []int64{parent.ID, child.ID, other.ID} {
		if _, err := service.CreateArticle(context.Background(), actor, kbID, ArticleInput{Title: "t", Content: "c", CategoryID: &category}, appsec.RequestMeta{}); err != nil {
			t.Fatal(err)
		}
	}
	page, err := service.Articles(context.Background(), actor, kbID, ArticleFilter{CategoryID: parent.ID}, Page{Limit: 10})
	if err != nil || page.Total != 2 || len(page.Items) != 2 {
		t.Fatalf("subtree page = %+v err=%v", page, err)
	}
	if _, err := service.Articles(context.Background(), actor, kbID, ArticleFilter{CategoryID: 999}, Page{Limit: 10}); !errors.Is(err, ErrCategoryNotFound) {
		t.Fatalf("missing category filter error = %v", err)
	}
	if _, err := service.Articles(context.Background(), actor, 404, ArticleFilter{}, Page{Limit: 10}); !errors.Is(err, appsec.ErrNotFound) {
		t.Fatalf("missing knowledge base error = %v", err)
	}
}
