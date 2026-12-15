package postgres

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	kb "github.com/zentrola/zentrola/internal/application/knowledge"
	appsec "github.com/zentrola/zentrola/internal/application/security"
	"github.com/zentrola/zentrola/internal/infrastructure/postgres/dbgen"
)

// 本文件实现知识库分类与文章的读写。写入时的加锁顺序固定为“知识库 → 分类 / 文章”，
// 后台处理任务也须遵守，避免死锁。

func optionalTime(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	value := t.Time.UTC()
	return &value
}

func optionalInt(v *int32) *int {
	if v == nil {
		return nil
	}
	value := int(*v)
	return &value
}

func (s *knowledgeSession) KnowledgeBaseExists(ctx context.Context, id int64) (bool, error) {
	return s.q.KnowledgeBaseExists(ctx, id)
}

func (s *knowledgeSession) Categories(ctx context.Context, knowledgeBaseID int64) ([]kb.Category, error) {
	rows, err := s.q.KnowledgeCategories(ctx, knowledgeBaseID)
	if err != nil {
		return nil, err
	}
	result := make([]kb.Category, 0, len(rows))
	for _, r := range rows {
		result = append(result, kb.Category{
			ID: r.ID, KnowledgeBaseID: r.KnowledgeBaseID, ParentID: r.ParentID, Depth: int(r.Depth), Name: r.Name,
			SortOrder: r.SortOrder, ChildCount: r.ChildCount, ArticleCount: r.ArticleCount, FileCount: r.FileCount,
			CreatedAt: r.CreatedAt.Time.UTC(), UpdatedAt: r.UpdatedAt.Time.UTC(),
		})
	}
	return result, nil
}

func (s *knowledgeSession) Category(ctx context.Context, id int64) (kb.Category, error) {
	r, err := s.q.KnowledgeCategory(ctx, id)
	if err != nil {
		return kb.Category{}, err
	}
	return kb.Category{
		ID: r.ID, KnowledgeBaseID: r.KnowledgeBaseID, ParentID: r.ParentID, Depth: int(r.Depth), Name: r.Name,
		SortOrder: r.SortOrder, ChildCount: r.ChildCount, ArticleCount: r.ArticleCount, FileCount: r.FileCount,
		CreatedAt: r.CreatedAt.Time.UTC(), UpdatedAt: r.UpdatedAt.Time.UTC(),
	}, nil
}

func categoryRecord(id, knowledgeBaseID int64, parentID *int64, path string, depth int16, name string, sortOrder int32) kb.CategoryRecord {
	return kb.CategoryRecord{ID: id, KnowledgeBaseID: knowledgeBaseID, ParentID: parentID, Path: path, Depth: int(depth), Name: name, SortOrder: sortOrder}
}

// CategoryRef 在分类不存在时直接返回 appsec.ErrNotFound，供用例在回调内区分“引用的分类不存在”。
func (s *knowledgeSession) CategoryRef(ctx context.Context, id int64) (kb.CategoryRecord, error) {
	r, err := s.q.KnowledgeCategoryRef(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return kb.CategoryRecord{}, appsec.ErrNotFound
	}
	if err != nil {
		return kb.CategoryRecord{}, err
	}
	return categoryRecord(r.ID, r.KnowledgeBaseID, r.ParentID, r.Path, r.Depth, r.Name, r.SortOrder), nil
}

func (s *knowledgeSession) LockCategory(ctx context.Context, id int64) (kb.CategoryRecord, error) {
	ref, err := s.q.KnowledgeCategoryRef(ctx, id)
	if err != nil {
		return kb.CategoryRecord{}, err
	}
	if _, err := s.q.LockKnowledgeBase(ctx, ref.KnowledgeBaseID); err != nil {
		return kb.CategoryRecord{}, err
	}
	r, err := s.q.LockKnowledgeCategory(ctx, id)
	if err != nil {
		return kb.CategoryRecord{}, err
	}
	return categoryRecord(r.ID, r.KnowledgeBaseID, r.ParentID, r.Path, r.Depth, r.Name, r.SortOrder), nil
}

