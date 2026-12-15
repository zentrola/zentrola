package catalog

import "strings"

// 模型用途。网关的对话、图片接口只接受 CHAT；向量化接口只接受 EMBEDDING。
const (
	ModelTypeChat      = "CHAT"
	ModelTypeEmbedding = "EMBEDDING"
	ModelTypeRerank    = "RERANK"
)

// MaxEmbeddingDimensions 是向量维度上限，与知识库的 pgvector HNSW 索引上限一致。
const MaxEmbeddingDimensions = 2000

// LegacyMaxEmbeddingDimensions 是早期允许登记的维度上限，数据库约束仍按它校验。超过 MaxEmbeddingDimensions
// 且不支持自定义维度的存量模型无法收敛到新上限，只允许在维度不变时保存其他字段。
const LegacyMaxEmbeddingDimensions = 4000

func ValidModelType(value string) bool {
	switch value {
	case ModelTypeChat, ModelTypeEmbedding, ModelTypeRerank:
		return true
	default:
		return false
	}
}

// ModelSpec 是模型类型及其附带的规格；向量模型必须声明维度和单次输入上限。
type ModelSpec struct {
	Type                     string
	EmbeddingDimensions      *int32
	SupportsCustomDimensions bool
	MaxInputTokens           *int32
}

// Valid 校验跨字段不变量：向量规格只属于向量模型，向量模型必须完整声明。
func (s ModelSpec) Valid() bool { return s.valid(MaxEmbeddingDimensions) }

// KeepsLegacyDimensions 判断规格是否只因沿用超过上限的存量维度而无效：前后都是不支持自定义维度的向量模型、
// 维度不变且不超过 LegacyMaxEmbeddingDimensions。
func (s ModelSpec) KeepsLegacyDimensions(previous ModelSpec) bool {
	return s.LegacyDimensionsCandidate() && previous.Type == ModelTypeEmbedding && !previous.SupportsCustomDimensions &&
		previous.EmbeddingDimensions != nil && *previous.EmbeddingDimensions == *s.EmbeddingDimensions
}

// LegacyDimensionsCandidate 判断规格在放宽到 LegacyMaxEmbeddingDimensions 后是否有效，且维度确实超过新上限；
// 是否真的沿用存量值要读取原模型后用 KeepsLegacyDimensions 确认。
func (s ModelSpec) LegacyDimensionsCandidate() bool {
	return s.Type == ModelTypeEmbedding && !s.SupportsCustomDimensions && s.EmbeddingDimensions != nil &&
		*s.EmbeddingDimensions > MaxEmbeddingDimensions && s.valid(LegacyMaxEmbeddingDimensions)
}

func (s ModelSpec) valid(maxDimensions int32) bool {
	if !ValidModelType(s.Type) {
		return false
	}
	if s.MaxInputTokens != nil && *s.MaxInputTokens <= 0 {
		return false
	}
	if s.Type != ModelTypeEmbedding {
		return s.EmbeddingDimensions == nil && !s.SupportsCustomDimensions
	}
	return s.EmbeddingDimensions != nil &&
		*s.EmbeddingDimensions >= 1 && *s.EmbeddingDimensions <= maxDimensions &&
		s.MaxInputTokens != nil
}

// knownEmbeddingSpecs 收录常见向量模型的可用规格；默认输出超过索引上限的模型按可配置维度登记。
var knownEmbeddingSpecs = map[string]ModelSpec{
	"text-embedding-3-small": embeddingSpec(1536, true, 8191),
	"text-embedding-3-large": embeddingSpec(2000, true, 8191),
	"text-embedding-ada-002": embeddingSpec(1536, false, 8191),
	"text-embedding-v3":      embeddingSpec(1024, true, 8192),
	"text-embedding-v4":      embeddingSpec(1024, true, 8192),
	"bge-m3":                 embeddingSpec(1024, false, 8192),
}

func embeddingSpec(dimensions int32, custom bool, maxInputTokens int32) ModelSpec {
	return ModelSpec{
		Type: ModelTypeEmbedding, EmbeddingDimensions: &dimensions,
		SupportsCustomDimensions: custom, MaxInputTokens: &maxInputTokens,
	}
}

// GuessModelSpec 按模型编码推测类型，只用于模型同步时的默认值，由管理员确认后再使用。
// 推测为向量模型但规格未知时 ok 为 false：不能凭空填写维度，调用方应跳过该模型，由管理员手工创建。
func GuessModelSpec(code string) (spec ModelSpec, ok bool) {
	normalized := strings.ToLower(strings.TrimSpace(code))
	if index := strings.LastIndex(normalized, "/"); index >= 0 {
		normalized = normalized[index+1:]
	}
	switch {
	case strings.Contains(normalized, "rerank"):
		return ModelSpec{Type: ModelTypeRerank}, true
	case strings.Contains(normalized, "embed") || strings.HasPrefix(normalized, "bge-"):
		known, exists := knownEmbeddingSpecs[normalized]
		if !exists {
			return ModelSpec{}, false
		}
		dimensions, maxInputTokens := *known.EmbeddingDimensions, *known.MaxInputTokens
		known.EmbeddingDimensions, known.MaxInputTokens = &dimensions, &maxInputTokens
		return known, true
	default:
		return ModelSpec{Type: ModelTypeChat}, true
	}
}
