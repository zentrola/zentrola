package management

import (
	"context"
	"errors"
	"testing"
	"time"

	appsec "github.com/zentrola/zentrola/internal/application/security"
	"github.com/zentrola/zentrola/internal/domain/admin"
	"github.com/zentrola/zentrola/internal/domain/operation"
)

type providerSessionStub struct {
	ProviderSession
	provider *Provider
	deleted  *time.Time
	audits   []Audit
}

func (s *providerSessionStub) Provider(context.Context, int64) (Provider, error) {
	return *s.provider, nil
}
func (s *providerSessionStub) ProviderMappings(context.Context, int64) ([]ProviderMapping, error) {
	return nil, nil
}
func (s *providerSessionStub) CreateProvider(_ context.Context, provider Provider) error {
	s.provider = &provider
	return nil
}
func (s *providerSessionStub) DeleteProvider(_ context.Context, _ int64, at time.Time) error {
	s.deleted = &at
	return nil
}
func (s *providerSessionStub) Audit(_ context.Context, audit Audit, _ appsec.RequestMeta) error {
	s.audits = append(s.audits, audit)
	return nil
}

type providerStoreStub struct{ session *providerSessionStub }

func (s providerStoreStub) ReadProvider(_ context.Context, _ admin.Identity, fn func(ProviderReadSession) error) error {
	return fn(s.session)
}
func (s providerStoreStub) WriteProvider(_ context.Context, _ admin.Identity, fn func(ProviderSession) error) error {
	return fn(s.session)
}

func TestProviderCreateAndDeleteUseNarrowStore(t *testing.T) {
	fixed := time.Date(2026, 10, 2, 3, 4, 5, 123456789, time.UTC)
	session := &providerSessionStub{}
	service := ProviderService{
		store: providerStoreStub{session: session}, ids: fixedMemberID{id: 31},
		cipher: providerTestCipher{}, now: func() time.Time { return fixed },
	}
	created, err := service.CreateProvider(context.Background(), admin.Identity{ID: 1}, ProviderInput{
		Name: " 服务商 ", Endpoints: []ProviderEndpoint{{ProtocolType: "OPENAI", BaseURL: "https://api.example.com/v1"}},
	}, appsec.RequestMeta{})
	if err != nil {
		t.Fatal(err)
	}
	wantTime := fixed.Truncate(time.Microsecond)
	if session.provider == nil || created.Code != "provider-31" || created.Name != "服务商" || !created.CreatedAt.Equal(wantTime) {
		t.Fatalf("unexpected provider: %+v", created)
	}
	if err := service.DeleteProvider(context.Background(), admin.Identity{ID: 1}, created.ID, appsec.RequestMeta{}); err != nil {
		t.Fatal(err)
	}
	if session.deleted == nil || !session.deleted.Equal(wantTime) || len(session.audits) != 2 {
		t.Fatalf("deletedAt=%v audits=%d", session.deleted, len(session.audits))
	}
}

type resourceSessionStub struct {
	ResourceSession
	provider             Provider
	record               *ResourceRecord
	hasOtherCredentials  bool
	deleted              bool
	audits               []Audit
	enabledWrites        int
	providerStatusWrites []string
}

func (s *resourceSessionStub) Provider(context.Context, int64) (Provider, error) {
	return s.provider, nil
}
func (s *resourceSessionStub) ProviderHasCredentials(context.Context, int64) (bool, error) {
	return s.hasOtherCredentials, nil
}
func (s *resourceSessionStub) SetProviderStatus(_ context.Context, _ int64, status string) error {
	s.provider.Status = status
	s.providerStatusWrites = append(s.providerStatusWrites, status)
	return nil
}
func (s *resourceSessionStub) Resource(context.Context, int64) (ResourceRecord, error) {
	return *s.record, nil
}
func (s *resourceSessionStub) CreateResource(_ context.Context, record ResourceRecord) error {
	s.record = &record
	return nil
}
func (s *resourceSessionStub) SetResourceEnabled(_ context.Context, _ int64, expectedVersion int64, enabled bool, at time.Time) error {
	if s.record.Version != expectedVersion {
		return ErrConflict
	}
	s.record.IsEnabled = enabled
	s.record.Version++
	s.record.UpdatedAt = at
	s.enabledWrites++
	return nil
}
func (s *resourceSessionStub) DeleteResource(context.Context, int64, time.Time) (bool, error) {
	s.deleted = true
	return true, nil
}
func (s *resourceSessionStub) Audit(_ context.Context, audit Audit, _ appsec.RequestMeta) error {
	s.audits = append(s.audits, audit)
	return nil
}

type resourceStoreStub struct{ session *resourceSessionStub }

func (s resourceStoreStub) ReadResource(_ context.Context, _ admin.Identity, fn func(ResourceReadSession) error) error {
	return fn(s.session)
}
func (s resourceStoreStub) WriteResource(_ context.Context, _ admin.Identity, fn func(ResourceSession) error) error {
	return fn(s.session)
}

