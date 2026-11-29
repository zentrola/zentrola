package gateway

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"
	"time"

	domainquota "github.com/zentrola/zentrola/internal/domain/quota"
)

type knowledgeQuotaStoreStub struct {
	embeddingStoreStub
	quota     KnowledgeQuota
	err       error
	principal int64
	base      int64
}

func (s *knowledgeQuotaStoreStub) ResolveKnowledgeQuota(_ context.Context, principalID, knowledgeBaseID int64) (KnowledgeQuota, error) {
	s.principal, s.base = principalID, knowledgeBaseID
	return s.quota, s.err
}

type quotaAdmissionStub struct {
	allowed bool
	err     error
	scopes  []domainquota.Scope
}

func (s *quotaAdmissionStub) Check(_ context.Context, scopes []domainquota.Scope, _ time.Time) (domainquota.Decision, error) {
	s.scopes = scopes
	return domainquota.Decision{Allowed: s.allowed}, s.err
}

func TestEmbedForCallerChargesCallerAndChecksQuota(t *testing.T) {
	scopes := []domainquota.Scope{{Type: domainquota.Principal, ID: 41, Limit: 100}, {Type: domainquota.Group, ID: 6, Limit: 50}}
	tests := []struct {
		name       string
		caller     int64
		admission  *quotaAdmissionStub
		storeErr   error
		wantErr    error
		wantCalls  int
		wantEvent  int64
		wantGroups []int64
	}{
		{"system caller skips quota", 0, &quotaAdmissionStub{}, nil, nil, 1, 99, nil},
		{"member within quota", 41, &quotaAdmissionStub{allowed: true}, nil, nil, 1, 41, []int64{6, 8}},
		{"member over quota", 41, &quotaAdmissionStub{allowed: false}, nil, ErrBudgetExceeded, 0, 0, nil},
		{"quota check failure", 41, &quotaAdmissionStub{err: errors.New("redis down")}, nil, ErrUnavailable, 0, 0, nil},
		{"quota resolve failure", 41, &quotaAdmissionStub{allowed: true}, ErrUnavailable, ErrUnavailable, 0, 0, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			upstream := upstreamFunc(func(context.Context, Route, Request, []byte) (*Response, error) {
				calls++
				return jsonResponse(http.StatusOK, embeddingResponse(1, 3, "4")), nil
			})
			store := &knowledgeQuotaStoreStub{
				embeddingStoreStub: embeddingStoreStub{target: EmbeddingTarget{SystemPrincipalID: 99, ModelCode: "kb", EmbeddingDimensions: 3, Routes: embedRoutes(11)}},
				quota:              KnowledgeQuota{Scopes: scopes, GroupIDs: []int64{6, 8}},
				err:                tc.storeErr,
			}
			recorder := &usageRecorder{}
			service := New(store, failoverCipher{}, upstream, WithUsageSubmitter(recorder), WithTokenQuotaAdmission(tc.admission))
			_, err := service.Embed(context.Background(), EmbedRequest{ModelID: 7, Inputs: []string{"问题"}, Dimensions: 3, KnowledgeBaseID: 88, CallerPrincipalID: tc.caller})
			if !errors.Is(err, tc.wantErr) || calls != tc.wantCalls {
				t.Fatalf("err=%v calls=%d", err, calls)
			}
			if tc.wantErr != nil {
				if len(recorder.events) != 0 {
					t.Fatalf("rejected call recorded usage: %+v", recorder.events)
				}
				return
			}
			if tc.caller != 0 && (store.principal != tc.caller || store.base != 88 || !slices.Equal(tc.admission.scopes, scopes)) {
				t.Fatalf("resolved principal=%d base=%d scopes=%v", store.principal, store.base, tc.admission.scopes)
			}
			if len(recorder.events) != 1 || recorder.events[0].PrincipalID != tc.wantEvent ||
				!slices.Equal(recorder.events[0].QuotaGroupIDs, tc.wantGroups) || recorder.events[0].KnowledgeBaseID != 88 {
				t.Fatalf("events=%+v", recorder.events)
			}
		})
	}
}

func TestEmbedRejectsNegativeCaller(t *testing.T) {
	service, store, _ := newEmbedService(t, EmbeddingTarget{SystemPrincipalID: 99}, nil)
	_, err := service.Embed(context.Background(), EmbedRequest{ModelID: 7, Inputs: []string{"x"}, Dimensions: 3, KnowledgeBaseID: 88, CallerPrincipalID: -1})
	if !errors.Is(err, ErrInvalid) || store.resolved != 0 {
		t.Fatalf("err=%v resolved=%d", err, store.resolved)
	}
}
