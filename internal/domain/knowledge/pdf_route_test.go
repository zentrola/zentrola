package knowledge

import (
	"errors"
	"math"
	"strings"
	"testing"
)

func TestMeasurePageText(t *testing.T) {
	tests := []struct {
		name        string
		raw         string
		wantChars   int
		wantGarbled float64
	}{
		{name: "empty", raw: "", wantChars: 0, wantGarbled: 0},
		{name: "whitespace only", raw: " \n\t\f\r ", wantChars: 0, wantGarbled: 0},
		{name: "chinese and latin", raw: "知识库 KB\n12", wantChars: 7, wantGarbled: 0},
		{name: "replacement chars", raw: "ab" + string([]rune{0xFFFD, 0xFFFD}), wantChars: 4, wantGarbled: 0.5},
		{name: "private use area", raw: string([]rune{0xE000, 0xE001, 0xF8FF}) + "x", wantChars: 4, wantGarbled: 0.75},
		{name: "supplementary private use", raw: "\U000F0001a", wantChars: 2, wantGarbled: 0.5},
		{name: "control chars", raw: "a\x01\x02b", wantChars: 4, wantGarbled: 0.5},
	}
	for _, tc := range tests {
		chars, garbled := MeasurePageText(tc.raw)
		if chars != tc.wantChars || math.Abs(garbled-tc.wantGarbled) > 1e-9 {
			t.Errorf("%s: got (%d, %v), want (%d, %v)", tc.name, chars, garbled, tc.wantChars, tc.wantGarbled)
		}
	}
}

func TestRoutePage(t *testing.T) {
	th := DefaultRouteThresholds
	tests := []struct {
		name    string
		metrics PageMetrics
		want    PageSource
	}{
		{name: "normal text page", metrics: PageMetrics{TextChars: 800}, want: PageTextLayer},
		{name: "text page with figure", metrics: PageMetrics{TextChars: 300, ImageCoverage: 0.6}, want: PageTextLayer},
		{name: "full page scan", metrics: PageMetrics{TextChars: 0, ImageCoverage: 1}, want: PageVision},
		{name: "scan with a few stray chars", metrics: PageMetrics{TextChars: 19, ImageCoverage: 0.9}, want: PageVision},
		{name: "scan coverage boundary", metrics: PageMetrics{TextChars: 0, ImageCoverage: 0.1}, want: PageVision},
		{name: "small logo on blank page", metrics: PageMetrics{TextChars: 0, ImageCoverage: 0.09}, want: PageSkipped},
		{name: "blank page", metrics: PageMetrics{}, want: PageSkipped},
		{name: "short title page", metrics: PageMetrics{TextChars: 6}, want: PageTextLayer},
		{name: "short title with small logo", metrics: PageMetrics{TextChars: 6, ImageCoverage: 0.05}, want: PageTextLayer},
		{name: "chars boundary is not a scan", metrics: PageMetrics{TextChars: 20, ImageCoverage: 1}, want: PageTextLayer},
		{name: "garbled text layer", metrics: PageMetrics{TextChars: 500, GarbledRatio: 0.4}, want: PageVision},
		{name: "garbled boundary", metrics: PageMetrics{TextChars: 500, GarbledRatio: 0.1}, want: PageVision},
		{name: "a little garbage is tolerated", metrics: PageMetrics{TextChars: 500, GarbledRatio: 0.09}, want: PageTextLayer},
		{name: "garbled ratio ignored on short pages", metrics: PageMetrics{TextChars: 3, GarbledRatio: 1}, want: PageTextLayer},
		{name: "invisible ocr layer is trusted", metrics: PageMetrics{TextChars: 600, ImageCoverage: 1, InvisibleText: true}, want: PageTextLayer},
	}
	for _, tc := range tests {
		if got := RoutePage(tc.metrics, th); got != tc.want {
			t.Errorf("%s: got %s, want %s", tc.name, got, tc.want)
		}
	}
}

func TestRouteThresholdsValidate(t *testing.T) {
	if err := DefaultRouteThresholds.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, th := range map[string]RouteThresholds{
		"zero chars":        {MinPageChars: 0, MinImageCoverage: 0.1, MaxGarbledRatio: 0.1},
		"zero coverage":     {MinPageChars: 20, MinImageCoverage: 0, MaxGarbledRatio: 0.1},
		"coverage above 1":  {MinPageChars: 20, MinImageCoverage: 1.1, MaxGarbledRatio: 0.1},
		"zero garbled":      {MinPageChars: 20, MinImageCoverage: 0.1, MaxGarbledRatio: 0},
		"garbled above one": {MinPageChars: 20, MinImageCoverage: 0.1, MaxGarbledRatio: 2},
	} {
		if err := th.Validate(); !errors.Is(err, ErrInvalidRouteThresholds) {
			t.Errorf("%s: error = %v", name, err)
		}
	}
}

