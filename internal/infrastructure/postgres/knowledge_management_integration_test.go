package postgres

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/zentrola/zentrola/internal/application/health"
	kb "github.com/zentrola/zentrola/internal/application/knowledge"
	appsec "github.com/zentrola/zentrola/internal/application/security"
	"github.com/zentrola/zentrola/internal/domain/admin"
	"github.com/zentrola/zentrola/internal/infrastructure/idgen"
	"github.com/zentrola/zentrola/internal/infrastructure/logging"
	cryptosec "github.com/zentrola/zentrola/internal/infrastructure/security"
	httptransport "github.com/zentrola/zentrola/internal/transport/http"
)

func TestKnowledgeBaseManagementAPI(t *testing.T) {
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
		var reader *bytes.Reader
		if body == nil {
			reader = bytes.NewReader(nil)
		} else {
			data, _ := json.Marshal(body)
			reader = bytes.NewReader(data)
		}
		req := httptest.NewRequest(method, path, reader)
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
	request("GET", "/api/v1/knowledge-bases", nil, 401)
	var login appsec.LoginResult
	decode(request("POST", "/api/v1/auth/login", map[string]string{"username": "admin", "password": "knowledge-test-password"}, 200), &login)
	token = login.Token

	for _, statement := range []string{
		`INSERT INTO model (id,model_code,display_name,model_type,embedding_dimensions,supports_custom_dimensions,max_input_tokens,status,created_by,updated_by,created_at,updated_at)
         VALUES (701,'kb-embedding','KB Embedding','EMBEDDING',1024,true,8192,'ACTIVE','system','system',now(),now()),
                (703,'kb-shared-embedding','Shared Embedding','EMBEDDING',1024,false,8192,'ACTIVE','system','system',now(),now())`,
		`INSERT INTO model (id,model_code,display_name,status,created_by,updated_by,created_at,updated_at)
         VALUES (702,'kb-chat','KB Chat','ACTIVE','system','system',now(),now())`,
		`INSERT INTO provider (id,provider_code,provider_name,provider_type,status,created_by,updated_by,created_at,updated_at)
         VALUES (801,'kb-provider-a','Provider A','CUSTOM','ACTIVE','system','system',now(),now()),
                (802,'kb-provider-b','Provider B','CUSTOM','ACTIVE','system','system',now(),now())`,
		`INSERT INTO provider_model (id,provider_id,model_id,upstream_model_code,priority,created_by,updated_by,created_at,updated_at)
         VALUES (901,801,701,'',100,'system','system',now(),now()),(902,801,702,'',100,'system','system',now(),now()),
                (903,801,703,'',100,'system','system',now(),now()),(904,802,703,'',100,'system','system',now(),now())`,
	} {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}

	create := func(name string, modelID string, dimensions int, want int) envelope {
		return request("POST", "/api/v1/knowledge-bases", map[string]any{
			"name": name, "description": "公司制度", "embeddingModelId": modelID, "embeddingDimensions": dimensions,
		}, want)
	}
	if e := create("制度库", "702", 1024, 409); e.Code != "KNOWLEDGE_EMBEDDING_MODEL_UNAVAILABLE" {
		t.Fatalf("chat model code = %s", e.Code)
	}
	if e := create("制度库", "703", 1024, 409); e.Code != "KNOWLEDGE_EMBEDDING_MODEL_UNAVAILABLE" {
		t.Fatalf("multi-provider model code = %s", e.Code)
	}
	create("制度库", "701", 1536, 400)
	create("制度库", "404404", 1024, 404)

	var created kb.KnowledgeBase
	decode(create("制度库", "701", 1024, 201), &created)
	if created.Status != "READY" || created.ChunkTargetTokens != 400 || created.ChunkMaxTokens != 800 || created.ChunkOverlapTokens != 50 ||
		created.EmbeddingVersion != 1 || created.EmbeddingModelCode != "kb-embedding" {
		t.Fatalf("created = %+v", created)
	}
	path := "/api/v1/knowledge-bases/" + strconv.FormatInt(created.ID, 10)
	indexExists := func(version int) bool {
		t.Helper()
		var exists bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
WHERE n.nspname=current_schema() AND c.relname=$1)`, knowledgeVectorIndexName(created.ID, int32(version))).Scan(&exists); err != nil {
			t.Fatal(err)
		}
		return exists
	}
	if !indexExists(1) {
		t.Fatal("vector index was not created with the knowledge base")
	}
	// 检索设置：阈值默认 0.5，修改后持久化且不触发重新处理；重排序模型必须是可用的 RERANK 模型。三次实际修改各写一条审计。
	if created.MaxVectorDistance != kb.DefaultMaxVectorDistance || created.RerankModelID != nil {
		t.Fatalf("created retrieval = %v, %v", created.MaxVectorDistance, created.RerankModelID)
	}
	var tuned kb.KnowledgeBase
	patch := func(name string, retrieval map[string]any, want int) envelope {
		return request("PATCH", path, map[string]any{"name": name, "description": "公司制度", "retrieval": retrieval}, want)
	}
	decode(patch("制度库", map[string]any{"rerankModelId": nil, "maxVectorDistance": 0.65}, 200), &tuned)
	if tuned.MaxVectorDistance != 0.65 || tuned.EmbeddingVersion != 1 || tuned.Status != "READY" {
		t.Fatalf("tuned = %+v", tuned)
	}
	patch("制度库", map[string]any{"rerankModelId": nil, "maxVectorDistance": 2.5}, 400)
	patch("制度库", map[string]any{"rerankModelId": nil}, 400)
	if e := patch("制度库", map[string]any{"rerankModelId": "701", "maxVectorDistance": 0.65}, 409); e.Code != "KNOWLEDGE_RERANK_MODEL_UNAVAILABLE" {
		t.Fatalf("embedding model as rerank code = %s", e.Code)
	}
	// 重排序模型只映射到没有 API Key 凭证的服务商时不可选；名称与检索设置在同一事务中，失败时名称也不变。
	for _, statement := range []string{
		`INSERT INTO model (id,model_code,display_name,model_type,status,created_by,updated_by,created_at,updated_at)
         VALUES (704,'kb-rerank','KB Rerank','RERANK','ACTIVE','system','system',now(),now())`,
		`INSERT INTO provider_model (id,provider_id,model_id,upstream_model_code,priority,created_by,updated_by,created_at,updated_at)
         VALUES (905,802,704,'',100,'system','system',now(),now())`,
		`INSERT INTO provider_endpoint (provider_id,protocol_type,base_url,created_by,updated_by,created_at,updated_at)
         VALUES (802,'OPENAI','https://rerank.example.com/v1','system','system',now(),now())`,
	} {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if e := patch("改名失败", map[string]any{"rerankModelId": "704", "maxVectorDistance": 0.65}, 409); e.Code != "KNOWLEDGE_RERANK_MODEL_UNAVAILABLE" {
		t.Fatalf("rerank model without api key code = %s", e.Code)
	}
	decode(request("GET", path, nil, 200), &tuned)
	if tuned.Name != "制度库" || tuned.RerankModelID != nil {
		t.Fatalf("failed update partly saved: %+v", tuned)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO provider_credential (
             id,provider_id,resource_name,credential_ciphertext,credential_nonce,key_version,
             auth_type,auth_adapter,created_by,updated_by,created_at,updated_at
         ) VALUES (961,802,'Rerank Key',decode(repeat('00',32),'hex'),decode(repeat('00',12),'hex'),1,
             'API_KEY','OPENAI','system','system',now(),now())`); err != nil {
		t.Fatal(err)
	}
	decode(patch("制度库", map[string]any{"rerankModelId": "704", "maxVectorDistance": 0.5}, 200), &tuned)
	if tuned.RerankModelID == nil || *tuned.RerankModelID != 704 || tuned.MaxVectorDistance != 0.5 {
		t.Fatalf("rerank with api key = %+v", tuned)
	}
	decode(patch("制度库", map[string]any{"rerankModelId": nil, "maxVectorDistance": 0.5}, 200), &tuned)
	if e := create("制度库", "701", 1024, 409); e.Code != "KNOWLEDGE_BASE_NAME_EXISTS" {
		t.Fatalf("duplicate name code = %s", e.Code)
	}

	var page struct {
		Items []kb.KnowledgeBase `json:"items"`
		Total int64              `json:"total"`
	}
	decode(request("GET", "/api/v1/knowledge-bases?status=READY&limit=10", nil, 200), &page)
	if page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != created.ID {
		t.Fatalf("list = %+v", page)
	}
	request("GET", "/api/v1/knowledge-bases?status=UNKNOWN", nil, 400)

	var updated kb.KnowledgeBase
	decode(request("PATCH", path, map[string]string{"name": "人事制度库", "description": "员工手册"}, 200), &updated)
	if updated.Name != "人事制度库" || updated.Description != "员工手册" {
		t.Fatalf("updated = %+v", updated)
	}

	// 模拟已处理完成的文章与切块，验证预估与重新处理。
	for _, statement := range []string{
		`INSERT INTO knowledge_article (id,status,knowledge_base_id,title,content,content_hash,byte_size,chunk_count,token_count,embedding_version,next_attempt_at,created_by,updated_by,created_at,updated_at)
         VALUES (1201,'READY',$1,'请假制度','请假需要提前申请',repeat('a',64),24,1,30,1,now(),'admin:1','admin:1',now(),now())`,
		`INSERT INTO knowledge_chunk (id,knowledge_base_id,knowledge_article_id,seq,content,content_lower,content_hash,token_count,embedding,embedding_version,embedding_model_id,created_at,updated_at)
         VALUES (1301,$1,1201,0,'请假需要提前申请','请假需要提前申请',repeat('c',64),30,('['||array_to_string(array_fill(0.1::real, ARRAY[1024]), ',')||']')::vector,1,701,now(),now())`,
	} {
		if _, err := pool.Exec(ctx, statement, created.ID); err != nil {
			t.Fatal(err)
		}
	}
	newConfig := map[string]any{"embeddingModelId": "701", "embeddingDimensions": 512, "chunkTargetTokens": 400, "chunkMaxTokens": 800, "chunkOverlapTokens": 50}
	var estimate kb.ReindexEstimate
	decode(request("POST", path+"/reindex-estimate", newConfig, 200), &estimate)
	if !estimate.EmbeddingChanged || estimate.ChunkingChanged || estimate.ArticleCount != 1 || estimate.ChunkCount != 1 || estimate.EstimatedTokens != 30 {
		t.Fatalf("estimate = %+v", estimate)
	}
	request("POST", path+"/reindex-estimate", map[string]any{"embeddingModelId": "701", "embeddingDimensions": 512, "chunkTargetTokens": 400, "chunkMaxTokens": 800}, 400)

	create("名称冲突库", "701", 1024, 201)
	newConfig["info"] = map[string]string{"name": "名称冲突库", "description": "不能部分保存"}
	if e := request("POST", path+"/reconfigure", newConfig, 409); e.Code != "KNOWLEDGE_BASE_NAME_EXISTS" {
		t.Fatalf("combined update duplicate name code = %s", e.Code)
	}
	var unchanged kb.KnowledgeBase
	decode(request("GET", path, nil, 200), &unchanged)
	if unchanged.Name != updated.Name || unchanged.EmbeddingVersion != 1 || unchanged.ChunkCount != 1 || unchanged.Status != "READY" {
		t.Fatalf("failed combined update did not roll back: %+v", unchanged)
	}
	newConfig["info"] = map[string]string{"name": "更新后的人事制度库", "description": "更新后的说明"}
	var reconfigured kb.KnowledgeBase
	decode(request("POST", path+"/reconfigure", newConfig, 200), &reconfigured)
	if reconfigured.Status != "REINDEXING" || reconfigured.EmbeddingVersion != 2 || reconfigured.ChunkConfigVersion != 1 ||
		reconfigured.EmbeddingDimensions != 512 || reconfigured.ReindexStartedAt == nil || reconfigured.ChunkCount != 0 || reconfigured.PendingCount != 1 ||
		reconfigured.Name != "更新后的人事制度库" || reconfigured.Description != "更新后的说明" {
		t.Fatalf("reconfigured = %+v", reconfigured)
	}
	var articleStatus string
	var chunkCount int32
	if err := pool.QueryRow(ctx, `SELECT status,chunk_count FROM knowledge_article WHERE id=1201`).Scan(&articleStatus, &chunkCount); err != nil || articleStatus != "PENDING" || chunkCount != 0 {
		t.Fatalf("article after reconfigure: status=%s chunks=%d err=%v", articleStatus, chunkCount, err)
	}
	if indexExists(1) || !indexExists(2) {
		t.Fatal("vector indexes were not swapped to the new version")
	}

	if e := request("POST", path+"/status", map[string]string{"status": "DISABLED"}, 409); e.Code != "KNOWLEDGE_BASE_STATE_CONFLICT" {
		t.Fatalf("disable while reindexing code = %s", e.Code)
	}
	// 模拟 worker 处理完成。
	if _, err := pool.Exec(ctx, `UPDATE knowledge_base SET status='READY',reindex_started_at=NULL WHERE id=$1`, created.ID); err != nil {
		t.Fatal(err)
	}
	var disabled kb.KnowledgeBase
	decode(request("POST", path+"/status", map[string]string{"status": "DISABLED"}, 200), &disabled)
	if disabled.Status != "DISABLED" {
		t.Fatalf("disabled = %+v", disabled)
	}
	newConfig["embeddingDimensions"] = 256
	if e := request("POST", path+"/reconfigure", newConfig, 409); e.Code != "KNOWLEDGE_BASE_STATE_CONFLICT" {
		t.Fatalf("reconfigure disabled code = %s", e.Code)
	}

	var audits int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM operation_log WHERE module='KNOWLEDGE' AND target_type='KNOWLEDGE_BASE' AND target_id=$1`, created.ID).Scan(&audits); err != nil || audits != 8 {
		t.Fatalf("knowledge audit rows = %d err=%v", audits, err)
	}

	request("DELETE", path, nil, 200)
	request("GET", path, nil, 404)
	request("DELETE", path, nil, 404)
	var remaining int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM knowledge_article WHERE knowledge_base_id=$1`, created.ID).Scan(&remaining); err != nil || remaining != 0 {
		t.Fatalf("articles remain after delete: %d err=%v", remaining, err)
	}
	if indexExists(2) {
		t.Fatal("vector index remains after delete")
	}
	// 删除后名称可以复用。
	create("制度库", "701", 1024, 201)

	t.Run("name and status filter across pages", func(t *testing.T) {
		var first, second, inactive kb.KnowledgeBase
		decode(create("pdf_入门", "701", 1024, 201), &first)
		decode(create("PDF_进阶", "701", 1024, 201), &second)
		create("PDFX不匹配", "701", 1024, 201)
		decode(create("PDF_已停用", "701", 1024, 201), &inactive)
		request("POST", "/api/v1/knowledge-bases/"+strconv.FormatInt(inactive.ID, 10)+"/status", map[string]string{"status": "DISABLED"}, 200)

		var result struct {
			Items      []kb.KnowledgeBase `json:"items"`
			Total      int64              `json:"total"`
			NextCursor *string            `json:"nextCursor"`
		}
		query := "/api/v1/knowledge-bases?keyword=+pDf_+&status=READY&limit=1"
		decode(request("GET", query, nil, 200), &result)
		if result.Total != 2 || len(result.Items) != 1 || result.Items[0].ID != second.ID ||
			result.NextCursor == nil || *result.NextCursor != strconv.FormatInt(second.ID, 10) {
			t.Fatalf("first page = %+v", result)
		}
		decode(request("GET", query+"&after="+*result.NextCursor, nil, 200), &result)
		if result.Total != 2 || len(result.Items) != 1 || result.Items[0].ID != first.ID || result.NextCursor != nil {
			t.Fatalf("second page = %+v", result)
		}
	})
}