func TestResourceCreateAndDeleteUseNarrowStore(t *testing.T) {
	fixed := time.Date(2026, 10, 2, 3, 4, 5, 123456789, time.UTC)
	session := &resourceSessionStub{provider: Provider{ID: 4, Status: "ACTIVE"}, hasOtherCredentials: true}
	service := ResourceService{
		store: resourceStoreStub{session: session}, ids: fixedMemberID{id: 41},
		cipher: providerTestCipher{}, now: func() time.Time { return fixed },
	}
	created, err := service.CreateResource(
		context.Background(), admin.Identity{ID: 1}, 4, "资源", "sk-valid-key", appsec.RequestMeta{},
	)
	if err != nil {
		t.Fatal(err)
	}
	wantTime := fixed.Truncate(time.Microsecond)
	if session.record == nil || created.ID != 41 || !created.CreatedAt.Equal(wantTime) || len(session.record.Sealed.Ciphertext) == 0 {
		t.Fatalf("unexpected resource: %+v record=%+v", created, session.record)
	}
	if err := service.DeleteResource(context.Background(), admin.Identity{ID: 1}, created.ID, appsec.RequestMeta{}); err != nil {
		t.Fatal(err)
	}
	if !session.deleted || len(session.audits) != 2 {
		t.Fatalf("deleted=%v audits=%d", session.deleted, len(session.audits))
	}
}

func TestDeleteResourceDisablesProviderWhenLastCredentialIsRemoved(t *testing.T) {
	tests := []struct {
		name                string
		providerStatus      string
		hasOtherCredentials bool
		wantStatusWrites    []string
		wantAudits          []operation.Type
	}{
		{
			name:             "last credential disables active provider",
			providerStatus:   "ACTIVE",
			wantStatusWrites: []string{"DISABLED"},
			wantAudits:       []operation.Type{operation.ResourceDelete, operation.ProviderStatusChange},
		},
		{
			name:                "other credential keeps provider enabled",
			providerStatus:      "ACTIVE",
			hasOtherCredentials: true,
			wantAudits:          []operation.Type{operation.ResourceDelete},
		},
		{
			name:           "already disabled provider is not audited again",
			providerStatus: "DISABLED",
			wantAudits:     []operation.Type{operation.ResourceDelete},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			session := &resourceSessionStub{
				provider:            Provider{ID: 4, Name: "测试服务商", Status: test.providerStatus},
				record:              &ResourceRecord{Resource: Resource{ID: 41, ProviderID: 4, Name: "待删除凭据"}},
				hasOtherCredentials: test.hasOtherCredentials,
			}
			service := ResourceService{store: resourceStoreStub{session: session}}
			if err := service.DeleteResource(context.Background(), admin.Identity{ID: 1}, 41, appsec.RequestMeta{}); err != nil {
				t.Fatal(err)
			}
			if len(session.providerStatusWrites) != len(test.wantStatusWrites) {
				t.Fatalf("provider status writes=%v, want %v", session.providerStatusWrites, test.wantStatusWrites)
			}
			for index, want := range test.wantStatusWrites {
				if session.providerStatusWrites[index] != want {
					t.Fatalf("provider status write[%d]=%q, want %q", index, session.providerStatusWrites[index], want)
				}
			}
			if len(session.audits) != len(test.wantAudits) {
				t.Fatalf("audits=%+v, want events %v", session.audits, test.wantAudits)
			}
			for index, want := range test.wantAudits {
				if session.audits[index].Event != want {
					t.Fatalf("audit[%d].Event=%q, want %q", index, session.audits[index].Event, want)
				}
			}
			if len(test.wantStatusWrites) > 0 {
				audit := session.audits[len(session.audits)-1]
				if audit.Target != "PROVIDER" || audit.ID != 4 || audit.Name != "测试服务商" {
					t.Fatalf("provider status audit=%+v", audit)
				}
				if audit.Before.(map[string]string)["status"] != "ACTIVE" ||
					audit.After.(map[string]string)["status"] != "DISABLED" {
					t.Fatalf("provider status audit payload=%+v", audit)
				}
			}
		})
	}
}

func TestSetResourceEnabledKeepsRuntimeStateAndSkipsNoop(t *testing.T) {
	fixed := time.Date(2026, 10, 28, 3, 0, 0, 0, time.UTC)
	session := &resourceSessionStub{record: &ResourceRecord{Resource: Resource{
		ID: 41, Version: 2, ProviderID: 4, Name: "订阅号", IsEnabled: true,
		RuntimeStatus: "BLOCKED", BlockedReason: stringPointer("BILLING"),
	}}}
	service := ResourceService{store: resourceStoreStub{session: session}, now: func() time.Time { return fixed }}
	actor := admin.Identity{ID: 1}
	ctx := context.Background()
	if err := service.SetResourceEnabled(ctx, actor, 41, false, appsec.RequestMeta{}); err != nil {
		t.Fatal(err)
	}
	if session.record.IsEnabled || session.record.RuntimeStatus != "BLOCKED" ||
		session.record.Version != 3 || session.enabledWrites != 1 || len(session.audits) != 1 ||
		session.audits[0].Event != operation.ResourceStatusChange {
		t.Fatalf("unexpected disabled resource: record=%+v writes=%d audits=%+v", session.record, session.enabledWrites, session.audits)
	}
	if err := service.SetResourceEnabled(ctx, actor, 41, false, appsec.RequestMeta{}); err != nil {
		t.Fatal(err)
	}
	if session.enabledWrites != 1 || len(session.audits) != 1 {
		t.Fatalf("no-op wrote state: writes=%d audits=%d", session.enabledWrites, len(session.audits))
	}
	if err := service.SetResourceEnabled(ctx, actor, 41, true, appsec.RequestMeta{}); err != nil {
		t.Fatal(err)
	}
	if !session.record.IsEnabled || session.record.RuntimeStatus != "BLOCKED" || session.enabledWrites != 2 {
		t.Fatalf("enable cleared runtime block: %+v", session.record)
	}
	if err := service.SetResourceEnabled(ctx, actor, 0, false, appsec.RequestMeta{}); !errors.Is(err, appsec.ErrInvalidArgument) || session.enabledWrites != 2 {
		t.Fatalf("invalid ID changed state: error=%v writes=%d", err, session.enabledWrites)
	}
}
