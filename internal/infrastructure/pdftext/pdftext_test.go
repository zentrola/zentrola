package pdftext

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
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
	if len(pages) != 2 || strings.TrimSpace(pages[0]) != "Hello Zentrola" || strings.TrimSpace(pages[1]) != "Second page" {
		t.Fatalf("pages = %q", pages)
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
	if pages, err := extractor.Extract(ctx, minimalPDF("again"), 10); err != nil || strings.TrimSpace(pages[0]) != "again" {
		t.Fatalf("after cancel pages=%q err=%v", pages, err)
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
	content, err := domain.NormalizePDFPages(pages)
	if err != nil {
		t.Fatal(err)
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
