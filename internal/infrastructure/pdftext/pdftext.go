// Package pdftext 用 pdfium（Chrome 的 PDF 引擎，编译为 WebAssembly 后由 wazero 执行）逐页提取 PDF 文字和版面指标。
// 纯 Go 实现，不需要 cgo 和系统库；引擎在第一次解析时才加载，不拖慢服务启动。
package pdftext

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/enums"
	pdfiumerrors "github.com/klippa-app/go-pdfium/errors"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/webassembly"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"

	kb "github.com/zentrola/zentrola/internal/application/knowledge"
	domain "github.com/zentrola/zentrola/internal/domain/knowledge"
)

// Extractor 实现 knowledge.PDFExtractor。实例池大小即最大并发解析数。
type Extractor struct {
	maxInstances int
	logger       *slog.Logger

	mu     sync.Mutex
	pool   pdfium.Pool
	closed bool
}

var _ kb.PDFExtractor = (*Extractor)(nil)

// New 创建提取器；maxInstances 小于 1 时按 1 处理。
func New(maxInstances int, logger *slog.Logger) *Extractor {
	if logger == nil {
		logger = slog.Default()
	}
	return &Extractor{maxInstances: max(maxInstances, 1), logger: logger}
}

// instancePool 第一次调用时加载引擎；加载失败时下次再试。
func (e *Extractor) instancePool() (pdfium.Pool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil, errors.New("pdf extractor is closed")
	}
	if e.pool != nil {
		return e.pool, nil
	}
	started := time.Now()
	pool, err := webassembly.Init(webassembly.Config{
		MinIdle: 0, MaxIdle: e.maxInstances, MaxTotal: e.maxInstances,
		// 沿用库默认需要的特性（pdfium 依赖 WebAssembly 异常处理），另外在超时取消时中断正在执行的
		// WebAssembly，避免异常文件一直占用实例。
		RuntimeConfig: wazero.NewRuntimeConfig().
			WithCoreFeatures(api.CoreFeaturesV2 | experimental.CoreFeaturesExceptionHandling).
			WithCloseOnContextDone(true),
	})
	if err != nil {
		return nil, fmt.Errorf("load pdf engine: %w", err)
	}
	e.logger.Info("pdf engine loaded", "instances", e.maxInstances, "duration_ms", time.Since(started).Milliseconds())
	e.pool = pool
	return pool, nil
}

// Extract 在独立的 goroutine 里解析，捕获引擎内部的 panic；ctx 结束时终止该实例并返回 ErrPDFParseTimeout。
func (e *Extractor) Extract(ctx context.Context, data []byte, maxPages int) ([]domain.PDFPageInput, error) {
	if len(data) == 0 || maxPages < 1 {
		return nil, kb.ErrPDFInvalid
	}
	pool, err := e.instancePool()
	if err != nil {
		return nil, err
	}
	instance, err := pool.GetInstanceWithContext(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return nil, kb.ErrPDFParseTimeout
		}
		return nil, fmt.Errorf("get pdf engine instance: %w", err)
	}
	type outcome struct {
		pages []domain.PDFPageInput
		err   error
	}
	done := make(chan outcome, 1)
	go func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				done <- outcome{err: fmt.Errorf("%w: engine panic", kb.ErrPDFInvalid)}
			}
		}()
		pages, err := extractPages(instance, data, maxPages)
		done <- outcome{pages, err}
	}()
	select {
	case result := <-done:
		_ = instance.Close()
		return result.pages, result.err
	case <-ctx.Done():
		// Kill 取消实例的执行上下文并把它从池中移除，池会按需重建。
		_ = instance.Kill()
		return nil, kb.ErrPDFParseTimeout
	}
}

// maxObjectsPerPage 限制每页检查的页面对象数（含表单对象内的对象）。逐字排版的页面可能有上万个文字对象，
// 每个对象都要跨 WebAssembly 调用，检查前若干个已足够判断图片覆盖率和文字是否可见。
const maxObjectsPerPage = 4000

func extractPages(instance pdfium.Pdfium, data []byte, maxPages int) ([]domain.PDFPageInput, error) {
	document, err := instance.OpenDocument(&requests.OpenDocument{File: &data})
	if err != nil {
		return nil, translateError(err)
	}
	//nolint:errcheck // pdfium 句柄释放失败无可处理
	defer instance.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: document.Document})
	count, err := instance.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: document.Document})
	if err != nil {
		return nil, translateError(err)
	}
	if count.PageCount > maxPages {
		return nil, kb.ErrPDFTooManyPages
	}
	pages := make([]domain.PDFPageInput, count.PageCount)
	for index := range pages {
		if pages[index], err = extractPage(instance, document.Document, index); err != nil {
			return nil, translateError(err)
		}
	}
	return pages, nil
}

