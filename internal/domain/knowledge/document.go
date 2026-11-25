package knowledge

import (
	"bytes"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
)

// TextParserVersion 是 md/txt 上传时解码与规范化规则的版本，写入 knowledge_file.parser_version。
const TextParserVersion = 1

var (
	// ErrUnsupportedEncoding 表示正文既不是 UTF-8 也不是 GBK（GB18030），或看起来是二进制文件。
	ErrUnsupportedEncoding = errors.New("unsupported text encoding")
	// ErrEmptyContent 表示去掉空白与控制字符后没有正文。
	ErrEmptyContent = errors.New("empty text content")
)

var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// DecodeText 把上传的 md/txt 原始字节解码为规范化的 UTF-8 正文：去掉 UTF-8 BOM；不是合法 UTF-8 时按
// GB18030（兼容 GBK）解码，仍有无法识别的字节就拒绝；含 NUL 字节视为二进制文件。换行统一为 \n，
// 去掉除换行与制表符以外的控制字符。
func DecodeText(raw []byte) (string, error) {
	raw = bytes.TrimPrefix(raw, utf8BOM)
	if bytes.IndexByte(raw, 0) >= 0 {
		return "", ErrUnsupportedEncoding
	}
	var text string
	if utf8.Valid(raw) {
		text = string(raw)
	} else {
		decoded, err := simplifiedchinese.GB18030.NewDecoder().Bytes(raw)
		if err != nil || !utf8.Valid(decoded) || bytes.ContainsRune(decoded, utf8.RuneError) {
			return "", ErrUnsupportedEncoding
		}
		text = string(decoded)
	}
	text = normalizeText(text)
	if strings.TrimSpace(text) == "" {
		return "", ErrEmptyContent
	}
	return text, nil
}

func normalizeText(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		// 去掉控制字符与正文中间残留的 BOM（零宽不换行空格）。
		if unicode.IsControl(r) || r == '\uFEFF' {
			return -1
		}
		return r
	}, text)
}

// MarkdownTitle 取出 Markdown 的标题并返回去掉 YAML front matter 后的正文。标题依次取 front matter 的
// title、第一个一级标题（不含代码块内的 #）；都没有时返回空串，由调用方改用文件名。
func MarkdownTitle(content string) (title, body string) {
	title, body = splitFrontMatter(content)
	if title == "" {
		title = firstHeading(body)
	}
	return title, body
}

// splitFrontMatter 识别以 --- 开头、以 --- 或 ... 结束的 front matter，只解析顶层的 title 字段；
// 没有结束标记时视为普通正文。
func splitFrontMatter(content string) (title, body string) {
	if !strings.HasPrefix(content, "---\n") {
		return "", content
	}
	lines := strings.SplitAfter(content, "\n")
	for index := 1; index < len(lines); index++ {
		line := strings.TrimRight(lines[index], "\n")
		if strings.TrimSpace(line) == "---" || strings.TrimSpace(line) == "..." {
			return frontMatterTitle(lines[1:index]), strings.Join(lines[index+1:], "")
		}
	}
	return "", content
}

func frontMatterTitle(lines []string) string {
	for _, line := range lines {
		line = strings.TrimRight(line, "\n")
		key, value, ok := strings.Cut(line, ":")
		if !ok || key != "title" {
			continue
		}
		value = strings.TrimSpace(value)
		if len(value) >= 2 && (value[0] == '"' && value[len(value)-1] == '"' || value[0] == '\'' && value[len(value)-1] == '\'') {
			value = value[1 : len(value)-1]
		}
		return strings.TrimSpace(value)
	}
	return ""
}

// firstHeading 返回第一个 ATX 一级标题（# 标题），跳过围栏代码块。
func firstHeading(content string) string {
	fence := ""
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimLeft(line, " ")
		if len(line)-len(trimmed) > 3 {
			continue
		}
		if fence != "" {
			if strings.HasPrefix(trimmed, fence) && strings.TrimSpace(strings.TrimLeft(trimmed, fence[:1])) == "" {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fence = trimmed[:3]
			continue
		}
		if trimmed == "#" || strings.HasPrefix(trimmed, "# ") || strings.HasPrefix(trimmed, "#\t") {
			heading := strings.TrimSpace(strings.TrimPrefix(trimmed, "#"))
			// 去掉 ATX 标题结尾可选的 # 序列。
			if stripped := strings.TrimRight(heading, "#"); stripped != heading && (stripped == "" || strings.HasSuffix(stripped, " ")) {
				heading = strings.TrimSpace(stripped)
			}
			if heading != "" {
				return heading
			}
		}
	}
	return ""
}
