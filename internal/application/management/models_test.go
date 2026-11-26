package management

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	appsec "github.com/zentrola/zentrola/internal/application/security"
	"github.com/zentrola/zentrola/internal/domain/admin"
)

func TestModelProviderPrioritiesValidateSnapshotAndAudit(t *testing.T) {
	at := time.Date(2026, 10, 13, 1, 2, 3, 0, time.UTC)
	session := &modelSessionStub{model: Model{ID: 8, Name: "模型"}, mappings: []ModelProviderMapping{
		{ID: 11, ModelID: 8, ProviderID: 2, Priority: 100, UpdatedAt: at},
		{ID: 12, ModelID: 8, ProviderID: 3, Priority: 100, UpdatedAt: at},
	}}
	service := ModelService{store: modelStoreStub{session: session}, now: func() time.Time { return at.Add(time.Minute) }}
	actor := admin.Identity{ID: 1}
	for _, inputs := range [][]ModelProviderPriorityInput{
		{{ID: 11, Priority: 0, UpdatedAt: at}, {ID: 12, Priority: 100, UpdatedAt: at}},
		{{ID: 11, Priority: 101, UpdatedAt: at}, {ID: 12, Priority: 100, UpdatedAt: at}},
		{{ID: 11, Priority: 10, UpdatedAt: at}, {ID: 11, Priority: 20, UpdatedAt: at}},
	} {
		if _, err := service.UpdateModelProviderPriorities(context.Background(), actor, 8, inputs, appsec.RequestMeta{}); !errors.Is(err, appsec.ErrInvalidArgument) {
			t.Fatalf("invalid input accepted: %v", err)
		}
	}
	if _, err := service.UpdateModelProviderPriorities(context.Background(), actor, 8, []ModelProviderPriorityInput{{ID: 11, Priority: 10, UpdatedAt: at}}, appsec.RequestMeta{}); !errors.Is(err, ErrConflict) {
		t.Fatalf("missing mapping should conflict: %v", err)
	}
	if _, err := service.UpdateModelProviderPriorities(context.Background(), actor, 8, []ModelProviderPriorityInput{{ID: 11, Priority: 10, UpdatedAt: at.Add(-time.Second)}, {ID: 12, Priority: 100, UpdatedAt: at}}, appsec.RequestMeta{}); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale snapshot should conflict: %v", err)
	}
	if len(session.priorityUpdates) != 0 || len(session.audits) != 0 {
		t.Fatal("invalid snapshots wrote data")
	}
	result, err := service.UpdateModelProviderPriorities(context.Background(), actor, 8, []ModelProviderPriorityInput{{ID: 11, Priority: 10, UpdatedAt: at}, {ID: 12, Priority: 100, UpdatedAt: at}}, appsec.RequestMeta{})
	if err != nil || len(result) != 2 || result[0].Priority != 10 || len(session.priorityUpdates) != 1 || len(session.audits) != 1 {
		t.Fatalf("priority update failed: result=%+v err=%v", result, err)
	}
}

func TestModelInputValidation(t *testing.T) {
	valid := ModelInput{Code: "official-model-v1", Name: "官方模型", Type: "CHAT", InputModalities: []string{"TEXT", "IMAGE"}}
	if !validModelInput(valid) {
		t.Fatal("valid model rejected")
	}
	for _, values := range [][]string{nil, {}, {"TEXT", "TEXT"}, {"text"}, {"UNKNOWN"}, {"TEXT", ""}} {
		model := valid
		model.InputModalities = values
		if validModelInput(model) {
			t.Errorf("invalid modalities accepted: %v", values)
		}
	}
	for _, mutate := range []func(*ModelInput){
		func(m *ModelInput) { m.Code = " " },
		func(m *ModelInput) { m.Type = "" },
		func(m *ModelInput) { m.Type = "IMAGE" },
		func(m *ModelInput) { m.Type = "EMBEDDING" },
		func(m *ModelInput) { m.EmbeddingDimensions = int32Ref(1024) },
		func(m *ModelInput) { m.SupportsCustomDimensions = true },
		func(m *ModelInput) { m.MaxInputTokens = int32Ref(0) },
		func(m *ModelInput) {
			m.Type, m.MaxInputTokens = "EMBEDDING", int32Ref(8192)
		},
		func(m *ModelInput) { m.Name = strings.Repeat("中", 43) },
		func(m *ModelInput) { m.Remark = strings.Repeat("中", 667) },
		func(m *ModelInput) { m.Remark = "\x00" },
		func(m *ModelInput) {
			publisherID := int64(0)
			m.PublisherProviderID = &publisherID
		},
	} {
		model := valid
		mutate(&model)
		if validModelInput(model) {
			t.Errorf("invalid model accepted: %+v", model)
		}
	}
}