func (s *knowledgeSession) CategorySubtreeDepth(ctx context.Context, knowledgeBaseID int64, path string) (int, error) {
	depth, err := s.q.KnowledgeCategorySubtreeDepth(ctx, dbgen.KnowledgeCategorySubtreeDepthParams{KnowledgeBaseID: knowledgeBaseID, PathPrefix: path})
	return int(depth), err
}

func (s *knowledgeSession) CategoryUsage(ctx context.Context, id int64) (kb.CategoryUsage, error) {
	r, err := s.q.KnowledgeCategoryUsage(ctx, &id)
	if err != nil {
		return kb.CategoryUsage{}, err
	}
	return kb.CategoryUsage{ChildCount: r.ChildCount, ArticleCount: r.ArticleCount, FileCount: r.FileCount}, nil
}

func (s *knowledgeSession) CreateCategory(ctx context.Context, r kb.CategoryRecord, at time.Time) error {
	return s.q.CreateKnowledgeCategory(ctx, dbgen.CreateKnowledgeCategoryParams{
		ID: r.ID, KnowledgeBaseID: r.KnowledgeBaseID, ParentID: r.ParentID, Path: r.Path, Depth: int16(r.Depth),
		Name: r.Name, SortOrder: r.SortOrder, CreatedBy: actorRef(s.actor.ID), CreatedAt: pgTime(at),
	})
}

func (s *knowledgeSession) UpdateCategory(ctx context.Context, before, after kb.CategoryRecord, at time.Time) error {
	actor, updatedAt := actorRef(s.actor.ID), pgTime(at)
	if err := s.q.UpdateKnowledgeCategory(ctx, dbgen.UpdateKnowledgeCategoryParams{
		ID: after.ID, ParentID: after.ParentID, Path: after.Path, Depth: int16(after.Depth), Name: after.Name,
		SortOrder: after.SortOrder, UpdatedBy: actor, UpdatedAt: updatedAt,
	}); err != nil {
		return err
	}
	if before.Path == after.Path {
		return nil
	}
	return s.q.MoveKnowledgeCategoryDescendants(ctx, dbgen.MoveKnowledgeCategoryDescendantsParams{
		NewPrefix: after.Path, OldPrefix: before.Path, DepthDelta: int16(after.Depth - before.Depth),
		UpdatedBy: actor, UpdatedAt: updatedAt, KnowledgeBaseID: after.KnowledgeBaseID, ID: after.ID,
	})
}

func (s *knowledgeSession) DeleteCategory(ctx context.Context, id int64, at time.Time) error {
	return s.q.SoftDeleteKnowledgeCategory(ctx, dbgen.SoftDeleteKnowledgeCategoryParams{ID: id, UpdatedBy: actorRef(s.actor.ID), UpdatedAt: pgTime(at)})
}

func (s *knowledgeSession) Articles(ctx context.Context, query kb.ArticleQuery, page kb.Page) ([]kb.Article, error) {
	rows, err := s.q.KnowledgeArticles(ctx, dbgen.KnowledgeArticlesParams{
		KnowledgeBaseID: query.KnowledgeBaseID, Status: query.Status, TitlePattern: likeContainsPattern(query.Keyword),
		CategoryPath: query.CategoryPath, AfterID: page.After, PageLimit: page.Limit,
	})
	if err != nil {
		return nil, err
	}
	result := make([]kb.Article, 0, len(rows))
	for _, r := range rows {
		result = append(result, kb.Article{
			ID: r.ID, KnowledgeBaseID: r.KnowledgeBaseID, CategoryID: r.CategoryID, Status: r.Status, Title: r.Title,
			ByteSize: int(r.ByteSize), SortOrder: r.SortOrder, ChunkCount: int(r.ChunkCount), TokenCount: int(r.TokenCount),
			AttemptCount: int(r.AttemptCount), LastError: r.LastError, ProcessedAt: optionalTime(r.ProcessedAt),
			CreatedAt: r.CreatedAt.Time.UTC(), UpdatedAt: r.UpdatedAt.Time.UTC(),
		})
	}
	return result, nil
}

func (s *knowledgeSession) CountArticles(ctx context.Context, query kb.ArticleQuery) (int64, error) {
	return s.q.CountKnowledgeArticles(ctx, dbgen.CountKnowledgeArticlesParams{
		KnowledgeBaseID: query.KnowledgeBaseID, Status: query.Status, TitlePattern: likeContainsPattern(query.Keyword),
		CategoryPath: query.CategoryPath,
	})
}

