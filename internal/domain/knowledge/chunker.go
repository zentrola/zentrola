package knowledge

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
)

// ChunkerVersion 是切块规则的版本。规则变化后递增，据此找出需要重新切块的文章和文件。
const ChunkerVersion = 3

// Format 是待切块正文的格式。
type Format int

const (
	FormatMarkdown Format = iota
	FormatText
	// FormatPDFText 是从 PDF 提取的文字，页与页之间用换页符 \f 分隔。
	FormatPDFText
)

// pageSeparator 分隔 PDF 各页的文字。
const pageSeparator = "\f"

// ChunkConfig 是知识库级的切块参数（Token）。
type ChunkConfig struct {
	TargetTokens  int
	MaxTokens     int
	OverlapTokens int
}

var ErrInvalidChunkConfig = errors.New("invalid chunk config")

func (c ChunkConfig) Valid() bool {
	return c.TargetTokens > 0 && c.MaxTokens >= c.TargetTokens && c.OverlapTokens >= 0 && c.OverlapTokens < c.TargetTokens
}

// Chunk 是切好的一块。向量化的文本为 EmbeddingText()；页码只记录在块上，不写入向量化文本。
type Chunk struct {
	Seq         int
	HeadingPath string
	// PageStart、PageEnd 只有 PDF 文字有值（从 1 开始），其他格式为 0。
	PageStart, PageEnd int
	Content            string
	ContentHash        string
	TokenCount         int
}

// HeadingPathSeparator 连接标题路径中的各级标题。
const HeadingPathSeparator = " > "

// EmbeddingText 是送去向量化的文本：标题路径 + 换行 + 正文；没有标题路径时只有正文。
func EmbeddingText(headingPath, content string) string {
	if headingPath == "" {
		return content
	}
	return headingPath + "\n" + content
}

// ContentHash 是标题路径 + 换行 + 正文的 SHA-256（小写 hex），同库同代次内相同哈希的切块可复用向量。
func ContentHash(headingPath, content string) string {
	sum := sha256.Sum256([]byte(headingPath + "\n" + content))
	return hex.EncodeToString(sum[:])
}

// unit 是打包时的最小移动单位：一个块级元素，或超长块切开后的一段。
type unit struct {
	text   string
	tokens int
	// prose 为 true 的单位可以截取尾部作为下一块的重叠内容；列表、表格、代码不做重叠。
	prose bool
	page  int
}

type draft struct {
	path      []string
	group     int
	units     []unit
	overlap   string
	pageStart int
	pageEnd   int
}

// Split 按格式把正文切成块。正文为空时返回空切片。
func Split(content string, format Format, config ChunkConfig) ([]Chunk, error) {
	if !config.Valid() {
		return nil, ErrInvalidChunkConfig
	}
	content = strings.ReplaceAll(content, "\r\n", "\n")
	var drafts []draft
	switch format {
	case FormatMarkdown:
		for _, s := range parseMarkdown(content) {
			path := fitHeadingPath(s.path, config)
			drafts = append(drafts, packSection(path, s.group, expandBlocks(s.blocks, config, pathTokens(path)), config, pathTokens(path))...)
		}
	case FormatText:
		drafts = packSection(nil, 0, proseUnits(content, 0, config), config, 0)
	case FormatPDFText:
		var units []unit
		for index, page := range strings.Split(content, pageSeparator) {
			units = append(units, proseUnits(page, index+1, config)...)
		}
		drafts = packSection(nil, 0, units, config, 0)
	default:
		return nil, ErrInvalidChunkConfig
	}
	return finish(mergeSmall(drafts, config)), nil
}

// fitHeadingPath 把标题路径限制在最大长度的四分之一以内，保证“标题路径 + 正文”不超过最大长度。
// 段落下一行紧跟 --- 时整段会成为 Setext 标题，标题可能很长。超出时先去掉外层标题、保留离正文最近的几级，
// 只剩一级仍超出时按字符截断这一级。
func fitHeadingPath(path []string, config ChunkConfig) []string {
	limit := max(config.MaxTokens/4, 1)
	if pathTokens(path) <= limit {
		return path
	}
	for len(path) > 1 && pathTokens(path) > limit {
		path = path[1:]
	}
	if pathTokens(path) <= limit {
		return path
	}
	runes := []rune(path[0])
	for len(runes) > 0 && pathTokens([]string{string(runes)}) > limit {
		runes = runes[:len(runes)-1]
	}
	if title := strings.TrimSpace(string(runes)); title != "" {
		return []string{title}
	}
	return nil
}

