// Package store 提供 PostgreSQL 连接、作用域隔离、任务租约、审批与预算持久化。
package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"mygo-seo/internal/contracts"
	"mygo-seo/migrations"
)

// OpenOptions 允许测试或部署覆盖连接池与角色名。
type OpenOptions struct {
	MaxConns      int32
	MinConns      int32
	AppRole       string
	BootstrapRole string
}

// Store 封装连接池；业务查询必须经 WithScope 设置事务局部作用域。
type Store struct {
	pool          *pgxpool.Pool
	appRole       string
	bootstrapRole string
}

// Open 使用默认角色名打开连接池。
func Open(ctx context.Context, dsn string) (*Store, error) {
	return OpenWithOptions(ctx, dsn, OpenOptions{})
}

// OpenWithOptions 打开连接池并验证可达性；不可达时显式失败，不降级到其他数据库。
func OpenWithOptions(ctx context.Context, dsn string, opts OpenOptions) (*Store, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("解析数据库连接失败: %w", err)
	}
	if opts.MaxConns > 0 {
		cfg.MaxConns = opts.MaxConns
	}
	if opts.MinConns > 0 {
		cfg.MinConns = opts.MinConns
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("创建连接池失败: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("PostgreSQL 不可达: %w", err)
	}
	appRole := opts.AppRole
	if appRole == "" {
		appRole = "mygo_seo_app"
	}
	bootstrapRole := opts.BootstrapRole
	if bootstrapRole == "" {
		bootstrapRole = "mygo_seo_bootstrap"
	}
	return &Store{pool: pool, appRole: appRole, bootstrapRole: bootstrapRole}, nil
}

// Close 关闭连接池。
func (s *Store) Close() {
	if s != nil && s.pool != nil {
		s.pool.Close()
	}
}

// Ping 检查数据库可达性。
func (s *Store) Ping(ctx context.Context) error {
	return s.pool.Ping(ctx)
}

// Migrate 在独立连接上按文件名顺序执行未应用的迁移。
// 迁移角色负责建表与授权；应用运行角色不得拥有 BYPASSRLS。
func Migrate(ctx context.Context, dsn string) error {
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return fmt.Errorf("连接迁移数据库失败: %w", err)
	}
	defer conn.Close(ctx)

	if _, err := conn.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version TEXT PRIMARY KEY,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
		)`); err != nil {
		return fmt.Errorf("创建迁移记录表失败: %w", err)
	}

	entries, err := migrations.FS.ReadDir(".")
	if err != nil {
		return fmt.Errorf("读取迁移目录失败: %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		names = append(names, entry.Name())
	}
	sort.Strings(names)

	for _, name := range names {
		var applied bool
		if err := conn.QueryRow(ctx,
			`SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version = $1)`, name,
		).Scan(&applied); err != nil {
			return fmt.Errorf("检查迁移状态失败: %w", err)
		}
		if applied {
			continue
		}
		sqlBytes, err := migrations.FS.ReadFile(name)
		if err != nil {
			return fmt.Errorf("读取迁移 %s 失败: %w", name, err)
		}
		tx, err := conn.Begin(ctx)
		if err != nil {
			return fmt.Errorf("开始迁移事务失败: %w", err)
		}
		if _, err := tx.Exec(ctx, string(sqlBytes)); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("迁移 %s 失败: %w", name, err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ($1)`, name); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("记录迁移 %s 失败: %w", name, err)
		}
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("提交迁移 %s 失败: %w", name, err)
		}
	}
	return nil
}

// WithScope 在事务内设置应用角色与作用域，事务结束后设置自动清理。
func (s *Store) WithScope(ctx context.Context, scope contracts.Scope, fn func(context.Context, pgx.Tx) error) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("开始事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := s.applyScope(ctx, tx, scope); err != nil {
		return err
	}
	if err := fn(ctx, tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Bootstrap 只在未初始化状态创建首个工作区；bootstrap 角色与应用角色分离。
func (s *Store) Bootstrap(ctx context.Context, workspaceName string) (int64, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("开始初始化事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, "SET LOCAL ROLE "+pgx.Identifier{s.bootstrapRole}.Sanitize()); err != nil {
		return 0, fmt.Errorf("切换到 bootstrap 角色失败: %w", err)
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(736053190001)`); err != nil {
		return 0, fmt.Errorf("获取初始化锁失败: %w", err)
	}
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM bootstrap_state)`).Scan(&exists); err != nil {
		return 0, fmt.Errorf("检查初始化状态失败: %w", err)
	}
	if exists {
		return 0, &contracts.Error{
			Code:    contracts.CodeAlreadyBootstrapped,
			Message: "工作区已完成初始化，bootstrap 入口已关闭",
		}
	}
	var workspaceID int64
	if err := tx.QueryRow(ctx,
		`INSERT INTO workspaces(name) VALUES ($1) RETURNING id`, workspaceName,
	).Scan(&workspaceID); err != nil {
		return 0, fmt.Errorf("创建首个工作区失败: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO bootstrap_state(id, workspace_id) VALUES (1, $1)`, workspaceID,
	); err != nil {
		return 0, fmt.Errorf("记录初始化状态失败: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("提交初始化事务失败: %w", err)
	}
	return workspaceID, nil
}

// CreateSite 在 workspace 作用域创建站点。
func (s *Store) CreateSite(ctx context.Context, workspaceID int64, siteKey, domain string) (int64, error) {
	scope := contracts.Scope{Level: contracts.ScopeWorkspace, WorkspaceID: workspaceID}
	var siteID int64
	err := s.WithScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx,
			`INSERT INTO sites(workspace_id, site_key, domain) VALUES ($1, $2, $3) RETURNING id`,
			workspaceID, siteKey, domain,
		).Scan(&siteID)
	})
	if err != nil {
		return 0, err
	}
	return siteID, nil
}

// scopeError 统一构造作用域错误。
func scopeError(code, message string, scope contracts.Scope) *contracts.Error {
	return &contracts.Error{
		Code:    code,
		Message: message,
		Details: mustJSON(map[string]any{
			"level":       scope.Level,
			"workspaceId": scope.WorkspaceID,
			"siteId":      scope.SiteID,
		}),
	}
}

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		return []byte(`{}`)
	}
	return b
}

// isNotFound 判断是否为查询无行。
func isNotFound(err error) bool {
	return errors.Is(err, pgx.ErrNoRows)
}
