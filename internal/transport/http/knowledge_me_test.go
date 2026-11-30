package http

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/zentrola/zentrola/internal/application/health"
	kb "github.com/zentrola/zentrola/internal/application/knowledge"
	appsec "github.com/zentrola/zentrola/internal/application/security"
	"github.com/zentrola/zentrola/internal/domain/principal"
)

type callerKnowledgeReader struct {
	allowed map[int64]bool
	base    kb.KnowledgeBase
	asked   []int64
}

func (r *callerKnowledgeReader) KnowledgeBase(_ context.Context, id int64) (kb.KnowledgeBase, error) {
	base := r.base
	base.ID = id
	return base, nil
}
func (r *callerKnowledgeReader) Categories(context.Context, int64) ([]kb.Category, error) {
	parent := int64(3)
	return []kb.Category{{ID: 3, Depth: 1, Name: "制度"}, {ID: 4, ParentID: &parent, Depth: 2, Name: "考勤"}}, nil
}
func (r *callerKnowledgeReader) CategoryRef(context.Context, int64) (kb.CategoryRecord, error) {
	return kb.CategoryRecord{}, appsec.ErrNotFound
}
func (r *callerKnowledgeReader) CategorySubtreeIDs(context.Context, int64, string) ([]int64, error) {
	return nil, nil
}
func (r *callerKnowledgeReader) AccessibleKnowledgeBases(_ context.Context, principalID int64) ([]kb.AccessibleKnowledgeBase, error) {
	r.asked = append(r.asked, principalID)
	return []kb.AccessibleKnowledgeBase{{ID: 9, Name: "员工手册", Status: kb.StatusReady}}, nil
}
func (r *callerKnowledgeReader) KnowledgeBaseAccessible(_ context.Context, principalID, id int64) (bool, error) {
	r.asked = append(r.asked, principalID)
	return r.allowed[id], nil
}

type callerKnowledgeStore struct{ reader *callerKnowledgeReader }

func (s callerKnowledgeStore) ReadAsCaller(_ context.Context, fn func(kb.CallerReader) error) error {
	return fn(s.reader)
}

type callerSearchStore struct{}

func (callerSearchStore) VectorSearch(context.Context, kb.VectorQuery) ([]kb.VectorMatch, error) {
	return []kb.VectorMatch{{ID: 70, Distance: 0.1}}, nil
}
func (callerSearchStore) KeywordSearch(context.Context, kb.KeywordQuery) ([]int64, error) {
	return []int64{70}, nil
}
func (callerSearchStore) SearchChunks(_ context.Context, ids []int64) ([]kb.SearchChunk, error) {
	article := int64(5)
	return []kb.SearchChunk{{ID: ids[0], ArticleID: &article, Title: "请假制度", HeadingPath: "请假 > 年假", Content: "年假 5 天"}}, nil
}

type callerEmbedder struct {
	err    error
	caller int64
}

func (e *callerEmbedder) Embed(_ context.Context, input kb.EmbedInput) ([][]float32, error) {
	e.caller = input.CallerPrincipalID
	if e.err != nil {
		return nil, e.err
	}
	return [][]float32{{0.1, 0.2}}, nil
}

func callerKnowledgeRouter(principalType string, reader *callerKnowledgeReader, embedder *callerEmbedder) http.Handler {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	keys := appsec.NewKeys(&selfUsageKeyStore{identity: appsec.PrincipalIdentity{ID: 42, AccessKeyID: 7, Type: principal.Type(principalType)}}, nil)
	service := kb.New(nil, nil, nil, kb.WithCallerStore(callerKnowledgeStore{reader}), kb.WithSearch(callerSearchStore{}, embedder))
	return NewRouter(logger, health.New(), CORSOptions{}, time.Second, "prod", &SecurityHandlers{Keys: keys, Knowledge: service})
}

