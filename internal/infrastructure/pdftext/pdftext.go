// Package pdftext 用 pdfium（Chrome 的 PDF 引擎，编译为 WebAssembly 后由 wazero 执行）提取 PDF 文字。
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
	pdfiumerrors "github.com/klippa-app/go-pdfium/errors"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/webassembly"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"

	kb "github.com/zentrola/zentrola/internal/application/knowledge"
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
func (e *Extractor) Extract(ctx context.Context, data []byte, maxPages int) ([]string, error) {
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
		pages []string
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

func extractPages(instance pdfium.Pdfium, data []byte, maxPages int) ([]string, error) {
	document, err := instance.OpenDocument(&requests.OpenDocument{File: &data})
	if err != nil {
		return nil, translateError(err)
	}
	defer instance.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: document.Document})
	count, err := instance.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: document.Document})
	if err != nil {
		return nil, translateError(err)
	}
	if count.PageCount > maxPages {
		return nil, kb.ErrPDFTooManyPages
	}
	pages := make([]string, count.PageCount)
	for index := range pages {
		text, err := instance.GetPageText(&requests.GetPageText{
			Page: requests.Page{ByIndex: &requests.PageByIndex{Document: document.Document, Index: index}},
		})
		if err != nil {
			return nil, translateError(err)
		}
		pages[index] = text.Text
	}
	return pages, nil
}

// translateError 把引擎错误映射为稳定的业务错误；未识别的错误按文件损坏处理。
func translateError(err error) error {
	switch {
	case errors.Is(err, pdfiumerrors.ErrPassword), errors.Is(err, pdfiumerrors.ErrSecurity):
		return kb.ErrPDFEncrypted
	default:
		return fmt.Errorf("%w: %v", kb.ErrPDFInvalid, err)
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
