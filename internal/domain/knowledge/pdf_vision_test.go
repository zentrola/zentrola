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
