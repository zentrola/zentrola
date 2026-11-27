package catalog

import "testing"

func int32Ptr(value int32) *int32 { return &value }

func TestModelSpecValid(t *testing.T) {
	tests := []struct {
		name string
		spec ModelSpec
		want bool
	}{
		{"chat", ModelSpec{Type: ModelTypeChat}, true},
		{"chat with input limit", ModelSpec{Type: ModelTypeChat, MaxInputTokens: int32Ptr(128000)}, true},
		{"rerank", ModelSpec{Type: ModelTypeRerank}, true},
		{"embedding", ModelSpec{Type: ModelTypeEmbedding, EmbeddingDimensions: int32Ptr(1024), SupportsCustomDimensions: true, MaxInputTokens: int32Ptr(8192)}, true},
		{"embedding max dimensions", ModelSpec{Type: ModelTypeEmbedding, EmbeddingDimensions: int32Ptr(2000), MaxInputTokens: int32Ptr(1)}, true},
		{"unknown type", ModelSpec{Type: "IMAGE"}, false},
		{"empty type", ModelSpec{}, false},
		{"chat with dimensions", ModelSpec{Type: ModelTypeChat, EmbeddingDimensions: int32Ptr(1024)}, false},
		{"rerank with custom dimensions", ModelSpec{Type: ModelTypeRerank, SupportsCustomDimensions: true}, false},
		{"chat zero input limit", ModelSpec{Type: ModelTypeChat, MaxInputTokens: int32Ptr(0)}, false},
		{"embedding without dimensions", ModelSpec{Type: ModelTypeEmbedding, MaxInputTokens: int32Ptr(8192)}, false},
		{"embedding without input limit", ModelSpec{Type: ModelTypeEmbedding, EmbeddingDimensions: int32Ptr(1024)}, false},
		{"embedding zero dimensions", ModelSpec{Type: ModelTypeEmbedding, EmbeddingDimensions: int32Ptr(0), MaxInputTokens: int32Ptr(8192)}, false},
		{"embedding too many dimensions", ModelSpec{Type: ModelTypeEmbedding, EmbeddingDimensions: int32Ptr(2001), MaxInputTokens: int32Ptr(8192)}, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := test.spec.Valid(); got != test.want {
				t.Fatalf("Valid() = %v, want %v", got, test.want)
			}
		})
	}
}

func TestGuessModelSpec(t *testing.T) {
	tests := []struct {
		code       string
		wantOK     bool
		wantType   string
		dimensions int32
	}{
		{"gpt-5.1", true, ModelTypeChat, 0},
		{"claude-sonnet-4-5", true, ModelTypeChat, 0},
		{"text-embedding-3-small", true, ModelTypeEmbedding, 1536},
		{"text-embedding-3-large", true, ModelTypeEmbedding, 2000},
		{"TEXT-EMBEDDING-V4", true, ModelTypeEmbedding, 1024},
		{"BAAI/bge-m3", true, ModelTypeEmbedding, 1024},
		{"gte-rerank-v2", true, ModelTypeRerank, 0},
		{"bge-reranker-v2-m3", true, ModelTypeRerank, 0},
		{"some-embedding-unknown", false, "", 0},
		{"bge-large-zh", false, "", 0},
	}
	for _, test := range tests {
		t.Run(test.code, func(t *testing.T) {
			spec, ok := GuessModelSpec(test.code)
			if ok != test.wantOK || spec.Type != test.wantType {
				t.Fatalf("GuessModelSpec() = %+v, %v", spec, ok)
			}
			if ok && !spec.Valid() {
				t.Fatalf("guessed spec is invalid: %+v", spec)
			}
			if test.dimensions != 0 && *spec.EmbeddingDimensions != test.dimensions {
				t.Fatalf("dimensions = %d, want %d", *spec.EmbeddingDimensions, test.dimensions)
			}
		})
	}
}

func TestGuessModelSpecReturnsCopies(t *testing.T) {
	first, _ := GuessModelSpec("text-embedding-3-small")
	*first.EmbeddingDimensions = 1
	second, _ := GuessModelSpec("text-embedding-3-small")
	if *second.EmbeddingDimensions != 1536 {
		t.Fatalf("known spec was mutated: %d", *second.EmbeddingDimensions)
	}
}
