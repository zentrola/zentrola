package knowledge

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// checkInvariants 校验所有切块都满足的约束：序号连续、正文非空、哈希一致、不超过上限。
func checkInvariants(t *testing.T, chunks []Chunk, config ChunkConfig) {
	t.Helper()
	for index, chunk := range chunks {
		if chunk.Seq != index {
			t.Errorf("chunk %d has seq %d", index, chunk.Seq)
		}
		if strings.TrimSpace(chunk.Content) == "" || chunk.Content != strings.TrimSpace(chunk.Content) {
			t.Errorf("chunk %d content is empty or untrimmed: %q", index, chunk.Content)
		}
		if chunk.ContentHash != ContentHash(chunk.HeadingPath, chunk.Content) || len(chunk.ContentHash) != 64 {
			t.Errorf("chunk %d hash mismatch", index)
		}
		if chunk.TokenCount != EstimateTokens(EmbeddingText(chunk.HeadingPath, chunk.Content)) {
			t.Errorf("chunk %d token count mismatch", index)
		}
		if chunk.TokenCount > config.MaxTokens {
			t.Errorf("chunk %d has %d tokens, above max %d:\n%s", index, chunk.TokenCount, config.MaxTokens, chunk.Content)
		}
	}
}

func mustSplit(t *testing.T, content string, format Format, config ChunkConfig) []Chunk {
	t.Helper()
	chunks, err := Split(content, format, config)
	if err != nil {
		t.Fatal(err)
	}
	checkInvariants(t, chunks, config)
	return chunks
}

func repeatSentences(sentence string, count int) string {
	parts := make([]string, count)
	for index := range parts {
		parts[index] = fmt.Sprintf("%s%d。", sentence, index)
	}
	return strings.Join(parts, "")
}

func TestEstimateTokens(t *testing.T) {
	for _, tc := range []struct {
		text string
		want int
	}{
		{"", 0},
		{"请假", 3},                     // 2 × 1.1 = 2.2
		{"leave policy", 3},           // 2.6 × 1.1 = 2.86
		{"请假 leave policy 2024。", 8},  // (2 + 3.9 + 0.5) × 1.1 = 7.04
		{"a_b", 4},                    // 1.3 + 0.5 + 1.3 = 3.1 × 1.1 = 3.41
		{"internationalization", 6},   // 20 个字符：1.3 + 8 × 0.5 = 5.3 × 1.1 = 5.83
		{strings.Repeat("f", 64), 31}, // 64 位十六进制哈希：1.3 + 52 × 0.5 = 27.3 × 1.1 = 30.03
		{"   \n\t", 0},
	} {
		if got := EstimateTokens(tc.text); got != tc.want {
			t.Errorf("EstimateTokens(%q) = %d, want %d", tc.text, got, tc.want)
		}
	}
}

func TestSplitRejectsInvalidConfig(t *testing.T) {
	for _, config := range []ChunkConfig{
		{TargetTokens: 0, MaxTokens: 10},
		{TargetTokens: 20, MaxTokens: 10},
		{TargetTokens: 10, MaxTokens: 20, OverlapTokens: 10},
		{TargetTokens: 10, MaxTokens: 20, OverlapTokens: -1},
	} {
		if _, err := Split("内容", FormatMarkdown, config); !errors.Is(err, ErrInvalidChunkConfig) {
			t.Errorf("config %+v error = %v", config, err)
		}
	}
	if _, err := Split("内容", Format(99), ChunkConfig{TargetTokens: 10, MaxTokens: 20}); !errors.Is(err, ErrInvalidChunkConfig) {
		t.Errorf("unknown format error = %v", err)
	}
}

