package knowledge

import (
	"regexp"
	"strings"
)

// blockKind 是切块关心的 Markdown 块级元素类型。只识别块级结构，行内语法原样保留。
type blockKind int

const (
	blockProse blockKind = iota // 段落、引用、HTML 等按文本处理的块
	blockList
	blockTable
	blockCode
)

type block struct {
	kind blockKind
	text string
	// units 是可以整体移动的最小单位：列表项、表格数据行、代码块中按空行分开的段。
	units []string
	// header 是表格的表头和分隔行，大表格按行分组时每组都重复；代码块是开头的围栏行。
	header string
	// footer 是代码块的结束围栏行。
	footer string
}

// section 是同一组标题下的内容；path 是从一级标题开始的标题路径，group 区分一级标题，
// 小块合并不跨越一级标题。
type section struct {
	path   []string
	group  int
	blocks []block
}

var (
	atxHeading     = regexp.MustCompile(`^ {0,3}(#{1,6})(?:[ \t]+(.*?))?(?:[ \t]+#+)?[ \t]*$`)
	setextHeading  = regexp.MustCompile(`^ {0,3}(=+|-+)[ \t]*$`)
	fenceOpen      = regexp.MustCompile("^( {0,3})(`{3,}|~{3,})(.*)$")
	thematicBreak  = regexp.MustCompile(`^ {0,3}((\*[ \t]*){3,}|(-[ \t]*){3,}|(_[ \t]*){3,})$`)
	listItem       = regexp.MustCompile(`^( {0,3})([-+*]|\d{1,9}[.)])([ \t]+|$)`)
	blockquoteLine = regexp.MustCompile(`^ {0,3}>`)
	tableDelimiter = regexp.MustCompile(`^[ \t]*\|?[ \t]*:?-+:?[ \t]*(\|[ \t]*:?-+:?[ \t]*)*\|?[ \t]*$`)
	markdownImage  = regexp.MustCompile(`!\[([^\]]*)\]\([^)]*\)`)
)

// parseMarkdown 按行扫描块级结构，返回按标题划分的章节。没有正文的章节被丢弃。
func parseMarkdown(content string) []section {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	sections := make([]section, 0)
	current := section{}
	type heading struct {
		level int
		text  string
	}
	stack := make([]heading, 0)
	group := 0
	flushSection := func() {
		if len(current.blocks) > 0 {
			sections = append(sections, current)
		}
	}
	startSection := func(level int, text string) {
		flushSection()
		for len(stack) > 0 && stack[len(stack)-1].level >= level {
			stack = stack[:len(stack)-1]
		}
		stack = append(stack, heading{level: level, text: text})
		if level == 1 {
			group++
		}
		path := make([]string, 0, len(stack))
		for _, item := range stack {
			if item.text != "" {
				path = append(path, item.text)
			}
		}
		current = section{path: path, group: group}
	}
	addBlock := func(b block) {
		if strings.TrimSpace(b.text) == "" {
			return
		}
		if b.kind != blockCode {
			b.text = markdownImage.ReplaceAllString(b.text, "$1")
			for index := range b.units {
				b.units[index] = markdownImage.ReplaceAllString(b.units[index], "$1")
			}
		}
		current.blocks = append(current.blocks, b)
	}

	for index := 0; index < len(lines); {
		line := lines[index]
		switch {
		case strings.TrimSpace(line) == "":
			index++
		case fenceOpen.MatchString(line):
			end := closingFence(lines, index)
			addBlock(codeBlock(lines[index:end]))
			index = end
		case atxHeading.MatchString(line):
			match := atxHeading.FindStringSubmatch(line)
			startSection(len(match[1]), strings.TrimSpace(match[2]))
			index++
		case thematicBreak.MatchString(line):
			index++
		case listItem.MatchString(line):
			end := listEnd(lines, index)
			addBlock(listBlock(lines[index:end]))
			index = end
		case blockquoteLine.MatchString(line):
			end := index
			for end < len(lines) && blockquoteLine.MatchString(lines[end]) {
				end++
			}
			addBlock(block{kind: blockProse, text: strings.Join(lines[index:end], "\n")})
			index = end
		case strings.Contains(line, "|") && index+1 < len(lines) && tableDelimiter.MatchString(lines[index+1]) && strings.Contains(lines[index+1], "-"):
			end := index + 2
			for end < len(lines) && strings.TrimSpace(lines[end]) != "" && strings.Contains(lines[end], "|") {
				end++
			}
			addBlock(tableBlock(lines[index:end]))
			index = end
		default:
			end := index + 1
			for end < len(lines) && !startsBlock(lines, end) {
				end++
			}
			// 段落后紧跟 === 或 --- 时是 Setext 标题。
			if end < len(lines) && setextHeading.MatchString(lines[end]) {
				level := 2
				if strings.Contains(lines[end], "=") {
					level = 1
				}
				startSection(level, strings.TrimSpace(strings.Join(lines[index:end], " ")))
				index = end + 1
				continue
			}
			addBlock(block{kind: blockProse, text: strings.Join(lines[index:end], "\n")})
			index = end
		}
	}
	flushSection()
	return sections
}