type modelSessionStub struct {
	ModelSession
	model           Model
	provider        Provider
	created         *Model
	updated         *Model
	deleted         *time.Time
	audits          []Audit
	mappings        []ModelProviderMapping
	priorityUpdates []ModelProviderPriorityInput
	// knowledgeBases 是引用该模型的知识库数；status 记录 SetModelStatus 写入的状态。
	knowledgeBases int64
	status         string
}

func (s *modelSessionStub) Model(context.Context, int64) (Model, error) { return s.model, nil }
func (s *modelSessionStub) ModelProviderMappings(context.Context, int64) ([]ModelProviderMapping, error) {
	return append([]ModelProviderMapping(nil), s.mappings...), nil
}
func (s *modelSessionStub) UpdateModelMappingPriority(_ context.Context, id int64, priority int32, at time.Time) error {
	s.priorityUpdates = append(s.priorityUpdates, ModelProviderPriorityInput{ID: id, Priority: priority, UpdatedAt: at})
	for i := range s.mappings {
		if s.mappings[i].ID == id {
			s.mappings[i].Priority = priority
			s.mappings[i].UpdatedAt = at
		}
	}
	return nil
}
func (s *modelSessionStub) Provider(context.Context, int64) (Provider, error) {
	return s.provider, nil
}
func (s *modelSessionStub) CreateModel(_ context.Context, model Model) error {
	s.created = &model
	return nil
}
func (s *modelSessionStub) UpdateModel(_ context.Context, model Model) error {
	s.updated = &model
	return nil
}
func (s *modelSessionStub) DeleteModel(_ context.Context, _ int64, at time.Time) error {
	s.deleted = &at
	return nil
}
func (s *modelSessionStub) Audit(_ context.Context, audit Audit, _ appsec.RequestMeta) error {
	s.audits = append(s.audits, audit)
	return nil
}

type modelStoreStub struct{ session *modelSessionStub }

func (s modelStoreStub) ReadModel(_ context.Context, _ admin.Identity, fn func(ModelLookup) error) error {
	return fn(s.session)
}
func (s modelStoreStub) WriteModel(_ context.Context, _ admin.Identity, fn func(ModelSession) error) error {
	return fn(s.session)
}

func TestModelCRUDUsesNarrowStoreAndInjectedClock(t *testing.T) {
	publisherID := int64(3)
	fixed := time.Date(2026, 10, 2, 3, 4, 5, 987654321, time.UTC)
	session := &modelSessionStub{
		model:    Model{ID: 8, Code: "old", Name: "旧模型", Status: "DISABLED"},
		provider: Provider{ID: publisherID, Name: "发布商"},
	}
	service := ModelService{
		store: modelStoreStub{session: session}, ids: fixedMemberID{id: 8}, now: func() time.Time { return fixed },
	}
	input := ModelInput{
		Code: " model-v2 ", Name: " 新模型 ", PublisherProviderID: &publisherID,
		InputModalities: []string{" TEXT "},
	}
	created, err := service.CreateModel(context.Background(), admin.Identity{ID: 1}, input, appsec.RequestMeta{})
	if err != nil {
		t.Fatal(err)
	}
	wantTime := fixed.Truncate(time.Microsecond)
	if session.created == nil || created.Code != "model-v2" || created.PublisherProviderName == nil ||
		*created.PublisherProviderName != "发布商" || !created.CreatedAt.Equal(wantTime) {
		t.Fatalf("unexpected created model: %+v", created)
	}
	updated, err := service.UpdateModel(context.Background(), admin.Identity{ID: 1}, 8, input, appsec.RequestMeta{})
	if err != nil || session.updated == nil || updated.Name != "新模型" || !updated.UpdatedAt.Equal(wantTime) {
		t.Fatalf("updated=%+v persisted=%+v err=%v", updated, session.updated, err)
	}
	if err := service.DeleteModel(context.Background(), admin.Identity{ID: 1}, 8, appsec.RequestMeta{}); err != nil {
		t.Fatal(err)
	}
	if session.deleted == nil || !session.deleted.Equal(wantTime) || len(session.audits) != 3 {
		t.Fatalf("deletedAt=%v audits=%d", session.deleted, len(session.audits))
	}
}