func pathTokens(path []string) int {
	if len(path) == 0 {
		return 0
	}
	return EstimateTokens(strings.Join(path, HeadingPathSeparator) + "\n")
}

// budget 返回扣除标题路径后的目标长度与上限，保证“标题路径 + 正文”不超过上限。
func budget(config ChunkConfig, reserved int) (int, int) {
	limit := config.MaxTokens - reserved
	if limit < config.MaxTokens/2 {
		limit = config.MaxTokens / 2
	}
	if limit < 1 {
		limit = 1
	}
	target := min(config.TargetTokens, limit)
	return target, limit
}

// proseUnits 按空行分段；超过上限的段落按句子继续切。
func proseUnits(text string, page int, config ChunkConfig) []unit {
	target, limit := budget(config, 0)
	units := make([]unit, 0)
	for _, paragraph := range strings.Split(text, "\n\n") {
		paragraph = strings.TrimSpace(paragraph)
		if paragraph == "" {
			continue
		}
		for _, piece := range splitText(paragraph, target, limit) {
			piece = strings.TrimSpace(piece)
			if piece != "" {
				units = append(units, unit{text: piece, tokens: EstimateTokens(piece), prose: true, page: page})
			}
		}
	}
	return units
}

// expandBlocks 把章节内的块展开为打包单位：不超过上限的块整体作为一个单位，超长的按类型切开。
func expandBlocks(blocks []block, config ChunkConfig, reserved int) []unit {
	target, limit := budget(config, reserved)
	units := make([]unit, 0, len(blocks))
	for _, b := range blocks {
		tokens := EstimateTokens(b.text)
		if tokens <= limit {
			units = append(units, unit{text: b.text, tokens: tokens, prose: b.kind == blockProse})
			continue
		}
		switch b.kind {
		case blockList:
			units = append(units, groupUnits(b.units, "", "", target, limit)...)
		case blockTable:
			units = append(units, groupUnits(b.units, b.header, "", target, limit)...)
		case blockCode:
			units = append(units, groupUnits(b.units, b.header, b.footer, target, limit)...)
		default:
			for _, piece := range splitText(b.text, target, limit) {
				if piece = strings.TrimSpace(piece); piece != "" {
					units = append(units, unit{text: piece, tokens: EstimateTokens(piece), prose: true})
				}
			}
		}
	}
	return units
}

// groupUnits 把列表项、表格数据行或代码段累积到目标长度；表格每组重复表头，代码每组重新包上围栏。
// 单个列表项或数据行本身超过上限时才在其内部按句子切开。
func groupUnits(items []string, header, footer string, target, limit int) []unit {
	wrap := func(body string) string {
		parts := make([]string, 0, 3)
		if header != "" {
			parts = append(parts, header)
		}
		parts = append(parts, body)
		if footer != "" {
			parts = append(parts, footer)
		}
		return strings.Join(parts, "\n")
	}
	separator := "\n"
	if footer != "" {
		separator = "\n\n"
	}
	result := make([]unit, 0)
	var current []string
	flush := func() {
		if len(current) == 0 {
			return
		}
		text := wrap(strings.Join(current, separator))
		result = append(result, unit{text: text, tokens: EstimateTokens(text)})
		current = nil
	}
	frame := EstimateTokens(wrap(""))
	for _, item := range items {
		if EstimateTokens(item)+frame > limit {
			flush()
			for _, piece := range splitText(item, max(1, target-frame), max(1, limit-frame)) {
				text := wrap(strings.TrimRight(piece, "\n"))
				result = append(result, unit{text: text, tokens: EstimateTokens(text)})
			}
			continue
		}
		if len(current) > 0 && EstimateTokens(wrap(strings.Join(append(current, item), separator))) > target {
			flush()
		}
		current = append(current, item)
	}
	flush()
	return result
}

