package management

import (
	"context"
	"errors"
	"testing"
	"time"

	appsec "github.com/zentrola/zentrola/internal/application/security"
	"github.com/zentrola/zentrola/internal/domain/admin"
)

func (s *modelSessionStub) KnowledgeBasesUsingModel(context.Context, int64) (int64, error) {
	return s.knowledgeBases, nil
}
func (s *modelSessionStub) SetModelStatus(_ context.Context, _ int64, status string) error {
	s.status = status
	return nil
}

func (w *mappingWriter) KnowledgeBasesUsingModel(_ context.Context, id int64) (int64, error) {
	if w.inUse[id] {
		return 1, nil
	}
	return 0, nil
}

func embeddingModel() Model {
	return Model{
		ID: 8, Code: "text-embedding", Name: "向量模型", Status: "ACTIVE", Type: "EMBEDDING", InputModalities: []string{"TEXT"},
		EmbeddingDimensions: int32Ref(1024), SupportsCustomDimensions: true, MaxInputTokens: int32Ref(8192),
	}
}

func embeddingInput(model Model) ModelInput {
	return ModelInput{
		Code: model.Code, Name: model.Name, Type: model.Type, InputModalities: []string{"TEXT"},
		EmbeddingDimensions: int32Ref(*model.EmbeddingDimensions), SupportsCustomDimensions: model.SupportsCustomDimensions,
		MaxInputTokens: int32Ref(*model.MaxInputTokens),
	}
}

func TestUpdateModelProtectsEmbeddingModelUsedByKnowledgeBase(t *testing.T) {
	tests := []struct {
		name   string
		change func(*ModelInput)
		want   error
	}{
		{"rename", func(in *ModelInput) { in.Name = "新名称"; in.Remark = "说明" }, nil},
		{"code", func(in *ModelInput) { in.Code = "text-embedding-v2" }, ErrEmbeddingModelInUse},
		{"type", func(in *ModelInput) {
			in.Type, in.EmbeddingDimensions, in.SupportsCustomDimensions, in.MaxInputTokens = "CHAT", nil, false, nil
		}, ErrEmbeddingModelInUse},
		{"dimensions", func(in *ModelInput) { in.EmbeddingDimensions = int32Ref(512) }, ErrEmbeddingModelInUse},
		{"custom dimensions", func(in *ModelInput) { in.SupportsCustomDimensions = false }, ErrEmbeddingModelInUse},
		{"max input tokens", func(in *ModelInput) { in.MaxInputTokens = int32Ref(4096) }, ErrEmbeddingModelInUse},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			model := embeddingModel()
			session := &modelSessionStub{model: model, knowledgeBases: 1, mappings: []ModelProviderMapping{{ID: 11, ProviderID: 1, ModelID: 8}}}
			service := ModelService{store: modelStoreStub{session: session}, now: time.Now}
			input := embeddingInput(model)
			tt.change(&input)
			_, err := service.UpdateModel(context.Background(), admin.Identity{ID: 1}, 8, input, appsec.RequestMeta{})
			if !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}
			if tt.want != nil && (session.updated != nil || len(session.audits) != 0) {
				t.Fatal("rejected update was persisted")
			}
			// 没有知识库引用时，同样的修改可以保存。
			session.knowledgeBases = 0
			if _, err := service.UpdateModel(context.Background(), admin.Identity{ID: 1}, 8, input, appsec.RequestMeta{}); err != nil {
				t.Fatalf("unused model update failed: %v", err)
			}
		})
	}
}

