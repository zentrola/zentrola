package knowledge

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	appsec "github.com/zentrola/zentrola/internal/application/security"
	"github.com/zentrola/zentrola/internal/domain/admin"
	domain "github.com/zentrola/zentrola/internal/domain/knowledge"
	"github.com/zentrola/zentrola/internal/domain/operation"
)

// 文件类型，与 knowledge_file.file_type 的取值一致。
const (
	FileTypeMarkdown = "MARKDOWN"
	FileTypeText     = "TEXT"
	FileTypePDF      = "PDF"
)

const (
	// DefaultUploadMaxBytes 与 DefaultUploadMaxFiles 是未配置时的单个文件大小上限与每次上传的文件数上限。
	DefaultUploadMaxBytes int64 = 10 << 20
	DefaultUploadMaxFiles       = 20
	// MaxFileNameBytes 限制上传文件名的 UTF-8 字节数，不超过 knowledge_file.file_name 的列长度。
	MaxFileNameBytes = 255
	// maxDuplicateHints 是重复提示里最多列出的已有文件数。
	maxDuplicateHints = 5
)

// 单个上传文件被拒绝的原因；同一次上传的其他文件照常处理。
var (
	ErrFileNameInvalid         = errors.New("knowledge file name is invalid")
	ErrFileTypeUnsupported     = errors.New("knowledge file type is not supported")
	ErrFileTooLarge            = errors.New("knowledge file is too large")
	ErrFileEmpty               = errors.New("knowledge file is empty")
	ErrFileInvalidPDF          = errors.New("knowledge file is not a valid PDF")
	ErrFileEncodingUnsupported = errors.New("knowledge file encoding is not supported")
	// ErrTooManyFiles 表示一次上传的文件数超过上限，超出的文件不处理。
	ErrTooManyFiles = errors.New("too many knowledge files in one upload")
)

// 上传结果。
const (
	UploadCreated   = "CREATED"
	UploadDuplicate = "DUPLICATE"
	UploadRejected  = "REJECTED"
)

// File 是知识库文件的视图，不含正文。
type File struct {
	ID              int64      `json:"id,string"`
	KnowledgeBaseID int64      `json:"knowledgeBaseId,string"`
	CategoryID      *int64     `json:"categoryId,string"`
	Status          string     `json:"status"`
	Title           string     `json:"title"`
	FileName        string     `json:"fileName"`
	FileType        string     `json:"fileType" enums:"MARKDOWN,TEXT,PDF"`
	FileSize        int64      `json:"fileSize"`
	FileHash        string     `json:"fileHash"`
	PageCount       *int       `json:"pageCount"`
	ContentSize     *int       `json:"contentSize"`
	SortOrder       int32      `json:"sortOrder"`
	ChunkCount      int        `json:"chunkCount"`
	TokenCount      int        `json:"tokenCount"`
	AttemptCount    int        `json:"attemptCount"`
	LastError       *string    `json:"lastError"`
	ParsedAt        *time.Time `json:"parsedAt"`
	ProcessedAt     *time.Time `json:"processedAt"`
	CreatedAt       time.Time  `json:"createdAt"`
	UpdatedAt       time.Time  `json:"updatedAt"`
}

// DuplicateFile 是重复提示里列出的已有文件。
type DuplicateFile struct {
	ID        int64     `json:"id,string"`
	Title     string    `json:"title"`
	FileName  string    `json:"fileName"`
	CreatedAt time.Time `json:"createdAt"`
}

// UploadOptions 是一次上传共用的选项。
type UploadOptions struct {
	CategoryID *int64
	// AllowDuplicate 为 true 时，同一知识库内已有相同内容的文件也照常保存。
	AllowDuplicate bool
}

// Upload 是一个上传文件的原始文件名与完整内容；调用方读取时须限制在上传上限 + 1 字节以内。
type Upload struct {
	FileName string
	Content  []byte
}

// UploadResult 是单个文件的上传结果。Outcome 为 REJECTED 时 Err 说明原因，由接口层映射为错误码。
type UploadResult struct {
	FileName   string          `json:"fileName"`
	Outcome    string          `json:"outcome" enums:"CREATED,DUPLICATE,REJECTED"`
	File       *File           `json:"file"`
	Duplicates []DuplicateFile `json:"duplicates"`
	Err        error           `json:"-"`
}

