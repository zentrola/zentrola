package postgres

import (
	"context"
	"io/fs"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

// TestGroupProviderPermissionBackfill 验证 00079 的回填：升级前已有的分组必须拿到全部服务商的授权，
// 否则升级瞬间所有分组都会因为 Default Deny 而失去候选服务商、整体断流。
func TestGroupProviderPermissionBackfill(t *testing.T) {
	ctx, pool, _ := isolatedDatabase(t)
	db := stdlib.OpenDBFromPool(pool)
	defer db.Close()
	source, _ := fs.Sub(migrations, "migrations")
	provider, err := goose.NewProvider(goose.DialectPostgres, db, source, goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 78); err != nil {
		t.Fatal(err)
	}
	seedGroupProviderFixture(t, ctx, pool)
	if _, err := provider.UpTo(ctx, 79); err != nil {
		t.Fatal(err)
	}

	// 两个存活分组 × 三个存活服务商（含已停用的那个）= 6 条授权；已软删的分组和服务商不回填。
	if got := countGrants(t, ctx, pool, ""); got != 6 {
		t.Fatalf("backfilled grants = %d, want 6", got)
	}
	// 已停用的服务商也要回填：漏掉它，重新启用后该分组就走不通了，行为与升级前不一致。
	if got := countGrants(t, ctx, pool, "AND provider_id=903"); got != 2 {
		t.Fatalf("grants for the disabled provider = %d, want 2", got)
	}
	if got := countGrants(t, ctx, pool, "AND group_id=812"); got != 0 {
		t.Fatal("backfill granted providers to a deleted group")
	}
	if got := countGrants(t, ctx, pool, "AND provider_id=904"); got != 0 {
		t.Fatal("backfill granted a deleted provider")
	}

	// 主键取自全局序列，不能和应用侧生成的 ID 撞号，也不能出现重复。
	var distinct int
	if err := pool.QueryRow(ctx, `SELECT count(DISTINCT id) FROM principal_group_provider_permission`).Scan(&distinct); err != nil || distinct != 6 {
		t.Fatalf("grant ids are not unique: got %d distinct: %v", distinct, err)
	}

	// 回落再升级：Down 清空整张表，重新 Up 时按当时的数据重新回填，不会因唯一索引冲突失败。
	if _, err := provider.DownTo(ctx, 78); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 79); err != nil {
		t.Fatal("repeated migration failed", err)
	}
	if got := countGrants(t, ctx, pool, ""); got != 6 {
		t.Fatalf("grants after re-upgrade = %d, want 6", got)
	}
}

func seedGroupProviderFixture(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	if _, err := pool.Exec(ctx, `
INSERT INTO principal_group (id,group_code,group_name,status,created_by,updated_by,created_at,updated_at)
VALUES (810,'alpha','官方组','ACTIVE','system','system',now(),now()),
       (811,'beta','中转组','DISABLED','system','system',now(),now()),
       (812,'gone','已删分组','DISABLED','system','system',now(),now());
UPDATE principal_group SET is_deleted=true WHERE id=812;
INSERT INTO provider (id,provider_code,provider_name,provider_type,status,created_by,updated_by,created_at,updated_at)
VALUES (901,'official','官方','OFFICIAL','ACTIVE','system','system',now(),now()),
       (902,'relay','中转','CUSTOM','ACTIVE','system','system',now(),now()),
       (903,'paused','停用的服务商','CUSTOM','DISABLED','system','system',now(),now()),
       (904,'removed','已删服务商','CUSTOM','DISABLED','system','system',now(),now());
UPDATE provider SET is_deleted=true WHERE id=904;`); err != nil {
		t.Fatal(err)
	}
}

func countGrants(t *testing.T, ctx context.Context, pool *pgxpool.Pool, filter string) int {
	t.Helper()
	var count int
	query := `SELECT count(*) FROM principal_group_provider_permission WHERE NOT is_deleted ` + filter
	if err := pool.QueryRow(ctx, query).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}
