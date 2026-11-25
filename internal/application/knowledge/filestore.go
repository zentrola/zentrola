package knowledge

import (
	"context"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"
)

// StorageDriverLocal 是写入 knowledge_file.storage_driver 的本地存储标识；以后增加对象存储时，
// 旧文件仍按记录里的取值选择实现。
const StorageDriverLocal = "LOCAL"

// ErrStoredFileMissing 表示记录指向的原件在存储中不存在，常见原因是多实例未共享存储目录。
var ErrStoredFileMissing = errors.New("stored knowledge file is missing")

// storageKeyPattern 与 knowledge_file.storage_key 的数据库约束一致，另外禁止空段和以 / 结尾。
var storageKeyPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*(/[a-z0-9][a-z0-9._-]*)*$`)

// MaxStorageKeyBytes 与 knowledge_file.storage_key 的列长度一致。
const MaxStorageKeyBytes = 512

// ValidStorageKey 判断原件路径是否安全：只含小写字母、数字与 . _ - /，不含 .. 与空段。
// 存储实现拼接真实路径前必须先校验。
func ValidStorageKey(key string) bool {
	return len(key) <= MaxStorageKeyBytes && storageKeyPattern.MatchString(key) && !strings.Contains(key, "..")
}

// fileHashPattern 与 knowledge_file.file_hash 的数据库约束一致：原始字节的 SHA-256，小写 hex。
var fileHashPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// ValidFileHash 判断是否为小写 hex 的 SHA-256。
func ValidFileHash(hash string) bool { return fileHashPattern.MatchString(hash) }

// StorageKey 按文件哈希生成原件路径 kb/<知识库 ID>/<文件哈希>.<扩展名>，不使用用户的文件名。
// 同一知识库内内容相同的文件得到同一路径并共用一份原件；fileHash 须满足 ValidFileHash。
func StorageKey(knowledgeBaseID int64, fileHash, extension string) string {
	return "kb/" + strconv.FormatInt(knowledgeBaseID, 10) + "/" + fileHash + "." + extension
}

// FileStore 保存上传文件的原件。key 由 StorageKey 生成；实现必须拒绝不满足 ValidStorageKey 的路径。
// 原件可能被多条记录共用，删除前须在 Store.LockStorageKey 内确认已无记录引用。
type FileStore interface {
	// Put 原子写入原件：写完并落盘后才对 Open 可见；读到的字节数与 size 不一致时返回 appsec.ErrInvalidArgument 且不留下文件。
	Put(ctx context.Context, key string, r io.Reader, size int64) error
	// Open 打开原件；不存在时返回 ErrStoredFileMissing。
	Open(ctx context.Context, key string) (io.ReadCloser, error)
	// Delete 删除原件；不存在时视为成功。
	Delete(ctx context.Context, key string) error
}
