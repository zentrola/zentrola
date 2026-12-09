package knowledge

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strconv"
	"strings"
	"testing"
	"time"

	appsec "github.com/zentrola/zentrola/internal/application/security"
	"github.com/zentrola/zentrola/internal/domain/operation"
)

func (f *fakeStore) File(_ context.Context, id int64) (File, error) {
	r, ok := f.files[id]
	if !ok {
		return File{}, appsec.ErrNotFound
	}
	return File{
		ID: r.ID, KnowledgeBaseID: r.KnowledgeBaseID, CategoryID: r.CategoryID, Status: f.statusOf(id), Title: r.Title,
		FileName: r.FileName, FileType: r.FileType, FileSize: r.FileSize, FileHash: r.FileHash, ContentSize: r.ContentSize,
	}, nil
}

func (f *fakeStore) statusOf(id int64) string {
	if status, ok := f.fileStatus[id]; ok {
		return status
	}
	return ItemPending
}

func (f *fakeStore) DuplicateFiles(_ context.Context, kbID int64, hash string, limit int) ([]DuplicateFile, error) {
	result := []DuplicateFile{}
	for _, r := range f.files {
		if r.KnowledgeBaseID == kbID && r.FileHash == hash && len(result) < limit {
			result = append(result, DuplicateFile{ID: r.ID, Title: r.Title, FileName: r.FileName})
		}
	}
	return result, nil
}

func (f *fakeStore) CreateFile(_ context.Context, r FileRecord, _ time.Time) error {
	if f.createErr != nil {
		return f.createErr
	}
	if f.files == nil {
		f.files = map[int64]FileRecord{}
	}
	f.files[r.ID] = r
	if r.StorageKey != nil {
		if f.referenced == nil {
			f.referenced = map[string]bool{}
		}
		f.referenced[*r.StorageKey] = true
	}
	return nil
}

// memoryFiles 是记录写入与删除的原件存储替身。
type memoryFiles struct {
	objects map[string][]byte
	puts    int
	putErr  error
}

func (m *memoryFiles) Put(_ context.Context, key string, r io.Reader, size int64) error {
	if m.putErr != nil {
		return m.putErr
	}
	data, err := io.ReadAll(r)
	if err != nil || int64(len(data)) != size {
		return appsec.ErrInvalidArgument
	}
	m.objects[key] = data
	m.puts++
	return nil
}

