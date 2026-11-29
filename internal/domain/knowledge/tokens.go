// Package knowledge 包含知识库的纯业务规则：切块、Token 估算等，不依赖存储与外部服务。
package knowledge

import (
	"math"
	"unicode"
)

// 普通单词按 1 个词计；超过 longWordRunes 个字符的“词”多半是 URL、哈希、base64 或压缩代码，
// 分词器会把它们拆成很多 Token，超出部分按每个字符 longWordRuneTokens 计，避免严重低估。
const (
	longWordRunes      = 12
	longWordRuneTokens = 0.5
)

// tokenCounter 按规则估算 Token，不引入分词器：中日韩字符每个算 1，英文和数字每个词算 1.3
// （超长的词再按长度追加），其他标点符号算 0.5，最后留 10% 余量。向量化的实际用量以上游返回为准。
// 每加一个字符估算值只增不减，hardCut 依赖这一点逐字符截断。
type tokenCounter struct {
	units   float64
	inWord  bool
	wordLen int
}

func (c *tokenCounter) add(r rune) {
	switch {
	case isCJK(r):
		c.units++
		c.inWord = false
	case unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r):
		if !c.inWord {
			c.units += 1.3
			c.inWord, c.wordLen = true, 0
		}
		c.wordLen++
		if c.wordLen > longWordRunes {
			c.units += longWordRuneTokens
		}
	case unicode.IsSpace(r):
		c.inWord = false
	default:
		c.units += 0.5
		c.inWord = false
	}
}

func (c *tokenCounter) tokens() int {
	return int(math.Ceil(c.units * 1.1))
}

// EstimateTokens 估算文本的 Token 数。
func EstimateTokens(text string) int {
	var counter tokenCounter
	for _, r := range text {
		counter.add(r)
	}
	return counter.tokens()
}

func isCJK(r rune) bool {
	return unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) ||
		unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r)
}
