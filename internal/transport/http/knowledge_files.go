package http

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	kb "github.com/zentrola/zentrola/internal/application/knowledge"
	mgmt "github.com/zentrola/zentrola/internal/application/management"
	appsec "github.com/zentrola/zentrola/internal/application/security"
)

// knowledgeUploadOverhead 是 multipart 边界与各段头部的余量，加在“单个文件上限 × 文件数上限”之上。
const knowledgeUploadOverhead int64 = 1 << 20

// knowledgeUploadField 是 multipart 表单里文件字段的名称，可以重复出现多次。
const knowledgeUploadField = "files"

// UploadErrorResponse 是被拒绝文件的原因，code 与普通接口的错误码一致。
type UploadErrorResponse struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// KnowledgeUploadItem 是单个文件的上传结果。outcome=CREATED 时 file 为新文件；DUPLICATE 表示同一知识库已有相同内容
// 的文件而未保存，确认后带 allowDuplicate=true 重新上传；REJECTED 时 error 说明原因。duplicates 列出相同内容的已有文件。
type KnowledgeUploadItem struct {
	FileName   string               `json:"fileName"`
	Outcome    string               `json:"outcome" enums:"CREATED,DUPLICATE,REJECTED"`
	File       *kb.File             `json:"file"`
	Duplicates []kb.DuplicateFile   `json:"duplicates"`
	Error      *UploadErrorResponse `json:"error"`
}

type KnowledgeUploadResponse struct {
	Items []KnowledgeUploadItem `json:"items"`
}

func knowledgeUploadItem(result kb.UploadResult) KnowledgeUploadItem {
	item := KnowledgeUploadItem{FileName: result.FileName, Outcome: result.Outcome, File: result.File, Duplicates: result.Duplicates}
	if item.Duplicates == nil {
		item.Duplicates = []kb.DuplicateFile{}
	}
	if result.Err != nil {
		_, code, message := applicationErrorStatus(result.Err)
		item.Error = &UploadErrorResponse{Code: code, Message: message}
	}
	return item
}

// knowledgeUploadOptions 解析查询参数 categoryId 与 allowDuplicate，每个最多出现一次，不接受其他参数。
func knowledgeUploadOptions(r *http.Request) (kb.UploadOptions, error) {
	var options kb.UploadOptions
	for name, values := range r.URL.Query() {
		if len(values) != 1 {
			return options, appsec.ErrInvalidArgument
		}
		value := strings.TrimSpace(values[0])
		switch name {
		case "categoryId":
			id, err := positiveID(value)
			if err != nil {
				return options, err
			}
			options.CategoryID = &id
		case "allowDuplicate":
			allow, err := strconv.ParseBool(value)
			if err != nil {
				return options, appsec.ErrInvalidArgument
			}
			options.AllowDuplicate = allow
		default:
			return options, appsec.ErrInvalidArgument
		}
	}
	return options, nil
}