func (m *memoryFiles) Open(_ context.Context, key string) (io.ReadCloser, error) {
	data, ok := m.objects[key]
	if !ok {
		return nil, ErrStoredFileMissing
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

func (m *memoryFiles) Delete(_ context.Context, key string) error {
	delete(m.objects, key)
	return nil
}

func uploadService(t *testing.T, options ...Option) (*Service, *fakeStore, *memoryFiles, int64) {
	t.Helper()
	store, files := newFakeStore(), &memoryFiles{objects: map[string][]byte{}}
	_, kbID := createdBase(t, store, &fakeIndexes{})
	service := New(store, &fakeIDs{next: 500}, &fakeIndexes{}, append([]Option{WithFileStore(files), syncIndexTasks}, options...)...)
	return service, store, files, kbID
}

func upload(t *testing.T, service *Service, kbID int64, options UploadOptions, name, content string) UploadResult {
	t.Helper()
	result, err := service.UploadFile(context.Background(), actor, kbID, options, Upload{FileName: name, Content: []byte(content)}, appsec.RequestMeta{})
	if err != nil {
		t.Fatalf("upload %s: %v", name, err)
	}
	return result
}

func TestUploadRejectsInvalidFilesWithoutStore(t *testing.T) {
	service, store, files, kbID := uploadService(t, WithUploadLimits(32, 0))
	writes := store.writes
	cases := []struct {
		name, content string
		want          error
	}{
		{"", "x", ErrFileNameInvalid},
		{"dir/", "x", ErrFileNameInvalid},
		{"bad\x01.md", "x", ErrFileNameInvalid},
		{strings.Repeat("a", MaxFileNameBytes) + ".md", "x", ErrFileNameInvalid},
		{"report.docx", "x", ErrFileTypeUnsupported},
		{"noext", "x", ErrFileTypeUnsupported},
		{"empty.txt", "", ErrFileEmpty},
		{"blank.md", " \n\t", ErrFileEmpty},
		{"only-front-matter.md", "---\ntitle: x\n---\n", ErrFileEmpty},
		{"large.txt", strings.Repeat("a", 33), ErrFileTooLarge},
		{"fake.pdf", "not a pdf", ErrFileInvalidPDF},
		{"binary.txt", "a\x00b", ErrFileEncodingUnsupported},
	}
	for _, tc := range cases {
		result := upload(t, service, kbID, UploadOptions{}, tc.name, tc.content)
		if result.Outcome != UploadRejected || !errors.Is(result.Err, tc.want) || result.File != nil {
			t.Errorf("%q: result = %+v, want %v", tc.name, result, tc.want)
		}
	}
	if store.writes != writes || files.puts != 0 {
		t.Fatal("rejected uploads reached the store")
	}
	if _, err := service.UploadFile(context.Background(), actor, 0, UploadOptions{}, Upload{FileName: "a.md", Content: []byte("a")}, appsec.RequestMeta{}); !errors.Is(err, appsec.ErrInvalidArgument) {
		t.Fatalf("invalid knowledge base error = %v", err)
	}
}

func TestUploadTextFileDecodesAndTitles(t *testing.T) {
	service, store, files, kbID := uploadService(t)
	result := upload(t, service, kbID, UploadOptions{}, `C:\docs\手册.md`, "---\r\ntitle: 员工手册\r\n---\r\n# 第一章\r\n正文")
	if result.Outcome != UploadCreated || result.File == nil || result.FileName != "手册.md" {
		t.Fatalf("result = %+v", result)
	}
	record := store.files[result.File.ID]
	if record.Title != "员工手册" || record.FileType != FileTypeMarkdown || record.Content == nil || *record.Content != "# 第一章\n正文" ||
		record.StorageKey != nil || *record.ContentHash != contentHash("# 第一章\n正文") || record.FileHash != fileHash([]byte("---\r\ntitle: 员工手册\r\n---\r\n# 第一章\r\n正文")) {
		t.Fatalf("record = %+v", record)
	}
	if files.puts != 0 {
		t.Fatal("text upload stored an original")
	}
	txt := upload(t, service, kbID, UploadOptions{}, "说明.TXT", "# 不是标题来源")
	if store.files[txt.File.ID].Title != "说明" || store.files[txt.File.ID].FileType != FileTypeText {
		t.Fatalf("txt record = %+v", store.files[txt.File.ID])
	}
	if last := store.audits[len(store.audits)-1]; last.Event != operation.KnowledgeFileUpload || last.Target != TargetKnowledgeFile {
		t.Fatalf("audit = %+v", last)
	}
}

func TestUploadDetectsDuplicates(t *testing.T) {
	service, store, _, kbID := uploadService(t)
	first := upload(t, service, kbID, UploadOptions{}, "a.md", "# A\n正文")
	second := upload(t, service, kbID, UploadOptions{}, "b.md", "# A\n正文")
	if second.Outcome != UploadDuplicate || second.File != nil || len(second.Duplicates) != 1 || second.Duplicates[0].ID != first.File.ID {
		t.Fatalf("duplicate = %+v", second)
	}
	allowed := upload(t, service, kbID, UploadOptions{AllowDuplicate: true}, "b.md", "# A\n正文")
	if allowed.Outcome != UploadCreated || len(allowed.Duplicates) != 1 || len(store.files) != 2 {
		t.Fatalf("allowed duplicate = %+v files=%d", allowed, len(store.files))
	}
}

func TestUploadChecksCategory(t *testing.T) {
	service, store, _, kbID := uploadService(t)
	store.categories[700] = &CategoryRecord{ID: 700, KnowledgeBaseID: 77, Path: "/700/", Depth: 1, Name: "外部"}
	for _, id := range []int64{700, 999} {
		category := id
		if _, err := service.UploadFile(context.Background(), actor, kbID, UploadOptions{CategoryID: &category}, Upload{FileName: "a.md", Content: []byte("a")}, appsec.RequestMeta{}); !errors.Is(err, ErrCategoryNotFound) {
			t.Fatalf("category %d error = %v", id, err)
		}
	}
	if _, err := service.UploadFile(context.Background(), actor, 404, UploadOptions{}, Upload{FileName: "a.md", Content: []byte("a")}, appsec.RequestMeta{}); !errors.Is(err, appsec.ErrNotFound) {
		t.Fatalf("missing knowledge base error = %v", err)
	}
}

func TestUploadPDFStoresSharedOriginal(t *testing.T) {
	service, store, files, kbID := uploadService(t)
	content := "%PDF-1.7 body"
	key := StorageKey(kbID, fileHash([]byte(content)), "pdf")
	first := upload(t, service, kbID, UploadOptions{}, "手册.pdf", content)
	record := store.files[first.File.ID]
	if first.Outcome != UploadCreated || record.StorageKey == nil || *record.StorageKey != key || *record.StorageDriver != StorageDriverLocal ||
		record.Content != nil || record.Title != "手册" || string(files.objects[key]) != content {
		t.Fatalf("pdf result = %+v record = %+v", first, record)
	}
	// 重复且未确认：不保存记录，原件仍被第一条记录引用，保留。
	if dup := upload(t, service, kbID, UploadOptions{}, "副本.pdf", content); dup.Outcome != UploadDuplicate {
		t.Fatalf("duplicate = %+v", dup)
	}
	if _, ok := files.objects[key]; !ok {
		t.Fatal("shared original removed by a duplicate upload")
	}
	if store.locked[len(store.locked)-1] != key {
		t.Fatalf("upload did not hold the storage key lock: %v", store.locked)
	}
}

func TestUploadPDFRemovesOriginalWhenRecordFails(t *testing.T) {
	service, store, files, kbID := uploadService(t)
	store.createErr = appsec.ErrUnavailable
	if _, err := service.UploadFile(context.Background(), actor, kbID, UploadOptions{}, Upload{FileName: "a.pdf", Content: []byte("%PDF-1")}, appsec.RequestMeta{}); !errors.Is(err, appsec.ErrUnavailable) {
		t.Fatalf("error = %v", err)
	}
	if files.puts != 1 || len(files.objects) != 0 {
		t.Fatalf("original left after failed insert: puts=%d objects=%d", files.puts, len(files.objects))
	}
	// 原件此前已被引用时，写记录失败也不能删除。
	key := StorageKey(kbID, fileHash([]byte("%PDF-1")), "pdf")
	files.objects[key] = []byte("%PDF-1")
	store.referenced = map[string]bool{key: true}
	if _, err := service.UploadFile(context.Background(), actor, kbID, UploadOptions{}, Upload{FileName: "a.pdf", Content: []byte("%PDF-1")}, appsec.RequestMeta{}); err == nil {
		t.Fatal("expected insert failure")
	}
	if _, ok := files.objects[key]; !ok {
		t.Fatal("referenced original removed after failed insert")
	}
	// 没有原件存储时 PDF 不可上传。
	plain := New(store, &fakeIDs{next: 900}, &fakeIndexes{})
	if _, err := plain.UploadFile(context.Background(), actor, kbID, UploadOptions{}, Upload{FileName: "a.pdf", Content: []byte("%PDF-1")}, appsec.RequestMeta{}); !errors.Is(err, appsec.ErrUnavailable) {
		t.Fatalf("no file store error = %v", err)
	}
}

func (f *fakeStore) FileDetail(ctx context.Context, id int64) (FileDetail, error) {
	file, err := f.File(ctx, id)
	if err != nil {
		return FileDetail{}, err
	}
	r := f.files[id]
	return FileDetail{File: file, Content: r.Content, ContentHash: r.ContentHash}, nil
}

func (f *fakeStore) Files(ctx context.Context, q FileQuery, _ Page) ([]File, error) {
	result := []File{}
	for id, r := range f.files {
		if r.KnowledgeBaseID != q.KnowledgeBaseID || (q.FileType != "" && r.FileType != q.FileType) {
			continue
		}
		if q.CategoryPath != "" && (r.CategoryID == nil || !strings.HasPrefix(f.categories[*r.CategoryID].Path, q.CategoryPath)) {
			continue
		}
		file, _ := f.File(ctx, id)
		result = append(result, file)
	}
	return result, nil
}

func (f *fakeStore) CountFiles(ctx context.Context, q FileQuery) (int64, error) {
	items, _ := f.Files(ctx, q, Page{})
	return int64(len(items)), nil
}

func TestFilesValidatesFiltersBeforeStore(t *testing.T) {
	store := newFakeStore()
	service := newTestService(store, &fakeIndexes{})
	for name, filter := range map[string]FileFilter{
		"status":   {Status: "DONE"},
		"type":     {FileType: "DOCX"},
		"category": {CategoryID: -1},
		"keyword":  {Keyword: strings.Repeat("a", MaxArticleTitleBytes+1)},
	} {
		if _, err := service.Files(context.Background(), actor, 1, filter, Page{Limit: 10}); !errors.Is(err, appsec.ErrInvalidArgument) {
			t.Errorf("%s: error = %v", name, err)
		}
	}
	if _, err := service.File(context.Background(), actor, 0); !errors.Is(err, appsec.ErrInvalidArgument) {
		t.Errorf("detail error = %v", err)
	}
	if store.reads != 0 {
		t.Fatal("invalid filters reached the store")
	}
}

func TestFilesFilterAndDetail(t *testing.T) {
	service, _, _, kbID := uploadService(t)
	parent := createCategory(t, service, kbID, "A", nil)
	child := createCategory(t, service, kbID, "B", &parent.ID)
	upload(t, service, kbID, UploadOptions{CategoryID: &child.ID}, "a.md", "# A\n正文")
	pdf := upload(t, service, kbID, UploadOptions{}, "b.pdf", "%PDF-1 b")
	page, err := service.Files(context.Background(), actor, kbID, FileFilter{CategoryID: parent.ID}, Page{Limit: 10})
	if err != nil || page.Total != 1 || page.Items[0].FileName != "a.md" {
		t.Fatalf("subtree page = %+v err=%v", page, err)
	}
	if page, err = service.Files(context.Background(), actor, kbID, FileFilter{FileType: FileTypePDF}, Page{Limit: 10}); err != nil || page.Total != 1 {
		t.Fatalf("type page = %+v err=%v", page, err)
	}
	if _, err := service.Files(context.Background(), actor, kbID, FileFilter{CategoryID: 999}, Page{Limit: 10}); !errors.Is(err, ErrCategoryNotFound) {
		t.Fatalf("missing category error = %v", err)
	}
	if _, err := service.Files(context.Background(), actor, 404, FileFilter{}, Page{Limit: 10}); !errors.Is(err, appsec.ErrNotFound) {
		t.Fatalf("missing knowledge base error = %v", err)
	}
	detail, err := service.File(context.Background(), actor, pdf.File.ID)
	if err != nil || detail.Content != nil || detail.FileType != FileTypePDF {
		t.Fatalf("pdf detail = %+v err=%v", detail, err)
	}
	if _, err := service.File(context.Background(), actor, 12345); !errors.Is(err, appsec.ErrNotFound) {
		t.Fatalf("missing file error = %v", err)
	}
}

func (f *fakeStore) FileSource(_ context.Context, id int64) (FileSource, error) {
	r, ok := f.files[id]
	if !ok {
		return FileSource{}, appsec.ErrNotFound
	}
	return FileSource{
		ID: r.ID, FileName: r.FileName, FileType: r.FileType, FileHash: r.FileHash, StorageDriver: r.StorageDriver,
		StorageKey: r.StorageKey, Content: r.Content, ContentHash: r.ContentHash,
	}, nil
}

func TestDownloadFile(t *testing.T) {
	service, _, files, kbID := uploadService(t)
	text := upload(t, service, kbID, UploadOptions{}, "手册.md", "---\ntitle: x\n---\n# 标题\r\n正文")
	pdf := upload(t, service, kbID, UploadOptions{}, "b.pdf", "%PDF-1 original")

	download, err := service.DownloadFile(context.Background(), actor, text.File.ID)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(download.Content)
	_ = download.Content.Close()
	if string(body) != "# 标题\n正文" || download.FileName != "手册.md" || download.ContentType != "text/markdown; charset=utf-8" ||
		download.ETag != contentHash("# 标题\n正文") {
		t.Fatalf("text download = %+v body=%q", download, body)
	}
	if _, ok := download.Content.(io.Seeker); !ok {
		t.Fatal("text download cannot seek")
	}

	if download, err = service.DownloadFile(context.Background(), actor, pdf.File.ID); err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(download.Content)
	if string(body) != "%PDF-1 original" || download.ContentType != "application/pdf" || download.ETag != fileHash([]byte("%PDF-1 original")) {
		t.Fatalf("pdf download = %+v body=%q", download, body)
	}

	files.objects = map[string][]byte{}
	if _, err := service.DownloadFile(context.Background(), actor, pdf.File.ID); !errors.Is(err, ErrStoredFileMissing) {
		t.Fatalf("missing original error = %v", err)
	}
	for id, want := range map[int64]error{0: appsec.ErrInvalidArgument, 12345: appsec.ErrNotFound} {
		if _, err := service.DownloadFile(context.Background(), actor, id); !errors.Is(err, want) {
			t.Errorf("id %d error = %v, want %v", id, err, want)
		}
	}
}

func (f *fakeStore) FileChunks(context.Context, int64) ([]ChunkView, error) {
	return []ChunkView{}, nil
}

func (f *fakeStore) FilePages(context.Context, int64) ([]FilePageView, error) {
	return []FilePageView{}, nil
}

func (f *fakeStore) LockFile(_ context.Context, id int64) (FileState, error) {
	r, ok := f.files[id]
	if !ok {
		return FileState{}, appsec.ErrNotFound
	}
	return FileState{ID: r.ID, KnowledgeBaseID: r.KnowledgeBaseID, CategoryID: r.CategoryID, Status: f.statusOf(id), Title: r.Title, FileName: r.FileName, FileType: r.FileType}, nil
}

func (f *fakeStore) UpdateFile(_ context.Context, before, after FileState, _ time.Time) error {
	r := f.files[after.ID]
	r.Title, r.CategoryID = after.Title, after.CategoryID
	f.files[after.ID] = r
	if !sameID(before.CategoryID, after.CategoryID) {
		f.fileMoves = append(f.fileMoves, after.ID)
	}
	return nil
}

func (f *fakeStore) RetryFile(_ context.Context, id int64, _ time.Time) error {
	if f.fileStatus == nil {
		f.fileStatus = map[int64]string{}
	}
	f.fileStatus[id] = ItemPending
	return nil
}

func (f *fakeStore) ReparseFile(_ context.Context, id int64, onlyFailedPages bool, _ time.Time) error {
	if f.fileStatus == nil {
		f.fileStatus = map[int64]string{}
	}
	f.fileStatus[id] = ItemPending
	f.reparsed = append(f.reparsed, onlyFailedPages)
	return nil
}

func (f *fakeStore) DeleteFile(_ context.Context, id int64) (*string, error) {
	key := f.files[id].StorageKey
	delete(f.files, id)
	if key != nil {
		f.referenced[*key] = false
		for _, r := range f.files {
			if r.StorageKey != nil && *r.StorageKey == *key {
				f.referenced[*key] = true
			}
		}
	}
	return key, nil
}

func TestUpdateFileOnlyChangesInfo(t *testing.T) {
	service, store, _, kbID := uploadService(t)
	category := createCategory(t, service, kbID, "手册", nil)
	created := upload(t, service, kbID, UploadOptions{}, "a.md", "# A\n正文")
	audits := len(store.audits)
	if _, err := service.UpdateFile(context.Background(), actor, created.File.ID, FileInput{Title: "A"}, appsec.RequestMeta{}); err != nil || len(store.audits) != audits {
		t.Fatalf("no-op update err=%v audits=%d->%d", err, audits, len(store.audits))
	}
	result, err := service.UpdateFile(context.Background(), actor, created.File.ID, FileInput{Title: "新标题", CategoryID: &category.ID, SortOrder: 3}, appsec.RequestMeta{})
	if err != nil || result.Title != "新标题" || len(store.fileMoves) != 1 || len(store.audits) != audits+1 ||
		store.audits[len(store.audits)-1].Event != operation.KnowledgeFileUpdate {
		t.Fatalf("update = %+v err=%v moves=%v", result, err, store.fileMoves)
	}
	if *store.files[created.File.ID].Content != "# A\n正文" {
		t.Fatal("update changed file content")
	}
	for name, input := range map[string]FileInput{"blank title": {Title: " "}, "bad category": {Title: "x", CategoryID: ptr(0)}} {
		if _, err := service.UpdateFile(context.Background(), actor, created.File.ID, input, appsec.RequestMeta{}); !errors.Is(err, appsec.ErrInvalidArgument) {
			t.Errorf("%s: error = %v", name, err)
		}
	}
	if _, err := service.UpdateFile(context.Background(), actor, created.File.ID, FileInput{Title: "x", CategoryID: ptr(999)}, appsec.RequestMeta{}); !errors.Is(err, ErrCategoryNotFound) {
		t.Fatalf("missing category error = %v", err)
	}
}

func TestRetryFileOnlyFromFailed(t *testing.T) {
	service, store, _, kbID := uploadService(t)
	created := upload(t, service, kbID, UploadOptions{}, "a.md", "# A\n正文")
	if _, err := service.RetryFile(context.Background(), actor, created.File.ID, appsec.RequestMeta{}); !errors.Is(err, ErrNotRetryable) {
		t.Fatalf("retry pending error = %v", err)
	}
	store.fileStatus = map[int64]string{created.File.ID: ItemFailed}
	result, err := service.RetryFile(context.Background(), actor, created.File.ID, appsec.RequestMeta{})
	if err != nil || result.Status != ItemPending || store.audits[len(store.audits)-1].Event != operation.KnowledgeFileRetry {
		t.Fatalf("retry = %+v err=%v", result, err)
	}
}

func TestReparseFile(t *testing.T) {
	service, store, _, kbID := uploadService(t)
	pdf := upload(t, service, kbID, UploadOptions{}, "a.pdf", "%PDF-1 reparse")
	text := upload(t, service, kbID, UploadOptions{}, "b.md", "# B\n正文")
	// 处理中的 PDF 与非 PDF 都不能重新解析。
	if _, err := service.ReparseFile(context.Background(), actor, pdf.File.ID, false, appsec.RequestMeta{}); !errors.Is(err, ErrNotReparsable) {
		t.Fatalf("pending pdf error = %v", err)
	}
	store.fileStatus = map[int64]string{pdf.File.ID: ItemReady, text.File.ID: ItemReady}
	if _, err := service.ReparseFile(context.Background(), actor, text.File.ID, false, appsec.RequestMeta{}); !errors.Is(err, ErrNotReparsable) {
		t.Fatalf("markdown error = %v", err)
	}
	for _, only := range []bool{true, false} {
		store.fileStatus[pdf.File.ID] = ItemFailed
		result, err := service.ReparseFile(context.Background(), actor, pdf.File.ID, only, appsec.RequestMeta{})
		audit := store.audits[len(store.audits)-1]
		if err != nil || result.Status != ItemPending || audit.Event != operation.KnowledgeFileReparse ||
			audit.After.(map[string]string)["onlyFailedPages"] != strconv.FormatBool(only) || store.reparsed[len(store.reparsed)-1] != only {
			t.Fatalf("reparse(%v) = %+v err=%v audit=%+v", only, result, err, audit)
		}
	}
	if _, err := service.ReparseFile(context.Background(), actor, 0, false, appsec.RequestMeta{}); !errors.Is(err, appsec.ErrInvalidArgument) {
		t.Fatalf("zero id error = %v", err)
	}
}

func TestDeleteFileKeepsSharedOriginal(t *testing.T) {
	service, store, files, kbID := uploadService(t)
	content := "%PDF-1 shared"
	key := StorageKey(kbID, fileHash([]byte(content)), "pdf")
	first := upload(t, service, kbID, UploadOptions{}, "a.pdf", content)
	second := upload(t, service, kbID, UploadOptions{AllowDuplicate: true}, "b.pdf", content)
	text := upload(t, service, kbID, UploadOptions{}, "c.md", "# C\n正文")
	if err := service.DeleteFile(context.Background(), actor, first.File.ID, appsec.RequestMeta{}); err != nil {
		t.Fatal(err)
	}
	if _, ok := files.objects[key]; !ok {
		t.Fatal("shared original removed while another file uses it")
	}
	if err := service.DeleteFile(context.Background(), actor, second.File.ID, appsec.RequestMeta{}); err != nil {
		t.Fatal(err)
	}
	if _, ok := files.objects[key]; ok {
		t.Fatal("original kept after the last file was deleted")
	}
	locked := len(store.locked)
	if err := service.DeleteFile(context.Background(), actor, text.File.ID, appsec.RequestMeta{}); err != nil || len(store.locked) != locked {
		t.Fatalf("text delete err=%v locked=%v", err, store.locked)
	}
	if err := service.DeleteFile(context.Background(), actor, text.File.ID, appsec.RequestMeta{}); !errors.Is(err, appsec.ErrNotFound) {
		t.Fatalf("second delete error = %v", err)
	}
	if _, err := service.FileChunks(context.Background(), actor, text.File.ID); !errors.Is(err, appsec.ErrNotFound) {
		t.Fatalf("chunks of deleted file error = %v", err)
	}
	if _, err := service.FilePages(context.Background(), actor, text.File.ID); !errors.Is(err, appsec.ErrNotFound) {
		t.Fatalf("pages of deleted file error = %v", err)
	}
	if _, err := service.FilePages(context.Background(), actor, 0); !errors.Is(err, appsec.ErrInvalidArgument) {
		t.Fatalf("pages of invalid id error = %v", err)
	}
}
