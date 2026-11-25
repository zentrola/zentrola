package knowledge

import (
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// PDFParserVersion 是 PDF 文字提取与规范化规则的版本，写入 knowledge_file.parser_version。
const PDFParserVersion = 1

// minAverageRunesPerPage 是判定有文字层的最低平均每页非空白字符数；低于它视为扫描件。
const minAverageRunesPerPage = 20

// ErrNoTextLayer 表示 PDF 没有可提取的文字层（通常是扫描件），重试也不会成功。
var ErrNoTextLayer = errors.New("pdf has no text layer")

// pageNumberLine 匹配单独成行的页码，如 “3”、“- 3 -”、“— 12 —”、“第 3 页”、“3 / 20”。
var pageNumberLine = regexp.MustCompile(`^(?:[-—–\s]*\d{1,4}[-—–\s]*|第\s*\d{1,4}\s*页|\d{1,4}\s*/\s*\d{1,4})$`)

// shortLinePercent：宽度不到页内最宽行这个百分比的行视为短行，之后断开段落。
const shortLinePercent = 80

// sentenceEnd 是段落可能结束的标点；以它结尾的行后断开段落，其余行与下一行拼接。
const sentenceEnd = "。！？；：.!?;:"

// NormalizePDFPages 把逐页提取的文字规范化后用换页符 \f 连接：去掉控制字符和页首、页尾单独成行的页码；
// 合并页内的硬换行（中文之间直接拼接，其他情况加一个空格）；以句末标点结尾的行、明显短于整行宽度的行
// （标题、表格行、段落末行）之后断开段落（空行分隔）。
// 平均每页非空白字符少于 20 个时视为扫描件，返回 ErrNoTextLayer。
func NormalizePDFPages(pages []string) (string, error) {
	if len(pages) == 0 {
		return "", ErrNoTextLayer
	}
	normalized := make([]string, len(pages))
	visible := 0
	for index, page := range pages {
		normalized[index] = normalizePDFPage(page)
		for _, r := range normalized[index] {
			if !unicode.IsSpace(r) {
				visible++
			}
		}
	}
	if visible < minAverageRunesPerPage*len(pages) {
		return "", ErrNoTextLayer
	}
	return strings.Join(normalized, pageSeparator), nil
}

func normalizePDFPage(page string) string {
	page = strings.ReplaceAll(page, "\r\n", "\n")
	page = strings.ReplaceAll(page, "\r", "\n")
	page = strings.Map(func(r rune) rune {
		switch {
		case r == '\n':
			return r
		case r == '\t', unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r), r == '\uFEFF', r == utf8.RuneError:
			return -1
		}
		return r
	}, page)
	var lines []string
	for _, line := range strings.Split(page, "\n") {
		if line = strings.Join(strings.Fields(line), " "); line != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) > 0 && pageNumberLine.MatchString(lines[0]) {
		lines = lines[1:]
	}
	if len(lines) > 0 && pageNumberLine.MatchString(lines[len(lines)-1]) {
		lines = lines[:len(lines)-1]
	}
	widest := 0
	for _, line := range lines {
		widest = max(widest, displayWidth(line))
	}
	var paragraphs []string
	var current strings.Builder
	for _, line := range lines {
		if current.Len() > 0 {
			previous, _ := utf8.DecodeLastRuneInString(current.String())
			next, _ := utf8.DecodeRuneInString(line)
			if !(joinsWithoutSpace(previous) && joinsWithoutSpace(next)) {
				current.WriteByte(' ')
			}
		}
		current.WriteString(line)
		last, _ := utf8.DecodeLastRuneInString(line)
		// 明显短于整行宽度的行是标题、表格行或段落的最后一行，之后断开。
		if strings.ContainsRune(sentenceEnd, last) || displayWidth(line)*10 < widest*shortLinePercent/10 {
			paragraphs = append(paragraphs, current.String())
			current.Reset()
		}
	}
	if current.Len() > 0 {
		paragraphs = append(paragraphs, current.String())
	}
	return strings.Join(paragraphs, "\n\n")
}

// joinsWithoutSpace 判断换行两侧的字符能否直接拼接：中日韩文字与全角标点之间不加空格。
func joinsWithoutSpace(r rune) bool {
	return isCJK(r) || unicode.In(r, unicode.Han) || (r >= 0x3000 && r <= 0x303F) || (r >= 0xFF00 && r <= 0xFFEF)
}

// displayWidth 估算一行的显示宽度：中日韩文字与全角字符算 2，其余算 1。
func displayWidth(line string) int {
	width := 0
	for _, r := range line {
		if joinsWithoutSpace(r) {
			width += 2
		} else {
			width++
		}
	}
	return width
}