func (s *knowledgeSession) Article(ctx context.Context, id int64) (kb.ArticleDetail, error) {
	r, err := s.q.KnowledgeArticle(ctx, id)
	if err != nil {
		return kb.ArticleDetail{}, err
	}
	return kb.ArticleDetail{
		Article: kb.Article{
			ID: r.ID, KnowledgeBaseID: r.KnowledgeBaseID, CategoryID: r.CategoryID, Status: r.Status, Title: r.Title,
			ByteSize: int(r.ByteSize), SortOrder: r.SortOrder, ChunkCount: int(r.ChunkCount), TokenCount: int(r.TokenCount),
			AttemptCount: int(r.AttemptCount), LastError: r.LastError, ProcessedAt: optionalTime(r.ProcessedAt),
			CreatedAt: r.CreatedAt.Time.UTC(), UpdatedAt: r.UpdatedAt.Time.UTC(),
		},
		Content: r.Content, ContentHash: r.ContentHash,
	}, nil
}

func (s *knowledgeSession) ArticleChunks(ctx context.Context, id int64) ([]kb.ChunkView, error) {
	rows, err := s.q.KnowledgeArticleChunks(ctx, &id)
	if err != nil {
		return nil, err
	}
	result := make([]kb.ChunkView, 0, len(rows))
	for _, r := range rows {
		result = append(result, kb.ChunkView{
			ID: r.ID, Seq: int(r.Seq), HeadingPath: r.HeadingPath, Content: r.Content, TokenCount: int(r.TokenCount),
			Embedded: r.Embedded, EmbeddingVersion: optionalInt(r.EmbeddingVersion),
			CreatedAt: r.CreatedAt.Time.UTC(), UpdatedAt: r.UpdatedAt.Time.UTC(),
		})
	}
	return result, nil
}

func (s *knowledgeSession) LockArticle(ctx context.Context, id int64) (kb.ArticleRecord, error) {
	knowledgeBaseID, err := s.q.KnowledgeArticleBaseID(ctx, id)
	if err != nil {
		return kb.ArticleRecord{}, err
	}
	if _, err := s.q.LockKnowledgeBase(ctx, knowledgeBaseID); err != nil {
		return kb.ArticleRecord{}, err
	}
	r, err := s.q.LockKnowledgeArticle(ctx, id)
	if err != nil {
		return kb.ArticleRecord{}, err
	}
	return kb.ArticleRecord{
		ID: r.ID, KnowledgeBaseID: r.KnowledgeBaseID, CategoryID: r.CategoryID, Status: r.Status, Title: r.Title,
		ContentHash: r.ContentHash, ByteSize: int(r.ByteSize), SortOrder: r.SortOrder,
	}, nil
}

func (s *knowledgeSession) CreateArticle(ctx context.Context, r kb.ArticleRecord, content string, at time.Time) error {
	return s.q.CreateKnowledgeArticle(ctx, dbgen.CreateKnowledgeArticleParams{
		ID: r.ID, KnowledgeBaseID: r.KnowledgeBaseID, CategoryID: r.CategoryID, Title: r.Title, Content: content,
		ContentHash: r.ContentHash, ByteSize: int32(r.ByteSize), SortOrder: r.SortOrder,
		CreatedAt: pgTime(at), CreatedBy: actorRef(s.actor.ID),
	})
}

func (s *knowledgeSession) UpdateArticle(ctx context.Context, before, after kb.ArticleRecord, content *string, at time.Time) error {
	actor, updatedAt := actorRef(s.actor.ID), pgTime(at)
	var err error
	if content != nil {
		err = s.q.UpdateKnowledgeArticleContent(ctx, dbgen.UpdateKnowledgeArticleContentParams{
			ID: after.ID, Title: after.Title, CategoryID: after.CategoryID, SortOrder: after.SortOrder, Content: *content,
			ContentHash: after.ContentHash, ByteSize: int32(after.ByteSize), UpdatedBy: actor, UpdatedAt: updatedAt,
		})
	} else {
		err = s.q.UpdateKnowledgeArticleInfo(ctx, dbgen.UpdateKnowledgeArticleInfoParams{
			ID: after.ID, Title: after.Title, CategoryID: after.CategoryID, SortOrder: after.SortOrder, UpdatedBy: actor, UpdatedAt: updatedAt,
		})
	}
	if err != nil {
		return err
	}
	if sameCategory(before.CategoryID, after.CategoryID) {
		return nil
	}
	return s.q.MoveKnowledgeArticleChunks(ctx, dbgen.MoveKnowledgeArticleChunksParams{
		KnowledgeArticleID: &after.ID, CategoryID: after.CategoryID, UpdatedAt: updatedAt,
	})
}

