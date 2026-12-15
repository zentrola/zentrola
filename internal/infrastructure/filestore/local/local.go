// Package local 把知识库上传文件的原件保存在本地目录（KNOWLEDGE_FILE_DIR）。
// 多实例部署时该目录必须由所有实例共享。
package local

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	kb "github.com/zentrola/zentrola/internal/application/knowledge"
	appsec "github.com/zentrola/zentrola/internal/application/security"
)

const (
	dirMode  os.FileMode = 0750
	fileMode os.FileMode = 0640
	// putAttempts 覆盖 Delete 清理空目录与 Put 创建同一目录并发交错的情况。
	putAttempts = 3
)

// Store 实现 knowledge.FileStore。
type Store struct {
	root string
}

var _ kb.FileStore = (*Store)(nil)

// New 解析根目录的绝对路径；不访问文件系统，启动时由 Check 创建并验证目录。
func New(root string) (*Store, error) {
	if strings.TrimSpace(root) == "" {
		return nil, errors.New("knowledge file directory is required")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, errors.New("knowledge file directory cannot be resolved")
	}
	return &Store{root: filepath.Clean(abs)}, nil
}

// Root 返回根目录的绝对路径，供启动日志与错误提示使用。
func (s *Store) Root() string { return s.root }

func unavailable(operation string, err error) error {
	return fmt.Errorf("local file store %s: %w", operation, errors.Join(appsec.ErrUnavailable, err))
}

// path 把 key 转为根目录下的真实路径；先按白名单校验，拼接后再确认没有离开根目录。
func (s *Store) path(key string) (string, error) {
	if !kb.ValidStorageKey(key) {
		return "", appsec.ErrInvalidArgument
	}
	full := filepath.Join(s.root, filepath.FromSlash(key))
	rel, err := filepath.Rel(s.root, full)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", appsec.ErrInvalidArgument
	}
	return full, nil
}

// Check 在启动时创建根目录，并写入、读回、删除一个探测文件，确认挂载与权限可用。
func (s *Store) Check(ctx context.Context) error {
	if err := os.MkdirAll(s.root, dirMode); err != nil {
		return unavailable("create root directory", err)
	}
	probe := filepath.Join(s.root, ".zentrola-probe-"+strconv.Itoa(os.Getpid()))
	content := "zentrola"
	if err := s.writeAtomic(ctx, probe, strings.NewReader(content), int64(len(content))); err != nil {
		return err
	}
	//nolint:errcheck // 探测文件清理，失败无可处理
	defer os.Remove(probe)
	data, err := os.ReadFile(probe)
	if err != nil {
		return unavailable("read probe file", err)
	}
	if string(data) != content {
		return unavailable("verify probe file", errors.New("probe content mismatch"))
	}
	if err := os.Remove(probe); err != nil {
		return unavailable("remove probe file", err)
	}
	return nil
}

func (s *Store) Put(ctx context.Context, key string, r io.Reader, size int64) error {
	if size < 0 || r == nil {
		return appsec.ErrInvalidArgument
	}
	full, err := s.path(key)
	if err != nil {
		return err
	}
	return s.writeAtomic(ctx, full, r, size)
}

// writeAtomic 先写同目录下的临时文件并落盘，确认字节数后再重命名为目标文件，读方不会看到写了一半的文件。
func (s *Store) writeAtomic(ctx context.Context, full string, r io.Reader, size int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	dir := filepath.Dir(full)
	var tmp *os.File
	for attempt := 1; ; attempt++ {
		if err := os.MkdirAll(dir, dirMode); err != nil {
			return unavailable("create directory", err)
		}
		var err error
		if tmp, err = os.CreateTemp(dir, "."+filepath.Base(full)+".*.tmp"); err == nil {
			break
		} else if !errors.Is(err, os.ErrNotExist) || attempt == putAttempts {
			return unavailable("create temporary file", err)
		}
	}
	tmpName := tmp.Name()
	committed := false
	defer func() {
		if !committed {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
		}
	}()
	if err := copyExactly(ctx, tmp, r, size); err != nil {
		return err
	}
	if err := tmp.Chmod(fileMode); err != nil && runtime.GOOS != "windows" {
		return unavailable("set file mode", err)
	}
	if err := tmp.Sync(); err != nil {
		return unavailable("sync file", err)
	}
	if err := tmp.Close(); err != nil {
		return unavailable("close file", err)
	}
	if err := os.Rename(tmpName, full); err != nil {
		return unavailable("rename file", err)
	}
	committed = true
	syncDir(dir)
	return nil
}

// writeError 区分写入目标失败与读取来源失败：前者是存储不可用，后者原样返回给调用方。
type writeError struct{ err error }

func (e writeError) Error() string { return e.err.Error() }

type targetWriter struct{ w io.Writer }

func (t targetWriter) Write(p []byte) (int, error) {
	n, err := t.w.Write(p)
	if err != nil {
		return n, writeError{err}
	}
	return n, nil
}

type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (c contextReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// copyExactly 复制恰好 size 个字节；来源更短或更长时返回 appsec.ErrInvalidArgument。
func copyExactly(ctx context.Context, w io.Writer, r io.Reader, size int64) error {
	source := contextReader{ctx: ctx, r: r}
	written, err := io.CopyN(targetWriter{w}, source, size)
	var target writeError
	switch {
	case errors.As(err, &target):
		return unavailable("write file", target.err)
	case errors.Is(err, io.EOF) || (err == nil && written != size):
		return appsec.ErrInvalidArgument
	case err != nil:
		return err
	}
	var extra [1]byte
	n, err := source.Read(extra[:])
	if n > 0 {
		return appsec.ErrInvalidArgument
	}
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

// syncDir 让重命名在掉电后也能保留；Windows 不支持对目录调用 Sync，失败时忽略。
func syncDir(dir string) {
	if runtime.GOOS == "windows" {
		return
	}
	if handle, err := os.Open(dir); err == nil {
		_ = handle.Sync()
		_ = handle.Close()
	}
}

func (s *Store) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	full, err := s.path(key)
	if err != nil {
		return nil, err
	}
	file, err := os.Open(full)
	if errors.Is(err, os.ErrNotExist) {
		return nil, kb.ErrStoredFileMissing
	}
	if err != nil {
		return nil, unavailable("open file", err)
	}
	return file, nil
}

// Delete 删除原件，并顺带清理因此变空的上级目录（不越过根目录）；原件不存在时视为成功。
func (s *Store) Delete(ctx context.Context, key string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	full, err := s.path(key)
	if err != nil {
		return err
	}
	if err := os.Remove(full); err != nil && !errors.Is(err, os.ErrNotExist) {
		return unavailable("remove file", err)
	}
	for dir := filepath.Dir(full); dir != s.root && strings.HasPrefix(dir, s.root+string(filepath.Separator)); dir = filepath.Dir(dir) {
		// 目录非空时删除失败，正是需要停下的地方。
		if os.Remove(dir) != nil {
			break
		}
	}
	return nil
}
