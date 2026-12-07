package knowledge

import (
	"context"
	"errors"

	domain "github.com/zentrola/zentrola/internal/domain/knowledge"
)

// PDF 解析失败的原因。除超时外都与文件本身有关，重试也不会成功，直接标记为 FAILED。
var (
	ErrPDFEncrypted    = errors.New("pdf is encrypted")
	ErrPDFInvalid      = errors.New("pdf is damaged or unsupported")
	ErrPDFTooManyPages = errors.New("pdf has too many pages")
	ErrPDFParseTimeout = errors.New("pdf parsing timed out")
)

// PDFExtractor 逐页提取 PDF 的原始文字和判断来源所需的版面指标（图片覆盖率、不可见文字），按页序返回。
// 页数超过 maxPages 时返回 ErrPDFTooManyPages；加密文件返回 ErrPDFEncrypted；无法解析的文件返回 ErrPDFInvalid；
// ctx 结束时中断解析。
type PDFExtractor interface {
	Extract(ctx context.Context, data []byte, maxPages int) ([]domain.PDFPageInput, error)
}

// PageImage 是渲染出的一页图片。
type PageImage struct {
	Data      []byte
	MediaType string
	Width     int
	Height    int
}

// PDFRenderer 把 PDF 的一页（pageNo 从 1 开始）渲染成图片，长边不超过 maxEdge 像素。
// 页码超出范围或文件无法解析时返回 ErrPDFInvalid；ctx 结束时中断渲染。
type PDFRenderer interface {
	RenderPage(ctx context.Context, data []byte, pageNo int, maxEdge int) (PageImage, error)
}