func TestParsePDFPages(t *testing.T) {
	body := "这一段正文足够长，用来保证这一页按文字层处理，不会被当作扫描页。"
	pages := []PDFPageInput{
		{Text: body + "\n1"},
		{Text: "", ImageCoverage: 1},                             // 扫描页
		{Text: body + "\n3"},                                     // 页码跨过扫描页仍能被佐证
		{Text: strings.Repeat(string(rune(0xFFFD)), 30) + "abc"}, // 乱码页
		{Text: ""},       // 空白页
		{Text: "第四章 总结"}, // 短标题页
		{Text: body, ImageCoverage: 1, InvisibleText: true}, // 带旧 OCR 层的扫描页
		{Text: "04 品牌案例分析", ImageCoverage: 1},               // 整页背景图上的章节标题，保留文字层兜底
	}
	content, parsed, err := ParsePDFPages(pages, DefaultRouteThresholds)
	if err != nil {
		t.Fatal(err)
	}
	wantSources := []PageSource{PageTextLayer, PageVision, PageTextLayer, PageVision, PageSkipped, PageTextLayer, PageTextLayer, PageVision}
	wantContents := []string{body, "", body, "", "", "第四章 总结", body, "04 品牌案例分析"}
	if len(parsed) != len(pages) {
		t.Fatalf("parsed %d pages, want %d", len(parsed), len(pages))
	}
	for index, page := range parsed {
		if page.PageNo != index+1 || page.Source != wantSources[index] || page.Content != wantContents[index] {
			t.Errorf("page %d: got (%d, %s, %q), want (%d, %s, %q)", index, page.PageNo, page.Source, page.Content,
				index+1, wantSources[index], wantContents[index])
		}
	}
	if !parsed[6].Metrics.InvisibleText || parsed[1].Metrics.ImageCoverage != 1 || parsed[3].Metrics.GarbledRatio < 0.9 {
		t.Errorf("metrics not carried over: %+v", parsed)
	}
	if want := strings.Join(wantContents, pageSeparator); content != want {
		t.Errorf("content:\ngot  %q\nwant %q", content, want)
	}
}

func TestParsePDFPagesWithoutUsableText(t *testing.T) {
	pages := []PDFPageInput{{ImageCoverage: 1}, {Text: "3", ImageCoverage: 0.8}, {}}
	content, parsed, err := ParsePDFPages(pages, DefaultRouteThresholds)
	if !errors.Is(err, ErrNoTextLayer) || content != "" {
		t.Fatalf("content=%q err=%v", content, err)
	}
	if len(parsed) != 3 || parsed[0].Source != PageVision || parsed[1].Source != PageVision || parsed[2].Source != PageSkipped {
		t.Fatalf("parsed = %+v", parsed)
	}
	if _, _, err := ParsePDFPages(pages, RouteThresholds{}); !errors.Is(err, ErrInvalidRouteThresholds) {
		t.Fatalf("invalid thresholds error = %v", err)
	}
}

func TestParsePDFPagesKeepsFallbackTextOnScans(t *testing.T) {
	// 扫描件上零星的兜底文字不算取得文字层，但每页结果里仍保留这些文字。
	_, parsed, err := ParsePDFPages([]PDFPageInput{{Text: "3", ImageCoverage: 1}, {ImageCoverage: 1}}, DefaultRouteThresholds)
	if !errors.Is(err, ErrNoTextLayer) || parsed[0].Content != "3" || parsed[1].Content != "" {
		t.Fatalf("parsed=%+v err=%v", parsed, err)
	}
	// 乱码页不保留兜底文字。
	garbled := strings.Repeat(string(rune(0xE000)), 30)
	_, parsed, err = ParsePDFPages([]PDFPageInput{{Text: garbled}, {Text: strings.Repeat("正文", 20)}}, DefaultRouteThresholds)
	if err != nil || parsed[0].Source != PageVision || parsed[0].Content != "" {
		t.Fatalf("garbled parsed=%+v err=%v", parsed, err)
	}
}
