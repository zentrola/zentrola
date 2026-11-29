package local

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	kb "github.com/zentrola/zentrola/internal/application/knowledge"
	appsec "github.com/zentrola/zentrola/internal/application/security"
)

// hash 返回由同一字符重复组成的 64 位小写 hex，作为测试用的文件哈希。
func hash(digit string) string { return strings.Repeat(digit, 64) }

func newStore(t *testing.T) *Store {
	t.Helper()
	store, err := New(filepath.Join(t.TempDir(), "knowledge"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	return store
}

func entries(t *testing.T, dir string) []string {
	t.Helper()
	var names []string
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(dir, path)
			names = append(names, filepath.ToSlash(rel))
		}
		return nil
	})
	return names
}

func TestCheckCreatesRootAndLeavesNoProbe(t *testing.T) {
	store := newStore(t)
	info, err := os.Stat(store.Root())
	if err != nil || !info.IsDir() {
		t.Fatalf("root stat = %v err=%v", info, err)
	}
	if names := entries(t, store.Root()); len(names) != 0 {
		t.Fatalf("probe left behind: %v", names)
	}
	// 根目录被同名文件占用时自检失败。
	blocked := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocked, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	bad, _ := New(blocked)
	if err := bad.Check(context.Background()); !errors.Is(err, appsec.ErrUnavailable) {
		t.Fatalf("blocked root error = %v", err)
	}
	if _, err := New(" "); err == nil {
		t.Fatal("blank root accepted")
	}
}

func TestPutOpenDeleteRoundTrip(t *testing.T) {
	store := newStore(t)
	ctx := context.Background()
	key := kb.StorageKey(101, hash("a"), "pdf")
	content := []byte("%PDF-1.7 content")
	if err := store.Put(ctx, key, bytes.NewReader(content), int64(len(content))); err != nil {
		t.Fatal(err)
	}
	if names := entries(t, store.Root()); len(names) != 1 || names[0] != "kb/101/"+hash("a")+".pdf" {
		t.Fatalf("stored files = %v", names)
	}
	file, err := store.Open(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(file)
	file.Close()
	if err != nil || !bytes.Equal(data, content) {
		t.Fatalf("read = %q err=%v", data, err)
	}
	// 覆盖写入同一 key 得到新内容。
	if err := store.Put(ctx, key, strings.NewReader("new"), 3); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(ctx, key); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Open(ctx, key); !errors.Is(err, kb.ErrStoredFileMissing) {
		t.Fatalf("open deleted error = %v", err)
	}
	// 空的上级目录一并清理，根目录保留。
	if _, err := os.Stat(filepath.Join(store.Root(), "kb")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("empty directories remain: %v", err)
	}
	if _, err := os.Stat(store.Root()); err != nil {
		t.Fatalf("root removed: %v", err)
	}
	if err := store.Delete(ctx, key); err != nil {
		t.Fatalf("delete missing file error = %v", err)
	}
}

func TestDeleteKeepsNonEmptyDirectories(t *testing.T) {
	store := newStore(t)
	ctx := context.Background()
	for _, digit := range []string{"1", "2"} {
		if err := store.Put(ctx, kb.StorageKey(7, hash(digit), "pdf"), strings.NewReader("x"), 1); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Delete(ctx, kb.StorageKey(7, hash("1"), "pdf")); err != nil {
		t.Fatal(err)
	}
	if names := entries(t, store.Root()); len(names) != 1 || names[0] != "kb/7/"+hash("2")+".pdf" {
		t.Fatalf("remaining files = %v", names)
	}
}

func TestPutRejectsSizeMismatchWithoutLeavingFiles(t *testing.T) {
	store := newStore(t)
	ctx := context.Background()
	for name, tc := range map[string]struct {
		body string
		size int64
	}{
		"shorter":  {"abc", 4},
		"longer":   {"abcde", 4},
		"negative": {"abc", -1},
	} {
		if err := store.Put(ctx, "kb/1/1.pdf", strings.NewReader(tc.body), tc.size); !errors.Is(err, appsec.ErrInvalidArgument) {
			t.Errorf("%s: error = %v", name, err)
		}
	}
	if names := entries(t, store.Root()); len(names) != 0 {
		t.Fatalf("files left after rejected writes: %v", names)
	}
}

type failingReader struct{ err error }

func (f failingReader) Read([]byte) (int, error) { return 0, f.err }

func TestPutPropagatesSourceErrorsAndCancellation(t *testing.T) {
	store := newStore(t)
	source := errors.New("client disconnected")
	if err := store.Put(context.Background(), "kb/1/1.pdf", failingReader{source}, 10); !errors.Is(err, source) || errors.Is(err, appsec.ErrUnavailable) {
		t.Fatalf("source error = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := store.Put(ctx, "kb/1/1.pdf", strings.NewReader("x"), 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled error = %v", err)
	}
	if names := entries(t, store.Root()); len(names) != 0 {
		t.Fatalf("files left: %v", names)
	}
}

func TestRejectsUnsafeKeys(t *testing.T) {
	store := newStore(t)
	ctx := context.Background()
	for _, key := range []string{
		"", "../escape.pdf", "kb/../../escape.pdf", "kb/1/../2.pdf", "/abs.pdf", `kb\1.pdf`, "KB/1.pdf",
		"kb//1.pdf", "kb/1/", ".hidden", "kb/.1.pdf", "kb/1.pdf\x00", "C:/x.pdf", strings.Repeat("a", kb.MaxStorageKeyBytes+1),
	} {
		if err := store.Put(ctx, key, strings.NewReader("x"), 1); !errors.Is(err, appsec.ErrInvalidArgument) {
			t.Errorf("put %q error = %v", key, err)
		}
		if _, err := store.Open(ctx, key); !errors.Is(err, appsec.ErrInvalidArgument) {
			t.Errorf("open %q error = %v", key, err)
		}
		if err := store.Delete(ctx, key); !errors.Is(err, appsec.ErrInvalidArgument) {
			t.Errorf("delete %q error = %v", key, err)
		}
	}
	if names := entries(t, filepath.Dir(store.Root())); len(names) != 0 {
		t.Fatalf("unsafe keys wrote files: %v", names)
	}
}
