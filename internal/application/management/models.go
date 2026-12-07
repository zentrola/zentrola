package management

import (
	"context"
	"slices"
	"strings"
	"time"

	appsec "github.com/zentrola/zentrola/internal/application/security"
	"github.com/zentrola/zentrola/internal/domain/admin"
	"github.com/zentrola/zentrola/internal/domain/catalog"
	"github.com/zentrola/zentrola/internal/domain/operation"
	"github.com/zentrola/zentrola/internal/domain/shared"
)

// ModelService 聚合逻辑模型用例，作为 Service 的嵌入式子服务保留现有调用 API。
// 它只持有模型写入需要的依赖，为继续拆分 management facade 建立稳定边界。
type ModelService struct {
	store ModelStore
	ids   shared.IDGenerator
	now   func() time.Time
}

type ModelLookup interface {
	Model(context.Context, int64) (Model, error)
	ModelProviderMappings(context.Context, int64) ([]ModelProviderMapping, error)
}

type ProviderLookup interface {
	Provider(context.Context, int64) (Provider, error)
}

type ModelSession interface {
	ModelLookup
	ProviderLookup
	KnowledgeModelReader
	CreateModel(context.Context, Model) error
	UpdateModel(context.Context, Model) error
	UpdateModelMappingPriority(context.Context, int64, int32, time.Time) error
	DeleteModel(context.Context, int64, time.Time) error
	SetModelStatus(context.Context, int64, string) error
	Audit(context.Context, Audit, appsec.RequestMeta) error
}

type ModelStore interface {
	ReadModel(context.Context, admin.Identity, func(ModelLookup) error) error
	WriteModel(context.Context, admin.Identity, func(ModelSession) error) error
}

// modelStoreAdapter 将共享事务会话收窄为模型用例实际需要的端口。
// PostgreSQL 适配器无需为每个子服务复制事务管理代码。
type modelStoreAdapter struct{ Store }

func (s modelStoreAdapter) ReadModel(ctx context.Context, actor admin.Identity, fn func(ModelLookup) error) error {
	if dependencyMissing(s.Store) {
		return appsec.ErrUnavailable
	}
	return s.Read(ctx, actor, func(reader Reader) error { return fn(reader) })
}

func (s modelStoreAdapter) WriteModel(ctx context.Context, actor admin.Identity, fn func(ModelSession) error) error {
	if dependencyMissing(s.Store) {
		return appsec.ErrUnavailable
	}
	return s.Write(ctx, actor, func(writer Writer) error { return fn(writer) })
}

func (s *ModelService) next(ctx context.Context) (int64, error) {
	return nextID(ctx, s.ids)
}

func (input *ModelInput) Normalize() {
	input.Code = strings.TrimSpace(input.Code)
	input.Name = strings.TrimSpace(input.Name)
	input.Remark = strings.TrimSpace(input.Remark)
	input.Type = strings.TrimSpace(input.Type)
	if input.Type == "" {
		input.Type = catalog.ModelTypeChat
	}
	for index := range input.InputModalities {
		input.InputModalities[index] = strings.TrimSpace(input.InputModalities[index])
	}
	if len(input.InputModalities) == 0 {
		input.InputModalities = []string{"TEXT"}
	}
}

func (input ModelInput) spec() catalog.ModelSpec {
	return catalog.ModelSpec{
		Type: input.Type, EmbeddingDimensions: input.EmbeddingDimensions,
		SupportsCustomDimensions: input.SupportsCustomDimensions, MaxInputTokens: input.MaxInputTokens,
	}
}

func (input ModelInput) Valid() bool { return validModelFields(input) && input.spec().Valid() }

func validModelFields(input ModelInput) bool {
	return validText(input.Code, 128) && validText(input.Name, 128) &&
		(input.PublisherProviderID == nil || *input.PublisherProviderID > 0) &&
		validRemark(input.Remark) && catalog.ValidModalities(input.InputModalities)
}

func (m Model) spec() catalog.ModelSpec {
	return catalog.ModelSpec{
		Type: m.Type, EmbeddingDimensions: m.EmbeddingDimensions,
		SupportsCustomDimensions: m.SupportsCustomDimensions, MaxInputTokens: m.MaxInputTokens,
	}
}