func (s *SecurityHandlers) mountKnowledgeFileRoutes(r chi.Router) {
	// @Summary 上传文件
	// @Tags 知识库
	// @Description 以 multipart/form-data 上传一个或多个 .md、.markdown、.txt、.pdf 文件，表单只接受重复出现的 files 字段；单个文件默认不超过 10 MiB，每次默认最多 20 个（KNOWLEDGE_UPLOAD_MAX_BYTES、KNOWLEDGE_UPLOAD_MAX_FILES）。逐个文件处理并返回结果：md/txt 按 UTF-8 或 GBK 解码后正文入库，不保存原件，Markdown 标题依次取 front matter 的 title、第一个一级标题、文件名；PDF 校验 %PDF- 文件头后按文件哈希保存原件，文字由后台任务解析。同一知识库已有相同内容的文件时返回 DUPLICATE 而不保存，确认后带 allowDuplicate=true 重新上传。知识库或分类不存在时整个请求失败。
	// @Accept multipart/form-data
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "知识库 ID"
	// @Param categoryId query string false "目标分类 ID；不传表示未分类"
	// @Param allowDuplicate query bool false "已有相同内容的文件时仍然保存"
	// @Param files formData file true "上传的文件，可重复多次"
	// @Success 200 {object} response{data=KnowledgeUploadResponse}
	// @Failure 400,401,404,503 {object} response
	// @Router /api/v1/knowledge-bases/{id}/files [post]
	r.Post("/knowledge-bases/{id}/files", s.uploadKnowledgeFiles)
	k := s.Knowledge
	// @Summary 文件列表
	// @Tags 知识库
	// @Description 按 ID 倒序分页，不返回正文；按分类筛选时包含其全部子分类，关键字同时匹配文件名和标题。
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "知识库 ID"
	// @Param categoryId query string false "分类 ID（含子分类）"
	// @Param status query string false "处理状态" Enums(PENDING,PROCESSING,READY,FAILED)
	// @Param fileType query string false "文件类型" Enums(MARKDOWN,TEXT,PDF)
	// @Param keyword query string false "文件名或标题关键字"
	// @Param after query string false "上一页最后一条的 ID"
	// @Param limit query int false "每页条数，1～100，默认 50"
	// @Success 200 {object} response{data=PageResponse[kb.File]}
	// @Failure 400,401,404,503 {object} response
	// @Router /api/v1/knowledge-bases/{id}/files [get]
	r.Get("/knowledge-bases/{id}/files", listEndpoint(func(req *http.Request, page mgmt.Page) (mgmt.PageData[kb.File], error) {
		id, err := routeID(req, "id")
		if err != nil {
			return mgmt.PageData[kb.File]{}, err
		}
		query := req.URL.Query()
		filter := kb.FileFilter{
			Status: strings.TrimSpace(query.Get("status")), FileType: strings.TrimSpace(query.Get("fileType")),
			Keyword: strings.TrimSpace(query.Get("keyword")),
		}
		if value := strings.TrimSpace(query.Get("categoryId")); value != "" {
			if filter.CategoryID, err = positiveID(value); err != nil {
				return mgmt.PageData[kb.File]{}, err
			}
		}
		return knowledgePageData(k.Files(req.Context(), adminFrom(req), id, filter, knowledgePage(page)))
	}, func(value kb.File) int64 { return value.ID }, "categoryId", "status", "fileType", "keyword"))
	// @Summary 文件详情
	// @Tags 知识库
	// @Description 含用于预览的正文：md/txt 为上传时解码后的原文，PDF 为解析出的文字（页间以换页符分隔），PDF 尚未解析时 content 为空。failedPageCount 是 PDF 没能取得文字的页数，这些页面检索不到，逐页原因见 /pages。
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "文件 ID"
	// @Success 200 {object} response{data=kb.FileDetail}
	// @Failure 400,401,404,503 {object} response
	// @Router /api/v1/knowledge-files/{id} [get]
	r.Get("/knowledge-files/{id}", idHandler(func(w http.ResponseWriter, req *http.Request, id int64) {
		data, err := k.File(req.Context(), adminFrom(req), id)
		adminResult(w, req, http.StatusOK, data, err)
	}))
	// @Summary 下载文件
	// @Tags 知识库
	// @Description PDF 返回上传时保存的原件（逐字节一致）；md/txt 不保存原件，返回入库的 UTF-8 正文（换行已统一、front matter 已去掉）。以附件形式返回，文件名按 RFC 5987 编码；支持 Range 断点续传与 If-None-Match 条件请求，ETag 为所返回内容的 SHA-256。原件丢失时返回 KNOWLEDGE_ORIGINAL_FILE_MISSING，通常是多实例未共享 KNOWLEDGE_FILE_DIR。
	// @Produce application/pdf,text/markdown,text/plain,json
	// @Security AdminBearer
	// @Param id path string true "文件 ID"
	// @Success 200 {file} file "文件内容"
	// @Success 206 {file} file "按 Range 返回的部分内容"
	// @Failure 400,401,404,503 {object} response
	// @Router /api/v1/knowledge-files/{id}/download [get]
	r.Get("/knowledge-files/{id}/download", idHandler(func(w http.ResponseWriter, req *http.Request, id int64) {
		download, err := k.DownloadFile(req.Context(), adminFrom(req), id)
		if err != nil {
			securityError(w, req, err)
			return
		}
		defer download.Content.Close()
		serveDownload(w, req, download)
	}))
	// @Summary 修改文件信息
	// @Tags 知识库
	// @Description 按完整字段修改标题、分类和排序：categoryId 为空表示未分类。文件内容只读，要改内容请删除后重新上传；修改后不重新处理，移动分类时同步更新切块的分类。
	// @Accept json
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "文件 ID"
	// @Param body body KnowledgeFileUpdateRequest true "文件字段"
	// @Success 200 {object} response{data=kb.File}
	// @Failure 400,401,404,409,503 {object} response
	// @Router /api/v1/knowledge-files/{id} [patch]
	r.Patch("/knowledge-files/{id}", idBodyHandler(func(w http.ResponseWriter, req *http.Request, id int64, input KnowledgeFileUpdateRequest) {
		data, err := k.UpdateFile(req.Context(), adminFrom(req), id, input.input(), requestMeta(req))
		adminResult(w, req, http.StatusOK, data, err)
	}))
	// @Summary 重试失败的文件
	// @Tags 知识库
	// @Description 只有 FAILED 的文件可以重试：重新排队，尝试次数清零；PDF 还没有解析出文字时会重新解析。扫描件、加密或损坏的 PDF 重试仍会失败，应删除后换文件重新上传。
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "文件 ID"
	// @Success 200 {object} response{data=kb.File}
	// @Failure 400,401,404,409,503 {object} response
	// @Router /api/v1/knowledge-files/{id}/retry [post]
	r.Post("/knowledge-files/{id}/retry", idHandler(func(w http.ResponseWriter, req *http.Request, id int64) {
		data, err := k.RetryFile(req.Context(), adminFrom(req), id, requestMeta(req))
		adminResult(w, req, http.StatusOK, data, err)
	}))
	// @Summary 重新解析 PDF
	// @Tags 知识库
	// @Description 只有 READY 或 FAILED 的 PDF 可以重新解析：清空正文后重新排队，由后台任务按知识库当前的视觉模型重新解析、切块和向量化。onlyFailedPages 为 true 时复用已由视觉模型转写成功的页面，只重做失败的页面；为 false 时全部页面重新解析和转写。旧切块保留到新结果写回时整体替换，期间仍可检索。
	// @Accept json
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "文件 ID"
	// @Param body body KnowledgeFileReparseRequest true "重新解析范围"
	// @Success 200 {object} response{data=kb.File}
	// @Failure 400,401,404,409,503 {object} response
	// @Router /api/v1/knowledge-files/{id}/reparse [post]
	r.Post("/knowledge-files/{id}/reparse", idBodyHandler(func(w http.ResponseWriter, req *http.Request, id int64, input KnowledgeFileReparseRequest) {
		data, err := k.ReparseFile(req.Context(), adminFrom(req), id, input.OnlyFailedPages, requestMeta(req))
		adminResult(w, req, http.StatusOK, data, err)
	}))
	// @Summary 删除文件
	// @Tags 知识库
	// @Description 物理删除文件记录及其切块，不可恢复；PDF 原件在没有其他文件记录共用时一并删除。
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "文件 ID"
	// @Success 200 {object} response
	// @Failure 400,401,404,503 {object} response
	// @Router /api/v1/knowledge-files/{id} [delete]
	r.Delete("/knowledge-files/{id}", deleteEndpoint(k.DeleteFile))
	// @Summary 文件切块
	// @Tags 知识库
	// @Description 按顺序返回文件当前的全部切块，PDF 切块带起止页码，用于排查切块与向量化结果；不返回向量值。
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "文件 ID"
	// @Success 200 {object} response{data=[]kb.ChunkView}
	// @Failure 400,401,404,503 {object} response
	// @Router /api/v1/knowledge-files/{id}/chunks [get]
	r.Get("/knowledge-files/{id}/chunks", idHandler(func(w http.ResponseWriter, req *http.Request, id int64) {
		data, err := k.FileChunks(req.Context(), adminFrom(req), id)
		adminResult(w, req, http.StatusOK, data, err)
	}))
	// @Summary PDF 逐页解析结果
	// @Tags 知识库
	// @Description 按页码返回 PDF 每页的文字来源（TEXT_LAYER=文字层、VISION=扫描页或乱码页，需要多模态模型转写、SKIPPED=空白页）、处理状态、判断指标和取得的字数，用于排查哪些页面检索不到。md/txt 文件和此前按旧规则解析的 PDF 返回空列表。
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "文件 ID"
	// @Success 200 {object} response{data=[]kb.FilePageView}
	// @Failure 400,401,404,503 {object} response
	// @Router /api/v1/knowledge-files/{id}/pages [get]
	r.Get("/knowledge-files/{id}/pages", idHandler(func(w http.ResponseWriter, req *http.Request, id int64) {
		data, err := k.FilePages(req.Context(), adminFrom(req), id)
		adminResult(w, req, http.StatusOK, data, err)
	}))
}