func TestModelInputNormalization(t *testing.T) {
	input := ModelInput{
		Code:            "  official-model-v1  ",
		Name:            "  官方模型  ",
		Type:            " EMBEDDING ",
		InputModalities: []string{" TEXT ", " IMAGE "},
		Remark:          "  备注  ",
		// 向量规格不做裁剪，原样校验。
		EmbeddingDimensions: int32Ref(1024), MaxInputTokens: int32Ref(8192),
	}
	input.Normalize()
	if !input.Valid() || input.Code != "official-model-v1" || input.Name != "官方模型" || input.Remark != "备注" ||
		input.Type != "EMBEDDING" || input.InputModalities[0] != "TEXT" || input.InputModalities[1] != "IMAGE" {
		t.Fatalf("unexpected normalized model input: %+v", input)
	}
	defaults := ModelInput{Code: "default-model", Name: "默认模型"}
	defaults.Normalize()
	if !defaults.Valid() || defaults.Type != "CHAT" || len(defaults.InputModalities) != 1 || defaults.InputModalities[0] != "TEXT" {
		t.Fatalf("unexpected model input defaults: %+v", defaults)
	}
}

func TestApplyModelInputCopiesSpec(t *testing.T) {
	input := ModelInput{Code: "embed", Name: "向量", Type: "EMBEDDING", InputModalities: []string{"TEXT"},
		EmbeddingDimensions: int32Ref(1024), SupportsCustomDimensions: true, MaxInputTokens: int32Ref(8192)}
	model := applyModelInput(Model{}, input)
	*input.EmbeddingDimensions, *input.MaxInputTokens = 1, 1
	if model.Type != "EMBEDDING" || *model.EmbeddingDimensions != 1024 || !model.SupportsCustomDimensions || *model.MaxInputTokens != 8192 {
		t.Fatalf("model spec was not copied: %+v", model)
	}
}

func int32Ref(value int32) *int32 { return &value }

func TestUpdateModelRejectsEmbeddingWithMultipleProviders(t *testing.T) {
	session := &modelSessionStub{
		model:    Model{ID: 8, Code: "shared", Name: "共享模型", Status: "ACTIVE", Type: "CHAT", InputModalities: []string{"TEXT"}},
		mappings: []ModelProviderMapping{{ID: 11, ProviderID: 1, ModelID: 8}, {ID: 12, ProviderID: 2, ModelID: 8}},
	}
	service := ModelService{store: modelStoreStub{session: session}, now: time.Now}
	embedding := ModelInput{
		Code: "shared", Name: "共享模型", Type: "EMBEDDING",
		EmbeddingDimensions: int32Ref(1024), MaxInputTokens: int32Ref(8192),
	}
	if _, err := service.UpdateModel(context.Background(), admin.Identity{ID: 1}, 8, embedding, appsec.RequestMeta{}); !errors.Is(err, ErrEmbeddingModelSingleProvider) {
		t.Fatalf("error = %v, want ErrEmbeddingModelSingleProvider", err)
	}
	if session.updated != nil || len(session.audits) != 0 {
		t.Fatal("rejected update was persisted")
	}
	session.mappings = session.mappings[:1]
	if _, err := service.UpdateModel(context.Background(), admin.Identity{ID: 1}, 8, embedding, appsec.RequestMeta{}); err != nil {
		t.Fatalf("single provider embedding update failed: %v", err)
	}
	// 对话模型可以由多个服务商提供，用于故障转移。
	session.mappings = append(session.mappings, ModelProviderMapping{ID: 12, ProviderID: 2, ModelID: 8})
	chat := ModelInput{Code: "shared", Name: "共享模型", Type: "CHAT"}
	if _, err := service.UpdateModel(context.Background(), admin.Identity{ID: 1}, 8, chat, appsec.RequestMeta{}); err != nil {
		t.Fatalf("chat model with multiple providers rejected: %v", err)
	}
}