func sameCategory(a, b *int64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func (s *knowledgeSession) RetryArticle(ctx context.Context, id int64, at time.Time) error {
	return s.q.RetryKnowledgeArticle(ctx, dbgen.RetryKnowledgeArticleParams{ID: id, UpdatedBy: actorRef(s.actor.ID), UpdatedAt: pgTime(at)})
}

func (s *knowledgeSession) DeleteArticle(ctx context.Context, id int64) error {
	return s.q.DeleteKnowledgeArticle(ctx, id)
}

func optionalInt32(v *int) *int32 {
	if v == nil {
		return nil
	}
	value := int32(*v)
	return &value
}

func (s *knowledgeSession) File(ctx context.Context, id int64) (kb.File, error) {
	r, err := s.q.KnowledgeFile(ctx, id)
	if err != nil {
		return kb.File{}, err
	}
	return fileView(r), nil
}

func fileView(r dbgen.KnowledgeFileRow) kb.File {
	return kb.File{
		ID: r.ID, KnowledgeBaseID: r.KnowledgeBaseID, CategoryID: r.CategoryID, Status: r.Status, Title: r.Title,
		FileName: r.FileName, FileType: r.FileType, FileSize: r.FileSize, FileHash: r.FileHash,
		PageCount: optionalInt(r.PageCount), ContentSize: optionalInt(r.ContentSize), SortOrder: r.SortOrder,
		ChunkCount: int(r.ChunkCount), TokenCount: int(r.TokenCount), AttemptCount: int(r.AttemptCount), LastError: r.LastError,
		ParsedAt: optionalTime(r.ParsedAt), ProcessedAt: optionalTime(r.ProcessedAt),
		CreatedAt: r.CreatedAt.Time.UTC(), UpdatedAt: r.UpdatedAt.Time.UTC(),
	}
}

func (s *knowledgeSession) FileDetail(ctx context.Context, id int64) (kb.FileDetail, error) {
	r, err := s.q.KnowledgeFileDetail(ctx, id)
	if err != nil {
		return kb.FileDetail{}, err
	}
	view := fileView(dbgen.KnowledgeFileRow{
		ID: r.ID, KnowledgeBaseID: r.KnowledgeBaseID, CategoryID: r.CategoryID, Status: r.Status, Title: r.Title,
		FileName: r.FileName, FileType: r.FileType, FileSize: r.FileSize, FileHash: r.FileHash, PageCount: r.PageCount,
		ContentSize: r.ContentSize, SortOrder: r.SortOrder, ChunkCount: r.ChunkCount, TokenCount: r.TokenCount,
		AttemptCount: r.AttemptCount, LastError: r.LastError, ParsedAt: r.ParsedAt, ProcessedAt: r.ProcessedAt,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	})
	return kb.FileDetail{File: view, Content: r.Content, ContentHash: r.ContentHash, FailedPageCount: int(r.FailedPageCount)}, nil
}

func (s *knowledgeSession) FilePages(ctx context.Context, id int64) ([]kb.FilePageView, error) {
	rows, err := s.q.KnowledgeFilePages(ctx, id)
	if err != nil {
		return nil, err
	}
	result := make([]kb.FilePageView, 0, len(rows))
	for _, r := range rows {
		result = append(result, kb.FilePageView{
			PageNo: int(r.PageNo), Source: r.Source, Status: r.Status, TextChars: int(r.TextChars),
			GarbledRatio: roundRatio(r.GarbledRatio), ImageCoverage: roundRatio(r.ImageCoverage), InvisibleText: r.InvisibleText,
			ContentChars: int(r.ContentChars), LastError: r.LastError, ParserVersion: int(r.ParserVersion),
			ModelID: r.ModelID, ModelCode: r.ModelCode, ModelName: r.ModelName,
			InputTokens: widenTokens(r.InputTokens), OutputTokens: widenTokens(r.OutputTokens),
		})
	}
	return result, nil
}

// roundRatio 把 REAL 读出的比例保留 4 位小数，避免 float32 转 float64 后出现 0.10000000149 这样的尾数。
func roundRatio(value float32) float64 {
	return math.Round(float64(value)*10000) / 10000
}

func (s *knowledgeSession) Files(ctx context.Context, query kb.FileQuery, page kb.Page) ([]kb.File, error) {
	rows, err := s.q.KnowledgeFiles(ctx, dbgen.KnowledgeFilesParams{
		KnowledgeBaseID: query.KnowledgeBaseID, Status: query.Status, FileType: query.FileType,
		NamePattern: likeContainsPattern(query.Keyword), CategoryPath: query.CategoryPath, AfterID: page.After, PageLimit: page.Limit,
	})
	if err != nil {
		return nil, err
	}
	result := make([]kb.File, 0, len(rows))
	for _, r := range rows {
		result = append(result, fileView(dbgen.KnowledgeFileRow(r)))
	}
	return result, nil
}

func (s *knowledgeSession) CountFiles(ctx context.Context, query kb.FileQuery) (int64, error) {
	return s.q.CountKnowledgeFiles(ctx, dbgen.CountKnowledgeFilesParams{
		KnowledgeBaseID: query.KnowledgeBaseID, Status: query.Status, FileType: query.FileType,
		NamePattern: likeContainsPattern(query.Keyword), CategoryPath: query.CategoryPath,
	})
}

func (s *knowledgeSession) DuplicateFiles(ctx context.Context, knowledgeBaseID int64, fileHash string, limit int) ([]kb.DuplicateFile, error) {
	rows, err := s.q.KnowledgeDuplicateFiles(ctx, dbgen.KnowledgeDuplicateFilesParams{
		KnowledgeBaseID: knowledgeBaseID, FileHash: fileHash, RowLimit: int32(limit),
	})
	if err != nil {
		return nil, err
	}
	result := make([]kb.DuplicateFile, 0, len(rows))
	for _, r := range rows {
		result = append(result, kb.DuplicateFile{ID: r.ID, Title: r.Title, FileName: r.FileName, CreatedAt: r.CreatedAt.Time.UTC()})
	}
	return result, nil
}

// CreateFile 写入新文件记录；md/txt 的正文生成时间即上传时间，PDF 待后台任务解析后再写入。
func (s *knowledgeSession) CreateFile(ctx context.Context, r kb.FileRecord, at time.Time) error {
	var parsedAt pgtype.Timestamptz
	if r.Content != nil {
		parsedAt = pgTime(at)
	}
	return s.q.CreateKnowledgeFile(ctx, dbgen.CreateKnowledgeFileParams{
		ID: r.ID, KnowledgeBaseID: r.KnowledgeBaseID, CategoryID: r.CategoryID, Title: r.Title, FileName: r.FileName,
		FileType: r.FileType, FileSize: r.FileSize, FileHash: r.FileHash, StorageDriver: r.StorageDriver, StorageKey: r.StorageKey,
		Content: r.Content, ContentHash: r.ContentHash, ContentSize: optionalInt32(r.ContentSize),
		ParserVersion: optionalInt32(r.ParserVersion), ParsedAt: parsedAt, CreatedAt: pgTime(at), CreatedBy: actorRef(s.actor.ID),
	})
}

func (s *knowledgeSession) FileSource(ctx context.Context, id int64) (kb.FileSource, error) {
	r, err := s.q.KnowledgeFileSource(ctx, id)
	if err != nil {
		return kb.FileSource{}, err
	}
	return kb.FileSource{
		ID: r.ID, FileName: r.FileName, FileType: r.FileType, FileHash: r.FileHash, StorageDriver: r.StorageDriver,
		StorageKey: r.StorageKey, Content: r.Content, ContentHash: r.ContentHash, CreatedAt: r.CreatedAt.Time.UTC(),
	}, nil
}

func (s *knowledgeSession) FileChunks(ctx context.Context, id int64) ([]kb.ChunkView, error) {
	rows, err := s.q.KnowledgeFileChunks(ctx, &id)
	if err != nil {
		return nil, err
	}
	result := make([]kb.ChunkView, 0, len(rows))
	for _, r := range rows {
		result = append(result, kb.ChunkView{
			ID: r.ID, Seq: int(r.Seq), HeadingPath: r.HeadingPath, PageStart: optionalInt(r.PageStart), PageEnd: optionalInt(r.PageEnd),
			Content: r.Content, TokenCount: int(r.TokenCount), Embedded: r.Embedded, EmbeddingVersion: optionalInt(r.EmbeddingVersion),
			CreatedAt: r.CreatedAt.Time.UTC(), UpdatedAt: r.UpdatedAt.Time.UTC(),
		})
	}
	return result, nil
}

// LockFile 先锁所属知识库再锁文件，与其他写入保持相同的加锁顺序。
func (s *knowledgeSession) LockFile(ctx context.Context, id int64) (kb.FileState, error) {
	knowledgeBaseID, err := s.q.KnowledgeFileBaseID(ctx, id)
	if err != nil {
		return kb.FileState{}, err
	}
	if _, err := s.q.LockKnowledgeBase(ctx, knowledgeBaseID); err != nil {
		return kb.FileState{}, err
	}
	r, err := s.q.LockKnowledgeFile(ctx, id)
	if err != nil {
		return kb.FileState{}, err
	}
	return kb.FileState{
		ID: r.ID, KnowledgeBaseID: r.KnowledgeBaseID, CategoryID: r.CategoryID, Status: r.Status, Title: r.Title,
		FileName: r.FileName, SortOrder: r.SortOrder, FileType: r.FileType,
	}, nil
}

func (s *knowledgeSession) UpdateFile(ctx context.Context, before, after kb.FileState, at time.Time) error {
	updatedAt := pgTime(at)
	if err := s.q.UpdateKnowledgeFileInfo(ctx, dbgen.UpdateKnowledgeFileInfoParams{
		ID: after.ID, Title: after.Title, CategoryID: after.CategoryID, SortOrder: after.SortOrder,
		UpdatedBy: actorRef(s.actor.ID), UpdatedAt: updatedAt,
	}); err != nil {
		return err
	}
	if sameCategory(before.CategoryID, after.CategoryID) {
		return nil
	}
	return s.q.MoveKnowledgeFileChunks(ctx, dbgen.MoveKnowledgeFileChunksParams{
		KnowledgeFileID: &after.ID, CategoryID: after.CategoryID, UpdatedAt: updatedAt,
	})
}

func (s *knowledgeSession) RetryFile(ctx context.Context, id int64, at time.Time) error {
	return s.q.RetryKnowledgeFile(ctx, dbgen.RetryKnowledgeFileParams{ID: id, UpdatedBy: actorRef(s.actor.ID), UpdatedAt: pgTime(at)})
}

// ReparseFile 清空 PDF 的正文并重新排队；onlyFailedPages 为 false 时删除逐页结果，全部页面重新转写，
// 为 true 时保留已转写成功的页面，由后台任务复用。
func (s *knowledgeSession) ReparseFile(ctx context.Context, id int64, onlyFailedPages bool, at time.Time) error {
	rows, err := s.q.ReparseKnowledgeFile(ctx, dbgen.ReparseKnowledgeFileParams{
		ID: id, UpdatedBy: actorRef(s.actor.ID), UpdatedAt: pgTime(at),
	})
	if err != nil || rows == 0 || onlyFailedPages {
		return err
	}
	return s.q.DeleteKnowledgeFilePages(ctx, id)
}

func (s *knowledgeSession) DeleteFile(ctx context.Context, id int64) (*string, error) {
	return s.q.DeleteKnowledgeFile(ctx, id)
}

func (s *knowledgeSession) CategorySubtreeIDs(ctx context.Context, knowledgeBaseID int64, path string) ([]int64, error) {
	return s.q.KnowledgeCategorySubtreeIDs(ctx, dbgen.KnowledgeCategorySubtreeIDsParams{KnowledgeBaseID: knowledgeBaseID, PathPrefix: path})
}
