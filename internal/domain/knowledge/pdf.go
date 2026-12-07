package knowledge

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// PDFParserVersion 是 PDF 文字提取、逐页路由与规范化规则的版本，写入 knowledge_file.parser_version。
// 3：按页判断来源（文字层、需要多模态转写、空白页），不再按整份文档的平均字数判定扫描件。
const PDFParserVersion = 3

// ErrNoTextLayer 表示 PDF 没有任何可用的文字（通常是扫描件），重试也不会成功。
var ErrNoTextLayer = errors.New("pdf has no text layer")

// markedPageNumber 匹配带页码格式的行，如 “- 3 -”、“— 12 —”、“第 3 页”、“3 / 20”，出现在页首或页尾就去掉。
// plainPageNumber 匹配只有数字的行，如 “3”；它也可能是年份标题、表格里的数字，只有相邻页同样位置附近
// 也有页码、且数值相差 1～2 时才当作页码去掉。
var (
	markedPageNumber = regexp.MustCompile(`^(?:[-—–]+\s*(\d{1,4})\s*[-—–]+|第\s*(\d{1,4})\s*页|(\d{1,4})\s*/\s*\d{1,4})$`)
	plainPageNumber  = regexp.MustCompile(`^(\d{1,4})$`)
)

// pageNumberCandidate 是页首或页尾一行可能的页码。rank 是所在页在有文字的页面中的序号：
// 空页（空白页、交给模型转写的页面）不参与佐证，两侧的页面按相邻处理。
type pageNumberCandidate struct {
	page, rank, value int
	head              bool
	marked            bool
}

func pageNumberOf(line string, page int, head bool) (pageNumberCandidate, bool) {
	if match := markedPageNumber.FindStringSubmatch(line); match != nil {
		value, _ := strconv.Atoi(match[1] + match[2] + match[3])
		return pageNumberCandidate{page: page, value: value, head: head, marked: true}, true
	}
	if match := plainPageNumber.FindStringSubmatch(line); match != nil {
		value, _ := strconv.Atoi(match[1])
		return pageNumberCandidate{page: page, value: value, head: head}, true
	}
	return pageNumberCandidate{}, false
}

// pageNumberEdges 判断每页的首行、末行是不是页码。只有数字的行要有佐证：本页或相邻页的另一处页码与它相差 1～2
// （相差 0 的通常是每页重复的年份或页眉）。相邻指有文字的页面之间相邻，中间隔着的空页不算。
func pageNumberEdges(pages [][]string) (dropHead, dropTail []bool) {
	var candidates []pageNumberCandidate
	rank := 0
	for index, lines := range pages {
		if len(lines) == 0 {
			continue
		}
		if candidate, ok := pageNumberOf(lines[0], index, true); ok {
			candidate.rank = rank
			candidates = append(candidates, candidate)
		}
		if len(lines) > 1 {
			if candidate, ok := pageNumberOf(lines[len(lines)-1], index, false); ok {
				candidate.rank = rank
				candidates = append(candidates, candidate)
			}
		}
		rank++
	}
	dropHead, dropTail = make([]bool, len(pages)), make([]bool, len(pages))
	for _, candidate := range candidates {
		confirmed := candidate.marked
		for _, other := range candidates {
			if confirmed {
				break
			}
			if other == candidate || other.rank < candidate.rank-1 || other.rank > candidate.rank+1 {
				continue
			}
			if diff := other.value - candidate.value; diff != 0 && diff >= -2 && diff <= 2 {
				confirmed = true
			}
		}
		if confirmed && candidate.head {
			dropHead[candidate.page] = true
		} else if confirmed {
			dropTail[candidate.page] = true
		}
	}
	return dropHead, dropTail
}

// shortLinePercent：宽度不到页内最宽行这个百分比的行视为短行，之后断开段落。
const shortLinePercent = 80

// sentenceEnd 是段落可能结束的标点；以它结尾的行后断开段落，其余行与下一行拼接。
const sentenceEnd = "。！？；：.!?;:"

// NormalizePDFPages 把逐页提取的文字规范化后用换页符 \f 连接：去掉控制字符和页首、页尾单独成行的页码；
// 合并页内的硬换行（中文之间直接拼接，其他情况加一个空格）；以句末标点结尾的行、明显短于整行宽度的行
// （标题、表格行、段落末行）之后断开段落（空行分隔）。
// 不使用文字层的页面由调用方传入空字符串，保留页序。所有页面都没有可见字符时返回 ErrNoTextLayer。
func NormalizePDFPages(pages []string) (string, error) {
	if len(pages) == 0 {
		return "", ErrNoTextLayer
	}
	lines := make([][]string, len(pages))
	for index, page := range pages {
		lines[index] = pdfLines(page)
	}
	dropHead, dropTail := pageNumberEdges(lines)
	normalized := make([]string, len(pages))
	visible := 0
	for index, pageLines := range lines {
		if dropTail[index] {
			pageLines = pageLines[:len(pageLines)-1]
		}
		if dropHead[index] && len(pageLines) > 0 {
			pageLines = pageLines[1:]
		}
		normalized[index] = joinPDFLines(pageLines)
		for _, r := range normalized[index] {
			if !unicode.IsSpace(r) {
				visible++
			}
		}
	}
	if visible == 0 {
		return "", ErrNoTextLayer
	}
	return strings.Join(normalized, pageSeparator), nil
}

// pdfLines 去掉控制字符、合并空白，返回非空的行。
func pdfLines(page string) []string {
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
	return lines
}

// joinPDFLines 合并页内的硬换行并按段落断开。
func joinPDFLines(lines []string) string {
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