// packSection 在同一章节内把单位累积到目标长度；章节内切开时，后一块以前一块末尾的正文作为重叠。
func packSection(path []string, group int, units []unit, config ChunkConfig, reserved int) []draft {
	target, limit := budget(config, reserved)
	drafts := make([]draft, 0)
	var current []unit
	tokens := 0
	overlap := ""
	flush := func() {
		if len(current) == 0 {
			return
		}
		d := draft{path: path, group: group, units: current, overlap: overlap, pageStart: current[0].page, pageEnd: current[len(current)-1].page}
		drafts = append(drafts, d)
		last := current[len(current)-1]
		overlap = ""
		if last.prose && config.OverlapTokens > 0 {
			overlap = overlapTail(last.text, config.OverlapTokens)
		}
		current, tokens = nil, 0
	}
	for _, u := range units {
		if len(current) > 0 && tokens+u.tokens > target {
			flush()
		}
		current = append(current, u)
		tokens += u.tokens
	}
	flush()
	// 加上重叠后超过上限的块不加重叠。
	for index := range drafts {
		if drafts[index].overlap != "" && EstimateTokens(drafts[index].overlap+"\n\n"+draftBody(drafts[index])) > limit {
			drafts[index].overlap = ""
		}
	}
	return drafts
}

func draftBody(d draft) string {
	parts := make([]string, 0, len(d.units))
	for _, u := range d.units {
		parts = append(parts, u.text)
	}
	return strings.Join(parts, "\n\n")
}

func draftContent(d draft) string {
	body := draftBody(d)
	if d.overlap == "" {
		return body
	}
	return d.overlap + "\n\n" + body
}

// mergeSmall 把太短的块并入同一一级标题下的相邻块。来自不同章节时，用相对标题标出各部分，
// 合并后的标题路径取两者的公共部分。
func mergeSmall(drafts []draft, config ChunkConfig) []draft {
	minimum := max(1, config.TargetTokens/4)
	merged := make([]draft, 0, len(drafts))
	for _, d := range drafts {
		if len(merged) > 0 {
			last := &merged[len(merged)-1]
			lastTokens := EstimateTokens(draftContent(*last))
			currentTokens := EstimateTokens(draftContent(d))
			if last.group == d.group && (lastTokens < minimum || currentTokens < minimum) {
				if combined, ok := mergeDrafts(*last, d, config); ok {
					*last = combined
					continue
				}
			}
		}
		merged = append(merged, d)
	}
	return merged
}

func mergeDrafts(first, second draft, config ChunkConfig) (draft, bool) {
	common := commonPrefix(first.path, second.path)
	label := func(d draft) []unit {
		units := d.units
		if d.overlap != "" && !samePath(d.path, first.path) {
			units = append([]unit{{text: d.overlap, prose: true}}, units...)
		}
		if relative := d.path[len(common):]; len(relative) > 0 {
			heading := strings.Join(relative, HeadingPathSeparator)
			units = append([]unit{{text: heading, tokens: EstimateTokens(heading)}}, units...)
		}
		return units
	}
	units := label(first)
	if samePath(first.path, second.path) {
		units = append(units, second.units...)
	} else {
		units = append(units, label(second)...)
	}
	combined := draft{
		path: common, group: first.group, units: units, overlap: "",
		pageStart: first.pageStart, pageEnd: second.pageEnd,
	}
	if samePath(first.path, common) {
		combined.overlap = first.overlap
	}
	if EstimateTokens(EmbeddingText(strings.Join(common, HeadingPathSeparator), draftContent(combined))) > config.MaxTokens {
		return draft{}, false
	}
	return combined, true
}

func commonPrefix(a, b []string) []string {
	n := 0
	for n < len(a) && n < len(b) && a[n] == b[n] {
		n++
	}
	return append([]string(nil), a[:n]...)
}

func samePath(a, b []string) bool {
	return len(a) == len(b) && len(commonPrefix(a, b)) == len(a)
}

func finish(drafts []draft) []Chunk {
	chunks := make([]Chunk, 0, len(drafts))
	for _, d := range drafts {
		content := strings.TrimSpace(draftContent(d))
		if content == "" {
			continue
		}
		path := strings.Join(d.path, HeadingPathSeparator)
		chunks = append(chunks, Chunk{
			Seq: len(chunks), HeadingPath: path, PageStart: d.pageStart, PageEnd: d.pageEnd,
			Content: content, ContentHash: ContentHash(path, content),
			TokenCount: EstimateTokens(EmbeddingText(path, content)),
		})
	}
	return chunks
}
