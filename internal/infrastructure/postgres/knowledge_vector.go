package postgres

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	appsec "github.com/zentrola/zentrola/internal/application/security"
)

// MaxKnowledgeVectorDimensions 是 pgvector HNSW 索引支持的最大维度。
const MaxKnowledgeVectorDimensions = 2000

var errInvalidVector = errors.New("invalid vector")

// encodeVector 把向量编码为 pgvector 的文本格式 [0.1,0.2,...]，与 sqlc 中 vector 列的 string 映射对应。
// 非有限值无法写入 pgvector，编码前拒绝。
func encodeVector(values []float32) (string, error) {
	if len(values) == 0 || len(values) > MaxKnowledgeVectorDimensions {
		return "", errInvalidVector
	}
	var builder strings.Builder
	builder.Grow(len(values)*12 + 2)
	builder.WriteByte('[')
	for index, value := range values {
		if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
			return "", errInvalidVector
		}
		if index > 0 {
			builder.WriteByte(',')
		}
		builder.WriteString(strconv.FormatFloat(float64(value), 'g', -1, 32))
	}
	builder.WriteByte(']')
	return builder.String(), nil
}

// decodeVector 解析 pgvector 的文本格式。
func decodeVector(text string) ([]float32, error) {
	text = strings.TrimSpace(text)
	if len(text) < 3 || text[0] != '[' || text[len(text)-1] != ']' {
		return nil, errInvalidVector
	}
	parts := strings.Split(text[1:len(text)-1], ",")
	if len(parts) > MaxKnowledgeVectorDimensions {
		return nil, errInvalidVector
	}
	values := make([]float32, len(parts))
	for index, part := range parts {
		value, err := strconv.ParseFloat(strings.TrimSpace(part), 32)
		if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
			return nil, errInvalidVector
		}
		values[index] = float32(value)
	}
	return values, nil
}

// KnowledgeVectorIndexes 管理按知识库、按向量代次创建的 HNSW 表达式部分索引。
// 不同知识库的模型维度不同，embedding 列不固定维度，索引必须带 ::vector(N) 转换并限定知识库与代次；
// 检索 SQL 的 WHERE 与 ORDER BY 表达式需与索引完全一致才能命中。
// CONCURRENTLY 不能在事务中执行，因此直接使用连接池；SQL 中拼接的只有校验过的整数。
type KnowledgeVectorIndexes struct {
	pool   *pgxpool.Pool
	logger *slog.Logger
}

func NewKnowledgeVectorIndexes(pool *pgxpool.Pool, loggers ...*slog.Logger) *KnowledgeVectorIndexes {
	return &KnowledgeVectorIndexes{pool: pool, logger: optionalLogger(loggers)}
}

func knowledgeVectorIndexName(knowledgeBaseID int64, version int32) string {
	return "ix_knowledge_chunk_hnsw_" + strconv.FormatInt(knowledgeBaseID, 10) + "_" + strconv.FormatInt(int64(version), 10)
}

func validKnowledgeVectorIndex(knowledgeBaseID int64, version int32, dimensions int) bool {
	return knowledgeBaseID > 0 && version > 0 && dimensions >= 1 && dimensions <= MaxKnowledgeVectorDimensions
}

// Ensure 创建知识库当前代次的 HNSW 索引；已存在且有效时不做任何事。上次 CONCURRENTLY 中途失败
// 留下的无效索引不会被 IF NOT EXISTS 修复，先删除再重建。可重复调用。
func (s *KnowledgeVectorIndexes) Ensure(ctx context.Context, knowledgeBaseID int64, version int32, dimensions int) error {
	if !validKnowledgeVectorIndex(knowledgeBaseID, version, dimensions) {
		return appsec.ErrInvalidArgument
	}
	name := knowledgeVectorIndexName(knowledgeBaseID, version)
	var valid *bool
	err := s.pool.QueryRow(ctx, `SELECT i.indisvalid FROM pg_index i
JOIN pg_class c ON c.oid=i.indexrelid
JOIN pg_namespace n ON n.oid=c.relnamespace
WHERE n.nspname=current_schema() AND c.relname=$1`, name).Scan(&valid)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return s.indexError(ctx, "inspect_vector_index", err)
	}
	if valid != nil && *valid {
		return nil
	}
	quoted := pgx.Identifier{name}.Sanitize()
	if valid != nil {
		s.logger.WarnContext(ctx, "rebuilding invalid knowledge vector index", "knowledge_base_id", knowledgeBaseID, "embedding_version", version)
		if _, err := s.pool.Exec(ctx, "DROP INDEX CONCURRENTLY IF EXISTS "+quoted); err != nil {
			return s.indexError(ctx, "drop_invalid_vector_index", err)
		}
	}
	statement := fmt.Sprintf(`CREATE INDEX CONCURRENTLY IF NOT EXISTS %s ON knowledge_chunk
USING hnsw ((embedding::vector(%d)) vector_cosine_ops)
WHERE knowledge_base_id = %d AND embedding_version = %d`, quoted, dimensions, knowledgeBaseID, version)
	if _, err := s.pool.Exec(ctx, statement); err != nil {
		return s.indexError(ctx, "create_vector_index", err)
	}
	return nil
}

// DropExcept 删除知识库除 keepVersion 以外的所有向量索引；keepVersion 为 0 时全部删除（删除知识库时使用）。
func (s *KnowledgeVectorIndexes) DropExcept(ctx context.Context, knowledgeBaseID int64, keepVersion int32) error {
	if knowledgeBaseID <= 0 || keepVersion < 0 {
		return appsec.ErrInvalidArgument
	}
	prefix := "ix_knowledge_chunk_hnsw_" + strconv.FormatInt(knowledgeBaseID, 10) + "_"
	rows, err := s.pool.Query(ctx, `SELECT c.relname FROM pg_class c
JOIN pg_namespace n ON n.oid=c.relnamespace
WHERE n.nspname=current_schema() AND c.relkind='i' AND starts_with(c.relname, $1)`, prefix)
	if err != nil {
		return s.indexError(ctx, "list_vector_indexes", err)
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return s.indexError(ctx, "list_vector_indexes", err)
	}
	keep := ""
	if keepVersion > 0 {
		keep = knowledgeVectorIndexName(knowledgeBaseID, keepVersion)
	}
	for _, name := range names {
		// 前缀以下划线结尾，不会命中其他知识库（如 1 与 12）；这里只跳过前缀后面不是代次数字的非标准索引名。
		version, parseErr := strconv.ParseInt(strings.TrimPrefix(name, prefix), 10, 32)
		if parseErr != nil || version <= 0 || name == keep {
			continue
		}
		if _, err := s.pool.Exec(ctx, "DROP INDEX CONCURRENTLY IF EXISTS "+pgx.Identifier{name}.Sanitize()); err != nil {
			return s.indexError(ctx, "drop_vector_index", err)
		}
	}
	return nil
}

func (s *KnowledgeVectorIndexes) indexError(ctx context.Context, operation string, err error) error {
	return diagnosePostgresError(ctx, s.logger, "knowledge_vector_index", operation, err, appsec.ErrUnavailable)
}