func TestDeleteAndDisableProtectEmbeddingModelUsedByKnowledgeBase(t *testing.T) {
	session := &modelSessionStub{model: embeddingModel(), knowledgeBases: 2}
	service := ModelService{store: modelStoreStub{session: session}, now: time.Now}
	ctx, actor := context.Background(), admin.Identity{ID: 1}
	if err := service.DeleteModel(ctx, actor, 8, appsec.RequestMeta{}); !errors.Is(err, ErrEmbeddingModelInUse) {
		t.Fatalf("delete error = %v, want ErrEmbeddingModelInUse", err)
	}
	if err := service.SetModelStatus(ctx, actor, 8, "DISABLED", appsec.RequestMeta{}); !errors.Is(err, ErrEmbeddingModelInUse) {
		t.Fatalf("disable error = %v, want ErrEmbeddingModelInUse", err)
	}
	if session.deleted != nil || session.status != "" || len(session.audits) != 0 {
		t.Fatal("rejected delete or disable was persisted")
	}
	// 启用不受影响；没有知识库引用后可以停用和删除。
	session.model.Status = "DISABLED"
	if err := service.SetModelStatus(ctx, actor, 8, "ACTIVE", appsec.RequestMeta{}); err != nil || session.status != "ACTIVE" {
		t.Fatalf("enable failed: err=%v status=%q", err, session.status)
	}
	session.model.Status, session.knowledgeBases = "ACTIVE", 0
	if err := service.SetModelStatus(ctx, actor, 8, "DISABLED", appsec.RequestMeta{}); err != nil {
		t.Fatalf("disable unused model failed: %v", err)
	}
	if err := service.DeleteModel(ctx, actor, 8, appsec.RequestMeta{}); err != nil || session.deleted == nil {
		t.Fatalf("delete unused model failed: %v", err)
	}
}

func visionModel() Model {
	return Model{ID: 3, Code: "vision-chat", Name: "视觉对话", Status: "ACTIVE", Type: "CHAT", InputModalities: []string{"TEXT", "IMAGE"}}
}

func TestVisionModelUsedByKnowledgeBaseIsProtected(t *testing.T) {
	ctx, actor := context.Background(), admin.Identity{ID: 1}
	tests := []struct {
		name   string
		change func(*ModelInput)
		want   error
	}{
		{"rename", func(in *ModelInput) { in.Name = "新名称" }, nil},
		{"add audio", func(in *ModelInput) { in.InputModalities = []string{"TEXT", "IMAGE", "AUDIO"} }, nil},
		{"drop image", func(in *ModelInput) { in.InputModalities = []string{"TEXT"} }, ErrVisionModelInUse},
		{"code", func(in *ModelInput) { in.Code = "vision-chat-v2" }, ErrVisionModelInUse},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			model := visionModel()
			session := &modelSessionStub{model: model, knowledgeBases: 1}
			service := ModelService{store: modelStoreStub{session: session}, now: time.Now}
			input := ModelInput{Code: model.Code, Name: model.Name, Type: model.Type, InputModalities: model.InputModalities}
			tt.change(&input)
			if _, err := service.UpdateModel(ctx, actor, 3, input, appsec.RequestMeta{}); !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}
		})
	}
	session := &modelSessionStub{model: visionModel(), knowledgeBases: 1}
	service := ModelService{store: modelStoreStub{session: session}, now: time.Now}
	if err := service.SetModelStatus(ctx, actor, 3, "DISABLED", appsec.RequestMeta{}); !errors.Is(err, ErrVisionModelInUse) {
		t.Fatalf("disable error = %v", err)
	}
	if err := service.DeleteModel(ctx, actor, 3, appsec.RequestMeta{}); !errors.Is(err, ErrVisionModelInUse) {
		t.Fatalf("delete error = %v", err)
	}
	// 没有知识库引用时可以删除。
	session.knowledgeBases = 0
	if err := service.DeleteModel(ctx, actor, 3, appsec.RequestMeta{}); err != nil {
		t.Fatalf("delete unused chat model failed: %v", err)
	}
}

func TestReplaceProviderMappingsProtectsEmbeddingModelUsedByKnowledgeBase(t *testing.T) {
	model := embeddingModel()
	newWriter := func() *mappingWriter {
		return &mappingWriter{
			mappings: []ProviderMapping{
				{ID: 10, ProviderID: 5, ModelID: 8, UpstreamModelCode: "embed-v1", Priority: 100},
				{ID: 11, ProviderID: 5, ModelID: 2, Priority: 100},
			},
			models: map[int64]Model{8: model},
			inUse:  map[int64]bool{8: true},
		}
	}
	tests := []struct {
		name   string
		inputs []ProviderMappingInput
		want   error
	}{
		{"keep unchanged", []ProviderMappingInput{{ModelID: 8, UpstreamModelCode: "embed-v1"}}, nil},
		{"change upstream code", []ProviderMappingInput{{ModelID: 8, UpstreamModelCode: "embed-v2"}, {ModelID: 2}}, ErrEmbeddingModelInUse},
		{"remove mapping", []ProviderMappingInput{{ModelID: 2}}, ErrEmbeddingModelInUse},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			writer := newWriter()
			_, err := (&ProviderService{}).replaceProviderMappings(context.Background(), writer, Provider{ID: 5}, tt.inputs)
			if !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}
			if tt.want != nil && (len(writer.updated) != 0 || len(writer.deleted) != 0) {
				t.Fatalf("rejected change was persisted: updated=%+v deleted=%v", writer.updated, writer.deleted)
			}
		})
	}
	// 没有知识库引用时可以移除映射。
	writer := newWriter()
	writer.inUse = nil
	if _, err := (&ProviderService{}).replaceProviderMappings(context.Background(), writer, Provider{ID: 5}, nil); err != nil || len(writer.deleted) != 2 {
		t.Fatalf("remove unused mappings: err=%v deleted=%v", err, writer.deleted)
	}
}

