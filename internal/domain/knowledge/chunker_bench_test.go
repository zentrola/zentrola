package knowledge

import (
	"fmt"
	"strings"
	"testing"
)

// 切块是知识库入库路径上最重的纯 CPU 步骤：一篇文档在上传时整体过一遍切块，
// 文档越长分配越多。这些基准用于比较切块逻辑改动前后的耗时与分配。

// benchMarkdown 生成带多级标题、段落与代码块的 Markdown 文档。
func benchMarkdown(sections int) string {
	var builder strings.Builder
	builder.WriteString("# Zentrola 使用说明\n\n")
	for i := range sections {
		fmt.Fprintf(&builder, "## 第 %d 章 配置与部署\n\n", i+1)
		fmt.Fprintf(&builder, "### %d.1 背景\n\n", i+1)
		builder.WriteString(strings.Repeat("这一段描述网关的部署方式与注意事项，包含若干中文长句以贴近真实文档。", 6))
		builder.WriteString("\n\n")
		fmt.Fprintf(&builder, "### %d.2 步骤\n\n", i+1)
		for step := range 4 {
			fmt.Fprintf(&builder, "%d. 第 %d 步：%s\n", step+1, step+1, strings.Repeat("执行对应的配置命令并确认返回结果。", 2))
		}
		builder.WriteString("\n```bash\ndocker compose up -d\ncurl http://127.0.0.1:9527/health/live\n```\n\n")
	}
	return builder.String()
}

// benchPDFText 生成以换页符分隔的 PDF 提取文字。
func benchPDFText(pages int) string {
	var builder strings.Builder
	for i := range pages {
		fmt.Fprintf(&builder, "第 %d 页\n\n", i+1)
		for range 5 {
			builder.WriteString(strings.Repeat("这是从 PDF 中提取的正文段落，换行与空格可能不规整。", 4))
			builder.WriteString("\n\n")
		}
		if i != pages-1 {
			builder.WriteString("\f")
		}
	}
	return builder.String()
}

func BenchmarkSplitMarkdown(b *testing.B) {
	config := ChunkConfig{TargetTokens: 400, MaxTokens: 800, OverlapTokens: 40}
	for _, sections := range []int{1, 10, 50} {
		content := benchMarkdown(sections)
		b.Run(fmt.Sprintf("sections=%d/size=%dKB", sections, len(content)/1024), func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(content)))
			for b.Loop() {
				if _, err := Split(content, FormatMarkdown, config); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkSplitPDFText(b *testing.B) {
	config := ChunkConfig{TargetTokens: 400, MaxTokens: 800, OverlapTokens: 40}
	for _, pages := range []int{1, 10, 50} {
		content := benchPDFText(pages)
		b.Run(fmt.Sprintf("pages=%d/size=%dKB", pages, len(content)/1024), func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(content)))
			for b.Loop() {
				if _, err := Split(content, FormatPDFText, config); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkChunkPostProcess 覆盖每个切块都要做的两步：拼向量化文本与算内容哈希。
func BenchmarkChunkPostProcess(b *testing.B) {
	chunks, err := Split(benchMarkdown(10), FormatMarkdown, ChunkConfig{TargetTokens: 400, MaxTokens: 800, OverlapTokens: 40})
	if err != nil {
		b.Fatal(err)
	}
	if len(chunks) == 0 {
		b.Fatal("no chunks produced")
	}
	b.Run("EmbeddingText", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			for _, chunk := range chunks {
				_ = EmbeddingText(chunk.HeadingPath, chunk.Content)
			}
		}
	})
	b.Run("ContentHash", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			for _, chunk := range chunks {
				_ = ContentHash(chunk.HeadingPath, chunk.Content)
			}
		}
	})
}
