package integration_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/store"
)

var (
	testAdmin *pgx.Conn
	testStore *store.Store
	testDSN   string
)

func TestMain(m *testing.M) {
	ctx := context.Background()
	superDSN := os.Getenv("MYGO_SEO_TEST_SUPER_DSN")
	if superDSN == "" {
		superDSN = "host=/tmp user=sky dbname=postgres"
	}
	superAdmin, err := pgx.Connect(ctx, superDSN)
	if err != nil {
		fmt.Fprintf(os.Stderr, "连接测试 PostgreSQL 失败（PG 不可达时测试必须显式失败）: %v\n", err)
		os.Exit(1)
	}

	baseCfg, err := pgx.ParseConfig(superDSN)
	if err != nil {
		fmt.Fprintf(os.Stderr, "解析测试 DSN 失败: %v\n", err)
		os.Exit(1)
	}
	dbName := fmt.Sprintf("mygo_seo_test_%d", os.Getpid())
	dbIdent := pgx.Identifier{dbName}.Sanitize()
	cleanup := func() {
		conn, err := pgx.Connect(ctx, superDSN)
		if err == nil {
			_, _ = conn.Exec(ctx, "DROP DATABASE IF EXISTS "+dbIdent+" WITH (FORCE)")
			_ = conn.Close(ctx)
		}
	}
	_, _ = superAdmin.Exec(ctx, "DROP DATABASE IF EXISTS "+dbIdent+" WITH (FORCE)")
	if _, err := superAdmin.Exec(ctx, "CREATE DATABASE "+dbIdent); err != nil {
		fmt.Fprintf(os.Stderr, "创建测试数据库失败: %v\n", err)
		cleanup()
		os.Exit(1)
	}

	testDSN = fmt.Sprintf("host=%s port=%d user=%s dbname=%s sslmode=disable",
		baseCfg.Host, baseCfg.Port, baseCfg.User, dbName)
	if baseCfg.Password != "" {
		testDSN += " password=" + baseCfg.Password
	}

	if err := store.Migrate(ctx, testDSN); err != nil {
		fmt.Fprintf(os.Stderr, "执行测试迁移失败: %v\n", err)
		cleanup()
		os.Exit(1)
	}
	testAdmin, err = pgx.Connect(ctx, testDSN)
	if err != nil {
		fmt.Fprintf(os.Stderr, "连接测试数据库失败: %v\n", err)
		cleanup()
		os.Exit(1)
	}
	st, err := store.OpenWithOptions(ctx, testDSN, store.OpenOptions{MaxConns: 8})
	if err != nil {
		fmt.Fprintf(os.Stderr, "打开测试连接池失败: %v\n", err)
		cleanup()
		os.Exit(1)
	}
	testStore = st

	code := m.Run()

	st.Close()
	_ = testAdmin.Close(ctx)
	_ = superAdmin.Close(ctx)
	cleanup()
	os.Exit(code)
}

func resetDB(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	rows, err := testAdmin.Query(ctx, `
		SELECT quote_ident(tablename)
		FROM pg_tables
		WHERE schemaname = 'public' AND tablename <> 'schema_migrations'
		ORDER BY tablename
	`)
	if err != nil {
		t.Fatalf("列出测试表失败: %v", err)
	}
	defer rows.Close()
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("读取测试表名失败: %v", err)
		}
		tables = append(tables, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("遍历测试表失败: %v", err)
	}
	if len(tables) == 0 {
		t.Fatalf("测试数据库没有业务表，迁移未生效")
	}
	if _, err := testAdmin.Exec(ctx,
		"TRUNCATE TABLE "+strings.Join(tables, ", ")+" RESTART IDENTITY CASCADE",
	); err != nil {
		t.Fatalf("清空测试数据库失败: %v", err)
	}
}

func siteScope(workspaceID, siteID int64) contracts.Scope {
	return contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: workspaceID, SiteID: siteID}
}

func workspaceScope(workspaceID int64) contracts.Scope {
	return contracts.Scope{Level: contracts.ScopeWorkspace, WorkspaceID: workspaceID}
}

func deviceScope() contracts.Scope {
	return contracts.Scope{Level: contracts.ScopeDevice}
}

func seedSite(t *testing.T, key string) (int64, int64) {
	t.Helper()
	ctx := context.Background()
	var workspaceID int64
	if err := testAdmin.QueryRow(ctx,
		`INSERT INTO workspaces(name) VALUES ($1) RETURNING id`, "ws-"+key,
	).Scan(&workspaceID); err != nil {
		t.Fatalf("创建测试工作区失败: %v", err)
	}
	var siteID int64
	if err := testAdmin.QueryRow(ctx,
		`INSERT INTO sites(workspace_id, site_key, domain) VALUES ($1, $2, $3) RETURNING id`,
		workspaceID, key, key+".example",
	).Scan(&siteID); err != nil {
		t.Fatalf("创建测试站点失败: %v", err)
	}
	return workspaceID, siteID
}

func createJob(t *testing.T, scope contracts.Scope, state string) string {
	t.Helper()
	jobID, err := testStore.CreateJob(context.Background(), scope, state, "测试目标")
	if err != nil {
		t.Fatalf("创建任务失败: %v", err)
	}
	return jobID
}

func createNode(t *testing.T, scope contracts.Scope, jobID, state string) string {
	t.Helper()
	nodeID, err := testStore.CreateJobNode(context.Background(), scope, jobID, state)
	if err != nil {
		t.Fatalf("创建任务节点失败: %v", err)
	}
	return nodeID
}

func countJobs(t *testing.T, st *store.Store, scope contracts.Scope) int {
	t.Helper()
	var count int
	err := st.WithScope(context.Background(), scope, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM jobs`).Scan(&count)
	})
	if err != nil {
		t.Fatalf("统计任务失败: %v", err)
	}
	return count
}

func countWorkspaces(t *testing.T, st *store.Store, scope contracts.Scope) int {
	t.Helper()
	var count int
	err := st.WithScope(context.Background(), scope, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM workspaces`).Scan(&count)
	})
	if err != nil {
		t.Fatalf("统计工作区失败: %v", err)
	}
	return count
}

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	if err == nil {
		t.Fatalf("期望错误码 %s，得到 nil", code)
	}
	var apiErr *contracts.Error
	if !errors.As(err, &apiErr) {
		t.Fatalf("错误类型不是 *contracts.Error: %T (%v)", err, err)
	}
	if apiErr.Code != code {
		t.Fatalf("错误码 = %s，期望 %s（%v）", apiErr.Code, code, err)
	}
}