// startsBlock 判断某行是否结束当前段落：空行或另一种块的开头。
func startsBlock(lines []string, index int) bool {
	line := lines[index]
	return strings.TrimSpace(line) == "" || fenceOpen.MatchString(line) || atxHeading.MatchString(line) ||
		listItem.MatchString(line) || blockquoteLine.MatchString(line) || setextHeading.MatchString(line) ||
		thematicBreak.MatchString(line)
}

func closingFence(lines []string, start int) int {
	match := fenceOpen.FindStringSubmatch(lines[start])
	marker := match[2]
	for index := start + 1; index < len(lines); index++ {
		trimmed := strings.TrimSpace(lines[index])
		if strings.HasPrefix(trimmed, marker[:3]) && strings.Trim(trimmed, marker[:1]) == "" && len(trimmed) >= len(marker) {
			return index + 1
		}
	}
	return len(lines)
}

// codeBlock 记录围栏行，超长时按空行分段，每段重新包上围栏。
func codeBlock(lines []string) block {
	b := block{kind: blockCode, text: strings.Join(lines, "\n"), header: lines[0]}
	body := lines[1:]
	if len(body) > 0 && closingFenceLine(lines[0], body[len(body)-1]) {
		b.footer = body[len(body)-1]
		body = body[:len(body)-1]
	} else {
		marker := fenceOpen.FindStringSubmatch(lines[0])[2]
		b.footer = marker
	}
	var current []string
	for _, line := range body {
		if strings.TrimSpace(line) == "" && len(current) > 0 {
			b.units = append(b.units, strings.Join(current, "\n"))
			current = nil
			continue
		}
		if strings.TrimSpace(line) != "" || len(current) > 0 {
			current = append(current, line)
		}
	}
	if len(current) > 0 {
		b.units = append(b.units, strings.Join(current, "\n"))
	}
	return b
}

func closingFenceLine(open, line string) bool {
	marker := fenceOpen.FindStringSubmatch(open)[2]
	trimmed := strings.TrimSpace(line)
	return len(trimmed) >= len(marker) && strings.Trim(trimmed, marker[:1]) == ""
}

// listEnd 找到列表结束的位置：列表项、缩进的续行，以及后面仍是列表内容的空行都属于列表。
func listEnd(lines []string, start int) int {
	index := start + 1
	for index < len(lines) {
		line := lines[index]
		switch {
		case listItem.MatchString(line):
			index++
		case strings.TrimSpace(line) == "":
			next := index + 1
			for next < len(lines) && strings.TrimSpace(lines[next]) == "" {
				next++
			}
			if next < len(lines) && (listItem.MatchString(lines[next]) || isIndented(lines[next])) {
				index = next
				continue
			}
			return index
		case isIndented(line):
			index++
		default:
			// 懒续行：紧跟在列表项后、没有缩进的普通文本仍属于上一项。
			if startsBlock(lines, index) {
				return index
			}
			index++
		}
	}
	return index
}

func isIndented(line string) bool {
	return strings.HasPrefix(line, "  ") || strings.HasPrefix(line, "\t")
}

// listBlock 按顶层列表项拆分单位；嵌套列表随父项移动。
func listBlock(lines []string) block {
	b := block{kind: blockList, text: strings.TrimRight(strings.Join(lines, "\n"), "\n")}
	baseIndent := len(listItem.FindStringSubmatch(lines[0])[1])
	var current []string
	for _, line := range lines {
		match := listItem.FindStringSubmatch(line)
		if match != nil && len(match[1]) <= baseIndent && len(current) > 0 {
			b.units = append(b.units, strings.TrimRight(strings.Join(current, "\n"), "\n"))
			current = nil
		}
		current = append(current, line)
	}
	if len(current) > 0 {
		b.units = append(b.units, strings.TrimRight(strings.Join(current, "\n"), "\n"))
	}
	return b
}

// tableBlock 拆出表头（标题行 + 分隔行）和数据行。
func tableBlock(lines []string) block {
	return block{
		kind:   blockTable,
		text:   strings.Join(lines, "\n"),
		header: lines[0] + "\n" + lines[1],
		units:  append([]string(nil), lines[2:]...),
	}
}
