package knowledge

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// EmptyPageMarker 是约定模型在页面没有文字时输出的标记。
const EmptyPageMarker = "<<EMPTY>>"

var (
	// fencedOutput 匹配整段输出被包在一个代码块里的情况（模型常加 ```markdown）。
	fencedOutput = regexp.MustCompile("(?s)^```[a-zA-Z]*\\s*\\n(.*?)\\n?```$")
	blankLines   = regexp.MustCompile(`\n{3,}`)
	// tablePaddingBefore、tablePaddingAfter 匹配表格行里竖线两侧为对齐补的连续空白（两个及以上）。
	tablePaddingBefore = regexp.MustCompile(`[ \t]{2,}\|`)
	tablePaddingAfter  = regexp.MustCompile(`\|[ \t]{2,}`)
	// tableRule 匹配表格的分隔行（如 |------|:---:|），tableDashes 匹配其中超过三个的横线。
	tableRule   = regexp.MustCompile(`^\|([ \t]*:?-+:?[ \t]*\|)+$`)
	tableDashes = regexp.MustCompile(`-{4,}`)
)

// CleanTranscription 整理模型转写的一页文字：去掉包住整段输出的代码块，统一换行，去掉每行行尾空白，
// 压掉表格里为对齐补的空白和横线，连续空行合并为一个，换页符换成换行（正文里的换页符只用于分页）。
// 输出只有空页标记时 empty 为 true。
func CleanTranscription(raw string) (content string, empty bool) {
	text := strings.TrimSpace(strings.ReplaceAll(raw, "\r\n", "\n"))
	if match := fencedOutput.FindStringSubmatch(text); match != nil {
		text = strings.TrimSpace(match[1])
	}
	if text == EmptyPageMarker {
		return "", true
	}
	text = strings.ReplaceAll(text, "\r", "\n")
	text = strings.ReplaceAll(text, pageSeparator, "\n")
	lines := strings.Split(text, "\n")
	for index, line := range lines {
		lines[index] = compactTableRow(strings.TrimRightFunc(line, func(r rune) bool { return r == ' ' || r == '\t' }))
	}
	text = blankLines.ReplaceAllString(strings.Join(lines, "\n"), "\n\n")
	return strings.TrimSpace(text), false
}

// compactTableRow 去掉 Markdown 表格行里为对齐补的空白和横线：它们不承载内容，却会占用切块长度。
// 只压缩竖线两侧两个及以上的空白，单个空格和单元格里的文字（包括公式里的 |x|）保持不变。
func compactTableRow(line string) string {
	row := strings.TrimLeft(line, " \t")
	if len(row) < 2 || !strings.HasPrefix(row, "|") || !strings.HasSuffix(row, "|") {
		return line
	}
	if tableRule.MatchString(row) {
		row = strings.NewReplacer(" ", "", "\t", "").Replace(row)
		return tableDashes.ReplaceAllString(row, "---")
	}
	row = tablePaddingBefore.ReplaceAllString(row, " |")
	return tablePaddingAfter.ReplaceAllString(row, "| ")
}

// LooksIncomplete 判断转写结果是否在表格中途结束：最后一行是没写完的表格行（以 | 开头却不以 | 结尾），
// 或者表格只写了表头和分隔行就结束了。模型偶尔在补对齐空格、横线时提前停止输出，这时并不报告截断，
// 表格内容却全部丢失。content 应是 CleanTranscription 整理过的文字。
func LooksIncomplete(content string) bool {
	lines := strings.Split(strings.TrimSpace(content), "\n")
	last := strings.TrimSpace(lines[len(lines)-1])
	if !strings.HasPrefix(last, "|") {
		return false
	}
	if len(last) < 2 || !strings.HasSuffix(last, "|") {
		return true
	}
	if !tableRule.MatchString(last) || len(lines) < 2 {
		return false
	}
	header := strings.TrimSpace(lines[len(lines)-2])
	return strings.HasPrefix(header, "|") && !tableRule.MatchString(header)
}

// refusalPhrases 是模型拒绝转写或只给说明时的常见开头特征，只用于判断很短的输出。
var refusalPhrases = []string{
	"无法识别", "无法转写", "无法读取", "无法辨认", "抱歉", "对不起",
	"i can't", "i cannot", "i can not", "i'm sorry", "i am sorry", "i'm unable", "i am unable", "sorry,", "unable to",
}

// maxRefusalRunes：超过这个长度的输出按正文处理，避免正文里恰好出现“抱歉”等词时被误判。
const maxRefusalRunes = 200

// LooksLikeRefusal 判断转写结果是否是拒答或说明文字，而不是页面上的文字。
func LooksLikeRefusal(content string) bool {
	text := strings.ToLower(strings.TrimSpace(content))
	if text == "" || utf8.RuneCountInString(text) > maxRefusalRunes {
		return false
	}
	for _, phrase := range refusalPhrases {
		if strings.Contains(text, phrase) {
			return true
		}
	}
	return false
}