func applyModelInput(m Model, input ModelInput) Model {
	m.Code, m.Name, m.Remark = input.Code, input.Name, input.Remark
	m.Type, m.InputModalities = input.Type, slices.Clone(input.InputModalities)
	m.EmbeddingDimensions = cloneInt32(input.EmbeddingDimensions)
	m.SupportsCustomDimensions = input.SupportsCustomDimensions
	m.MaxInputTokens = cloneInt32(input.MaxInputTokens)
	m.PublisherProviderID, m.PublisherProviderName = nil, nil
	if input.PublisherProviderID != nil {
		publisherID := *input.PublisherProviderID
		m.PublisherProviderID = &publisherID
	}
	return m
}

type modelMappingLister interface {
	ModelProviderMappings(context.Context, int64) ([]ModelProviderMapping, error)
}

// embeddingMappedElsewhere 判断向量模型是否已由 providerID 以外的服务商提供。
// 管理写入在同一把事务锁下串行执行，这里的先查后写不会与并发写入交错。
func embeddingMappedElsewhere(ctx context.Context, r modelMappingLister, model Model, providerID int64) (bool, error) {
	if model.Type != catalog.ModelTypeEmbedding {
		return false, nil
	}
	mappings, err := r.ModelProviderMappings(ctx, model.ID)
	if err != nil {
		return false, err
	}
	for _, mapping := range mappings {
		if mapping.ProviderID != providerID {
			return true, nil
		}
	}
	return false, nil
}

// ensureEmbeddingModelUnused 在向量模型被未删除的知识库引用时返回 ErrEmbeddingModelInUse。
// 其他类型的模型不会被知识库引用，直接放行，不查询知识库。
// 知识库写入与管理写入共用同一把事务锁，这里的先查后写不会与并发建库或切换模型交错。
func ensureEmbeddingModelUnused(ctx context.Context, r KnowledgeModelReader, model Model) error {
	if model.Type != catalog.ModelTypeEmbedding {
		return nil
	}
	count, err := r.KnowledgeBasesUsingModel(ctx, model.ID)
	if err != nil {
		return err
	}
	if count > 0 {
		return ErrEmbeddingModelInUse
	}
	return nil
}

func ensureRerankModelUnused(ctx context.Context, r KnowledgeModelReader, model Model) error {
	if model.Type != catalog.ModelTypeRerank {
		return nil
	}
	count, err := r.KnowledgeBasesUsingModel(ctx, model.ID)
	if err != nil {
		return err
	}
	if count > 0 {
		return ErrRerankModelInUse
	}
	return nil
}

// ensureVisionModelUnused 在知识库把对话模型用作视觉模型时阻止删除、停用、改编码或类型、去掉图片输入。
// 与向量、重排序模型共用 KnowledgeBasesUsingModel 计数：对话模型只可能被用作视觉模型。
func ensureVisionModelUnused(ctx context.Context, r KnowledgeModelReader, model Model) error {
	if model.Type != catalog.ModelTypeChat {
		return nil
	}
	count, err := r.KnowledgeBasesUsingModel(ctx, model.ID)
	if err != nil {
		return err
	}
	if count > 0 {
		return ErrVisionModelInUse
	}
	return nil
}

func acceptsImage(model Model) bool {
	for _, modality := range model.InputModalities {
		if modality == "IMAGE" {
			return true
		}
	}
	return false
}

// embeddingIdentityChanged 判断修改是否会改变向量模型生成的向量：编码（映射未填上游编码时即上游编码）、
// 类型和向量规格。名称、说明、发布方和输入类型不影响向量。
func embeddingIdentityChanged(before, after Model) bool {
	return before.Code != after.Code || before.Type != after.Type ||
		!equalInt32(before.EmbeddingDimensions, after.EmbeddingDimensions) ||
		before.SupportsCustomDimensions != after.SupportsCustomDimensions ||
		!equalInt32(before.MaxInputTokens, after.MaxInputTokens)
}

