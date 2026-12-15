package knowledge

import (
	"errors"
	"strings"
	"unicode"
)

// PageSource 是一页 PDF 文字的来源。
type PageSource string

const (
	// PageTextLayer：使用 PDF 自带的文字层。
	PageTextLayer PageSource = "TEXT_LAYER"
	// PageVision：文字层缺失（扫描页）或不可用（乱码），需要多模态模型转写。
	PageVision PageSource = "VISION"
	// PageSkipped：没有文字也没有图片的空白页。
	PageSkipped PageSource = "SKIPPED"
)

// PageMetrics 是判断一页来源所用的指标。TextChars 与 GarbledRatio 由 MeasurePageText 从原始文字层统计；
// ImageCoverage（图片面积占页面面积的比例，0～1）与 InvisibleText（文字对象大多不可见，通常是扫描件上叠加的旧 OCR 层）
// 由 PDF 引擎提供。
type PageMetrics struct {
	TextChars     int
	GarbledRatio  float64
	ImageCoverage float64
	InvisibleText bool
}

// RouteThresholds 是逐页判断的阈值。
type RouteThresholds struct {
	// MinPageChars：非空白字符少于它且图片覆盖率达到 MinImageCoverage 的页面视为扫描页。
	MinPageChars int
	// MinImageCoverage：图片覆盖率的下限，0～1。
	MinImageCoverage float64
	// MaxGarbledRatio：乱码字符占比达到它的页面视为文字层不可用，0～1。
	MaxGarbledRatio float64
}

// DefaultRouteThresholds 是校准前的默认阈值。
var DefaultRouteThresholds = RouteThresholds{MinPageChars: 20, MinImageCoverage: 0.1, MaxGarbledRatio: 0.1}

// ErrInvalidRouteThresholds 表示阈值超出取值范围。
var ErrInvalidRouteThresholds = errors.New("invalid pdf page route thresholds")

// Validate 检查阈值的取值范围。
func (t RouteThresholds) Validate() error {
	if t.MinPageChars < 1 || t.MinImageCoverage <= 0 || t.MinImageCoverage > 1 || t.MaxGarbledRatio <= 0 || t.MaxGarbledRatio > 1 {
		return ErrInvalidRouteThresholds
	}
	return nil
}

// MeasurePageText 统计原始文字层的非空白字符数和乱码比例。乱码字符是替换符 U+FFFD、私有区字符和控制字符，
// 通常来自缺少 ToUnicode 映射的字体。必须在规范化之前统计，规范化会删掉替换符和控制字符。
func MeasurePageText(raw string) (chars int, garbledRatio float64) {
	garbled := 0
	for _, r := range raw {
		if unicode.IsSpace(r) {
			continue
		}
		chars++
		if r == unicode.ReplacementChar || unicode.Is(unicode.Co, r) || unicode.IsControl(r) {
			garbled++
		}
	}
	if chars == 0 {
		return 0, 0
	}
	return chars, float64(garbled) / float64(chars)
}

// RoutePage 按顺序判断一页的来源，命中即停：
//  1. 文字少于 MinPageChars 且图片覆盖率达到 MinImageCoverage：扫描页，交给模型；
//  2. 文字不少于 MinPageChars 且乱码比例达到 MaxGarbledRatio：文字层不可用，交给模型；
//  3. 没有任何文字（图片也不够多）：空白页，跳过；
//  4. 其余页面（含只有少量文字的标题页、带不可见旧 OCR 层的扫描页）：使用文字层。
func RoutePage(metrics PageMetrics, thresholds RouteThresholds) PageSource {
	switch {
	case metrics.TextChars < thresholds.MinPageChars && metrics.ImageCoverage >= thresholds.MinImageCoverage:
		return PageVision
	case metrics.TextChars >= thresholds.MinPageChars && metrics.GarbledRatio >= thresholds.MaxGarbledRatio:
		return PageVision
	case metrics.TextChars == 0:
		return PageSkipped
	default:
		return PageTextLayer
	}
}

// PDFPageInput 是 PDF 引擎逐页提取的原始结果。
type PDFPageInput struct {
	Text          string
	ImageCoverage float64
	InvisibleText bool
}

// ParsedPDFPage 是一页的判断结果与规范化后的文字。PageTextLayer 页面是完整的文字层；文字层不是乱码的
// PageVision 页面（扫描页、整页背景图上的短标题）保留文字层里已有的少量文字作为兜底，转写后再整页替换；
// 乱码页和空白页没有文字。
type ParsedPDFPage struct {
	PageNo  int
	Source  PageSource
	Metrics PageMetrics
	Content string
}

// ParsePDFPages 逐页统计指标、判断来源，并规范化有文字的页面，返回按 \f 连接的正文和每页结果。
// 没有文字的页面在正文里保留为空页，页码不变。没有任何一页按文字层取得文字时返回 ErrNoTextLayer
// （扫描件上零星的兜底文字不算），此时仍返回每页结果，供调用方说明原因。
func ParsePDFPages(pages []PDFPageInput, thresholds RouteThresholds) (string, []ParsedPDFPage, error) {
	if err := thresholds.Validate(); err != nil {
		return "", nil, err
	}
	parsed := make([]ParsedPDFPage, len(pages))
	texts := make([]string, len(pages))
	for index, page := range pages {
		chars, garbled := MeasurePageText(page.Text)
		metrics := PageMetrics{TextChars: chars, GarbledRatio: garbled, ImageCoverage: page.ImageCoverage, InvisibleText: page.InvisibleText}
		parsed[index] = ParsedPDFPage{PageNo: index + 1, Source: RoutePage(metrics, thresholds), Metrics: metrics}
		if parsed[index].Source == PageTextLayer || parsed[index].Source == PageVision && garbled < thresholds.MaxGarbledRatio {
			texts[index] = page.Text
		}
	}
	content, err := NormalizePDFPages(texts)
	if err != nil {
		return "", parsed, err
	}
	// 规范化把页内的空白（含换页符）统一成空格，正文里的换页符只来自页间分隔。
	hasTextLayer := false
	for index, text := range strings.Split(content, pageSeparator) {
		parsed[index].Content = text
		hasTextLayer = hasTextLayer || parsed[index].Source == PageTextLayer && text != ""
	}
	if !hasTextLayer {
		return "", parsed, ErrNoTextLayer
	}
	return content, parsed, nil
}