func extractPage(instance pdfium.Pdfium, document references.FPDF_DOCUMENT, index int) (domain.PDFPageInput, error) {
	loaded, err := instance.FPDF_LoadPage(&requests.FPDF_LoadPage{Document: document, Index: index})
	if err != nil {
		return domain.PDFPageInput{}, err
	}
	//nolint:errcheck // pdfium 句柄释放失败无可处理
	defer instance.FPDF_ClosePage(&requests.FPDF_ClosePage{Page: loaded.Page})
	page := requests.Page{ByReference: &loaded.Page}
	text, err := instance.GetPageText(&requests.GetPageText{Page: page})
	if err != nil {
		return domain.PDFPageInput{}, err
	}
	box, err := instance.FPDF_GetPageBoundingBox(&requests.FPDF_GetPageBoundingBox{Page: page})
	if err != nil {
		return domain.PDFPageInput{}, err
	}
	objects, err := instance.FPDFPage_CountObjects(&requests.FPDFPage_CountObjects{Page: page})
	if err != nil {
		return domain.PDFPageInput{}, err
	}
	stats := layoutStats{bounds: normalizeRect(box.Rect.Left, box.Rect.Bottom, box.Rect.Right, box.Rect.Top)}
	for objectIndex := 0; objectIndex < objects.Count && stats.visited < maxObjectsPerPage; objectIndex++ {
		object, err := instance.FPDFPage_GetObject(&requests.FPDFPage_GetObject{Page: page, Index: objectIndex})
		if err != nil {
			return domain.PDFPageInput{}, err
		}
		if err := stats.visit(instance, object.PageObject); err != nil {
			return domain.PDFPageInput{}, err
		}
	}
	return domain.PDFPageInput{Text: text.Text, ImageCoverage: stats.coverage(), InvisibleText: stats.invisibleText()}, nil
}

// rect 是页面坐标系里的矩形，left <= right、bottom <= top。
type rect struct{ left, bottom, right, top float64 }

func normalizeRect(left, bottom, right, top float32) rect {
	r := rect{left: float64(left), bottom: float64(bottom), right: float64(right), top: float64(top)}
	if r.left > r.right {
		r.left, r.right = r.right, r.left
	}
	if r.bottom > r.top {
		r.bottom, r.top = r.top, r.bottom
	}
	return r
}

func (r rect) area() float64 { return max(r.right-r.left, 0) * max(r.top-r.bottom, 0) }

func (r rect) intersect(other rect) rect {
	return rect{left: max(r.left, other.left), bottom: max(r.bottom, other.bottom), right: min(r.right, other.right), top: min(r.top, other.top)}
}

// layoutStats 汇总一页的图片面积和文字对象的可见性。
type layoutStats struct {
	bounds         rect
	imageArea      float64
	textObjects    int
	invisibleTexts int
	visited        int
}

// coverage 返回图片面积占页面面积的比例；图片重叠的部分会重复计算，最大取 1。
func (s *layoutStats) coverage() float64 {
	pageArea := s.bounds.area()
	if pageArea <= 0 {
		return 0
	}
	return min(s.imageArea/pageArea, 1)
}

// invisibleText 判断文字对象是否大多不可见（渲染模式为不可见或只作裁剪），通常是扫描件上叠加的 OCR 文字层。
func (s *layoutStats) invisibleText() bool {
	return s.invisibleTexts > 0 && s.invisibleTexts*2 > s.textObjects
}

// visit 统计一个页面对象。表单对象内的对象坐标相对表单自身，没有换算到页面坐标，因此包含图片的表单对象
// 按表单对象自身在页面上的范围计入图片面积（扫描件常把整页图片包在表单对象里）。
func (s *layoutStats) visit(instance pdfium.Pdfium, object references.FPDF_PAGEOBJECT) error {
	s.visited++
	kind, err := instance.FPDFPageObj_GetType(&requests.FPDFPageObj_GetType{PageObject: object})
	if err != nil {
		return err
	}
	switch kind.Type {
	case enums.FPDF_PAGEOBJ_IMAGE:
		return s.addImageArea(instance, object)
	case enums.FPDF_PAGEOBJ_TEXT:
		mode, err := instance.FPDFTextObj_GetTextRenderMode(&requests.FPDFTextObj_GetTextRenderMode{PageObject: object})
		if err != nil {
			return err
		}
		s.textObjects++
		if mode.TextRenderMode == enums.FPDF_TEXTRENDERMODE_INVISIBLE || mode.TextRenderMode == enums.FPDF_TEXTRENDERMODE_CLIP {
			s.invisibleTexts++
		}
	case enums.FPDF_PAGEOBJ_FORM:
		inner := layoutStats{bounds: s.bounds, visited: s.visited}
		count, err := instance.FPDFFormObj_CountObjects(&requests.FPDFFormObj_CountObjects{PageObject: object})
		if err != nil {
			return err
		}
		for index := 0; index < count.Count && inner.visited < maxObjectsPerPage; index++ {
			child, err := instance.FPDFFormObj_GetObject(&requests.FPDFFormObj_GetObject{PageObject: object, Index: uint64(index)})
			if err != nil {
				return err
			}
			if err := inner.visit(instance, child.PageObject); err != nil {
				return err
			}
		}
		s.visited = inner.visited
		s.textObjects += inner.textObjects
		s.invisibleTexts += inner.invisibleTexts
		if inner.imageArea > 0 {
			return s.addImageArea(instance, object)
		}
	}
	return nil
}

func (s *layoutStats) addImageArea(instance pdfium.Pdfium, object references.FPDF_PAGEOBJECT) error {
	bounds, err := instance.FPDFPageObj_GetBounds(&requests.FPDFPageObj_GetBounds{PageObject: object})
	if err != nil {
		return err
	}
	s.imageArea += normalizeRect(bounds.Left, bounds.Bottom, bounds.Right, bounds.Top).intersect(s.bounds).area()
	return nil
}

// translateError 把引擎错误映射为稳定的业务错误；未识别的错误按文件损坏处理。
func translateError(err error) error {
	switch {
	case errors.Is(err, pdfiumerrors.ErrPassword), errors.Is(err, pdfiumerrors.ErrSecurity):
		return kb.ErrPDFEncrypted
	default:
		return fmt.Errorf("%w: %w", kb.ErrPDFInvalid, err)
	}
}

// Close 释放引擎；之后的 Extract 返回错误。
func (e *Extractor) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.closed = true
	if e.pool == nil {
		return nil
	}
	pool := e.pool
	e.pool = nil
	return pool.Close()
}
