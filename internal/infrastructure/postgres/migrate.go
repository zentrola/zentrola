package postgres

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

//go:embed migrations/*.sql
var migrations embed.FS

//go:embed baseline/*.sql
var baselineMigrations embed.FS

// requiredExtensions 是知识库依赖的 PostgreSQL 扩展：pgvector 存向量并建 HNSW 索引，
// pg_bigm 做中文关键词检索，btree_gin 把知识库 ID 与 pg_bigm 合进同一个 GIN 索引。
var requiredExtensions = []string{"vector", "pg_bigm", "btree_gin"}

// MissingExtensionsError 表示数据库缺少必需的扩展。迁移前检查，避免执行到一半才失败。
type MissingExtensionsError struct{ Names []string }

func (e *MissingExtensionsError) Error() string {
	return "PostgreSQL is missing required extensions: " + strings.Join(e.Names, ", ") +
		". Upgrade the database image to longjianghu/postgres:17.11-alpine3.24, or install pgvector (0.8 or later) and pg_bigm on the external database; see docs/operations.md"
}

// checkRequiredExtensions 只检查扩展是否可安装（已安装的也在 pg_available_extensions 中），
// 实际安装由迁移执行。
func checkRequiredExtensions(ctx context.Context, pool *pgxpool.Pool) error {
	rows, err := pool.Query(ctx, `SELECT name FROM pg_available_extensions WHERE name = ANY($1)`, requiredExtensions)
	if err != nil {
		return fmt.Errorf("cannot inspect PostgreSQL extensions: %w", err)
	}
	available, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("cannot inspect PostgreSQL extensions: %w", err)
	}
	missing := make([]string, 0)
	for _, name := range requiredExtensions {
		if !slices.Contains(available, name) {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return &MissingExtensionsError{Names: missing}
	}
	return nil
}

// Migrate 使用独立 Provider 避免全局注册状态，迁移随二进制交付。
func Migrate(ctx context.Context, pool *pgxpool.Pool) (migrateErr error) {
	if err := checkRequiredExtensions(ctx, pool); err != nil {
		return err
	}
	// db 只是 pool 的 database/sql 包装，关闭它会把借出的连接归还给 pool，不影响 pool 本身。
	db := stdlib.OpenDBFromPool(pool)
	defer func() {
		if err := db.Close(); err != nil {
			migrateErr = errors.Join(migrateErr, err)
		}
	}()
	// 首发版本的新数据库直接使用当前结构基线，并把 Goose 版本记为 41；
	// 已经存在迁移记录的数据库继续使用历史迁移链，保证升级兼容。
	var hasMigrationTable bool
	if err := pool.QueryRow(ctx, `
SELECT EXISTS (
    SELECT 1
    FROM information_schema.tables
    WHERE table_schema = current_schema() AND table_name = 'goose_db_version'
)`).Scan(&hasMigrationTable); err != nil {
		return fmt.Errorf("cannot inspect migration state: %w", err)
	}
	if !hasMigrationTable {
		source, err := fs.Sub(baselineMigrations, "baseline")
		if err != nil {
			return err
		}
		locker, err := lock.NewPostgresSessionLocker()
		if err != nil {
			return err
		}
		provider, err := goose.NewProvider(goose.DialectPostgres, db, source,
			goose.WithSessionLocker(locker), goose.WithDisableGlobalRegistry(true))
		if err != nil {
			return fmt.Errorf("cannot initialize migrations: %w", err)
		}
		if _, err := provider.Up(ctx); err != nil {
			return fmt.Errorf("PostgreSQL migration failed: %w", err)
		}
		// baseline 仅代表 00001–00041；同一次启动继续执行 00042 及后续迁移，
		// 避免全新数据库必须重启一次才能达到当前 schema。
	}
	source, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return err
	}
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return err
	}
	providerOptions := []goose.ProviderOption{
		goose.WithSessionLocker(locker),
		goose.WithDisableGlobalRegistry(true),
	}
	// Baseline 数据库只记录版本 41；达到该版本后，旧迁移已由 baseline 代表，
	// 后续执行必须排除 00001–00041，避免 Goose 将它们识别为缺失的乱序迁移。
	var currentVersion int64
	if err := pool.QueryRow(ctx, `SELECT COALESCE(MAX(version_id), 0) FROM goose_db_version WHERE is_applied`).Scan(&currentVersion); err != nil {
		return fmt.Errorf("cannot inspect migration version: %w", err)
	}
	if currentVersion >= 41 {
		excluded := make([]int64, 41)
		for index := range excluded {
			excluded[index] = int64(index + 1)
		}
		providerOptions = append(providerOptions, goose.WithExcludeVersions(excluded))
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, db, source, providerOptions...)
	if err != nil {
		return fmt.Errorf("cannot initialize migrations: %w", err)
	}
	if _, err := provider.Up(ctx); err != nil {
		return fmt.Errorf("PostgreSQL migration failed: %w", err)
	}
	return nil
}
