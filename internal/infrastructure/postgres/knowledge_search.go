package postgres

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	kb "github.com/zentrola/zentrola/internal/application/knowledge"
	appsec "github.com/zentrola/zentrola/internal/application/security"
	"github.com/zentrola/zentrola/internal/infrastructure/postgres/dbgen"
)

// KnowledgeSearchStore 执行知识库的向量检索与关键词检索。
//
// 向量检索的 SQL 必须与按知识库、按代次建的 HNSW 表达式部分索引一致：维度、知识库 ID 与代次以校验过的整数
// 写进 SQL 文本（参数化后通用执行计划无法证明满足部分索引条件），只有查询向量与分类走参数。
type KnowledgeSearchStore struct {
	pool   *pgxpool.Pool
	logger *slog.Logger
}

var _ kb.SearchStore = (*KnowledgeSearchStore)(nil)

func NewKnowledgeSearchStore(pool *pgxpool.Pool, loggers ...*slog.Logger) *KnowledgeSearchStore {
	return &KnowledgeSearchStore{pool: pool, logger: optionalLogger(loggers)}
}

func (s *KnowledgeSearchStore) searchError(ctx context.Context, operation string, err error) error {
	if err == nil {
		return nil
	}
	return diagnosePostgresError(ctx, s.logger, "knowledge_search", operation, err, knowledgeError(err))
}

// VectorSearch 在只读事务内开启 HNSW 迭代扫描：按分类过滤时，索引扫描会继续往下找，直到凑够 Limit 条；
// relaxed_order 可能让结果略微乱序，外层再按距离排一次。
func (s *KnowledgeSearchStore) VectorSearch(ctx context.Context, query kb.VectorQuery) ([]kb.VectorMatch, error) {
	if !validKnowledgeVectorIndex(query.KnowledgeBaseID, int32(query.EmbeddingVersion), query.Dimensions) ||
		len(query.Vector) != query.Dimensions || query.Limit < 1 {
		return nil, appsec.ErrInvalidArgument
	}
	vector, err := encodeVector(query.Vector)
	if err != nil {
		return nil, appsec.ErrInvalidArgument
	}
	filter, args := "", []any{vector}
	if len(query.CategoryIDs) > 0 {
		filter, args = " AND category_id = ANY($2::bigint[])", append(args, query.CategoryIDs)
	}
	statement := fmt.Sprintf(`WITH candidates AS MATERIALIZED (
    SELECT id, embedding::vector(%[1]d) <=> $1::vector(%[1]d) AS distance
    FROM knowledge_chunk
    WHERE knowledge_base_id = %[2]d AND embedding_version = %[3]d AND embedding IS NOT NULL%[4]s
    ORDER BY embedding::vector(%[1]d) <=> $1::vector(%[1]d)
    LIMIT %[5]d)
SELECT id, distance FROM candidates ORDER BY distance, id`,
		query.Dimensions, query.KnowledgeBaseID, query.EmbeddingVersion, filter, query.Limit)
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, s.searchError(ctx, "begin_transaction", err)
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	if _, err := tx.Exec(ctx, "SET LOCAL hnsw.ef_search = 100; SET LOCAL hnsw.iterative_scan = relaxed_order"); err != nil {
		return nil, s.searchError(ctx, "configure_vector_scan", err)
	}
	rows, err := tx.Query(ctx, statement, args...)
	if err != nil {
		return nil, s.searchError(ctx, "vector_search", err)
	}
	matches, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (kb.VectorMatch, error) {
		var match kb.VectorMatch
		err := row.Scan(&match.ID, &match.Distance)
		return match, err
	})
	if err != nil {
		return nil, s.searchError(ctx, "vector_search", err)
	}
	return matches, s.searchError(ctx, "commit_transaction", tx.Commit(ctx))
}

// KeywordSearch 用 pg_bigm 匹配关键词：每个关键词一个 LIKE 条件并以 OR 连接，以便使用
// (knowledge_base_id, content_lower gin_bigm_ops) 组合索引；关键词与正文都经数据库 lower() 处理。
func (s *KnowledgeSearchStore) KeywordSearch(ctx context.Context, query kb.KeywordQuery) ([]int64, error) {
	if query.KnowledgeBaseID <= 0 || len(query.Keywords) == 0 || len(query.Keywords) > 5 || query.Limit < 1 {
		return nil, appsec.ErrInvalidArgument
	}
	args := []any{query.KnowledgeBaseID}
	matches, hits, similarity := make([]string, len(query.Keywords)), make([]string, len(query.Keywords)), make([]string, len(query.Keywords))
	for index, keyword := range query.Keywords {
		args = append(args, keyword)
		param := "$" + strconv.Itoa(len(args))
		matches[index] = "content_lower LIKE likequery(lower(" + param + "::text))"
		hits[index] = "(" + matches[index] + ")::int"
		similarity[index] = "bigm_similarity(content_lower, lower(" + param + "::text))"
	}
	filter := ""
	if len(query.CategoryIDs) > 0 {
		args = append(args, query.CategoryIDs)
		filter = " AND category_id = ANY($" + strconv.Itoa(len(args)) + "::bigint[])"
	}
	statement := fmt.Sprintf(`SELECT id FROM (
    SELECT id, %s AS hits, %s AS similarity
    FROM knowledge_chunk
    WHERE knowledge_base_id = $1%s AND (%s)) matched
ORDER BY hits DESC, similarity DESC, id
LIMIT %d`, strings.Join(hits, " + "), strings.Join(similarity, " + "), filter, strings.Join(matches, " OR "), query.Limit)
	rows, err := s.pool.Query(ctx, statement, args...)
	if err != nil {
		return nil, s.searchError(ctx, "keyword_search", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	return ids, s.searchError(ctx, "keyword_search", err)
}

func (s *KnowledgeSearchStore) SearchChunks(ctx context.Context, ids []int64) ([]kb.SearchChunk, error) {
	rows, err := dbgen.New(s.pool).KnowledgeSearchChunks(ctx, ids)
	if err != nil {
		return nil, s.searchError(ctx, "load_search_chunks", err)
	}
	result := make([]kb.SearchChunk, 0, len(rows))
	for _, r := range rows {
		result = append(result, kb.SearchChunk{
			ID: r.ID, ArticleID: r.KnowledgeArticleID, FileID: r.KnowledgeFileID, CategoryID: r.CategoryID,
			HeadingPath: r.HeadingPath, PageStart: optionalInt(r.PageStart), PageEnd: optionalInt(r.PageEnd),
			Content: r.Content, Title: r.Title, FileName: r.FileName,
		})
	}
	return result, nil
}
