package pdftext

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/requests"

	kb "github.com/zentrola/zentrola/internal/application/knowledge"
)

const (
	// renderDPI 是默认渲染精度；页面较大时按 maxEdge 降低。
	renderDPI = 150
	// minRenderDPI 防止超大页面被缩到无法辨认。
	minRenderDPI = 36
	// maxPNGBytes：PNG 超过它时改用 JPEG，避免超出上游的图片大小限制。
	maxPNGBytes = 4 << 20
	jpegQuality = 85
)

var _ kb.PDFRenderer = (*Extractor)(nil)

// RenderPage 渲染一页并编码成图片：优先 PNG（文字为主的页面更小更清晰），超过 maxPNGBytes 改用 JPEG。
// 透明背景铺成白色。和 Extract 一样在独立的 goroutine 里执行，ctx 结束时终止实例。
func (e *Extractor) RenderPage(ctx context.Context, data []byte, pageNo int, maxEdge int) (kb.PageImage, error) {
	if len(data) == 0 || pageNo < 1 || maxEdge < 1 {
		return kb.PageImage{}, kb.ErrPDFInvalid
	}
	pool, err := e.instancePool()
	if err != nil {
		return kb.PageImage{}, err
	}
	instance, err := pool.GetInstanceWithContext(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return kb.PageImage{}, kb.ErrPDFParseTimeout
		}
		return kb.PageImage{}, fmt.Errorf("get pdf engine instance: %w", err)
	}
	type outcome struct {
		image kb.PageImage
		err   error
	}
	done := make(chan outcome, 1)
	go func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				done <- outcome{err: fmt.Errorf("%w: engine panic", kb.ErrPDFInvalid)}
			}
		}()
		rendered, err := renderPage(instance, data, pageNo-1, maxEdge)
		done <- outcome{rendered, err}
	}()
	select {
	case result := <-done:
		_ = instance.Close()
		return result.image, result.err
	case <-ctx.Done():
		_ = instance.Kill()
		return kb.PageImage{}, kb.ErrPDFParseTimeout
	}
}

func renderPage(instance pdfium.Pdfium, data []byte, index int, maxEdge int) (kb.PageImage, error) {
	document, err := instance.OpenDocument(&requests.OpenDocument{File: &data})
	if err != nil {
		return kb.PageImage{}, translateError(err)
	}
	//nolint:errcheck // pdfium 句柄释放失败无可处理
	defer instance.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: document.Document})
	count, err := instance.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: document.Document})
	if err != nil {
		return kb.PageImage{}, translateError(err)
	}
	if index >= count.PageCount {
		return kb.PageImage{}, fmt.Errorf("%w: page %d out of range", kb.ErrPDFInvalid, index+1)
	}
	size, err := instance.FPDF_GetPageSizeByIndexF(&requests.FPDF_GetPageSizeByIndexF{Document: document.Document, Index: index})
	if err != nil {
		return kb.PageImage{}, translateError(err)
	}
	rendered, err := instance.RenderPageInDPI(&requests.RenderPageInDPI{
		Page: requests.Page{ByIndex: &requests.PageByIndex{Document: document.Document, Index: index}},
		DPI:  renderingDPI(float64(size.Size.Width), float64(size.Size.Height), maxEdge),
	})
	if err != nil {
		return kb.PageImage{}, translateError(err)
	}
	defer rendered.Cleanup()
	return encodePage(rendered.Result.RenderedImage)
}

// renderingDPI 返回不超过 renderDPI、且使长边不超过 maxEdge 像素的精度。页面尺寸单位是 pt（1/72 英寸）。
func renderingDPI(widthPt, heightPt float64, maxEdge int) int {
	longest := max(widthPt, heightPt)
	if longest <= 0 {
		return renderDPI
	}
	dpi := min(renderDPI, int(float64(maxEdge)*72/longest))
	return max(dpi, minRenderDPI)
}

// encodePage 把渲染结果铺到白底上再编码。渲染缓冲区在 Cleanup 后失效，这里先复制出来。
func encodePage(rendered image.Image) (kb.PageImage, error) {
	if rendered == nil {
		return kb.PageImage{}, fmt.Errorf("%w: empty render", kb.ErrPDFInvalid)
	}
	bounds := rendered.Bounds()
	canvas := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	draw.Draw(canvas, canvas.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(canvas, canvas.Bounds(), rendered, bounds.Min, draw.Over)
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, canvas); err != nil {
		return kb.PageImage{}, err
	}
	mediaType := "image/png"
	if buffer.Len() > maxPNGBytes {
		buffer.Reset()
		if err := jpeg.Encode(&buffer, canvas, &jpeg.Options{Quality: jpegQuality}); err != nil {
			return kb.PageImage{}, err
		}
		mediaType = "image/jpeg"
	}
	return kb.PageImage{Data: buffer.Bytes(), MediaType: mediaType, Width: bounds.Dx(), Height: bounds.Dy()}, nil
}
