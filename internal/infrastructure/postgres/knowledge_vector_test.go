package postgres

import (
	"errors"
	"math"
	"strings"
	"testing"
)

func TestKnowledgeVectorCodecRoundTrip(t *testing.T) {
	values := []float32{0.1, -2.5, 3e-8, 1, 0, float32(math.MaxFloat32)}
	text, err := encodeVector(values)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(text, "[0.1,-2.5,3e-08,1,0,") || !strings.HasSuffix(text, "]") {
		t.Fatalf("encoded vector = %s", text)
	}
	decoded, err := decodeVector(text)
	if err != nil {
		t.Fatal(err)
	}
	for index := range values {
		if decoded[index] != values[index] {
			t.Fatalf("value %d = %v, want %v", index, decoded[index], values[index])
		}
	}
	if decoded, err := decodeVector(" [1, 2 ,3] "); err != nil || len(decoded) != 3 || decoded[1] != 2 {
		t.Fatalf("pgvector text with spaces = %v, %v", decoded, err)
	}
}

func TestKnowledgeVectorCodecRejectsInvalidValues(t *testing.T) {
	tooLong := make([]float32, MaxKnowledgeVectorDimensions+1)
	for name, values := range map[string][]float32{
		"empty":    {},
		"too long": tooLong,
		"NaN":      {float32(math.NaN())},
		"infinite": {float32(math.Inf(1))},
	} {
		if _, err := encodeVector(values); !errors.Is(err, errInvalidVector) {
			t.Errorf("encode %s error = %v", name, err)
		}
	}
	for _, text := range []string{"", "[]", "1,2", "[1,2", "[1,,2]", "[1,a]", "[NaN]", "[1e40]"} {
		if _, err := decodeVector(text); !errors.Is(err, errInvalidVector) {
			t.Errorf("decode %q error = %v", text, err)
		}
	}
}

func TestKnowledgeVectorIndexNameAndValidation(t *testing.T) {
	if got := knowledgeVectorIndexName(12, 3); got != "ix_knowledge_chunk_hnsw_12_3" {
		t.Fatalf("index name = %s", got)
	}
	for _, tc := range []struct {
		knowledgeBaseID int64
		version         int32
		dimensions      int
		want            bool
	}{
		{1, 1, 1, true}, {1, 1, MaxKnowledgeVectorDimensions, true},
		{0, 1, 3, false}, {1, 0, 3, false}, {1, 1, 0, false}, {1, 1, MaxKnowledgeVectorDimensions + 1, false},
	} {
		if got := validKnowledgeVectorIndex(tc.knowledgeBaseID, tc.version, tc.dimensions); got != tc.want {
			t.Errorf("valid(%d,%d,%d) = %v", tc.knowledgeBaseID, tc.version, tc.dimensions, got)
		}
	}
}

func TestMissingExtensionsErrorNamesExtensionsAndGuidance(t *testing.T) {
	message := (&MissingExtensionsError{Names: []string{"vector", "pg_bigm"}}).Error()
	for _, want := range []string{"vector, pg_bigm", "longjianghu/postgres:17.11-alpine3.24", "docs/operations.md"} {
		if !strings.Contains(message, want) {
			t.Fatalf("message %q does not contain %q", message, want)
		}
	}
}
