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
		if !looksLikeGBK(raw) {
			return "", ErrUnsupportedEncoding
		}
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

// minGB2312Percent 是双字节字符中落在 GB2312 常用区的最低比例。
const minGB2312Percent = 80

// looksLikeGBK 判断非 UTF-8 的字节是否像 GBK 编码的中文。GB18030 几乎能解码任意字节，Windows-1252、Latin-1、
// Shift-JIS、Big5 等其他编码会被解成乱码中文；而真实的简体中文文本绝大多数字符都在 GB2312 常用区
// （首字节 0xA1～0xF7、尾字节 0xA1～0xFE）。双字节字符里常用区的比例过低时视为其他编码。
func looksLikeGBK(raw []byte) bool {
	common, other := 0, 0
	for index := 0; index < len(raw); {
		lead := raw[index]
		if lead < 0x80 {
			index++
			continue
		}
		if index+1 >= len(raw) {
			other++
			break
		}
		trail := raw[index+1]
		if trail >= 0x30 && trail <= 0x39 {
			// GB18030 四字节字符（扩展区），中文文本里很少见。
			other++
			index += 4
			continue
		}
		if lead >= 0xA1 && lead <= 0xF7 && trail >= 0xA1 && trail <= 0xFE {
			common++
		} else {
			other++
		}
		index += 2
	}
	total := common + other
	return total == 0 || common*100 >= total*minGB2312Percent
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
