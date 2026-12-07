package knowledge

import (
	"context"
	"strconv"

	appsec "github.com/zentrola/zentrola/internal/application/security"
	"github.com/zentrola/zentrola/internal/domain/admin"
	"github.com/zentrola/zentrola/internal/domain/operation"
)

// FileState 是修改、重试、删除文件时需要的当前状态（加锁读取）。
type FileState struct {
	ID              int64
	KnowledgeBaseID int64
	CategoryID      *int64
	Status          string
	Title           string
	FileName        string
	SortOrder       int32
	FileType        string
}

// FileInput 是修改文件的完整字段；文件内容只读，CategoryID 为空表示未分类。
type FileInput struct {
	Title      string
	CategoryID *int64
	SortOrder  int32
}

// FileChunks 返回文件当前的全部切块，PDF 切块带页码，用于排查切块与向量化结果。
func (s *Service) FileChunks(ctx context.Context, actor admin.Identity, id int64) ([]ChunkView, error) {
	if id <= 0 {
		return nil, appsec.ErrInvalidArgument
	}
	var result []ChunkView
	err := s.store.Read(ctx, actor, func(r Reader) error {
		var err error
		if result, err = r.FileChunks(ctx, id); err != nil || len(result) > 0 {
			return err
		}
		// 没有切块时确认文件存在，区分“尚未处理”与“不存在”。
		_, err = r.File(ctx, id)
		return err
	})
	return result, err
}

// FilePages 返回 PDF 的逐页解析结果，用于排查哪些页面没能取得文字；md/txt 和解析版本 3 之前的 PDF 返回空列表。
func (s *Service) FilePages(ctx context.Context, actor admin.Identity, id int64) ([]FilePageView, error) {
	if id <= 0 {
		return nil, appsec.ErrInvalidArgument
	}
	var result []FilePageView
	err := s.store.Read(ctx, actor, func(r Reader) error {
		var err error
		if result, err = r.FilePages(ctx, id); err != nil || len(result) > 0 {
			return err
		}
		// 没有逐页记录时确认文件存在，区分“没有记录”与“不存在”。
		_, err = r.File(ctx, id)
		return err
	})
	return result, err
}

// UpdateFile 修改文件的标题、分类与排序；内容只读，修改后不重新处理。移动分类时同步更新切块的分类。
// 没有变化时不写入、不记操作日志。
func (s *Service) UpdateFile(ctx context.Context, actor admin.Identity, id int64, input FileInput, meta appsec.RequestMeta) (File, error) {
	if id <= 0 || !validText(input.Title, MaxArticleTitleBytes) || !validOptionalID(input.CategoryID) {
		return File{}, appsec.ErrInvalidArgument
	}
	var result File
	err := s.store.Write(ctx, actor, func(w Writer) error {
		current, err := w.LockFile(ctx, id)
		if err != nil {
			return err
		}
		next := current
		next.Title, next.SortOrder = input.Title, input.SortOrder
		if !sameID(current.CategoryID, input.CategoryID) {
			if input.CategoryID != nil {
				if _, err := categoryRef(ctx, w, current.KnowledgeBaseID, *input.CategoryID); err != nil {
					return err
				}
			}
			next.CategoryID = input.CategoryID
		}
		if next == current {
			result, err = w.File(ctx, id)
			return err
		}
		if err := w.UpdateFile(ctx, current, next, s.businessTime()); err != nil {
			return err
		}
		if result, err = w.File(ctx, id); err != nil {
			return err
		}
		return w.Audit(ctx, Audit{
			Event: operation.KnowledgeFileUpdate, Target: TargetKnowledgeFile, ID: id, Name: next.Title,
			Before: auditFileState(current), After: auditFileState(next),
		}, meta)
	})
	return result, err
}

// RetryFile 让处理失败的文件重新排队，尝试次数清零；PDF 还没有正文时由后台任务重新解析。
func (s *Service) RetryFile(ctx context.Context, actor admin.Identity, id int64, meta appsec.RequestMeta) (File, error) {
	if id <= 0 {
		return File{}, appsec.ErrInvalidArgument
	}
	var result File
	err := s.store.Write(ctx, actor, func(w Writer) error {
		current, err := w.LockFile(ctx, id)
		if err != nil {
			return err
		}
		if current.Status != ItemFailed {
			return ErrNotRetryable
		}
		if err := w.RetryFile(ctx, id, s.businessTime()); err != nil {
			return err
		}
		if result, err = w.File(ctx, id); err != nil {
			return err
		}
		return w.Audit(ctx, Audit{
			Event: operation.KnowledgeFileRetry, Target: TargetKnowledgeFile, ID: id, Name: current.Title,
			Before: map[string]string{"status": current.Status}, After: map[string]string{"status": ItemPending},
		}, meta)
	})
	return result, err
}

// ReparseFile 重新解析处理完成或失败的 PDF：清空正文后重新排队，由后台任务按知识库当前的视觉模型重新解析。
// onlyFailedPages 为 true 时复用已转写成功的页面，只重做失败的页面；旧切块保留到新结果写回时整体替换。
func (s *Service) ReparseFile(ctx context.Context, actor admin.Identity, id int64, onlyFailedPages bool, meta appsec.RequestMeta) (File, error) {
	if id <= 0 {
		return File{}, appsec.ErrInvalidArgument
	}
	var result File
	err := s.store.Write(ctx, actor, func(w Writer) error {
		current, err := w.LockFile(ctx, id)
		if err != nil {
			return err
		}
		if current.FileType != FileTypePDF || current.Status != ItemReady && current.Status != ItemFailed {
			return ErrNotReparsable
		}
		if err := w.ReparseFile(ctx, id, onlyFailedPages, s.businessTime()); err != nil {
			return err
		}
		if result, err = w.File(ctx, id); err != nil {
			return err
		}
		return w.Audit(ctx, Audit{
			Event: operation.KnowledgeFileReparse, Target: TargetKnowledgeFile, ID: id, Name: current.Title,
			Before: map[string]string{"status": current.Status},
			After:  map[string]string{"status": ItemPending, "onlyFailedPages": strconv.FormatBool(onlyFailedPages)},
		}, meta)
	})
	return result, err
}

// DeleteFile 物理删除文件记录，切块随之删除；事务提交后，原件不再被任何记录引用时才清理。
// 原件清理失败只记录日志，不影响结果。
func (s *Service) DeleteFile(ctx context.Context, actor admin.Identity, id int64, meta appsec.RequestMeta) error {
	if id <= 0 {
		return appsec.ErrInvalidArgument
	}
	var storageKey *string
	err := s.store.Write(ctx, actor, func(w Writer) error {
		current, err := w.LockFile(ctx, id)
		if err != nil {
			return err
		}
		if storageKey, err = w.DeleteFile(ctx, id); err != nil {
			return err
		}
		return w.Audit(ctx, Audit{
			Event: operation.KnowledgeFileDelete, Target: TargetKnowledgeFile, ID: id, Name: current.Title,
			Before: auditFileState(current), After: map[string]bool{"deleted": true},
		}, meta)
	})
	if err != nil {
		return err
	}
	if storageKey != nil {
		s.removeFiles(ctx, []string{*storageKey})
	}
	return nil
}

func auditFileState(r FileState) map[string]any {
	var category any
	if r.CategoryID != nil {
		category = idString(*r.CategoryID)
	}
	return map[string]any{
		"knowledgeBaseId": idString(r.KnowledgeBaseID), "categoryId": category, "title": r.Title,
		"fileName": r.FileName, "sortOrder": r.SortOrder,
	}
}
