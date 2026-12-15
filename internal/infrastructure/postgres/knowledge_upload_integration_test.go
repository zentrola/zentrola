package postgres

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"golang.org/x/text/encoding/simplifiedchinese"

	"github.com/zentrola/zentrola/internal/application/health"
	kb "github.com/zentrola/zentrola/internal/application/knowledge"
	appsec "github.com/zentrola/zentrola/internal/application/security"
	"github.com/zentrola/zentrola/internal/domain/admin"
	localfiles "github.com/zentrola/zentrola/internal/infrastructure/filestore/local"
	"github.com/zentrola/zentrola/internal/infrastructure/idgen"
	"github.com/zentrola/zentrola/internal/infrastructure/logging"
	cryptosec "github.com/zentrola/zentrola/internal/infrastructure/security"
	httptransport "github.com/zentrola/zentrola/internal/transport/http"
)

type uploadPart struct {
	field, name string
	content     []byte
}

func TestKnowledgeFileUploadAPI(t *testing.T) {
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
	files, err := localfiles.New(filepath.Join(t.TempDir(), "knowledge"))
	if err != nil {
		t.Fatal(err)
	}
	if err := files.Check(ctx); err != nil {
		t.Fatal(err)
	}
	service := kb.New(NewKnowledgeStore(pool, ids), ids, NewKnowledgeVectorIndexes(pool), kb.WithFileStore(files), kb.WithUploadLimits(1<<20, 3),
		kb.WithIndexTaskRunner(func(task func()) { task() }))
	var logs synchronizedLogs
	router := httptransport.NewRouter(logging.New(&logs, "json", slog.LevelInfo), health.New(), httptransport.CORSOptions{}, time.Second, "prod",
		&httptransport.SecurityHandlers{Admin: admins, Knowledge: service, KnowledgeUploadReadTimeout: time.Minute})
	token := ""
	type envelope struct {
		Code string          `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	send := func(method, path, contentType string, body []byte, want int) envelope {
		t.Helper()
		req := httptest.NewRequest(method, path, bytes.NewReader(body))
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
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
	request := func(method, path string, body any, want int) envelope {
		t.Helper()
		var data []byte
		if body != nil {
			data, _ = json.Marshal(body)
		}
		return send(method, path, "application/json", data, want)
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
         VALUES (721,'kb-upload-embedding','KB Embedding','EMBEDDING',1024,true,8192,'ACTIVE','system','system',now(),now())`,
		`INSERT INTO provider (id,provider_code,provider_name,provider_type,status,created_by,updated_by,created_at,updated_at)
         VALUES (821,'kb-upload-provider','Provider','CUSTOM','ACTIVE','system','system',now(),now())`,
		`INSERT INTO provider_model (id,provider_id,model_id,upstream_model_code,priority,created_by,updated_by,created_at,updated_at)
         VALUES (921,821,721,'',100,'system','system',now(),now())`,
	} {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	var base kb.KnowledgeBase
	decode(request("POST", "/api/v1/knowledge-bases", map[string]any{"name": "上传库", "embeddingModelId": "721", "embeddingDimensions": 1024}, 201), &base)
	basePath := "/api/v1/knowledge-bases/" + strconv.FormatInt(base.ID, 10)
	var category kb.Category
	decode(request("POST", basePath+"/categories", map[string]any{"name": "手册"}, 201), &category)

	type uploadResponse struct {
		Items []httptransport.KnowledgeUploadItem `json:"items"`
	}
	upload := func(query string, parts []uploadPart, want int) (uploadResponse, envelope) {
		t.Helper()
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		for _, part := range parts {
			var w interface{ Write([]byte) (int, error) }
			var err error
			if part.name == "" {
				w, err = writer.CreateFormField(part.field)
			} else {
				w, err = writer.CreateFormFile(part.field, part.name)
			}
			if err != nil {
				t.Fatal(err)
			}
			_, _ = w.Write(part.content)
		}
		_ = writer.Close()
		e := send("POST", basePath+"/files"+query, writer.FormDataContentType(), body.Bytes(), want)
		var result uploadResponse
		if want == 200 {
			decode(e, &result)
		}
		return result, e
	}
	gbk, _ := simplifiedchinese.GBK.NewEncoder().Bytes([]byte("考勤制度\r\n每天打卡"))
	pdf := []byte("%PDF-1.7\n测试原件")
	sum := sha256.Sum256(pdf)
	pdfKey := "kb/" + strconv.FormatInt(base.ID, 10) + "/" + hex.EncodeToString(sum[:]) + ".pdf"
	pdfPath := filepath.Join(files.Root(), filepath.FromSlash(pdfKey))

	result, _ := upload("?categoryId="+strconv.FormatInt(category.ID, 10), []uploadPart{
		{"files", "员工手册.md", []byte("---\ntitle: 员工手册\n---\n# 第一章\n请假需提前申请")},
		{"files", "考勤.txt", gbk},
		{"files", "制度.pdf", pdf},
	}, 200)
	if len(result.Items) != 3 {
		t.Fatalf("items = %+v", result.Items)
	}
	for _, item := range result.Items {
		if item.Outcome != kb.UploadCreated || item.File == nil || item.File.Status != "PENDING" || item.File.CategoryID == nil || *item.File.CategoryID != category.ID {
			t.Fatalf("item = %+v", item)
		}
	}
	if result.Items[0].File.Title != "员工手册" || result.Items[1].File.Title != "考勤" || result.Items[2].File.Title != "制度" ||
		result.Items[2].File.FileType != "PDF" || result.Items[2].File.ContentSize != nil {
		t.Fatalf("titles/types = %+v", result.Items)
	}
	var content, storageKey *string
	if err := pool.QueryRow(ctx, `SELECT content FROM knowledge_file WHERE id=$1`, result.Items[1].File.ID).Scan(&content); err != nil || content == nil || *content != "考勤制度\n每天打卡" {
		t.Fatalf("gbk content = %v err=%v", content, err)
	}
	if err := pool.QueryRow(ctx, `SELECT storage_key FROM knowledge_file WHERE id=$1`, result.Items[2].File.ID).Scan(&storageKey); err != nil || storageKey == nil || *storageKey != pdfKey {
		t.Fatalf("pdf storage key = %v err=%v", storageKey, err)
	}
	if data, err := os.ReadFile(pdfPath); err != nil || !bytes.Equal(data, pdf) {
		t.Fatalf("stored original = %q err=%v", data, err)
	}

	pdfID := result.Items[2].File.ID
	// 重复内容：未确认时不保存；确认后保存并共用同一原件。
	result, _ = upload("", []uploadPart{{"files", "副本.pdf", pdf}, {"files", "a.docx", []byte("x")}, {"files", "坏.pdf", []byte("nope")}}, 200)
	if result.Items[0].Outcome != kb.UploadDuplicate || len(result.Items[0].Duplicates) != 1 || result.Items[0].Duplicates[0].ID != pdfID {
		t.Fatalf("duplicate = %+v", result.Items[0])
	}
	if result.Items[1].Outcome != kb.UploadRejected || result.Items[1].Error == nil || result.Items[1].Error.Code != "KNOWLEDGE_FILE_TYPE_UNSUPPORTED" ||
		result.Items[2].Error == nil || result.Items[2].Error.Code != "KNOWLEDGE_FILE_INVALID_PDF" {
		t.Fatalf("rejections = %+v", result.Items[1:])
	}
	result, _ = upload("?allowDuplicate=true", []uploadPart{{"files", "副本.pdf", pdf}}, 200)
	if result.Items[0].Outcome != kb.UploadCreated || len(result.Items[0].Duplicates) != 1 {
		t.Fatalf("allowed duplicate = %+v", result.Items[0])
	}
	var shared int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM knowledge_file WHERE storage_key=$1`, pdfKey).Scan(&shared); err != nil || shared != 2 {
		t.Fatalf("records sharing original = %d err=%v", shared, err)
	}

	// 列表：不返回正文，按分类子树、类型与关键字筛选；详情含正文。
	var page struct {
		Items []kb.File `json:"items"`
		Total int64     `json:"total"`
	}
	decode(request("GET", basePath+"/files?categoryId="+strconv.FormatInt(category.ID, 10), nil, 200), &page)
	if page.Total != 3 || len(page.Items) != 3 {
		t.Fatalf("category page = %+v", page)
	}
	decode(request("GET", basePath+"/files?fileType=PDF&limit=1", nil, 200), &page)
	if page.Total != 2 || len(page.Items) != 1 {
		t.Fatalf("pdf page = %+v", page)
	}
	decode(request("GET", basePath+"/files?keyword=员工", nil, 200), &page)
	if page.Total != 1 || page.Items[0].Title != "员工手册" {
		t.Fatalf("keyword page = %+v", page)
	}
	request("GET", basePath+"/files?fileType=DOCX", nil, 400)
	var detail kb.FileDetail
	decode(request("GET", "/api/v1/knowledge-files/"+strconv.FormatInt(page.Items[0].ID, 10), nil, 200), &detail)
	if detail.Content == nil || *detail.Content != "# 第一章\n请假需提前申请" || detail.ContentHash == nil {
		t.Fatalf("markdown detail = %+v", detail)
	}
	decode(request("GET", "/api/v1/knowledge-files/"+strconv.FormatInt(pdfID, 10), nil, 200), &detail)
	if detail.Content != nil || detail.FileType != "PDF" {
		t.Fatalf("pdf detail = %+v", detail)
	}
	request("GET", "/api/v1/knowledge-files/404404", nil, 404)

	// 下载：md 返回入库正文，PDF 返回原件；支持 Range 与 If-None-Match。
	download := func(id int64, headers map[string]string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest("GET", "/api/v1/knowledge-files/"+strconv.FormatInt(id, 10)+"/download", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		for key, value := range headers {
			req.Header.Set(key, value)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("download %d: got %d, want %d; body=%s", id, rec.Code, want, rec.Body.String())
		}
		return rec
	}
	rec := download(page.Items[0].ID, nil, 200)
	if rec.Body.String() != "# 第一章\n请假需提前申请" || rec.Header().Get("Content-Type") != "text/markdown; charset=utf-8" ||
		rec.Header().Get("Content-Disposition") != `attachment; filename="____.md"; filename*=UTF-8''%E5%91%98%E5%B7%A5%E6%89%8B%E5%86%8C.md` {
		t.Fatalf("markdown download headers=%v body=%q", rec.Header(), rec.Body.String())
	}
	rec = download(pdfID, nil, 200)
	etag := rec.Header().Get("ETag")
	if !bytes.Equal(rec.Body.Bytes(), pdf) || rec.Header().Get("Content-Type") != "application/pdf" ||
		etag != `"`+hex.EncodeToString(sum[:])+`"` || rec.Header().Get("Accept-Ranges") != "bytes" {
		t.Fatalf("pdf download headers=%v", rec.Header())
	}
	if rec = download(pdfID, map[string]string{"Range": "bytes=0-4"}, 206); rec.Body.String() != "%PDF-" {
		t.Fatalf("range body = %q", rec.Body.String())
	}
	download(pdfID, map[string]string{"If-None-Match": etag}, 304)
	if err := os.Remove(pdfPath); err != nil {
		t.Fatal(err)
	}
	if rec = download(pdfID, nil, 404); !bytes.Contains(rec.Body.Bytes(), []byte("KNOWLEDGE_ORIGINAL_FILE_MISSING")) {
		t.Fatalf("missing original body = %s", rec.Body.String())
	}
	if err := os.WriteFile(pdfPath, pdf, 0o640); err != nil {
		t.Fatal(err)
	}
	download(404404, nil, 404)

	// 修改信息：内容不变，移动分类时切块的分类同步更新。
	markdownID := page.Items[0].ID
	markdownPath := "/api/v1/knowledge-files/" + strconv.FormatInt(markdownID, 10)
	if _, err := pool.Exec(ctx, `INSERT INTO knowledge_chunk (id,knowledge_base_id,knowledge_file_id,category_id,seq,content,content_lower,content_hash,token_count,created_at,updated_at)
VALUES (5101,$1,$2,$3,0,'请假需提前申请','请假需提前申请',repeat('c',64),10,now(),now())`, base.ID, markdownID, category.ID); err != nil {
		t.Fatal(err)
	}
	var updatedFile kb.File
	decode(request("PATCH", markdownPath, map[string]any{"title": "员工手册（新版）", "categoryId": nil, "sortOrder": 2}, 200), &updatedFile)
	if updatedFile.Title != "员工手册（新版）" || updatedFile.CategoryID != nil || updatedFile.SortOrder != 2 || updatedFile.Status != "PENDING" {
		t.Fatalf("updated file = %+v", updatedFile)
	}
	var chunkCategory *int64
	if err := pool.QueryRow(ctx, `SELECT category_id FROM knowledge_chunk WHERE id=5101`).Scan(&chunkCategory); err != nil || chunkCategory != nil {
		t.Fatalf("chunk category = %v err=%v", chunkCategory, err)
	}
	request("PATCH", markdownPath, map[string]any{"title": "x"}, 400)
	if e := request("PATCH", markdownPath, map[string]any{"title": "x", "categoryId": "404404", "sortOrder": 0}, 404); e.Code != "KNOWLEDGE_CATEGORY_NOT_FOUND" {
		t.Fatalf("missing category code = %s", e.Code)
	}

	// 切块：PDF 切块带页码。
	pdfPath2 := "/api/v1/knowledge-files/" + strconv.FormatInt(pdfID, 10)
	var pdfChunks []kb.ChunkView
	decode(request("GET", pdfPath2+"/chunks", nil, 200), &pdfChunks)
	if len(pdfChunks) != 0 {
		t.Fatalf("unprocessed pdf chunks = %+v", pdfChunks)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO knowledge_chunk (id,knowledge_base_id,knowledge_file_id,seq,page_start,page_end,content,content_lower,content_hash,token_count,created_at,updated_at)
VALUES (5102,$1,$2,0,3,4,'第三页','第三页',repeat('d',64),5,now(),now())`, base.ID, pdfID); err != nil {
		t.Fatal(err)
	}
	decode(request("GET", pdfPath2+"/chunks", nil, 200), &pdfChunks)
	if len(pdfChunks) != 1 || pdfChunks[0].PageStart == nil || *pdfChunks[0].PageStart != 3 || *pdfChunks[0].PageEnd != 4 {
		t.Fatalf("pdf chunks = %+v", pdfChunks)
	}
	request("GET", "/api/v1/knowledge-files/404404/chunks", nil, 404)

	// 重试：只有 FAILED 可以重试。
	if e := request("POST", pdfPath2+"/retry", nil, 409); e.Code != "KNOWLEDGE_NOT_RETRYABLE" {
		t.Fatalf("retry pending code = %s", e.Code)
	}
	if _, err := pool.Exec(ctx, `UPDATE knowledge_file SET status='FAILED',attempt_count=5,last_error='未识别到文字' WHERE id=$1`, pdfID); err != nil {
		t.Fatal(err)
	}
	var retried kb.File
	decode(request("POST", pdfPath2+"/retry", nil, 200), &retried)
	if retried.Status != "PENDING" || retried.AttemptCount != 0 || retried.LastError != nil {
		t.Fatalf("retried = %+v", retried)
	}

	// 删除：共用的原件在仍被引用时保留；md 删除后切块级联删除。
	request("DELETE", pdfPath2, nil, 200)
	request("GET", pdfPath2, nil, 404)
	if _, err := os.Stat(pdfPath); err != nil {
		t.Fatalf("shared original removed while another file uses it: %v", err)
	}
	request("DELETE", markdownPath, nil, 200)
	request("DELETE", markdownPath, nil, 404)
	var remainingChunks int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM knowledge_chunk WHERE id IN (5101,5102)`).Scan(&remainingChunks); err != nil || remainingChunks != 0 {
		t.Fatalf("chunks remain after file deletion: %d err=%v", remainingChunks, err)
	}

	// 超过文件数上限的文件不处理。
	result, _ = upload("", []uploadPart{{"files", "1.md", []byte("一")}, {"files", "2.md", []byte("二")}, {"files", "3.md", []byte("三")}, {"files", "4.md", []byte("四")}}, 200)
	if len(result.Items) != 4 || result.Items[3].Error == nil || result.Items[3].Error.Code != "KNOWLEDGE_UPLOAD_TOO_MANY_FILES" {
		t.Fatalf("too many files = %+v", result.Items)
	}
	// 超出的文件把请求体撑过上限（单个 1 MiB × 3 个 + 1 MiB）：已保存的文件照常返回，出错处记为文件过多，不再整体失败。
	big := bytes.Repeat([]byte("a"), 900<<10)
	result, _ = upload("", []uploadPart{
		{"files", "5.md", []byte("五")}, {"files", "6.md", []byte("六")}, {"files", "7.md", []byte("七")},
		{"files", "8.md", big}, {"files", "9.md", big}, {"files", "10.md", big}, {"files", "11.md", big}, {"files", "12.md", big},
	}, 200)
	if len(result.Items) < 4 || result.Items[0].Outcome != "CREATED" || result.Items[2].Outcome != "CREATED" {
		t.Fatalf("saved files missing from partial result: %+v", result.Items)
	}
	if last := result.Items[len(result.Items)-1]; last.Outcome != "REJECTED" || last.Error == nil || last.Error.Code != "KNOWLEDGE_UPLOAD_TOO_MANY_FILES" {
		t.Fatalf("body limit result = %+v", last)
	}
	// 整个请求失败的情况。
	if _, e := upload("?categoryId=404404", []uploadPart{{"files", "x.md", []byte("x")}}, 404); e.Code != "KNOWLEDGE_CATEGORY_NOT_FOUND" {
		t.Fatalf("missing category code = %s", e.Code)
	}
	upload("", []uploadPart{{"note", "", []byte("x")}}, 400)
	upload("", nil, 400)
	upload("?unknown=1", []uploadPart{{"files", "x.md", []byte("x")}}, 400)
	send("POST", basePath+"/files", "application/json", []byte(`{}`), 400)
	send("POST", "/api/v1/knowledge-bases/404404/files", "multipart/form-data; boundary=x", []byte("--x\r\nContent-Disposition: form-data; name=\"files\"; filename=\"a.md\"\r\n\r\na\r\n--x--\r\n"), 404)

	// 之前 7 次成功上传，加上部分成功的那次请求里保存的 3 个文件。
	var audits int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM operation_log WHERE operation_type='KNOWLEDGE_FILE_UPLOAD'`).Scan(&audits); err != nil || audits != 10 {
		t.Fatalf("upload audit rows = %d err=%v", audits, err)
	}
	// 删除知识库后清理原件。
	request("DELETE", basePath, nil, 200)
	if _, err := os.Stat(pdfPath); !os.IsNotExist(err) {
		t.Fatalf("original remains after knowledge base deletion: %v", err)
	}
}
