package knowledge

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	domain "github.com/zentrola/zentrola/internal/domain/knowledge"
)

// TranscribeInput 是一次逐页转写请求，用量记在 SYSTEM 主体“知识库”名下。
type TranscribeInput struct {
	KnowledgeBaseID int64
	ModelID         int64
	System          string
	Prompt          string
	Image           PageImage
	MaxOutputTokens int
}

// Transcription 是模型对一页的转写结果。Truncated 表示输出因长度上限被截断；上游没有返回用量时 Token 为空。
type Transcription struct {
	Text         string
	Truncated    bool
	InputTokens  *int64
	OutputTokens *int64
}

// PageTranscriber 调用知识库绑定的视觉模型转写一页。
type PageTranscriber interface {
	Transcribe(ctx context.Context, input TranscribeInput) (Transcription, error)
}

var (
	// ErrVisionInputRejected 表示上游拒绝了图片本身（如过大）：降低分辨率重试一次，仍被拒绝时这一页记为失败。
	ErrVisionInputRejected = errors.New("vision input rejected")
	// ErrVisionCallFailed 表示调用视觉模型临时失败（限流、超时、上游错误），整个文件按退避重试，已转写的页面保留。
	ErrVisionCallFailed = errors.New("vision call failed")
)

// VisionCallError 是调用视觉模型临时失败的原因，同时匹配 ErrVisionCallFailed。Code 是网关的稳定错误码，
// RequestID 用于在网关与上游的诊断日志里找到这次调用；两者都不含凭据或上游原文。
type VisionCallError struct {
	Code, RequestID string
	Err             error
}

func (e *VisionCallError) Error() string { return "vision call failed: " + e.Code }

func (e *VisionCallError) Unwrap() []error { return []error{ErrVisionCallFailed, e.Err} }

// VisionPageLimitError 表示需要模型转写的页数超过上限；重试也不会成功，管理员调大上限后重新解析。
type VisionPageLimitError struct {
	Pages, Limit int
}

func (e *VisionPageLimitError) Error() string {
	return fmt.Sprintf("vision pages %d exceed limit %d", e.Pages, e.Limit)
}

// errTranscribedEmpty 表示已经交给视觉模型转写，正文仍然为空。
var errTranscribedEmpty = fmt.Errorf("%w: no text after transcription", domain.ErrNoTextLayer)

const (
	// visionMaxOutputTokens 是一页转写的输出上限，足够容纳一页密排的正文或表格。
	visionMaxOutputTokens = 8192
	// visionRetryEdgePercent：上游拒绝图片时，按这个比例缩小长边再试一次。
	visionRetryEdgePercent = 70
)

// visionSystemPrompt 约束模型只做逐字转写。
const visionSystemPrompt = `你是文档转写工具。请把图片中这一页文档上的全部文字逐字转写出来。
要求：
1. 不总结、不改写、不纠错、不翻译，保持原文的语言和用词。
2. 按阅读顺序输出；多栏排版先左栏后右栏。
3. 标题用 Markdown 标题，表格输出为 Markdown 表格，公式尽量用 LaTeX。
4. 不输出页眉、页脚和页码。
5. 不要描述图片本身；图片里的文字照常转写。
6. 页面上没有任何文字时，只输出 ` + domain.EmptyPageMarker + `。
7. 只输出转写结果，不加任何说明。`

const visionUserPrompt = "请转写这一页。"

// 逐页失败的说明，面向管理员展示。
const (
	visionNoModelMessage      = "这一页是扫描件或文字层是乱码，需要视觉模型转写；知识库没有绑定视觉模型"
	visionNoModelPartial      = "这一页以图片为主，需要视觉模型转写；知识库没有绑定视觉模型，只保留了文字层里的少量文字"
	visionModelGoneMessage    = "视觉模型不可用（已停用、已删除或没有可用的服务商），请检查知识库绑定的视觉模型后重新解析"
	visionRejectedMessage     = "模型拒绝了这一页的图片"
	visionTruncatedMessage    = "模型输出被截断"
	visionRefusalMessage      = "模型没有给出这一页的文字"
	visionRenderFailedMessage = "这一页渲染失败"
)

type pdfVision struct {
	renderer    PDFRenderer
	transcriber PageTranscriber
	maxPages    int
	pageTimeout time.Duration
	maxEdge     int
}

// WithPDFVision 启用扫描页和乱码页的多模态转写：知识库绑定了视觉模型时逐页渲染并调用模型。
// 每个文件最多转写 maxPages 页；单页（渲染加调用）最多 pageTimeout；图片长边不超过 maxEdge 像素。
func WithPDFVision(renderer PDFRenderer, transcriber PageTranscriber, maxPages int, pageTimeout time.Duration, maxEdge int) ProcessorOption {
	return func(p *Processor) {
		if renderer != nil && transcriber != nil && maxPages > 0 && pageTimeout > 0 && maxEdge > 0 {
			p.vision = &pdfVision{renderer: renderer, transcriber: transcriber, maxPages: maxPages, pageTimeout: pageTimeout, maxEdge: maxEdge}
		}
	}
}

// visionModel 返回本次解析要用的视觉模型；未启用转写或知识库没有绑定时返回 nil。
func (p *Processor) visionModel(ctx context.Context, item WorkItem) (*int64, error) {
	if p.vision == nil {
		return nil, nil
	}
	config, err := p.store.ProcessingConfig(ctx, item.KnowledgeBaseID)
	if err != nil {
		return nil, err
	}
	return config.VisionModelID, nil
}

