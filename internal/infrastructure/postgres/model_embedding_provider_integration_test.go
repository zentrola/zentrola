package postgres

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"testing"
	"time"

	mgmt "github.com/zentrola/zentrola/internal/application/management"
	appsec "github.com/zentrola/zentrola/internal/application/security"
	"github.com/zentrola/zentrola/internal/domain/admin"
	"github.com/zentrola/zentrola/internal/infrastructure/idgen"
	cryptosec "github.com/zentrola/zentrola/internal/infrastructure/security"
)

// 向量模型只允许一个服务商映射（不做故障转移）；对话模型不受限制。
func TestEmbeddingModelAllowsSingleProviderMapping(t *testing.T) {
	ctx, pool, _ := integrationDatabase(t)
	ids := idgen.New(pool)
	securityStore := NewSecurityStore(pool, ids)
	passwords, err := cryptosec.NewPasswords(4)
	if err != nil {
		t.Fatal(err)
	}
	entropy := make([]byte, 32)
	_, _ = rand.Read(entropy)
	tokens, err := cryptosec.NewJWT(base64.StdEncoding.EncodeToString(entropy))
	if err != nil {
		t.Fatal(err)
	}
	admins := appsec.NewAdmin(securityStore, passwords, tokens, admin.LoginPolicy{MaxFailures: 5, LockDuration: 15 * time.Minute})
	if err := admins.Bootstrap(ctx, "admin", "embedding-test-password"); err != nil {
		t.Fatal(err)
	}
	login, err := admins.Login(ctx, "admin", "embedding-test-password", appsec.RequestMeta{})
	if err != nil {
		t.Fatal(err)
	}
	actor, err := admins.Authenticate(ctx, login.Token)
	if err != nil {
		t.Fatal(err)
	}
	master, err := cryptosec.LoadMasterKey("AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	if err != nil {
		t.Fatal(err)
	}
	cipher, err := cryptosec.NewCredentials(master)
	if err != nil {
		t.Fatal(err)
	}
	service := mgmt.New(NewManagementStore(pool, ids), ids, cipher, successfulConnectionTester())

	dimensions, maxInputTokens := int32(1024), int32(8192)
	embedding, err := service.CreateModel(ctx, actor, mgmt.ModelInput{
		Code: "embedding-single-provider", Name: "向量模型", Type: "EMBEDDING",
		EmbeddingDimensions: &dimensions, MaxInputTokens: &maxInputTokens,
	}, appsec.RequestMeta{})
	if err != nil {
		t.Fatal(err)
	}
	if err := service.SetModelStatus(ctx, actor, embedding.ID, "ACTIVE", appsec.RequestMeta{}); err != nil {
		t.Fatal(err)
	}
	chat := createActiveTestModel(t, ctx, service, actor, "chat-multi-provider", "对话模型", []string{"TEXT"})
	endpoints := []mgmt.ProviderEndpoint{{ProtocolType: "OPENAI", BaseURL: "https://provider.example.com/v1"}}

	first := createTestProvider(t, ctx, pool, service, actor, "向量服务商 A", endpoints, []mgmt.ProviderMappingInput{
		{ModelID: embedding.ID}, {ModelID: chat.ID},
	})
	// 第二个服务商可以提供对话模型，但不能再提供同一个向量模型。
	if _, err := service.CreateProvider(ctx, actor, mgmt.ProviderInput{
		Name: "向量服务商 B", Endpoints: endpoints,
		Mappings: []mgmt.ProviderMappingInput{{ModelID: chat.ID}, {ModelID: embedding.ID}},
	}, appsec.RequestMeta{}); !errors.Is(err, mgmt.ErrEmbeddingModelSingleProvider) {
		t.Fatalf("second embedding provider error = %v", err)
	}
	second := createTestProvider(t, ctx, pool, service, actor, "向量服务商 B", endpoints, []mgmt.ProviderMappingInput{{ModelID: chat.ID}})
	if _, err := service.UpdateProvider(ctx, actor, second.ID, mgmt.ProviderInput{
		Name: "向量服务商 B", Endpoints: endpoints,
		Mappings: []mgmt.ProviderMappingInput{{ModelID: chat.ID}, {ModelID: embedding.ID}},
	}, appsec.RequestMeta{}); !errors.Is(err, mgmt.ErrEmbeddingModelSingleProvider) {
		t.Fatalf("adding embedding mapping to another provider error = %v", err)
	}
	// 原服务商再次保存自己的映射不受影响。
	if _, err := service.UpdateProvider(ctx, actor, first.ID, mgmt.ProviderInput{
		Name: "向量服务商 A", Endpoints: endpoints,
		Mappings: []mgmt.ProviderMappingInput{{ModelID: embedding.ID, UpstreamModelCode: "renamed-upstream"}, {ModelID: chat.ID}},
	}, appsec.RequestMeta{}); err != nil {
		t.Fatalf("existing embedding mapping update failed: %v", err)
	}
	// 已由两个服务商提供的对话模型不能直接改成向量模型。
	if _, err := service.UpdateModel(ctx, actor, chat.ID, mgmt.ModelInput{
		Code: chat.Code, Name: chat.Name, Type: "EMBEDDING",
		EmbeddingDimensions: &dimensions, MaxInputTokens: &maxInputTokens,
	}, appsec.RequestMeta{}); !errors.Is(err, mgmt.ErrEmbeddingModelSingleProvider) {
		t.Fatalf("multi-provider chat model converted to embedding: %v", err)
	}
	mappings, err := service.ModelProviderMappings(ctx, actor, embedding.ID)
	if err != nil || len(mappings) != 1 || mappings[0].ProviderID != first.ID {
		t.Fatalf("embedding mappings = %+v, err = %v", mappings, err)
	}
	// 删除原服务商的映射后，向量模型可以改由另一个服务商提供。
	if _, err := service.UpdateProvider(ctx, actor, first.ID, mgmt.ProviderInput{
		Name: "向量服务商 A", Endpoints: endpoints, Mappings: []mgmt.ProviderMappingInput{{ModelID: chat.ID}},
	}, appsec.RequestMeta{}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.UpdateProvider(ctx, actor, second.ID, mgmt.ProviderInput{
		Name: "向量服务商 B", Endpoints: endpoints,
		Mappings: []mgmt.ProviderMappingInput{{ModelID: chat.ID}, {ModelID: embedding.ID}},
	}, appsec.RequestMeta{}); err != nil {
		t.Fatalf("moving embedding model to another provider failed: %v", err)
	}
}