// FileRecord 是新建文件记录的完整字段。md/txt 带正文、不带原件；PDF 带原件路径、正文待解析。
type FileRecord struct {
	ID              int64
	KnowledgeBaseID int64
	CategoryID      *int64
	Title           string
	FileName        string
	FileType        string
	FileSize        int64
	FileHash        string
	StorageDriver   *string
	StorageKey      *string
	Content         *string
	ContentHash     *string
	ContentSize     *int
	ParserVersion   *int
}

// UploadLimits 返回单个文件的字节数上限与每次上传的文件数上限，供接口层限制请求体。
func (s *Service) UploadLimits() (maxBytes int64, maxFiles int) {
	return s.uploadMaxBytes, s.uploadMaxFiles
}

// WithUploadLimits 设置上传上限；非正数时保留默认值。
func WithUploadLimits(maxBytes int64, maxFiles int) Option {
	return func(s *Service) {
		if maxBytes > 0 {
			s.uploadMaxBytes = maxBytes
		}
		if maxFiles > 0 {
			s.uploadMaxFiles = maxFiles
		}
	}
}

func fileHash(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

// cleanFileName 只保留路径的最后一段（浏览器和客户端可能带上目录），并校验能安全展示。
func cleanFileName(name string) (string, bool) {
	if index := strings.LastIndexAny(name, `/\`); index >= 0 {
		name = name[index+1:]
	}
	name = strings.TrimSpace(name)
	valid := name != "" && name != "." && name != ".." && len(name) <= MaxFileNameBytes && utf8.ValidString(name) &&
		strings.IndexFunc(name, unicode.IsControl) < 0
	return name, valid
}

func fileTypeOf(name string) (string, bool) {
	switch strings.ToLower(path.Ext(name)) {
	case ".md", ".markdown":
		return FileTypeMarkdown, true
	case ".txt":
		return FileTypeText, true
	case ".pdf":
		return FileTypePDF, true
	}
	return "", false
}

// truncateText 按 UTF-8 字符边界截断到 max 字节以内并去掉首尾空白。
func truncateText(text string, max int) string {
	text = strings.TrimSpace(text)
	if len(text) <= max {
		return text
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return strings.TrimSpace(text[:cut])
}

// fileTitle 依次使用候选标题、去掉扩展名的文件名、完整文件名。
func fileTitle(candidate, name string) string {
	for _, title := range []string{candidate, strings.TrimSuffix(name, path.Ext(name)), name} {
		if title = truncateText(title, MaxArticleTitleBytes); title != "" {
			return title
		}
	}
	return name
}

// prepareUpload 完成不依赖数据库的校验与解析：文件名、类型、大小、PDF 文件头；md/txt 解码正文并取标题。
func (s *Service) prepareUpload(upload Upload) (FileRecord, error) {
	name, ok := cleanFileName(upload.FileName)
	if !ok {
		return FileRecord{}, ErrFileNameInvalid
	}
	fileType, ok := fileTypeOf(name)
	if !ok {
		return FileRecord{}, ErrFileTypeUnsupported
	}
	size := int64(len(upload.Content))
	if size == 0 {
		return FileRecord{}, ErrFileEmpty
	}
	if size > s.uploadMaxBytes {
		return FileRecord{}, ErrFileTooLarge
	}
	record := FileRecord{FileName: name, FileType: fileType, FileSize: size, FileHash: fileHash(upload.Content)}
	if fileType == FileTypePDF {
		if !bytes.HasPrefix(upload.Content, []byte("%PDF-")) {
			return FileRecord{}, ErrFileInvalidPDF
		}
		record.Title = fileTitle("", name)
		return record, nil
	}
	content, err := domain.DecodeText(upload.Content)
	switch {
	case errors.Is(err, domain.ErrEmptyContent):
		return FileRecord{}, ErrFileEmpty
	case err != nil:
		return FileRecord{}, ErrFileEncodingUnsupported
	}
	title := ""
	if fileType == FileTypeMarkdown {
		if title, content = domain.MarkdownTitle(content); strings.TrimSpace(content) == "" {
			return FileRecord{}, ErrFileEmpty
		}
	}
	hash, contentSize, version := contentHash(content), len(content), domain.TextParserVersion
	record.Title = fileTitle(title, name)
	record.Content, record.ContentHash, record.ContentSize, record.ParserVersion = &content, &hash, &contentSize, &version
	return record, nil
}

// UploadFile 保存一个上传文件。返回的 error 只表示整次上传无法继续（参数非法、知识库或分类不存在、依赖不可用）；
// 单个文件不合规或内容重复时返回 nil，原因记录在结果里。
//
// md/txt 的正文直接入库，不保存原件。PDF 在原件路径锁内先写原件、再写记录；没有写入记录且原件此前未被引用时
// 删除刚写入的原件。同一知识库内已有相同内容（file_hash）的文件时，除非 AllowDuplicate，否则返回 DUPLICATE
// 而不保存。新文件进入待处理队列，PDF 的文字由后台任务解析。
func (s *Service) UploadFile(ctx context.Context, actor admin.Identity, knowledgeBaseID int64, options UploadOptions, upload Upload, meta appsec.RequestMeta) (UploadResult, error) {
	if knowledgeBaseID <= 0 || !validOptionalID(options.CategoryID) {
		return UploadResult{}, appsec.ErrInvalidArgument
	}
	record, err := s.prepareUpload(upload)
	if err != nil {
		name, _ := cleanFileName(upload.FileName)
		if name == "" {
			name = upload.FileName
		}
		return UploadResult{FileName: name, Outcome: UploadRejected, Duplicates: []DuplicateFile{}, Err: err}, nil
	}
	if record.ID, err = s.nextID(ctx); err != nil {
		return UploadResult{}, err
	}
	record.KnowledgeBaseID, record.CategoryID = knowledgeBaseID, options.CategoryID
	if record.FileType != FileTypePDF {
		return s.insertFile(ctx, actor, record, options.AllowDuplicate, meta)
	}
	if s.files == nil {
		return UploadResult{}, appsec.ErrUnavailable
	}
	key, driver := StorageKey(knowledgeBaseID, record.FileHash, "pdf"), StorageDriverLocal
	record.StorageKey, record.StorageDriver = &key, &driver
	var result UploadResult
	err = s.store.LockStorageKey(ctx, key, func(referenced bool) error {
		// 同一路径的原件内容由哈希决定，已被引用时重写也是同样的字节，可顺带修复丢失的原件。
		if err := s.files.Put(ctx, key, bytes.NewReader(upload.Content), record.FileSize); err != nil {
			return err
		}
		var insertErr error
		result, insertErr = s.insertFile(ctx, actor, record, options.AllowDuplicate, meta)
		if !referenced && (insertErr != nil || result.Outcome != UploadCreated) {
			cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
			if err := s.files.Delete(cleanupCtx, key); err != nil {
				s.logger.WarnContext(ctx, "knowledge file removal failed", "storage_key", key, "error_code", "KNOWLEDGE_FILE_DELETE_FAILED")
			}
			cancel()
		}
		return insertErr
	})
	return result, err
}

func (s *Service) insertFile(ctx context.Context, actor admin.Identity, record FileRecord, allowDuplicate bool, meta appsec.RequestMeta) (UploadResult, error) {
	result := UploadResult{FileName: record.FileName}
	err := s.store.Write(ctx, actor, func(w Writer) error {
		if _, err := w.LockKnowledgeBase(ctx, record.KnowledgeBaseID); err != nil {
			return err
		}
		if record.CategoryID != nil {
			if _, err := categoryRef(ctx, w, record.KnowledgeBaseID, *record.CategoryID); err != nil {
				return err
			}
		}
		var err error
		if result.Duplicates, err = w.DuplicateFiles(ctx, record.KnowledgeBaseID, record.FileHash, maxDuplicateHints); err != nil {
			return err
		}
		if len(result.Duplicates) > 0 && !allowDuplicate {
			result.Outcome = UploadDuplicate
			return nil
		}
		if err := w.CreateFile(ctx, record, s.businessTime()); err != nil {
			return err
		}
		file, err := w.File(ctx, record.ID)
		if err != nil {
			return err
		}
		result.Outcome, result.File = UploadCreated, &file
		return w.Audit(ctx, Audit{
			Event: operation.KnowledgeFileUpload, Target: TargetKnowledgeFile, ID: record.ID, Name: record.Title,
			After: auditFileUpload(record, len(result.Duplicates) > 0),
		}, meta)
	})
	if err != nil {
		return UploadResult{}, err
	}
	return result, nil
}

// auditFileUpload 只记录文件元数据与哈希，不把正文写入操作日志。
func auditFileUpload(r FileRecord, duplicate bool) map[string]any {
	var category any
	if r.CategoryID != nil {
		category = idString(*r.CategoryID)
	}
	return map[string]any{
		"knowledgeBaseId": idString(r.KnowledgeBaseID), "categoryId": category, "title": r.Title,
		"fileName": r.FileName, "fileType": r.FileType, "fileSize": r.FileSize, "fileHash": r.FileHash,
		"duplicate": duplicate,
	}
}

// FileDetail 是文件详情，含用于预览的正文：md/txt 为解码后的原文，PDF 为解析出的文字（页间以 \f 分隔），
// PDF 尚未解析时为空。FailedPageCount 是 PDF 没能取得文字的页数，这些页面检索不到。
type FileDetail struct {
	File
	Content         *string `json:"content"`
	ContentHash     *string `json:"contentHash"`
	FailedPageCount int     `json:"failedPageCount"`
}

// FilePageView 是 PDF 一页的解析结果，不含文字本身（文字见文件详情的正文）。
type FilePageView struct {
	PageNo        int     `json:"pageNo"`
	Source        string  `json:"source" enums:"TEXT_LAYER,VISION,SKIPPED"`
	Status        string  `json:"status" enums:"DONE,FAILED"`
	TextChars     int     `json:"textChars"`
	GarbledRatio  float64 `json:"garbledRatio"`
	ImageCoverage float64 `json:"imageCoverage"`
	InvisibleText bool    `json:"invisibleText"`
	ContentChars  int     `json:"contentChars"`
	LastError     *string `json:"lastError"`
	ParserVersion int     `json:"parserVersion"`
	// ModelID、ModelCode、ModelName 是转写这一页的视觉模型，没有调用模型时为空；模型已删除时只有 ID。
	ModelID   *int64  `json:"modelId,string"`
	ModelCode *string `json:"modelCode"`
	ModelName *string `json:"modelName"`
	// InputTokens、OutputTokens 是转写这一页消耗的 Token，没有调用模型或上游未返回用量时为空。
	InputTokens  *int64 `json:"inputTokens"`
	OutputTokens *int64 `json:"outputTokens"`
}

// FileFilter 是文件列表的筛选条件；CategoryID 非零时包含其全部子分类，Keyword 同时匹配文件名与标题。
type FileFilter struct {
	CategoryID int64
	Status     string
	FileType   string
	Keyword    string
}

// FileQuery 是传给存储的列表条件；CategoryPath 为空表示不按分类过滤。
type FileQuery struct {
	KnowledgeBaseID int64
	CategoryPath    string
	Status          string
	FileType        string
	Keyword         string
}

func validFileTypeFilter(fileType string) bool {
	switch fileType {
	case "", FileTypeMarkdown, FileTypeText, FileTypePDF:
		return true
	}
	return false
}

// Files 按 ID 倒序分页列出文件，不返回正文。
func (s *Service) Files(ctx context.Context, actor admin.Identity, knowledgeBaseID int64, filter FileFilter, page Page) (PageData[File], error) {
	filter.Keyword = strings.TrimSpace(filter.Keyword)
	if knowledgeBaseID <= 0 || filter.CategoryID < 0 || !validItemStatus(filter.Status) || !validFileTypeFilter(filter.FileType) ||
		page.After < 0 || page.Limit < 1 || !utf8.ValidString(filter.Keyword) || len(filter.Keyword) > MaxArticleTitleBytes {
		return PageData[File]{}, appsec.ErrInvalidArgument
	}
	var result PageData[File]
	err := s.store.Read(ctx, actor, func(r Reader) error {
		exists, err := r.KnowledgeBaseExists(ctx, knowledgeBaseID)
		if err != nil {
			return err
		}
		if !exists {
			return appsec.ErrNotFound
		}
		query := FileQuery{KnowledgeBaseID: knowledgeBaseID, Status: filter.Status, FileType: filter.FileType, Keyword: filter.Keyword}
		if filter.CategoryID > 0 {
			category, err := categoryRef(ctx, r, knowledgeBaseID, filter.CategoryID)
			if err != nil {
				return err
			}
			query.CategoryPath = category.Path
		}
		if result.Items, err = r.Files(ctx, query, page); err != nil {
			return err
		}
		result.Total, err = r.CountFiles(ctx, query)
		return err
	})
	return result, err
}

// File 返回文件详情，含用于预览的正文。
func (s *Service) File(ctx context.Context, actor admin.Identity, id int64) (FileDetail, error) {
	if id <= 0 {
		return FileDetail{}, appsec.ErrInvalidArgument
	}
	var result FileDetail
	err := s.store.Read(ctx, actor, func(r Reader) error {
		var err error
		result, err = r.FileDetail(ctx, id)
		return err
	})
	return result, err
}