func callerKnowledgeRequest(router http.Handler, method, path, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Authorization", "Bearer vk-"+base64.RawURLEncoding.EncodeToString(make([]byte, 32)))
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

func TestCallerKnowledgeRoutes(t *testing.T) {
	newReader := func() *callerKnowledgeReader {
		return &callerKnowledgeReader{
			allowed: map[int64]bool{9: true},
			base:    kb.KnowledgeBase{Status: kb.StatusReady, EmbeddingModelID: 2, EmbeddingDimensions: 2, EmbeddingVersion: 1, MaxVectorDistance: 0.5},
		}
	}
	tests := []struct {
		name      string
		principal string
		method    string
		path      string
		body      string
		embedErr  error
		status    int
		code      string
		contains  []string
		excludes  []string
	}{
		{name: "member lists", principal: "MEMBER", method: http.MethodGet, path: "/api/v1/me/knowledge-bases",
			status: http.StatusOK, contains: []string{`"name":"员工手册"`, `"id":"9"`}},
		{name: "application lists", principal: "APPLICATION", method: http.MethodGet, path: "/api/v1/me/knowledge-bases",
			status: http.StatusOK, contains: []string{`"id":"9"`}},
		{name: "system principal rejected", principal: "SYSTEM", method: http.MethodGet, path: "/api/v1/me/knowledge-bases",
			status: http.StatusUnauthorized},
		{name: "unknown query rejected", principal: "MEMBER", method: http.MethodGet, path: "/api/v1/me/knowledge-bases?limit=5",
			status: http.StatusBadRequest},
		{name: "categories", principal: "MEMBER", method: http.MethodGet, path: "/api/v1/me/knowledge-bases/9/categories",
			status: http.StatusOK, contains: []string{`"parentId":"3"`, `"name":"考勤"`}, excludes: []string{"articleCount"}},
		{name: "categories without access", principal: "MEMBER", method: http.MethodGet, path: "/api/v1/me/knowledge-bases/10/categories",
			status: http.StatusNotFound, code: "NOT_FOUND"},
		{name: "search", principal: "APPLICATION", method: http.MethodPost, path: "/api/v1/me/knowledge-bases/9/search",
			body: `{"query":"年假有几天","topK":3}`, status: http.StatusOK,
			contains: []string{`"title":"请假制度"`, `"sourceId":"5"`, `"mode":"HYBRID"`},
			excludes: []string{"vectorDistance", "keywordRank", "timing", "keywords"}},
		{name: "search without access", principal: "MEMBER", method: http.MethodPost, path: "/api/v1/me/knowledge-bases/10/search",
			body: `{"query":"年假"}`, status: http.StatusNotFound, code: "NOT_FOUND"},
		{name: "search over quota", principal: "MEMBER", method: http.MethodPost, path: "/api/v1/me/knowledge-bases/9/search",
			body: `{"query":"年假"}`, embedErr: &kb.EmbedError{Message: "quota", Err: kb.ErrQuotaExceeded},
			status: http.StatusTooManyRequests, code: "BUDGET_EXCEEDED"},
		{name: "search invalid topK", principal: "MEMBER", method: http.MethodPost, path: "/api/v1/me/knowledge-bases/9/search",
			body: `{"query":"年假","topK":21}`, status: http.StatusBadRequest},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			reader, embedder := newReader(), &callerEmbedder{err: tc.embedErr}
			recorder := callerKnowledgeRequest(callerKnowledgeRouter(tc.principal, reader, embedder), tc.method, tc.path, tc.body)
			body := recorder.Body.String()
			if recorder.Code != tc.status {
				t.Fatalf("status=%d body=%s", recorder.Code, body)
			}
			if tc.code != "" {
				var envelope struct{ Code string }
				if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil || envelope.Code != tc.code {
					t.Fatalf("code=%q err=%v body=%s", envelope.Code, err, body)
				}
			}
			for _, want := range tc.contains {
				if !strings.Contains(body, want) {
					t.Fatalf("body misses %s: %s", want, body)
				}
			}
			for _, unwanted := range tc.excludes {
				if strings.Contains(body, unwanted) {
					t.Fatalf("body exposes %s: %s", unwanted, body)
				}
			}
			for _, principalID := range reader.asked {
				if principalID != 42 {
					t.Fatalf("access checked for principal %d", principalID)
				}
			}
			if tc.method == http.MethodPost && tc.status == http.StatusOK && embedder.caller != 42 {
				t.Fatalf("embedding charged to %d", embedder.caller)
			}
		})
	}
}
