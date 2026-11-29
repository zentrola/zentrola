package postgres

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"log/slog"

	"github.com/zentrola/zentrola/internal/application/health"
	kb "github.com/zentrola/zentrola/internal/application/knowledge"
	appsec "github.com/zentrola/zentrola/internal/application/security"
	"github.com/zentrola/zentrola/internal/domain/admin"
	"github.com/zentrola/zentrola/internal/infrastructure/idgen"
	"github.com/zentrola/zentrola/internal/infrastructure/logging"
	cryptosec "github.com/zentrola/zentrola/internal/infrastructure/security"
	httptransport "github.com/zentrola/zentrola/internal/transport/http"
)

func TestKnowledgeCategoryAndArticleAPI(t *testing.T) {
	ctx, pool, _ := integrationDatabase(t)
	ids := idgen.New(pool)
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
	admins := appsec.NewAdmin(NewSecurityStore(pool, ids), passwords, tokens, admin.LoginPolicy{MaxFailures: 5, LockDuration: 15 * time.Minute})
	if err := admins.Bootstrap(ctx, "admin", "knowledge-test-password"); err != nil {
		t.Fatal(err)
	}
	service := kb.New(NewKnowledgeStore(pool, ids), ids, NewKnowledgeVectorIndexes(pool), kb.WithIndexTaskRunner(func(task func()) { task() }))
	var logs synchronizedLogs
	router := httptransport.NewRouter(logging.New(&logs, "json", slog.LevelInfo), health.New(), httptransport.CORSOptions{}, time.Second, "prod",
		&httptransport.SecurityHandlers{Admin: admins, Knowledge: service})
	token := ""
	type envelope struct {
		Code string          `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	request := func(method, path string, body any, want int) envelope {
		t.Helper()
		var data []byte
		if body != nil {
			data, _ = json.Marshal(body)
		}
		req := httptest.NewRequest(method, path, bytes.NewReader(data))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s: got %d, want %d; body=%s", method, path, rec.Code, want, rec.Body.String())
		}
		var result envelope
		if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	decode := func(e envelope, target any) {
		t.Helper()
		if err := json.Unmarshal(e.Data, target); err != nil {
			t.Fatal(err)
		}
	}
	var login appsec.LoginResult
	decode(request("POST", "/api/v1/auth/login", map[string]string{"username": "admin", "password": "knowledge-test-password"}, 200), &login)
	token = login.Token

	for _, statement := range []string{
		`INSERT INTO model (id,model_code,display_name,model_type,embedding_dimensions,supports_custom_dimensions,max_input_tokens,status,created_by,updated_by,created_at,updated_at)
         VALUES (711,'kb-content-embedding','KB Embedding','EMBEDDING',1024,true,8192,'ACTIVE','system','system',now(),now())`,
		`INSERT INTO provider (id,provider_code,provider_name,provider_type,status,created_by,updated_by,created_at,updated_at)
         VALUES (811,'kb-content-provider','Provider','CUSTOM','ACTIVE','system','system',now(),now())`,
		`INSERT INTO provider_model (id,provider_id,model_id,upstream_model_code,priority,created_by,updated_by,created_at,updated_at)
         VALUES (911,811,711,'',100,'system','system',now(),now())`,
	} {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	var base kb.KnowledgeBase
	decode(request("POST", "/api/v1/knowledge-bases", map[string]any{"name": "制度库", "embeddingModelId": "711", "embeddingDimensions": 1024}, 201), &base)
	basePath := "/api/v1/knowledge-bases/" + strconv.FormatInt(base.ID, 10)
	request("GET", "/api/v1/knowledge-bases/404404/categories", nil, 404)

	createCategory := func(name string, parent *kb.Category, want int) (kb.Category, envelope) {
		t.Helper()
		body := map[string]any{"name": name}
		if parent != nil {
			body["parentId"] = strconv.FormatInt(parent.ID, 10)
		}
		e := request("POST", basePath+"/categories", body, want)
		var category kb.Category
		if want == 201 {
			decode(e, &category)
		}
		return category, e
	}
	a, _ := createCategory("产品", nil, 201)
	b, _ := createCategory("概览", &a, 201)
	c, _ := createCategory("细节", &b, 201)
	d, _ := createCategory("制度", nil, 201)
	if c.Depth != 3 || c.ParentID == nil || *c.ParentID != b.ID {
		t.Fatalf("third level = %+v", c)
	}
	if _, e := createCategory("第四级", &c, 422); e.Code != "KNOWLEDGE_CATEGORY_TOO_DEEP" {
		t.Fatalf("fourth level code = %s", e.Code)
	}
	if _, e := createCategory("概览", &a, 409); e.Code != "KNOWLEDGE_CATEGORY_NAME_EXISTS" {
		t.Fatalf("duplicate name code = %s", e.Code)
	}
	if e := request("POST", basePath+"/categories", map[string]any{"name": "x", "parentId": "404404"}, 404); e.Code != "KNOWLEDGE_CATEGORY_NOT_FOUND" {
		t.Fatalf("missing parent code = %s", e.Code)
	}
	categoryPath := func(category kb.Category) string {
		return "/api/v1/knowledge-categories/" + strconv.FormatInt(category.ID, 10)
	}
	move := func(category kb.Category, parent *kb.Category, want int) envelope {
		t.Helper()
		body := map[string]any{"name": category.Name, "sortOrder": category.SortOrder, "parentId": nil}
		if parent != nil {
			body["parentId"] = strconv.FormatInt(parent.ID, 10)
		}
		return request("PATCH", categoryPath(category), body, want)
	}
	if e := move(a, &c, 422); e.Code != "KNOWLEDGE_CATEGORY_CYCLE" {
		t.Fatalf("cycle code = %s", e.Code)
	}
	if e := move(a, &d, 422); e.Code != "KNOWLEDGE_CATEGORY_TOO_DEEP" {
		t.Fatalf("too deep move code = %s", e.Code)
	}
	// 把“概览”（含“细节”）移到“制度”下，子树路径同步改写。
	move(b, &d, 200)
	var path string
	var depth int16
	if err := pool.QueryRow(ctx, `SELECT path,depth FROM knowledge_category WHERE id=$1`, c.ID).Scan(&path, &depth); err != nil {
		t.Fatal(err)
	}
	if want := "/" + strconv.FormatInt(d.ID, 10) + "/" + strconv.FormatInt(b.ID, 10) + "/" + strconv.FormatInt(c.ID, 10) + "/"; path != want || depth != 3 {
		t.Fatalf("descendant path=%s depth=%d, want %s", path, depth, want)
	}
	// 移为一级分类。
	move(b, nil, 200)
	if err := pool.QueryRow(ctx, `SELECT depth FROM knowledge_category WHERE id=$1`, c.ID).Scan(&depth); err != nil || depth != 2 {
		t.Fatalf("descendant depth after root move = %d err=%v", depth, err)
	}

	// 文章：新建、筛选、修改、切块分类同步、重试、删除。
	var article kb.ArticleDetail
	decode(request("POST", basePath+"/articles", map[string]any{
		"title": "请假制度", "content": "# 请假\r\n需要提前申请", "categoryId": strconv.FormatInt(c.ID, 10),
	}, 201), &article)
	if article.Status != "PENDING" || article.Content != "# 请假\n需要提前申请" || article.CategoryID == nil || *article.CategoryID != c.ID {
		t.Fatalf("article = %+v", article)
	}
	request("POST", basePath+"/articles", map[string]any{"title": "考勤", "content": "打卡", "categoryId": strconv.FormatInt(d.ID, 10)}, 201)
	request("POST", basePath+"/articles", map[string]any{"title": "未分类 100%_", "content": "内容"}, 201)
	if e := request("POST", basePath+"/articles", map[string]any{"title": "x", "content": "y", "categoryId": "404404"}, 404); e.Code != "KNOWLEDGE_CATEGORY_NOT_FOUND" {
		t.Fatalf("missing category code = %s", e.Code)
	}
	request("POST", basePath+"/articles", map[string]any{"title": "x", "content": strings.Repeat("a", kb.MaxArticleBytes+1)}, 400)

	var page struct {
		Items []kb.Article `json:"items"`
		Total int64        `json:"total"`
	}
	decode(request("GET", basePath+"/articles?categoryId="+strconv.FormatInt(b.ID, 10), nil, 200), &page)
	if page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != article.ID {
		t.Fatalf("subtree page = %+v", page)
	}
	decode(request("GET", basePath+"/articles?keyword="+"%25_", nil, 200), &page)
	if page.Total != 1 || page.Items[0].Title != "未分类 100%_" {
		t.Fatalf("keyword page = %+v", page)
	}
	decode(request("GET", basePath+"/articles?status=PENDING&limit=2", nil, 200), &page)
	if page.Total != 3 || len(page.Items) != 2 {
		t.Fatalf("status page = %+v", page)
	}
	request("GET", basePath+"/articles?status=DONE", nil, 400)

	// 模拟 worker 处理完成并写入切块。
	if _, err := pool.Exec(ctx, `UPDATE knowledge_article SET status='READY',chunk_count=1,token_count=10 WHERE id=$1`, article.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO knowledge_chunk (id,knowledge_base_id,knowledge_article_id,category_id,seq,heading_path,content,content_lower,content_hash,token_count,created_at,updated_at)
        VALUES (1401,$1,$2,$3,0,'请假','需要提前申请','需要提前申请',repeat('c',64),10,now(),now())`, base.ID, article.ID, c.ID); err != nil {
		t.Fatal(err)
	}
	articlePath := "/api/v1/knowledge-articles/" + strconv.FormatInt(article.ID, 10)
	var chunks []kb.ChunkView
	decode(request("GET", articlePath+"/chunks", nil, 200), &chunks)
	if len(chunks) != 1 || chunks[0].HeadingPath != "请假" || chunks[0].Embedded {
		t.Fatalf("chunks = %+v", chunks)
	}

	// 只改分类：保持 READY，切块分类同步。
	var updated kb.ArticleDetail
	decode(request("PATCH", articlePath, map[string]any{
		"title": "请假制度", "content": "# 请假\n需要提前申请", "categoryId": strconv.FormatInt(d.ID, 10), "sortOrder": 1,
	}, 200), &updated)
	var chunkCategory int64
	if err := pool.QueryRow(ctx, `SELECT category_id FROM knowledge_chunk WHERE id=1401`).Scan(&chunkCategory); err != nil || chunkCategory != d.ID {
		t.Fatalf("chunk category = %d err=%v", chunkCategory, err)
	}
	if updated.Status != "READY" || updated.SortOrder != 1 {
		t.Fatalf("info update = %+v", updated)
	}
	// 改正文：重新排队，旧切块保留到重新处理完成。
	decode(request("PATCH", articlePath, map[string]any{
		"title": "请假制度", "content": "# 请假\n需要提前三天申请", "categoryId": strconv.FormatInt(d.ID, 10), "sortOrder": 1,
	}, 200), &updated)
	if updated.Status != "PENDING" || updated.ContentHash == article.ContentHash {
		t.Fatalf("content update = %+v", updated)
	}
	request("PATCH", articlePath, map[string]any{"title": "请假制度", "content": "x"}, 400)

	if e := request("POST", articlePath+"/retry", nil, 409); e.Code != "KNOWLEDGE_NOT_RETRYABLE" {
		t.Fatalf("retry pending code = %s", e.Code)
	}
	if _, err := pool.Exec(ctx, `UPDATE knowledge_article SET status='FAILED',attempt_count=5,last_error='boom' WHERE id=$1`, article.ID); err != nil {
		t.Fatal(err)
	}
	var retried kb.ArticleDetail
	decode(request("POST", articlePath+"/retry", nil, 200), &retried)
	if retried.Status != "PENDING" || retried.AttemptCount != 0 || retried.LastError != nil {
		t.Fatalf("retried = %+v", retried)
	}

	// 分类下有文章时不能删除；删除文章后切块级联删除，分类随后可删除。
	if e := request("DELETE", categoryPath(d), nil, 409); e.Code != "KNOWLEDGE_CATEGORY_NOT_EMPTY" {
		t.Fatalf("delete non-empty code = %s", e.Code)
	}
	var categories []kb.Category
	decode(request("GET", basePath+"/categories", nil, 200), &categories)
	if len(categories) != 4 {
		t.Fatalf("categories = %+v", categories)
	}
	for _, category := range categories {
		if category.ID == d.ID && category.ArticleCount != 2 {
			t.Fatalf("category d counts = %+v", category)
		}
	}
	request("DELETE", articlePath, nil, 200)
	request("GET", articlePath, nil, 404)
	var remaining int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM knowledge_chunk WHERE knowledge_article_id=$1`, article.ID).Scan(&remaining); err != nil || remaining != 0 {
		t.Fatalf("chunks remain = %d err=%v", remaining, err)
	}
	request("DELETE", categoryPath(c), nil, 200)
	request("DELETE", categoryPath(c), nil, 404)
	// 删除后同名分类可以重建。
	createCategory("细节", &b, 201)

	var audits int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM operation_log WHERE module='KNOWLEDGE' AND target_type IN ('KNOWLEDGE_CATEGORY','KNOWLEDGE_ARTICLE')`).Scan(&audits); err != nil || audits != 15 {
		t.Fatalf("content audit rows = %d err=%v", audits, err)
	}
}
