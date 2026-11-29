package knowledge

import (
	"context"
	"errors"
	"io"
	"strings"
	"time"

	appsec "github.com/zentrola/zentrola/internal/application/security"
	"github.com/zentrola/zentrola/internal/domain/admin"
)

// FileSource 是下载文件所需的记录字段：PDF 读原件，md/txt 返回入库的正文。
type FileSource struct {
	ID            int64
	FileName      string
	FileType      string
	FileHash      string
	StorageDriver *string
	StorageKey    *string
	Content       *string
	ContentHash   *string
	CreatedAt     time.Time
}

// Download 是待发送的文件。Content 由调用方关闭；实现了 io.Seeker 时接口层可支持断点续传与条件请求。
type Download struct {
	FileName    string
	ContentType string
	// ETag 是发送内容的 SHA-256：PDF 为原件哈希，md/txt 为正文哈希。
	ETag    string
	ModTime time.Time
	Content io.ReadCloser
}

// readSeekNopCloser 让入库的正文同时支持 Seek 与 Close。
type readSeekNopCloser struct{ *strings.Reader }

func (readSeekNopCloser) Close() error { return nil }

func downloadContentType(fileType string) string {
	switch fileType {
	case FileTypePDF:
		return "application/pdf"
	case FileTypeMarkdown:
		return "text/markdown; charset=utf-8"
	default:
		return "text/plain; charset=utf-8"
	}
}

// DownloadFile 打开文件供下载：PDF 返回上传时保存的原件（逐字节一致）；md/txt 不保存原件，返回入库的
// UTF-8 正文（换行已统一、front matter 已去掉）。只在读取记录时使用事务，原件在事务外打开。
// 原件不存在时返回 ErrStoredFileMissing。
func (s *Service) DownloadFile(ctx context.Context, actor admin.Identity, id int64) (Download, error) {
	if id <= 0 {
		return Download{}, appsec.ErrInvalidArgument
	}
	var source FileSource
	if err := s.store.Read(ctx, actor, func(r Reader) error {
		var err error
		source, err = r.FileSource(ctx, id)
		return err
	}); err != nil {
		return Download{}, err
	}
	download := Download{FileName: source.FileName, ContentType: downloadContentType(source.FileType), ModTime: source.CreatedAt}
	if source.FileType != FileTypePDF {
		if source.Content == nil || source.ContentHash == nil {
			return Download{}, appsec.ErrUnavailable
		}
		download.ETag, download.Content = *source.ContentHash, readSeekNopCloser{strings.NewReader(*source.Content)}
		return download, nil
	}
	if s.files == nil || source.StorageKey == nil || source.StorageDriver == nil || *source.StorageDriver != StorageDriverLocal {
		return Download{}, appsec.ErrUnavailable
	}
	content, err := s.files.Open(ctx, *source.StorageKey)
	if err != nil {
		if errors.Is(err, ErrStoredFileMissing) {
			s.logger.WarnContext(ctx, "knowledge original file is missing",
				"knowledge_file_id", id, "storage_key", *source.StorageKey, "error_code", "KNOWLEDGE_ORIGINAL_FILE_MISSING")
		}
		return Download{}, err
	}
	download.ETag, download.Content = source.FileHash, content
	return download, nil
}