// KnowledgeFileUpdateRequest 是修改文件信息的完整字段；categoryId 为空表示未分类。
type KnowledgeFileUpdateRequest struct {
	Title      string `json:"title" binding:"required"`
	CategoryID *int64 `json:"categoryId,string"`
	SortOrder  *int32 `json:"sortOrder" binding:"required"`
}

func (r *KnowledgeFileUpdateRequest) Normalize() { r.Title = strings.TrimSpace(r.Title) }

func (r KnowledgeFileUpdateRequest) Valid() bool { return r.SortOrder != nil }

func (r KnowledgeFileUpdateRequest) input() kb.FileInput {
	return kb.FileInput{Title: r.Title, CategoryID: r.CategoryID, SortOrder: *r.SortOrder}
}

var _ requestPayload = (*KnowledgeFileUpdateRequest)(nil)

// KnowledgeFileReparseRequest 是重新解析 PDF 的范围：onlyFailedPages 为 true 时只重做失败的页面。
type KnowledgeFileReparseRequest struct {
	OnlyFailedPages bool `json:"onlyFailedPages"`
}

func (*KnowledgeFileReparseRequest) Normalize() {}

func (KnowledgeFileReparseRequest) Valid() bool { return true }

var _ requestPayload = (*KnowledgeFileReparseRequest)(nil)

