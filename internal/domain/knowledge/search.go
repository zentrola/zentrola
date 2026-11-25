package knowledge

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/width"
)

const (
	// MaxKeywords 是关键词检索最多使用的关键词数。
	MaxKeywords = 5
	// RRFConstant 是倒数排名融合的平滑常数 k：score = Σ 1 / (k + rank)。
	RRFConstant = 60
	// longCJKRunes 以上长度的中文片段再拆成相邻两字，弥补没有分词器时整句难以命中的问题。
	longCJKRunes = 4
)

// stopwords 是常见的疑问词、助词与客套词；长的放前面，切分时优先匹配。
var stopwords = []string{
	"是什么", "为什么", "怎么样", "怎么办", "有没有", "是不是", "能不能", "可不可以", "请问", "什么", "怎么", "如何",
	"哪些", "哪个", "多少", "可以", "能否", "是否", "一下", "我们", "你们", "他们", "这个", "那个",
	"的", "了", "吗", "呢", "吧", "啊", "是", "在", "和", "与", "及", "或", "也", "就", "都", "要", "有", "我", "你",
}

var englishStopwords = map[string]bool{
	"a": true, "an": true, "the": true, "is": true, "are": true, "was": true, "be": true, "to": true, "of": true,
	"in": true, "on": true, "for": true, "and": true, "or": true, "how": true, "what": true, "why": true, "do": true,
	"does": true, "can": true, "i": true, "it": true, "with": true,
}

// Keywords 从问题里拆出关键词：全角转半角、转小写，按空白、标点和中英文交界切分，去掉停用词和单个字。
// 中文片段先在停用词处断开，超过 4 个字的片段再拆成相邻两字。英文与数字更有区分度，优先保留；
// 最多保留 MaxKeywords 个，顺序固定。
func Keywords(query string) []string {
	query = strings.ToLower(width.Narrow.String(strings.TrimSpace(query)))
	var words, cjkShort, cjkPairs []string
	seen := map[string]bool{}
	add := func(list *[]string, word string) {
		if utf8.RuneCountInString(word) < 2 || seen[word] {
			return
		}
		seen[word] = true
		*list = append(*list, word)
	}
	for _, token := range splitScripts(query) {
		first, _ := utf8.DecodeRuneInString(token)
		if !isCJK(first) {
			if !englishStopwords[token] {
				add(&words, token)
			}
			continue
		}
		for _, segment := range splitStopwords(token) {
			runes := []rune(segment)
			if len(runes) <= longCJKRunes {
				add(&cjkShort, segment)
				continue
			}
			for index := 0; index+1 < len(runes); index++ {
				add(&cjkPairs, string(runes[index:index+2]))
			}
		}
	}
	result := append(append(words, cjkShort...), cjkPairs...)
	if len(result) > MaxKeywords {
		result = result[:MaxKeywords]
	}
	return result
}

// splitScripts 按空白、标点与中文/非中文的交界切分。
func splitScripts(text string) []string {
	var tokens []string
	var current strings.Builder
	currentCJK := false
	flush := func() {
		if current.Len() > 0 {
			tokens = append(tokens, current.String())
			current.Reset()
		}
	}
	for _, r := range text {
		if !unicode.IsLetter(r) && !unicode.IsNumber(r) {
			flush()
			continue
		}
		cjk := isCJK(r)
		if current.Len() > 0 && cjk != currentCJK {
			flush()
		}
		currentCJK = cjk
		current.WriteRune(r)
	}
	flush()
	return tokens
}

// splitStopwords 在停用词出现的位置断开中文片段。
func splitStopwords(text string) []string {
	var segments []string
	start := 0
	for index := 0; index < len(text); {
		matched := ""
		for _, word := range stopwords {
			if strings.HasPrefix(text[index:], word) {
				matched = word
				break
			}
		}
		if matched == "" {
			_, size := utf8.DecodeRuneInString(text[index:])
			index += size
			continue
		}
		if index > start {
			segments = append(segments, text[start:index])
		}
		index += len(matched)
		start = index
	}
	if start < len(text) {
		segments = append(segments, text[start:])
	}
	return segments
}

// Fused 是融合后的一条结果；某一路没有命中时对应名次为 0。
type Fused struct {
	ID          int64
	Score       float64
	VectorRank  int
	KeywordRank int
}

// FuseRRF 用倒数排名融合合并两路结果（各自已按相关度排好序，名次从 1 开始），按分数降序取前 topK 条；
// 分数相同时依次比较向量名次、关键词名次与 ID，结果稳定。
func FuseRRF(vectorIDs, keywordIDs []int64, topK int) []Fused {
	byID := map[int64]*Fused{}
	var order []*Fused
	get := func(id int64) *Fused {
		if fused, ok := byID[id]; ok {
			return fused
		}
		fused := &Fused{ID: id}
		byID[id] = fused
		order = append(order, fused)
		return fused
	}
	for index, id := range vectorIDs {
		if fused := get(id); fused.VectorRank == 0 {
			fused.VectorRank = index + 1
			fused.Score += 1 / float64(RRFConstant+index+1)
		}
	}
	for index, id := range keywordIDs {
		if fused := get(id); fused.KeywordRank == 0 {
			fused.KeywordRank = index + 1
			fused.Score += 1 / float64(RRFConstant+index+1)
		}
	}
	rank := func(value int) int {
		if value == 0 {
			return int(^uint(0) >> 1)
		}
		return value
	}
	sort.SliceStable(order, func(i, j int) bool {
		a, b := order[i], order[j]
		switch {
		case a.Score != b.Score:
			return a.Score > b.Score
		case rank(a.VectorRank) != rank(b.VectorRank):
			return rank(a.VectorRank) < rank(b.VectorRank)
		case rank(a.KeywordRank) != rank(b.KeywordRank):
			return rank(a.KeywordRank) < rank(b.KeywordRank)
		default:
			return a.ID < b.ID
		}
	})
	if topK >= 0 && len(order) > topK {
		order = order[:topK]
	}
	result := make([]Fused, len(order))
	for index, fused := range order {
		result[index] = *fused
	}
	return result
}
