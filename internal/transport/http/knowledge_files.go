package http

import (
	"errors"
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
	// @Description 含用于预览的正文：md/txt 为上传时解码后的原文，PDF 为解析出的文字（页间以换页符分隔），PDF 尚未解析时 content 为空。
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
}

// uploadKnowledgeFiles 流式读取 multipart：每读完一个文件就交给用例处理，内存里最多只有一个文件。
// 出错前已处理的文件已经保存；请求格式错误时整体失败，客户端重新上传时会收到重复提示。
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
			securityError(w, r, appsec.ErrInvalidArgument)
			return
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
			securityError(w, r, appsec.ErrInvalidArgument)
			return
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