// serveDownload 以附件形式发送文件。内容可 Seek 时交给 http.ServeContent 处理 Range、If-None-Match 等条件请求，
// 并在 Linux 上走 sendfile；否则直接复制。
func serveDownload(w http.ResponseWriter, r *http.Request, download kb.Download) {
	header := w.Header()
	header.Set("Content-Type", download.ContentType)
	header.Set("Content-Disposition", attachmentDisposition(download.FileName))
	header.Set("X-Content-Type-Options", "nosniff")
	// 管理端文件不进入共享缓存；浏览器每次都按 ETag 重新验证。
	header.Set("Cache-Control", "private, no-cache")
	if download.ETag != "" {
		header.Set("ETag", `"`+download.ETag+`"`)
	}
	if seeker, ok := download.Content.(io.ReadSeeker); ok {
		http.ServeContent(w, r, "", download.ModTime, seeker)
		return
	}
	if !download.ModTime.IsZero() {
		header.Set("Last-Modified", download.ModTime.UTC().Format(http.TimeFormat))
	}
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = io.Copy(w, download.Content)
	}
}

// attachmentDisposition 生成兼容新旧客户端的 Content-Disposition：filename 为只含安全 ASCII 的回退名，
// filename* 按 RFC 5987 以 UTF-8 百分号编码完整文件名。
func attachmentDisposition(name string) string {
	var fallback, encoded strings.Builder
	for _, r := range name {
		switch {
		case r < 0x20 || r > 0x7e || r == '"' || r == '\\' || r == '%' || r == ';':
			fallback.WriteByte('_')
		default:
			fallback.WriteRune(r)
		}
	}
	for _, b := range []byte(name) {
		if isRFC5987AttrChar(b) {
			encoded.WriteByte(b)
		} else {
			fmt.Fprintf(&encoded, "%%%02X", b)
		}
	}
	return `attachment; filename="` + fallback.String() + `"; filename*=UTF-8''` + encoded.String()
}

// isRFC5987AttrChar 判断字节是否属于 RFC 5987 的 attr-char，可在 filename* 中原样出现。
func isRFC5987AttrChar(b byte) bool {
	switch {
	case b >= 'a' && b <= 'z', b >= 'A' && b <= 'Z', b >= '0' && b <= '9':
		return true
	}
	return strings.IndexByte("!#$&+-.^_`|~", b) >= 0
}