func TestSplitMarkdownStructure(t *testing.T) {
	config := ChunkConfig{TargetTokens: 40, MaxTokens: 80, OverlapTokens: 5}
	long := func(prefix string) string { return repeatSentences(prefix, 4) } // 每段约 30 Token，不会被合并
	for _, tc := range []struct {
		name      string
		content   string
		wantPaths []string
		check     func(t *testing.T, chunks []Chunk)
	}{
		{
			name:      "multi level headings",
			content:   "# 考勤制度\n\n" + long("总则") + "\n\n## 请假流程\n\n" + long("请假") + "\n\n### 病假\n\n" + long("病假"),
			wantPaths: []string{"考勤制度", "考勤制度 > 请假流程", "考勤制度 > 请假流程 > 病假"},
			check: func(t *testing.T, chunks []Chunk) {
				for _, chunk := range chunks {
					if strings.Contains(chunk.Content, "#") {
						t.Errorf("heading line leaked into content: %q", chunk.Content)
					}
				}
			},
		},
		{
			name:      "skipped heading level and empty section",
			content:   "# 手册\n## 空章节\n### 细则\n\n" + long("细则"),
			wantPaths: []string{"手册 > 空章节 > 细则"},
		},
		{
			name:      "setext headings and no heading preamble",
			content:   long("前言") + "\n\n产品概览\n========\n\n" + long("概览") + "\n\n安装\n----\n\n" + long("安装"),
			wantPaths: []string{"", "产品概览", "产品概览 > 安装"},
		},
		{
			name:      "image keeps alt text",
			content:   "# 架构\n\n" + long("说明") + "![系统架构图](https://example.com/a.png)",
			wantPaths: []string{"架构"},
			check: func(t *testing.T, chunks []Chunk) {
				if !strings.Contains(chunks[0].Content, "系统架构图") || strings.Contains(chunks[0].Content, "example.com") {
					t.Errorf("image was not replaced by alt text: %q", chunks[0].Content)
				}
			},
		},
		{
			name:      "short sections merge within the same top heading only",
			content:   "# 制度\n\n## 甲\n\n短内容一。\n\n## 乙\n\n短内容二。\n\n# 附录\n\n短内容三。",
			wantPaths: []string{"制度", "附录"},
			check: func(t *testing.T, chunks []Chunk) {
				if !strings.Contains(chunks[0].Content, "甲\n\n短内容一。") || !strings.Contains(chunks[0].Content, "乙\n\n短内容二。") {
					t.Errorf("merged sections lost their relative headings: %q", chunks[0].Content)
				}
				if strings.Contains(chunks[1].Content, "短内容二") {
					t.Errorf("chunks merged across top-level headings: %q", chunks[1].Content)
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chunks := mustSplit(t, tc.content, FormatMarkdown, config)
			paths := make([]string, 0, len(chunks))
			for _, chunk := range chunks {
				paths = append(paths, chunk.HeadingPath)
				if chunk.PageStart != 0 || chunk.PageEnd != 0 {
					t.Errorf("markdown chunk has page numbers: %+v", chunk)
				}
			}
			if strings.Join(paths, "|") != strings.Join(tc.wantPaths, "|") {
				t.Fatalf("paths = %q, want %q", paths, tc.wantPaths)
			}
			if tc.check != nil {
				tc.check(t, chunks)
			}
		})
	}
}

func TestSplitLongParagraphWithOverlap(t *testing.T) {
	config := ChunkConfig{TargetTokens: 100, MaxTokens: 150, OverlapTokens: 20}
	content := "# 长文\n\n" + repeatSentences("员工请假应当提前在系统中提交申请并注明事由", 40)
	chunks := mustSplit(t, content, FormatMarkdown, config)
	if len(chunks) < 5 {
		t.Fatalf("long paragraph produced %d chunks", len(chunks))
	}
	for index := 1; index < len(chunks); index++ {
		previous := strings.TrimSpace(chunks[index-1].Content)
		head := strings.SplitN(chunks[index].Content, "\n\n", 2)[0]
		if head == "" || !strings.HasSuffix(previous, head) {
			t.Fatalf("chunk %d does not start with the tail of chunk %d: head=%q", index, index-1, head)
		}
		if EstimateTokens(head) > config.OverlapTokens {
			t.Fatalf("overlap %q exceeds %d tokens", head, config.OverlapTokens)
		}
		if chunks[index].HeadingPath != "长文" {
			t.Fatalf("split chunk lost heading path: %q", chunks[index].HeadingPath)
		}
	}
}

func TestSplitMixedLanguageAndHardCut(t *testing.T) {
	config := ChunkConfig{TargetTokens: 30, MaxTokens: 40, OverlapTokens: 0}
	mixed := strings.Repeat("Zentrola 支持 knowledge base 检索, ", 30)
	chunks := mustSplit(t, mixed, FormatText, config)
	if len(chunks) < 2 {
		t.Fatalf("mixed text produced %d chunks", len(chunks))
	}
	// 没有任何切分点的超长文本按字符截断。
	unbroken := strings.Repeat("知", 200)
	chunks = mustSplit(t, unbroken, FormatText, config)
	joined := ""
	for _, chunk := range chunks {
		joined += chunk.Content
	}
	if joined != unbroken || len(chunks) < 5 {
		t.Fatalf("hard cut lost text or did not split: %d chunks", len(chunks))
	}
}

func TestSplitLargeTableRepeatsHeader(t *testing.T) {
	config := ChunkConfig{TargetTokens: 60, MaxTokens: 90, OverlapTokens: 10}
	rows := make([]string, 0, 30)
	for index := range 30 {
		rows = append(rows, fmt.Sprintf("| 员工%d | 年假 | %d 天 |", index, index%15))
	}
	header := "| 姓名 | 假期类型 | 天数 |\n| --- | --- | ---: |"
	content := "# 假期余额\n\n" + header + "\n" + strings.Join(rows, "\n")
	chunks := mustSplit(t, content, FormatMarkdown, config)
	if len(chunks) < 3 {
		t.Fatalf("large table produced %d chunks", len(chunks))
	}
	seen := 0
	for _, chunk := range chunks {
		if !strings.HasPrefix(chunk.Content, header+"\n") {
			t.Fatalf("table chunk does not start with the header:\n%s", chunk.Content)
		}
		seen += strings.Count(chunk.Content, "| 员工")
	}
	if seen != 30 {
		t.Fatalf("table rows were lost or duplicated: %d", seen)
	}
	// 小表格整体作为一块。
	small := mustSplit(t, "# 小表\n\n"+header+"\n"+strings.Join(rows[:2], "\n"), FormatMarkdown, config)
	if len(small) != 1 || !strings.HasPrefix(small[0].Content, header) {
		t.Fatalf("small table was split: %+v", small)
	}
}

func TestSplitLongCodeBlockByBlankLines(t *testing.T) {
	config := ChunkConfig{TargetTokens: 60, MaxTokens: 90, OverlapTokens: 10}
	functions := make([]string, 0, 12)
	for index := range 12 {
		functions = append(functions, fmt.Sprintf("func handler%d(w http.ResponseWriter) {\n\tw.WriteHeader(%d)\n}", index, 200+index))
	}
	content := "# 示例\n\n```go\n" + strings.Join(functions, "\n\n") + "\n```"
	chunks := mustSplit(t, content, FormatMarkdown, config)
	if len(chunks) < 2 {
		t.Fatalf("long code block produced %d chunks", len(chunks))
	}
	total := 0
	for _, chunk := range chunks {
		if !strings.HasPrefix(chunk.Content, "```go\n") || !strings.HasSuffix(chunk.Content, "\n```") {
			t.Fatalf("code chunk is not fenced:\n%s", chunk.Content)
		}
		total += strings.Count(chunk.Content, "func handler")
		if strings.Count(chunk.Content, "{") != strings.Count(chunk.Content, "}") {
			t.Fatalf("code chunk split inside a function:\n%s", chunk.Content)
		}
	}
	if total != 12 {
		t.Fatalf("functions lost or duplicated: %d", total)
	}
}

func TestSplitLongListKeepsItems(t *testing.T) {
	config := ChunkConfig{TargetTokens: 50, MaxTokens: 80, OverlapTokens: 10}
	items := make([]string, 0, 20)
	for index := range 20 {
		items = append(items, fmt.Sprintf("- 第%d条：员工应遵守考勤规定\n  - 补充说明%d", index, index))
	}
	content := "# 守则\n\n" + strings.Join(items, "\n")
	chunks := mustSplit(t, content, FormatMarkdown, config)
	if len(chunks) < 3 {
		t.Fatalf("long list produced %d chunks", len(chunks))
	}
	total := 0
	for _, chunk := range chunks {
		for _, line := range strings.Split(chunk.Content, "\n") {
			if strings.HasPrefix(line, "- 第") {
				total++
			}
		}
		if strings.Count(chunk.Content, "- 第") != strings.Count(chunk.Content, "  - 补充说明") {
			t.Fatalf("list item separated from its nested item:\n%s", chunk.Content)
		}
	}
	if total != 20 {
		t.Fatalf("list items lost or duplicated: %d", total)
	}
}

func TestSplitPlainText(t *testing.T) {
	config := ChunkConfig{TargetTokens: 400, MaxTokens: 800, OverlapTokens: 50}
	chunks := mustSplit(t, "只有一行的文本", FormatText, config)
	if len(chunks) != 1 || chunks[0].Content != "只有一行的文本" || chunks[0].HeadingPath != "" {
		t.Fatalf("single line text = %+v", chunks)
	}
	if chunks := mustSplit(t, "  \n\n \t", FormatText, config); len(chunks) != 0 {
		t.Fatalf("blank text produced chunks: %+v", chunks)
	}
	// 纯文本不识别 Markdown 标题。
	chunks = mustSplit(t, "# 不是标题\n\n正文", FormatText, config)
	if len(chunks) != 1 || chunks[0].HeadingPath != "" || !strings.HasPrefix(chunks[0].Content, "# 不是标题") {
		t.Fatalf("plain text treated markdown syntax specially: %+v", chunks)
	}
}

func TestSplitPDFTextTracksPages(t *testing.T) {
	small := ChunkConfig{TargetTokens: 30, MaxTokens: 60, OverlapTokens: 5}
	pages := []string{
		repeatSentences("第一页内容", 3),
		"   ",
		repeatSentences("第三页内容", 3),
	}
	chunks := mustSplit(t, strings.Join(pages, "\f"), FormatPDFText, small)
	if len(chunks) < 2 {
		t.Fatalf("pdf text produced %d chunks", len(chunks))
	}
	for _, chunk := range chunks {
		if chunk.PageStart < 1 || chunk.PageEnd < chunk.PageStart || chunk.HeadingPath != "" {
			t.Fatalf("invalid pdf chunk: %+v", chunk)
		}
		if chunk.PageStart == 2 || chunk.PageEnd == 2 && !strings.Contains(chunk.Content, "第三页") {
			t.Fatalf("blank page produced content: %+v", chunk)
		}
	}
	if chunks[0].PageStart != 1 || chunks[len(chunks)-1].PageEnd != 3 {
		t.Fatalf("page range = %d..%d", chunks[0].PageStart, chunks[len(chunks)-1].PageEnd)
	}
	// 目标长度足够时，段落跨页累积到同一块。
	large := ChunkConfig{TargetTokens: 400, MaxTokens: 800, OverlapTokens: 50}
	chunks = mustSplit(t, strings.Join(pages, "\f"), FormatPDFText, large)
	if len(chunks) != 1 || chunks[0].PageStart != 1 || chunks[0].PageEnd != 3 {
		t.Fatalf("cross-page chunk = %+v", chunks)
	}
	chunks = mustSplit(t, "只有一页", FormatPDFText, large)
	if len(chunks) != 1 || chunks[0].PageStart != 1 || chunks[0].PageEnd != 1 {
		t.Fatalf("single page chunk = %+v", chunks)
	}
}

func TestSplitIsDeterministic(t *testing.T) {
	config := ChunkConfig{TargetTokens: 40, MaxTokens: 80, OverlapTokens: 5}
	content := "# 甲\n\n" + repeatSentences("内容", 30) + "\n\n## 乙\n\n- 一\n- 二\n\n| a | b |\n|---|---|\n| 1 | 2 |"
	first := mustSplit(t, content, FormatMarkdown, config)
	second := mustSplit(t, content, FormatMarkdown, config)
	if fmt.Sprint(first) != fmt.Sprint(second) {
		t.Fatal("chunking is not deterministic")
	}
}

func TestOverlapTail(t *testing.T) {
	text := "第一句话很长很长很长。第二句。第三句。"
	if got := overlapTail(text, EstimateTokens("第二句。第三句。")); got != "第二句。第三句。" {
		t.Fatalf("overlap = %q", got)
	}
	if got := overlapTail(text, 0); got != "" {
		t.Fatalf("zero budget overlap = %q", got)
	}
	// 单句超出预算时按字符取尾部，从词边界开始。
	if got := overlapTail("this is one very long english sentence without stops", 5); got == "" || strings.HasPrefix(got, "s ") || EstimateTokens(got) > 5 {
		t.Fatalf("rune tail overlap = %q", got)
	}
}

func TestSplitCutsLongWords(t *testing.T) {
	// 证书、base64 数据或压缩代码是一个超长的“词”，必须按长度估算并按字符切开，不能整段当作几个 Token。
	// Markdown 图片语法会被替换成替代文字，内嵌的 base64 图片不会进入切块。
	config := ChunkConfig{TargetTokens: 400, MaxTokens: 800, OverlapTokens: 50}
	long := strings.Repeat("MIIBIjANBgkqhkiG9w0BAQEFAAOC", 4000)
	for name, tc := range map[string]struct {
		content string
		format  Format
	}{
		"text":     {"证书内容：" + long, FormatText},
		"markdown": {"# 证书\n\n```\n" + long + "\n```", FormatMarkdown},
	} {
		chunks, err := Split(tc.content, tc.format, config)
		if err != nil {
			t.Fatal(err)
		}
		if len(chunks) < 50 {
			t.Fatalf("%s: long word produced only %d chunks", name, len(chunks))
		}
		for index, chunk := range chunks {
			if chunk.TokenCount > config.MaxTokens || len(chunk.Content) > config.MaxTokens*3 {
				t.Fatalf("%s chunk %d: %d tokens, %d bytes", name, index, chunk.TokenCount, len(chunk.Content))
			}
		}
	}
}

func TestSplitCapsLongHeadingPath(t *testing.T) {
	// 段落下一行紧跟 --- 时整段成为 Setext 标题；标题路径再长，切块也不能超过最大长度。
	config := ChunkConfig{TargetTokens: 60, MaxTokens: 100, OverlapTokens: 0}
	longTitle := strings.Repeat("很长的标题", 20)
	for name, content := range map[string]string{
		"atx":    "# " + longTitle + "\n\n" + strings.Repeat("正文内容需要切块。", 60),
		"setext": strings.Repeat("这一段文字被误当成标题。", 12) + "\n---\n\n" + strings.Repeat("正文内容需要切块。", 60),
		"nested": "# 一级\n\n## " + longTitle + "\n\n### 三级\n\n" + strings.Repeat("正文内容需要切块。", 60),
	} {
		chunks, err := Split(content, FormatMarkdown, config)
		if err != nil {
			t.Fatal(err)
		}
		for index, chunk := range chunks {
			if chunk.TokenCount > config.MaxTokens {
				t.Fatalf("%s chunk %d: %d tokens > %d (heading %q)", name, index, chunk.TokenCount, config.MaxTokens, chunk.HeadingPath)
			}
			if EstimateTokens(chunk.HeadingPath+"\n") > config.MaxTokens/4 {
				t.Fatalf("%s chunk %d: heading path too long: %q", name, index, chunk.HeadingPath)
			}
		}
	}
	// 较短的标题路径保持不变。
	chunks, err := Split("# 一级\n\n## 二级\n\n正文", FormatMarkdown, config)
	if err != nil || len(chunks) != 1 || chunks[0].HeadingPath != "一级 > 二级" {
		t.Fatalf("short path changed: %+v err=%v", chunks, err)
	}
}
