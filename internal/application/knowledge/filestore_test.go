package knowledge

import (
	"strings"
	"testing"
)

func TestStorageKeyUsesFileHash(t *testing.T) {
	hash := strings.Repeat("ab", 32)
	key := StorageKey(101, hash, "pdf")
	if key != "kb/101/"+hash+".pdf" || !ValidStorageKey(key) {
		t.Fatalf("storage key = %q", key)
	}
	for _, value := range []string{"", strings.Repeat("A", 64), strings.Repeat("a", 63), strings.Repeat("g", 64), "../" + strings.Repeat("a", 61)} {
		if ValidFileHash(value) {
			t.Errorf("hash %q accepted", value)
		}
	}
	if !ValidFileHash(hash) {
		t.Fatal("valid hash rejected")
	}
}
