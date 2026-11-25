package knowledge

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// splitter 把文本切成若干段，段落拼接后与原文完全一致（分隔符留在前一段末尾）。
type splitter func(string) []string

// splitLevels 是超长文本的切分点，依次尝试：段落 → 换行 → 中文句末标点 → 英文句号 → 逗号 → 空白。
// 都切不开时按字符直接截断。
var splitLevels = []splitter{
	splitAfterSeparator("\n\n"),
	splitAfterSeparator("\n"),
	splitAfterRunes("。！？；", "”’」』）)\""),
	splitEnglishSentences,
	splitAfterRunes("，、,", ""),
	splitAfterRunes(" \t", ""),
}

func splitAfterSeparator(separator string) splitter {
	return func(text string) []string {
		segments := make([]string, 0)
		for {
			index := strings.Index(text, separator)
			if index < 0 {
				break
			}
			end := index + len(separator)
			// 连续的分隔符都并入前一段。
			for strings.HasPrefix(text[end:], separator) {
				end += len(separator)
			}
			segments = append(segments, text[:end])
			text = text[end:]
		}
		if text != "" {
			segments = append(segments, text)
		}
		return segments
	}
}

// splitAfterRunes 在任一切分字符之后切开，紧随其后的收尾字符（如右引号、右括号）留在前一段。
func splitAfterRunes(separators, closers string) splitter {
	return func(text string) []string {
		segments := make([]string, 0)
		start := 0
		for index := 0; index < len(text); {
			r, size := utf8.DecodeRuneInString(text[index:])
			index += size
			if !strings.ContainsRune(separators, r) {
				continue
			}
			for index < len(text) {
				next, nextSize := utf8.DecodeRuneInString(text[index:])
				if !strings.ContainsRune(closers, next) && !strings.ContainsRune(separators, next) {
					break
				}
				index += nextSize
			}
			segments = append(segments, text[start:index])
			start = index
		}
		if start < len(text) {
			segments = append(segments, text[start:])
		}
		return segments
	}
}

// splitEnglishSentences 在 ". " "! " "? " 之后切开，避免把小数点和缩写中间的句号当成句末。
func splitEnglishSentences(text string) []string {
	segments := make([]string, 0)
	start := 0
	for index := 0; index+1 < len(text); index++ {
		if (text[index] == '.' || text[index] == '!' || text[index] == '?') && unicode.IsSpace(rune(text[index+1])) {
			end := index + 1
			for end < len(text) && (text[end] == ' ' || text[end] == '\t') {
				end++
			}
			segments = append(segments, text[start:end])
			start = end
			index = end - 1
		}
	}
	if start < len(text) {
		segments = append(segments, text[start:])
	}
	return segments
}

// splitText 把超过 limit 的文本切成多段：先按切分点切开，再把相邻小段累积到 target，
// 每段都不超过 limit。只有一段时原样返回。
func splitText(text string, target, limit int) []string {
	return splitTextAt(text, target, limit, 0)
}

func splitTextAt(text string, target, limit, level int) []string {
	if EstimateTokens(text) <= limit {
		return []string{text}
	}
	for ; level < len(splitLevels); level++ {
		segments := splitLevels[level](text)
		if len(segments) < 2 {
			continue
		}
		return packSegments(segments, target, limit, level+1)
	}
	return hardCut(text, limit)
}

func packSegments(segments []string, target, limit, nextLevel int) []string {
	pieces := make([]string, 0)
	var current strings.Builder
	flush := func() {
		if strings.TrimSpace(current.String()) != "" {
			pieces = append(pieces, current.String())
		}
		current.Reset()
	}
	for _, segment := range segments {
		if EstimateTokens(segment) > limit {
			flush()
			pieces = append(pieces, splitTextAt(segment, target, limit, nextLevel)...)
			continue
		}
		if current.Len() > 0 && EstimateTokens(current.String()+segment) > target {
			flush()
		}
		current.WriteString(segment)
	}
	flush()
	return pieces
}

// hardCut 按字符截断，每段不超过 limit。
func hardCut(text string, limit int) []string {
	pieces := make([]string, 0)
	var counter tokenCounter
	start := 0
	for index, r := range text {
		counter.add(r)
		if counter.tokens() > limit && index > start {
			pieces = append(pieces, text[start:index])
			start = index
			counter = tokenCounter{}
			counter.add(r)
		}
	}
	if start < len(text) {
		pieces = append(pieces, text[start:])
	}
	return pieces
}

// overlapTail 取文本末尾不超过 budget Token 的部分，作为下一块开头的重叠内容。
// 优先按整句截取；最后一句也超过预算时，按字符取尾部并从词边界开始。
func overlapTail(text string, budget int) string {
	text = strings.TrimSpace(text)
	if budget <= 0 || text == "" {
		return ""
	}
	sentences := splitLevels[2](text)
	if len(sentences) < 2 {
		sentences = splitEnglishSentences(text)
	}
	tail := ""
	for index := len(sentences) - 1; index >= 0; index-- {
		candidate := sentences[index] + tail
		if EstimateTokens(candidate) > budget {
			break
		}
		tail = candidate
	}
	if strings.TrimSpace(tail) != "" && tail != text {
		return strings.TrimSpace(tail)
	}
	if tail == text {
		// 整段都不超过预算时不重复整段，只取后半部分，避免两块内容几乎相同。
		budget /= 2
	}
	runes := []rune(text)
	start := len(runes)
	for start > 0 && EstimateTokens(string(runes[start-1:])) <= budget {
		start--
	}
	for start < len(runes) && start > 0 && !unicode.IsSpace(runes[start-1]) && !isCJK(runes[start]) && !isCJK(runes[start-1]) {
		start++
	}
	return strings.TrimSpace(string(runes[start:]))
}
