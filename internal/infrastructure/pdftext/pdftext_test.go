package pdftext

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	kb "github.com/zentrola/zentrola/internal/application/knowledge"
	domain "github.com/zentrola/zentrola/internal/domain/knowledge"
)

// minimalPDF 生成每页一行 Helvetica 文字的最小 PDF，交叉引用表偏移按实际字节计算。
func minimalPDF(pages ...string) []byte {
	var objects []string
	kids := make([]string, len(pages))
	for index := range pages {
		kids[index] = fmt.Sprintf("%d 0 R", 4+index*2)
	}
	objects = append(objects,
		"<< /Type /Catalog /Pages 2 0 R >>",
		fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(pages)),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	)
	for index, text := range pages {
		stream := fmt.Sprintf("BT /F1 12 Tf 72 720 Td (%s) Tj ET", text)
		objects = append(objects,
			fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>", 5+index*2),
			fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream),
		)
	}
	var buffer bytes.Buffer
	buffer.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects))
	for index, object := range objects {
		offsets[index] = buffer.Len()
		fmt.Fprintf(&buffer, "%d 0 obj\n%s\nendobj\n", index+1, object)
	}
	xref := buffer.Len()
	fmt.Fprintf(&buffer, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, offset := range offsets {
		fmt.Fprintf(&buffer, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&buffer, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	return buffer.Bytes()
}

func TestExtract(t *testing.T) {
	extractor := New(2, nil)
	defer extractor.Close()
	ctx := context.Background()
	pages, err := extractor.Extract(ctx, minimalPDF("Hello Zentrola", "Second page"), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 2 || strings.TrimSpace(pages[0].Text) != "Hello Zentrola" || strings.TrimSpace(pages[1].Text) != "Second page" ||
		pages[0].ImageCoverage != 0 || pages[0].InvisibleText {
		t.Fatalf("pages = %+v", pages)
	}
	if _, err := extractor.Extract(ctx, minimalPDF("a", "b", "c"), 2); !errors.Is(err, kb.ErrPDFTooManyPages) {
		t.Fatalf("too many pages error = %v", err)
	}
	for name, data := range map[string][]byte{
		"not a pdf": []byte("%PDF-1.4 truncated garbage"),
		"empty":     nil,
	} {
		if _, err := extractor.Extract(ctx, data, 10); !errors.Is(err, kb.ErrPDFInvalid) {
			t.Errorf("%s: error = %v", name, err)
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := extractor.Extract(canceled, minimalPDF("x"), 10); !errors.Is(err, kb.ErrPDFParseTimeout) {
		t.Fatalf("canceled error = %v", err)
	}
	// 取消后实例池仍可用。
	if pages, err := extractor.Extract(ctx, minimalPDF("again"), 10); err != nil || strings.TrimSpace(pages[0].Text) != "again" {
		t.Fatalf("after cancel pages=%+v err=%v", pages, err)
	}
	if err := extractor.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := extractor.Extract(ctx, minimalPDF("x"), 10); err == nil {
		t.Fatal("closed extractor still extracts")
	}
}

// TestExtractSample 用本地的真实 PDF 检查中文提取与规范化：设置 ZENTROLA_PDF_SAMPLE 为文件路径时运行。
// 样本可能受版权保护，不提交到仓库。
func TestExtractSample(t *testing.T) {
	path := os.Getenv("ZENTROLA_PDF_SAMPLE")
	if path == "" {
		t.Skip("set ZENTROLA_PDF_SAMPLE to a local PDF to run this test")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	extractor := New(1, nil)
	defer extractor.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	pages, err := extractor.Extract(ctx, data, 500)
	if err != nil {
		t.Fatal(err)
	}
	content, parsed, err := domain.ParsePDFPages(pages, domain.DefaultRouteThresholds)
	if err != nil {
		t.Fatal(err)
	}
	for _, page := range parsed {
		t.Logf("page %d: source=%s chars=%d garbled=%.3f images=%.3f invisible=%v", page.PageNo, page.Source,
			page.Metrics.TextChars, page.Metrics.GarbledRatio, page.Metrics.ImageCoverage, page.Metrics.InvisibleText)
	}
	chunks, err := domain.Split(content, domain.FormatPDFText, domain.ChunkConfig{TargetTokens: 400, MaxTokens: 800, OverlapTokens: 50})
	if err != nil {
		t.Fatal(err)
	}
	if out := os.Getenv("ZENTROLA_PDF_SAMPLE_OUT"); out != "" {
		var report strings.Builder
		for _, chunk := range chunks {
			fmt.Fprintf(&report, "===== chunk %d pages %d-%d tokens %d\n%s\n", chunk.Seq, chunk.PageStart, chunk.PageEnd, chunk.TokenCount, chunk.Content)
		}
		if err := os.WriteFile(out, []byte(report.String()), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("pages=%d content_runes=%d chunks=%d", len(pages), len([]rune(content)), len(chunks))
}

// TestCalibrationSamples 用 pdfium 解析每个校准样本，检查每页的指标与判断结果符合预期。
func TestCalibrationSamples(t *testing.T) {
	extractor := New(1, nil)
	defer extractor.Close()
	for _, sample := range calibrationSamples {
		pages, err := extractor.Extract(context.Background(), buildSamplePDF(sample.pages...), 10)
		if err != nil {
			t.Fatalf("%s: %v", sample.name, err)
		}
		if len(pages) != len(sample.sources) {
			t.Fatalf("%s: %d pages, want %d", sample.name, len(pages), len(sample.sources))
		}
		for index, page := range pages {
			chars, garbled := domain.MeasurePageText(page.Text)
			metrics := domain.PageMetrics{TextChars: chars, GarbledRatio: garbled, ImageCoverage: page.ImageCoverage, InvisibleText: page.InvisibleText}
			if got := domain.RoutePage(metrics, domain.DefaultRouteThresholds); string(got) != sample.sources[index] {
				t.Errorf("%s page %d: source %s, want %s (metrics %+v, text %q)", sample.name, index+1, got, sample.sources[index], metrics, page.Text)
			}
		}
	}
}

// TestSampleMetrics 检查版面指标的取值：整页图片覆盖率为 1，表单里的图片按表单范围计算，不可见文字被识别。
func TestSampleMetrics(t *testing.T) {
	extractor := New(1, nil)
	defer extractor.Close()
	pages, err := extractor.Extract(context.Background(), buildSamplePDF(
		samplePage{images: []sampleImage{fullPageScan}},
		samplePage{images: []sampleImage{{x: 0, y: 0, width: pageWidth / 2, height: pageHeight}}},
		samplePage{images: []sampleImage{{x: -100, y: -100, width: pageWidth, height: pageHeight}}},
		samplePage{images: []sampleImage{{x: 0, y: 0, width: pageWidth, height: pageHeight / 4, inForm: true}}},
		samplePage{images: []sampleImage{fullPageScan}, invisibleLines: paragraph("ocr")},
		samplePage{lines: paragraph("visible"), invisibleLines: []string{"one hidden line"}},
	), 10)
	if err != nil {
		t.Fatal(err)
	}
	wantCoverage := []float64{1, 0.5, float64((pageWidth-100)*(pageHeight-100)) / float64(pageWidth*pageHeight), 0.25, 1, 0}
	wantInvisible := []bool{false, false, false, false, true, false}
	for index, page := range pages {
		if diff := page.ImageCoverage - wantCoverage[index]; diff > 0.01 || diff < -0.01 {
			t.Errorf("page %d coverage = %.4f, want %.4f", index+1, page.ImageCoverage, wantCoverage[index])
		}
		if page.InvisibleText != wantInvisible[index] {
			t.Errorf("page %d invisible = %v, want %v", index+1, page.InvisibleText, wantInvisible[index])
		}
	}
}

// TestSamplesUpToDate 校验 testdata/samples 下的样本文件与生成代码一致；设置 ZENTROLA_UPDATE_PDF_SAMPLES=1 时重新生成。
// 样本文件供人工上传到知识库查看效果，也用于以后校准多模态转写。
func TestSamplesUpToDate(t *testing.T) {
	dir := filepath.Join("testdata", "samples")
	update := os.Getenv("ZENTROLA_UPDATE_PDF_SAMPLES") == "1"
	if update {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, sample := range calibrationSamples {
		path := filepath.Join(dir, sample.name+".pdf")
		want := buildSamplePDF(sample.pages...)
		if update {
			if err := os.WriteFile(path, want, 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%v; run with ZENTROLA_UPDATE_PDF_SAMPLES=1 to generate", err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s is out of date; run with ZENTROLA_UPDATE_PDF_SAMPLES=1 to regenerate", path)
		}
	}
}

// TestExtractManyObjects 检查逐字排版（每个字符一个文字对象）的大页面：对象检查有上限，耗时可控。
func TestExtractManyObjects(t *testing.T) {
	lines := make([]string, 5000)
	for index := range lines {
		lines[index] = "x"
	}
	pages := make([]samplePage, 10)
	for index := range pages {
		pages[index] = samplePage{lines: lines}
	}
	extractor := New(1, nil)
	defer extractor.Close()
	// 先加载引擎，计时只算解析。
	if _, err := extractor.Extract(context.Background(), minimalPDF("warm up"), 1); err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	result, err := extractor.Extract(context.Background(), buildSamplePDF(pages...), 50)
	if err != nil {
		t.Fatal(err)
	}
	elapsed := time.Since(started)
	if len(result) != len(pages) || result[0].InvisibleText {
		t.Fatalf("pages = %d invisible=%v", len(result), result[0].InvisibleText)
	}
	t.Logf("%d pages with %d text objects each took %s", len(pages), len(lines), elapsed)
	if elapsed > 30*time.Second {
		t.Fatalf("extraction took %s", elapsed)
	}
}
