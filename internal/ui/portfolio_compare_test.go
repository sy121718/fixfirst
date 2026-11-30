package ui

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/contracts"
)

type portfolioCapture struct {
	scope contracts.Scope
	err   error
}

func (p *portfolioCapture) PortfolioCompare(_ context.Context, scope contracts.Scope, _ json.RawMessage) (contracts.Result, error) {
	p.scope = scope
	return contracts.Result{}, p.err
}

// 跨站对比必须传有效的 site 作用域，空作用域会被提供方判为 scope_required。
func TestPortfolioCompareUsesSiteScope(t *testing.T) {
	p := &portfolioCapture{}
	s := NewShell(Deps{Portfolio: p})
	sites := []Site{{ID: 7, WorkspaceID: 4, Key: "https://a.example/"}}
	tt := ui.NewTester(func(c *ui.Context) {
		tm := c.Theme()
		s.renderPortfolioCompare(c, tm, sites)
	}, 800, 600)
	_ = tt
	if err := p.scope.Validate(); err != nil {
		t.Fatalf("跨站对比传出无效作用域：%+v, %v", p.scope, err)
	}
	if p.scope.Level != contracts.ScopeSite || p.scope.WorkspaceID != 4 || p.scope.SiteID != 7 {
		t.Fatalf("跨站对比作用域不是完整站点身份：%+v", p.scope)
	}
}

// scope 校验失败不能被显示成依赖缺失。
func TestPortfolioCompareScopeErrorIsNotDependencyMissing(t *testing.T) {
	scopeErr := &contracts.Error{Code: contracts.CodeScopeRequired, Message: "缺少作用域层级"}
	p := &portfolioCapture{err: scopeErr}
	s := NewShell(Deps{Portfolio: p})
	tt := ui.NewTester(func(c *ui.Context) {
		s.renderPortfolioCompare(c, c.Theme(), []Site{{ID: 7, WorkspaceID: 4, Key: "https://a.example/"}})
	}, 800, 300)
	if !tt.HasText("跨站对比范围无效") || tt.HasText("跨站对比暂不可用") {
		t.Fatalf("scope 错误被误报为依赖缺失：%v", tt.Texts())
	}
	if !errors.As(p.err, &scopeErr) || scopeErr.Code != contracts.CodeScopeRequired {
		t.Fatal("测试错误码意外变化")
	}
}
