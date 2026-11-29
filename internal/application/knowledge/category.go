package knowledge

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	appsec "github.com/zentrola/zentrola/internal/application/security"
	"github.com/zentrola/zentrola/internal/domain/admin"
	"github.com/zentrola/zentrola/internal/domain/operation"
)

// MaxCategoryDepth 是分类树的层级上限，与数据库约束一致。
const MaxCategoryDepth = 3

// Category 是分类树的一个节点；计数只统计直接下级与直接归属的文章、文件。
type Category struct {
	ID              int64     `json:"id,string"`
	KnowledgeBaseID int64     `json:"knowledgeBaseId,string"`
	ParentID        *int64    `json:"parentId,string"`
	Depth           int       `json:"depth"`
	Name            string    `json:"name"`
	SortOrder       int32     `json:"sortOrder"`
	ChildCount      int64     `json:"childCount"`
	ArticleCount    int64     `json:"articleCount"`
	FileCount       int64     `json:"fileCount"`
	CreatedAt       time.Time `json:"createdAt"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

// CategoryRecord 是写入用例需要的分类状态；Path 为含自身的物化路径，如 /101/205/。
type CategoryRecord struct {
	ID              int64
	KnowledgeBaseID int64
	ParentID        *int64
	Path            string
	Depth           int
	Name            string
	SortOrder       int32
}

type CategoryUsage struct {
	ChildCount   int64
	ArticleCount int64
	FileCount    int64
}

// CategoryInput 是新建或修改分类的完整字段；ParentID 为空表示一级分类。
type CategoryInput struct {
	Name      string
	ParentID  *int64
	SortOrder int32
}

func categoryPath(parentPath string, id int64) string {
	if parentPath == "" {
		parentPath = "/"
	}
	return parentPath + strconv.FormatInt(id, 10) + "/"
}

func sameID(a, b *int64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func validOptionalID(id *int64) bool { return id == nil || *id > 0 }

// categoryRef 读取同一知识库内的分类；不存在或属于其他知识库时返回 ErrCategoryNotFound。
func categoryRef(ctx context.Context, r interface {
	CategoryRef(context.Context, int64) (CategoryRecord, error)
}, knowledgeBaseID, id int64) (CategoryRecord, error) {
	ref, err := r.CategoryRef(ctx, id)
	if errors.Is(err, appsec.ErrNotFound) || (err == nil && ref.KnowledgeBaseID != knowledgeBaseID) {
		return CategoryRecord{}, ErrCategoryNotFound
	}
	return ref, err
}

func (s *Service) Categories(ctx context.Context, actor admin.Identity, knowledgeBaseID int64) ([]Category, error) {
	if knowledgeBaseID <= 0 {
		return nil, appsec.ErrInvalidArgument
	}
	var result []Category
	err := s.store.Read(ctx, actor, func(r Reader) error {
		exists, err := r.KnowledgeBaseExists(ctx, knowledgeBaseID)
		if err != nil {
			return err
		}
		if !exists {
			return appsec.ErrNotFound
		}
		result, err = r.Categories(ctx, knowledgeBaseID)
		return err
	})
	return result, err
}

func (s *Service) CreateCategory(ctx context.Context, actor admin.Identity, knowledgeBaseID int64, input CategoryInput, meta appsec.RequestMeta) (Category, error) {
	if knowledgeBaseID <= 0 || !validText(input.Name, 128) || !validOptionalID(input.ParentID) {
		return Category{}, appsec.ErrInvalidArgument
	}
	id, err := s.nextID(ctx)
	if err != nil {
		return Category{}, err
	}
	var result Category
	err = s.store.Write(ctx, actor, func(w Writer) error {
		if _, err := w.LockKnowledgeBase(ctx, knowledgeBaseID); err != nil {
			return err
		}
		record := CategoryRecord{ID: id, KnowledgeBaseID: knowledgeBaseID, ParentID: input.ParentID, Name: input.Name, SortOrder: input.SortOrder, Depth: 1}
		parentPath := ""
		if input.ParentID != nil {
			parent, err := categoryRef(ctx, w, knowledgeBaseID, *input.ParentID)
			if err != nil {
				return err
			}
			if parent.Depth >= MaxCategoryDepth {
				return ErrCategoryTooDeep
			}
			record.Depth, parentPath = parent.Depth+1, parent.Path
		}
		record.Path = categoryPath(parentPath, id)
		if err := w.CreateCategory(ctx, record, s.businessTime()); err != nil {
			return err
		}
		var err error
		if result, err = w.Category(ctx, id); err != nil {
			return err
		}
		return w.Audit(ctx, Audit{Event: operation.KnowledgeCategoryCreate, Target: TargetKnowledgeCategory, ID: id, Name: input.Name, After: auditCategory(record)}, meta)
	})
	return result, err
}

// UpdateCategory 重命名、调整排序或移动分类（改 ParentID）。移动时不能移到自身或子孙分类下，
// 移动后整棵子树不能超过 3 级；子孙分类的路径与层级同步更新。分类不参与向量化，无需重新处理。
func (s *Service) UpdateCategory(ctx context.Context, actor admin.Identity, id int64, input CategoryInput, meta appsec.RequestMeta) (Category, error) {
	if id <= 0 || !validText(input.Name, 128) || !validOptionalID(input.ParentID) {
		return Category{}, appsec.ErrInvalidArgument
	}
	var result Category
	err := s.store.Write(ctx, actor, func(w Writer) error {
		current, err := w.LockCategory(ctx, id)
		if err != nil {
			return err
		}
		next := current
		next.Name, next.SortOrder = input.Name, input.SortOrder
		if !sameID(current.ParentID, input.ParentID) {
			next.ParentID, next.Depth, next.Path = nil, 1, categoryPath("", id)
			if input.ParentID != nil {
				parent, err := categoryRef(ctx, w, current.KnowledgeBaseID, *input.ParentID)
				if err != nil {
					return err
				}
				if strings.HasPrefix(parent.Path, current.Path) {
					return ErrCategoryCycle
				}
				next.ParentID, next.Depth, next.Path = input.ParentID, parent.Depth+1, categoryPath(parent.Path, id)
			}
			deepest, err := w.CategorySubtreeDepth(ctx, current.KnowledgeBaseID, current.Path)
			if err != nil {
				return err
			}
			if next.Depth+deepest-current.Depth > MaxCategoryDepth {
				return ErrCategoryTooDeep
			}
		}
		if next == current {
			result, err = w.Category(ctx, id)
			return err
		}
		if err := w.UpdateCategory(ctx, current, next, s.businessTime()); err != nil {
			return err
		}
		if result, err = w.Category(ctx, id); err != nil {
			return err
		}
		return w.Audit(ctx, Audit{
			Event: operation.KnowledgeCategoryUpdate, Target: TargetKnowledgeCategory, ID: id, Name: next.Name,
			Before: auditCategory(current), After: auditCategory(next),
		}, meta)
	})
	return result, err
}

// DeleteCategory 逻辑删除分类；下面还有子分类、文章或文件时拒绝。
func (s *Service) DeleteCategory(ctx context.Context, actor admin.Identity, id int64, meta appsec.RequestMeta) error {
	if id <= 0 {
		return appsec.ErrInvalidArgument
	}
	return s.store.Write(ctx, actor, func(w Writer) error {
		current, err := w.LockCategory(ctx, id)
		if err != nil {
			return err
		}
		usage, err := w.CategoryUsage(ctx, id)
		if err != nil {
			return err
		}
		if usage.ChildCount > 0 || usage.ArticleCount > 0 || usage.FileCount > 0 {
			return ErrCategoryNotEmpty
		}
		if err := w.DeleteCategory(ctx, id, s.businessTime()); err != nil {
			return err
		}
		return w.Audit(ctx, Audit{
			Event: operation.KnowledgeCategoryDelete, Target: TargetKnowledgeCategory, ID: id, Name: current.Name,
			Before: auditCategory(current), After: map[string]bool{"deleted": true},
		}, meta)
	})
}

func auditCategory(r CategoryRecord) map[string]any {
	var parent any
	if r.ParentID != nil {
		parent = idString(*r.ParentID)
	}
	return map[string]any{
		"knowledgeBaseId": idString(r.KnowledgeBaseID), "parentId": parent, "depth": r.Depth,
		"name": r.Name, "sortOrder": r.SortOrder,
	}
}