type mappedProviderSession struct {
	*providerSessionStub
	mappings []ProviderMapping
	model    Model
	inUse    bool
}

func (s *mappedProviderSession) ProviderMappings(context.Context, int64) ([]ProviderMapping, error) {
	return append([]ProviderMapping(nil), s.mappings...), nil
}
func (s *mappedProviderSession) Model(context.Context, int64) (Model, error) { return s.model, nil }
func (s *mappedProviderSession) KnowledgeBasesUsingModel(context.Context, int64) (int64, error) {
	if s.inUse {
		return 1, nil
	}
	return 0, nil
}

type mappedProviderStore struct{ session *mappedProviderSession }

func (s mappedProviderStore) ReadProvider(_ context.Context, _ admin.Identity, fn func(ProviderReadSession) error) error {
	return fn(s.session)
}
func (s mappedProviderStore) WriteProvider(_ context.Context, _ admin.Identity, fn func(ProviderSession) error) error {
	return fn(s.session)
}

func TestDeleteProviderProtectsEmbeddingModelUsedByKnowledgeBase(t *testing.T) {
	session := &mappedProviderSession{
		providerSessionStub: &providerSessionStub{provider: &Provider{ID: 5, Name: "向量服务商"}},
		mappings:            []ProviderMapping{{ID: 10, ProviderID: 5, ModelID: 8}},
		model:               embeddingModel(), inUse: true,
	}
	service := ProviderService{store: mappedProviderStore{session: session}, now: time.Now}
	if err := service.DeleteProvider(context.Background(), admin.Identity{ID: 1}, 5, appsec.RequestMeta{}); !errors.Is(err, ErrEmbeddingModelInUse) {
		t.Fatalf("error = %v, want ErrEmbeddingModelInUse", err)
	}
	if session.deleted != nil || len(session.audits) != 0 {
		t.Fatal("rejected provider delete was persisted")
	}
	session.inUse = false
	if err := service.DeleteProvider(context.Background(), admin.Identity{ID: 1}, 5, appsec.RequestMeta{}); err != nil || session.deleted == nil {
		t.Fatalf("delete provider without knowledge base reference failed: %v", err)
	}
}

func TestUpdateModelKeepsLegacyDimensionsOnly(t *testing.T) {
	legacy := embeddingModel()
	legacy.EmbeddingDimensions, legacy.SupportsCustomDimensions = int32Ref(3072), false
	tests := []struct {
		name   string
		change func(*ModelInput)
		ok     bool
	}{
		{"rename keeps legacy dimensions", func(in *ModelInput) { in.Name = "新名称" }, true},
		{"another legacy value", func(in *ModelInput) { in.EmbeddingDimensions = int32Ref(4000) }, false},
		{"lower to limit", func(in *ModelInput) { in.EmbeddingDimensions = int32Ref(2000) }, true},
		{"enable custom dimensions", func(in *ModelInput) { in.SupportsCustomDimensions = true }, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			session := &modelSessionStub{model: legacy}
			service := ModelService{store: modelStoreStub{session: session}, now: time.Now}
			input := embeddingInput(legacy)
			tt.change(&input)
			_, err := service.UpdateModel(context.Background(), admin.Identity{ID: 1}, 8, input, appsec.RequestMeta{})
			if tt.ok != (err == nil) || (!tt.ok && !errors.Is(err, appsec.ErrInvalidArgument)) {
				t.Fatalf("error = %v, want ok=%v", err, tt.ok)
			}
		})
	}
	// 新建模型不能使用超过上限的维度。
	if embeddingInput(legacy).Valid() {
		t.Fatal("legacy dimensions accepted for a new model")
	}
}
