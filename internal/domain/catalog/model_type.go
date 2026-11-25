package catalog

import "strings"

// 模型用途。网关的对话、图片接口只接受 CHAT；向量化接口只接受 EMBEDDING。
const (
	ModelTypeChat      = "CHAT"
	ModelTypeEmbedding = "EMBEDDING"
	ModelTypeRerank    = "RERANK"
)

// 向量维度上限与数据库约束一致；知识库还会进一步限制为 pgvector HNSW 支持的 2000 维。
const MaxEmbeddingDimensions = 4000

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
func (s ModelSpec) Valid() bool {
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
		*s.EmbeddingDimensions >= 1 && *s.EmbeddingDimensions <= MaxEmbeddingDimensions &&
		s.MaxInputTokens != nil
}

// knownEmbeddingSpecs 收录常见向量模型的官方规格，供模型同步创建新模型时填写默认值。
var knownEmbeddingSpecs = map[string]ModelSpec{
	"text-embedding-3-small": embeddingSpec(1536, true, 8191),
	"text-embedding-3-large": embeddingSpec(3072, true, 8191),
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