// markUntranscribed 把需要转写的页面记为失败（没有绑定视觉模型），保留文字层里的兜底文字。
func markUntranscribed(parsed *ParsedPDF) {
	for index := range parsed.Pages {
		page := &parsed.Pages[index]
		if page.Source != domain.PageVision {
			continue
		}
		message := visionNoModelMessage
		if page.Content != "" {
			message = visionNoModelPartial
		}
		page.Status, page.LastError = PageStatusFailed, &message
	}
}

// transcribePages 逐页渲染并转写需要模型的页面。上一轮已转写成功的页面（同一解析版本）直接复用；
// 每转写完一页就写回这一页，进程中断或锁被接手后不用重做。返回 false 表示文件已不由本实例持有。
// 视觉模型临时失败时返回错误，整个文件按退避重试。
func (p *Processor) transcribePages(ctx context.Context, item WorkItem, data []byte, modelID int64, parsed *ParsedPDF) (bool, error) {
	pending := 0
	for _, page := range parsed.Pages {
		if page.Source == domain.PageVision {
			pending++
		}
	}
	if pending == 0 {
		return true, nil
	}
	if pending > p.vision.maxPages {
		return false, &VisionPageLimitError{Pages: pending, Limit: p.vision.maxPages}
	}
	reusable, err := p.store.TranscribedPages(ctx, item.ID, parsed.ParserVersion)
	if err != nil {
		return false, err
	}
	modelGone := false
	for index := range parsed.Pages {
		page := &parsed.Pages[index]
		if page.Source != domain.PageVision {
			continue
		}
		if done, ok := reusable[page.PageNo]; ok {
			page.Status, page.Content, page.LastError = PageStatusDone, done.Content, nil
			page.ModelID, page.InputTokens, page.OutputTokens = done.ModelID, done.InputTokens, done.OutputTokens
			continue
		}
		if modelGone {
			p.failPage(page, visionModelGoneMessage)
			continue
		}
		result, err := p.transcribePage(ctx, item, data, modelID, page.PageNo)
		switch {
		case ctx.Err() != nil:
			return false, ctx.Err()
		case errors.Is(err, ErrVisionModelUnavailable):
			modelGone = true
			p.failPage(page, visionModelGoneMessage)
			continue
		case errors.Is(err, ErrVisionInputRejected):
			p.failPage(page, visionRejectedMessage)
			continue
		case errors.Is(err, errRenderFailed):
			p.failPage(page, visionRenderFailedMessage)
			continue
		case err != nil:
			return false, err
		}
		page.ModelID, page.InputTokens, page.OutputTokens = &modelID, result.InputTokens, result.OutputTokens
		content, empty := domain.CleanTranscription(result.Text)
		switch {
		case result.Truncated:
			p.failPage(page, visionTruncatedMessage)
			continue
		case !empty && (content == "" || domain.LooksLikeRefusal(content)):
			p.failPage(page, visionRefusalMessage)
			continue
		}
		page.Status, page.Content, page.LastError = PageStatusDone, content, nil
		saved, err := p.store.SaveTranscribedPage(ctx, p.options.Owner, item, *page, parsed.ParserVersion, p.businessTime())
		if err != nil {
			return false, err
		}
		if !saved {
			return false, nil
		}
	}
	return true, nil
}

// failPage 把一页记为失败；文字层里的兜底文字保留在正文里。
func (p *Processor) failPage(page *ParsedPage, message string) {
	page.Status, page.LastError = PageStatusFailed, &message
}

var errRenderFailed = errors.New("pdf page render failed")

// transcribePage 渲染一页并调用模型；上游拒绝图片时缩小一级分辨率再试一次。
func (p *Processor) transcribePage(ctx context.Context, item WorkItem, data []byte, modelID int64, pageNo int) (Transcription, error) {
	edge := p.vision.maxEdge
	for attempt := 0; ; attempt++ {
		pageCtx, cancel := context.WithTimeout(ctx, p.vision.pageTimeout)
		image, err := p.vision.renderer.RenderPage(pageCtx, data, pageNo, edge)
		if err != nil {
			cancel()
			if ctx.Err() != nil {
				return Transcription{}, ctx.Err()
			}
			p.logger.WarnContext(ctx, "knowledge pdf page render failed", "source_id", item.ID, "knowledge_base_id", item.KnowledgeBaseID,
				"page_no", pageNo, "error_code", "KNOWLEDGE_PDF_RENDER_FAILED")
			return Transcription{}, errRenderFailed
		}
		result, err := p.vision.transcriber.Transcribe(pageCtx, TranscribeInput{
			KnowledgeBaseID: item.KnowledgeBaseID, ModelID: modelID, System: visionSystemPrompt, Prompt: visionUserPrompt,
			Image: image, MaxOutputTokens: visionMaxOutputTokens,
		})
		cancel()
		if errors.Is(err, ErrVisionInputRejected) && attempt == 0 {
			edge = edge * visionRetryEdgePercent / 100
			continue
		}
		return result, err
	}
}

// mergePages 按页序合并各页文字，换页符分隔；只要有一页有文字就返回 true。
func mergePages(pages []ParsedPage) (string, bool) {
	texts := make([]string, len(pages))
	visible := false
	for index, page := range pages {
		texts[index] = page.Content
		visible = visible || strings.TrimSpace(page.Content) != ""
	}
	return strings.Join(texts, "\f"), visible
}
