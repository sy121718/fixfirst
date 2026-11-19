package store

import (
	"context"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5"

	"mygo-seo/internal/contracts"
)

type scopeContextKey struct{}

// WithScopeContext 将作用域绑定到 context，供不显式接收 Scope 的 Store 方法使用。
func WithScopeContext(ctx context.Context, scope contracts.Scope) context.Context {
	return context.WithValue(ctx, scopeContextKey{}, scope)
}

// ScopeFromContext 读取绑定作用域。
func ScopeFromContext(ctx context.Context) (contracts.Scope, bool) {
	scope, ok := ctx.Value(scopeContextKey{}).(contracts.Scope)
	return scope, ok
}

// applyScope 在事务内切换到应用角色并设置事务局部作用域。
func (s *Store) applyScope(ctx context.Context, tx pgx.Tx, scope contracts.Scope) error {
	if _, err := tx.Exec(ctx, "SET LOCAL ROLE "+pgx.Identifier{s.appRole}.Sanitize()); err != nil {
		return fmt.Errorf("切换到应用角色失败: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`SELECT set_config('app.workspace_id', $1, true), set_config('app.site_id', $2, true)`,
		strconv.FormatInt(scope.WorkspaceID, 10),
		strconv.FormatInt(scope.SiteID, 10),
	); err != nil {
		return fmt.Errorf("设置事务作用域失败: %w", err)
	}
	return nil
}

func requireSiteScope(scope contracts.Scope) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if scope.Level != contracts.ScopeSite {
		return scopeError(contracts.CodeScopeMismatch, "该操作需要 site 作用域", scope)
	}
	return nil
}

func scopeFromContextOrError(ctx context.Context) (contracts.Scope, error) {
	scope, ok := ScopeFromContext(ctx)
	if !ok {
		return contracts.Scope{}, &contracts.Error{
			Code:    contracts.CodeScopeRequired,
			Message: "缺少作用域上下文",
		}
	}
	return scope, nil
}