func equalInt32(a, b *int32) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func cloneInt32(value *int32) *int32 {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func hydrateModelPublisher(ctx context.Context, w ProviderLookup, model *Model) error {
	if model.PublisherProviderID == nil {
		return nil
	}
	provider, err := w.Provider(ctx, *model.PublisherProviderID)
	if err != nil {
		return err
	}
	publisherName := provider.Name
	model.PublisherProviderName = &publisherName
	return nil
}

func (s *ModelService) CreateModel(ctx context.Context, actor admin.Identity, input ModelInput, meta appsec.RequestMeta) (Model, error) {
	input.Normalize()
	if !input.Valid() {
		return Model{}, appsec.ErrInvalidArgument
	}
	id, err := s.next(ctx)
	if err != nil {
		return Model{}, err
	}
	now := businessTime(s.now)
	model := applyModelInput(Model{ID: id, Status: "DISABLED", CreatedAt: now, UpdatedAt: now}, input)
	err = s.store.WriteModel(ctx, actor, func(w ModelSession) error {
		if err := hydrateModelPublisher(ctx, w, &model); err != nil {
			return err
		}
		if err := w.CreateModel(ctx, model); err != nil {
			return err
		}
		return w.Audit(ctx, Audit{Event: operation.ModelCreate, Target: "MODEL", ID: id, Name: model.Name, After: model}, meta)
	})
	return model, err
}

func (s *ModelService) UpdateModel(ctx context.Context, actor admin.Identity, id int64, input ModelInput, meta appsec.RequestMeta) (Model, error) {
	input.Normalize()
	spec := input.spec()
	legacy := !spec.Valid() && spec.LegacyDimensionsCandidate()
	if id <= 0 || !validModelFields(input) || (!spec.Valid() && !legacy) {
		return Model{}, appsec.ErrInvalidArgument
	}
	var model Model
	err := s.store.WriteModel(ctx, actor, func(w ModelSession) error {
		before, err := w.Model(ctx, id)
		if err != nil {
			return err
		}
		// 超过上限的存量维度只能原样保留，不能新填或改成另一个超限值。
		if legacy && !spec.KeepsLegacyDimensions(before.spec()) {
			return appsec.ErrInvalidArgument
		}
		model = applyModelInput(before, input)
		model.UpdatedAt = businessTime(s.now)
		if embeddingIdentityChanged(before, model) {
			if err := ensureEmbeddingModelUnused(ctx, w, before); err != nil {
				return err
			}
		}
		if before.Code != model.Code || before.Type != model.Type {
			if err := ensureRerankModelUnused(ctx, w, before); err != nil {
				return err
			}
		}
		if before.Code != model.Code || before.Type != model.Type || acceptsImage(before) && !acceptsImage(model) {
			if err := ensureVisionModelUnused(ctx, w, before); err != nil {
				return err
			}
		}
		if model.Type == catalog.ModelTypeEmbedding {
			mappings, err := w.ModelProviderMappings(ctx, id)
			if err != nil {
				return err
			}
			if len(mappings) > 1 {
				return ErrEmbeddingModelSingleProvider
			}
		}
		if err := hydrateModelPublisher(ctx, w, &model); err != nil {
			return err
		}
		if err := w.UpdateModel(ctx, model); err != nil {
			return err
		}
		return w.Audit(ctx, Audit{Event: operation.ModelUpdate, Target: "MODEL", ID: id, Name: model.Name, Before: before, After: model}, meta)
	})
	return model, err
}

func (s *ModelService) DeleteModel(ctx context.Context, actor admin.Identity, id int64, meta appsec.RequestMeta) error {
	if id <= 0 {
		return appsec.ErrInvalidArgument
	}
	return s.store.WriteModel(ctx, actor, func(w ModelSession) error {
		model, err := w.Model(ctx, id)
		if err != nil {
			return err
		}
		if err := ensureEmbeddingModelUnused(ctx, w, model); err != nil {
			return err
		}
		if err := ensureRerankModelUnused(ctx, w, model); err != nil {
			return err
		}
		if err := ensureVisionModelUnused(ctx, w, model); err != nil {
			return err
		}
		if err := w.DeleteModel(ctx, id, businessTime(s.now)); err != nil {
			return err
		}
		return w.Audit(ctx, Audit{Event: operation.ModelDelete, Target: "MODEL", ID: id, Name: model.Name, Before: model, After: map[string]bool{"deleted": true}}, meta)
	})
}

func (s *ModelService) Model(ctx context.Context, actor admin.Identity, id int64) (Model, error) {
	if id <= 0 {
		return Model{}, appsec.ErrInvalidArgument
	}
	var model Model
	err := s.store.ReadModel(ctx, actor, func(r ModelLookup) error {
		var err error
		model, err = r.Model(ctx, id)
		return err
	})
	return model, err
}

func (s *ModelService) ModelProviderMappings(ctx context.Context, actor admin.Identity, id int64) ([]ModelProviderMapping, error) {
	if id <= 0 {
		return nil, appsec.ErrInvalidArgument
	}
	var mappings []ModelProviderMapping
	err := s.store.ReadModel(ctx, actor, func(r ModelLookup) error {
		if _, err := r.Model(ctx, id); err != nil {
			return err
		}
		var err error
		mappings, err = r.ModelProviderMappings(ctx, id)
		return err
	})
	return mappings, err
}

func (s *ModelService) UpdateModelProviderPriorities(ctx context.Context, actor admin.Identity, id int64, inputs []ModelProviderPriorityInput, meta appsec.RequestMeta) ([]ModelProviderMapping, error) {
	if id <= 0 {
		return nil, appsec.ErrInvalidArgument
	}
	seen := make(map[int64]struct{}, len(inputs))
	for _, input := range inputs {
		if input.ID <= 0 || input.Priority < 1 || input.Priority > 100 || input.UpdatedAt.IsZero() {
			return nil, appsec.ErrInvalidArgument
		}
		if _, duplicate := seen[input.ID]; duplicate {
			return nil, appsec.ErrInvalidArgument
		}
		seen[input.ID] = struct{}{}
	}
	var result []ModelProviderMapping
	err := s.store.WriteModel(ctx, actor, func(w ModelSession) error {
		model, err := w.Model(ctx, id)
		if err != nil {
			return err
		}
		current, err := w.ModelProviderMappings(ctx, id)
		if err != nil {
			return err
		}
		if len(current) != len(inputs) {
			return ErrConflict
		}
		byID := make(map[int64]ModelProviderPriorityInput, len(inputs))
		for _, input := range inputs {
			byID[input.ID] = input
		}
		for _, mapping := range current {
			input, exists := byID[mapping.ID]
			if !exists || !mapping.UpdatedAt.Equal(input.UpdatedAt) {
				return ErrConflict
			}
		}
		before, after := make([]map[string]any, 0), make([]map[string]any, 0)
		now := businessTime(s.now)
		for _, mapping := range current {
			input := byID[mapping.ID]
			if mapping.Priority == input.Priority {
				continue
			}
			before = append(before, map[string]any{"mappingId": idString(mapping.ID), "providerId": idString(mapping.ProviderID), "priority": mapping.Priority})
			after = append(after, map[string]any{"mappingId": idString(mapping.ID), "providerId": idString(mapping.ProviderID), "priority": input.Priority})
			if err := w.UpdateModelMappingPriority(ctx, mapping.ID, input.Priority, now); err != nil {
				return err
			}
		}
		if len(after) > 0 {
			if err := w.Audit(ctx, Audit{Event: operation.ModelUpdate, Target: "MODEL", ID: id, Name: model.Name, Before: map[string]any{"providerPriorities": before}, After: map[string]any{"providerPriorities": after}}, meta); err != nil {
				return err
			}
		}
		result, err = w.ModelProviderMappings(ctx, id)
		return err
	})
	return result, err
}

func (s *ModelService) SetModelStatus(ctx context.Context, actor admin.Identity, id int64, status string, meta appsec.RequestMeta) error {
	if id <= 0 || !validStatus(status) {
		return appsec.ErrInvalidArgument
	}
	return s.store.WriteModel(ctx, actor, func(w ModelSession) error {
		m, err := w.Model(ctx, id)
		if err != nil {
			return err
		}
		if m.Status == status {
			return nil
		}
		if status != "ACTIVE" {
			if err := ensureEmbeddingModelUnused(ctx, w, m); err != nil {
				return err
			}
			if err := ensureRerankModelUnused(ctx, w, m); err != nil {
				return err
			}
			if err := ensureVisionModelUnused(ctx, w, m); err != nil {
				return err
			}
		}
		if err := w.SetModelStatus(ctx, id, status); err != nil {
			return err
		}
		return w.Audit(ctx, Audit{Event: operation.ModelStatusChange, Target: "MODEL", ID: id, Name: m.Name, Before: map[string]string{"status": m.Status}, After: map[string]string{"status": status}}, meta)
	})
}

func owner(actor admin.Identity, r Resource) catalog.CredentialOwner {
	return catalog.CredentialOwner{ProviderID: r.ProviderID, ResourceID: r.ID}
}