// uploadKnowledgeFiles 流式读取 multipart：每读完一个文件就交给用例处理，内存里最多只有一个文件。
// 一个文件都还没处理时，请求格式错误按整体失败返回；已经保存过文件后读取出错（例如超出请求体上限），
// 不再整体失败，而是返回已有结果并把出错的文件记为 REJECTED，避免客户端看不到已保存的文件、重传后全是重复提示。
func (s *SecurityHandlers) uploadKnowledgeFiles(w http.ResponseWriter, r *http.Request) {
	k := s.Knowledge
	id, err := routeID(r, "id")
	if err != nil {
		securityError(w, r, err)
		return
	}
	options, err := knowledgeUploadOptions(r)
	if err != nil {
		securityError(w, r, err)
		return
	}
	maxBytes, maxFiles := k.UploadLimits()
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes*int64(maxFiles)+knowledgeUploadOverhead)
	if s.KnowledgeUploadReadTimeout > 0 {
		_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(s.KnowledgeUploadReadTimeout))
	}
	reader, err := r.MultipartReader()
	if err != nil {
		securityError(w, r, appsec.ErrInvalidArgument)
		return
	}
	items := []KnowledgeUploadItem{}
	count := 0
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			if len(items) == 0 {
				securityError(w, r, appsec.ErrInvalidArgument)
				return
			}
			items = append(items, knowledgeUploadItem(kb.UploadResult{Outcome: kb.UploadRejected, Err: uploadReadError(err, count, maxFiles)}))
			break
		}
		if part.FormName() != knowledgeUploadField || part.FileName() == "" {
			_ = part.Close()
			securityError(w, r, appsec.ErrInvalidArgument)
			return
		}
		count++
		if count > maxFiles {
			items = append(items, knowledgeUploadItem(kb.UploadResult{FileName: part.FileName(), Outcome: kb.UploadRejected, Err: kb.ErrTooManyFiles}))
			_ = part.Close()
			continue
		}
		// 多读 1 字节，用于判断是否超过上限；超限的文件由用例拒绝，剩余内容在读取下一段时丢弃。
		content, err := io.ReadAll(io.LimitReader(part, maxBytes+1))
		name := part.FileName()
		_ = part.Close()
		if err != nil {
			if len(items) == 0 {
				securityError(w, r, appsec.ErrInvalidArgument)
				return
			}
			items = append(items, knowledgeUploadItem(kb.UploadResult{FileName: name, Outcome: kb.UploadRejected, Err: uploadReadError(err, count, maxFiles)}))
			break
		}
		result, err := k.UploadFile(r.Context(), adminFrom(r), id, options, kb.Upload{FileName: name, Content: content}, requestMeta(r))
		if err != nil {
			if len(items) == 0 {
				securityError(w, r, err)
				return
			}
			// 已有文件保存成功时不再整体失败，把原因记在这个文件上。
			result = kb.UploadResult{FileName: name, Outcome: kb.UploadRejected, Err: err}
		}
		items = append(items, knowledgeUploadItem(result))
	}
	if count == 0 {
		securityError(w, r, appsec.ErrInvalidArgument)
		return
	}
	adminResult(w, r, http.StatusOK, KnowledgeUploadResponse{Items: items}, nil)
}

// uploadReadError 说明读取上传请求中途失败的原因：超出请求体上限时，文件数已超限报文件过多，否则报文件过大；
// 其他读取错误按请求格式错误处理。
func uploadReadError(err error, count, maxFiles int) error {
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge) && count >= maxFiles:
		return kb.ErrTooManyFiles
	case errors.As(err, &tooLarge):
		return kb.ErrFileTooLarge
	default:
		return appsec.ErrInvalidArgument
	}
}

var knowledgeFileErrorMappings = []applicationErrorMapping{
	{kb.ErrFileNameInvalid, http.StatusBadRequest, "KNOWLEDGE_FILE_NAME_INVALID", "The file name is empty, too long, or contains control characters."},
	{kb.ErrFileTypeUnsupported, http.StatusUnsupportedMediaType, "KNOWLEDGE_FILE_TYPE_UNSUPPORTED", "Only .md, .markdown, .txt, and .pdf files are supported."},
	{kb.ErrFileTooLarge, http.StatusRequestEntityTooLarge, "KNOWLEDGE_FILE_TOO_LARGE", "The file exceeds the upload size limit."},
	{kb.ErrFileEmpty, http.StatusBadRequest, "KNOWLEDGE_FILE_EMPTY", "The file has no content."},
	{kb.ErrFileInvalidPDF, http.StatusBadRequest, "KNOWLEDGE_FILE_INVALID_PDF", "The file is not a valid PDF."},
	{kb.ErrFileEncodingUnsupported, http.StatusBadRequest, "KNOWLEDGE_FILE_ENCODING_UNSUPPORTED", "Text files must be encoded in UTF-8 or GBK."},
	{kb.ErrTooManyFiles, http.StatusBadRequest, "KNOWLEDGE_UPLOAD_TOO_MANY_FILES", "Too many files in one upload."},
	{kb.ErrStoredFileMissing, http.StatusNotFound, "KNOWLEDGE_ORIGINAL_FILE_MISSING", "The original file is missing. Check that KNOWLEDGE_FILE_DIR is shared by all instances."},
}
