package pdftext

import (
	"bytes"
	"context"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"testing"

	kb "github.com/zentrola/zentrola/internal/application/knowledge"
)

func TestRenderPage(t *testing.T) {
	extractor := New(1, nil)
	defer extractor.Close()
	ctx := context.Background()
	data := minimalPDF("Hello Zentrola", "Second page")
	tests := []struct {
		name                string
		maxEdge             int
		wantWidth, wantHigh int
	}{
		// 612x792pt 的页面按 150 DPI 渲染为 1275x1650。
		{"default dpi", 2000, 1275, 1650},
		// 长边限制为 800 时按比例降低 DPI；DPI 取整时向下取，800×72/792 取 72，渲染为 612x792。
		{"limited edge", 800, 612, 792},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rendered, err := extractor.RenderPage(ctx, data, 2, tt.maxEdge)
			if err != nil {
				t.Fatal(err)
			}
			config, format, err := image.DecodeConfig(bytes.NewReader(rendered.Data))
			if err != nil {
				t.Fatal(err)
			}
			if rendered.MediaType != "image/"+format || format != "png" {
				t.Fatalf("media type %s, format %s", rendered.MediaType, format)
			}
			if max(config.Width, config.Height) > tt.maxEdge || config.Width != rendered.Width || config.Height != rendered.Height {
				t.Fatalf("size %dx%d, reported %dx%d, max edge %d", config.Width, config.Height, rendered.Width, rendered.Height, tt.maxEdge)
			}
			if abs(config.Width-tt.wantWidth) > 2 || abs(config.Height-tt.wantHigh) > 2 {
				t.Fatalf("size %dx%d, want about %dx%d", config.Width, config.Height, tt.wantWidth, tt.wantHigh)
			}
		})
	}
	for _, pageNo := range []int{0, 3} {
		if _, err := extractor.RenderPage(ctx, data, pageNo, 2000); !errors.Is(err, kb.ErrPDFInvalid) {
			t.Fatalf("page %d error = %v", pageNo, err)
		}
	}
	if _, err := extractor.RenderPage(ctx, []byte("not a pdf"), 1, 2000); !errors.Is(err, kb.ErrPDFInvalid) {
		t.Fatalf("invalid pdf error = %v", err)
	}
}

// TestRenderScannedSample 渲染整页图片的扫描页样本，背景必须是不透明的图片。
func TestRenderScannedSample(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "samples", "scanned.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	extractor := New(1, nil)
	defer extractor.Close()
	rendered, err := extractor.RenderPage(context.Background(), data, 1, 1000)
	if err != nil {
		t.Fatal(err)
	}
	decoded, _, err := image.Decode(bytes.NewReader(rendered.Data))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, alpha := decoded.At(0, 0).RGBA(); alpha != 0xffff {
		t.Fatalf("corner alpha = %d, want opaque", alpha)
	}
	if bounds := decoded.Bounds(); max(bounds.Dx(), bounds.Dy()) > 1000 {
		t.Fatalf("bounds = %v", bounds)
	}
}

func abs(value int) int {
	if value < 0 {
		return -value
	}
	return value
}
