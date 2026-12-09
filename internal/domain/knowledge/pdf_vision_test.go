package knowledge

import "testing"

func TestCleanTranscription(t *testing.T) {
	tests := []struct {
		name, raw, want string
		empty           bool
	}{
		{"plain", "第一段  \r\n\r\n\r\n\r\n第二段\t", "第一段\n\n第二段", false},
		{"fenced", "```markdown\n# 标题\n\n| a | b |\n```", "# 标题\n\n| a | b |", false},
		{"empty marker", "  " + EmptyPageMarker + "\n", "", true},
		{"fenced empty marker", "```\n" + EmptyPageMarker + "\n```", "", true},
		{"form feed", "上一页\f下一页", "上一页\n下一页", false},
		{"inner fence kept", "说明\n```go\nx\n```", "说明\n```go\nx\n```", false},
		{"table padding", "| 分类   | 指标名称     |\n|--------|:------------:|\n|        | 总得分       |",
			"| 分类 | 指标名称 |\n|---|:---:|\n| | 总得分 |", false},
		{"compact table kept", "| a | b |\n|---|---|\n| $|x|$ | 1 |", "| a | b |\n|---|---|\n| $|x|$ | 1 |", false},
		{"spaced rule", "| --- | :-----: |", "|---|:---:|", false},
		{"indented table", "  |  a  |  b  |", "| a | b |", false},
		{"not a table", "正文  |  不是表格", "正文  |  不是表格", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, empty := CleanTranscription(tt.raw)
			if got != tt.want || empty != tt.empty {
				t.Fatalf("CleanTranscription() = %q, %v; want %q, %v", got, empty, tt.want, tt.empty)
			}
		})
	}
}

func TestLooksIncomplete(t *testing.T) {
	tests := []struct {
		name, text string
		want       bool
	}{
		{"plain text", "# 标题\n\n正文", false},
		{"complete table", "| a | b |\n|---|---|\n| 1 | 2 |", false},
		{"text after table", "| a | b |\n|---|---|\n| 1 | 2 |\n\n来源：某机构", false},
		{"cut rule", "# 数据指标定义\n\n| 分类 | 指标名称 |\n|--------|-----------", true},
		{"cut row", "| a | b |\n|---|---|\n| 1 | 2 和", true},
		{"header and rule only", "说明\n\n| a | b |\n|---|---|", true},
		{"bare pipe", "正文\n|", true},
		{"rule alone", "|---|---|", false},
		{"blockquote chart", "> [图表] 标题；柱状图\n> - A 1", false},
	}
	for _, tt := range tests {
		if got := LooksIncomplete(tt.text); got != tt.want {
			t.Errorf("%s: LooksIncomplete(%q) = %v, want %v", tt.name, tt.text, got, tt.want)
		}
	}
}

func TestLooksLikeRefusal(t *testing.T) {
	long := ""
	for range 30 {
		long += "抱歉的是这段正文本身很长。"
	}
	tests := []struct {
		text string
		want bool
	}{
		{"抱歉，我无法识别这张图片中的文字。", true},
		{"I'm sorry, but I can't help with that.", true},
		{"Unable to read the text in this image.", true},
		{"第三章 总则", false},
		{"", false},
		{long, false},
	}
	for _, tt := range tests {
		if got := LooksLikeRefusal(tt.text); got != tt.want {
			t.Errorf("LooksLikeRefusal(%q) = %v, want %v", tt.text, got, tt.want)
		}
	}
}
