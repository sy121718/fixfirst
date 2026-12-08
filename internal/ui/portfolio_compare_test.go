package ui

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/contracts"
)

type portfolioRequest struct {
	ctx   context.Context
	scope contracts.Scope
	raw   json.RawMessage
}

type portfolioCapture struct {
	calls   chan portfolioRequest
	release <-chan struct{}
	err     error
}

func (p *portfolioCapture) PortfolioCompare(ctx context.Context, scope contracts.Scope, raw json.RawMessage) (contracts.Result, error) {
	p.calls <- portfolioRequest{ctx: ctx, scope: scope, raw: raw}
	if p.release != nil {
		select {
		case <-p.release:
		case <-ctx.Done():
			return contracts.Result{}, ctx.Err()
		}
	}
	return contracts.Result{Status: contracts.StatusComplete, Data: json.RawMessage(`{"sites":[]}`)}, p.err
}

func nextPortfolioRequest(t *testing.T, p *portfolioCapture) portfolioRequest {
	t.Helper()
	select {
	case call := <-p.calls:
		return call
	case <-time.After(time.Second):
		t.Fatal("后台跨站请求未启动")
		return portfolioRequest{}
	}
}

// 跨站对比必须异步加载，且普通重绘与站点顺序变化不能重复查询。
func TestPortfolioCompareUsesSiteScope(t *testing.T) {
	release := make(chan struct{})
	p := &portfolioCapture{calls: make(chan portfolioRequest, 16), release: release}
	s := NewShell(Deps{Portfolio: p})
	t.Cleanup(s.clearPortfolio)
	a := Site{ID: 7, WorkspaceID: 4, Key: "https://a.example/"}
	b := Site{ID: 8, WorkspaceID: 4, Key: "https://b.example/"}
	sites := []Site{b, a}
	tt := ui.NewTester(func(c *ui.Context) { s.renderPortfolioCompare(c, c.Theme(), sites) }, 800, 600)
	call := nextPortfolioRequest(t, p)
	if err := call.scope.Validate(); err != nil || call.scope.WorkspaceID != 4 || call.scope.SiteID != 7 {
		t.Fatalf("跨站对比传出无效作用域：%+v, %v", call.scope, err)
	}
	if _, ok := call.ctx.Deadline(); !ok {
		t.Fatal("跨站请求没有总超时")
	}
	sites = []Site{a, b}
	for range 3 {
		tt.Frame()
	}
	if !tt.HasText("正在读取跨站对比") {
		t.Fatal("等待请求期间未显示加载状态")
	}
	close(release)
	waitChat(t, tt, func() bool { return tt.HasText("跨站涨跌对比") })
	select {
	case <-p.calls:
		t.Fatal("重绘或站点顺序变化触发了重复查询")
	default:
	}
	s.overviewDays = 7
	tt.Frame()
	if got := string(nextPortfolioRequest(t, p).raw); got != `{"days":7,"sites":["https://a.example/","https://b.example/"]}` {
		t.Fatalf("切换日期后请求未更新：%s", got)
	}
}

// scope 校验失败不能被显示成依赖缺失，也不能逐帧重试。
func TestPortfolioCompareScopeErrorIsNotDependencyMissing(t *testing.T) {
	p := &portfolioCapture{calls: make(chan portfolioRequest, 16), err: &contracts.Error{Code: contracts.CodeScopeRequired}}
	s := NewShell(Deps{Portfolio: p})
	tt := ui.NewTester(func(c *ui.Context) {
		s.renderPortfolioCompare(c, c.Theme(), []Site{{ID: 7, WorkspaceID: 4, Key: "https://a.example/"}})
	}, 800, 300)
	_ = nextPortfolioRequest(t, p)
	waitChat(t, tt, func() bool { return tt.HasText("跨站对比范围无效") })
	if tt.HasText("跨站对比暂不可用") || len(p.calls) != 0 {
		t.Fatalf("scope 错误显示错误或触发重复请求：%v", tt.Texts())
	}
}

func TestPortfolioCompareCancelsObsoleteRequest(t *testing.T) {
	p := &portfolioCapture{calls: make(chan portfolioRequest, 16), release: make(chan struct{})}
	s := NewShell(Deps{Portfolio: p})
	t.Cleanup(s.clearPortfolio)
	tt := ui.NewTester(func(c *ui.Context) {
		s.renderPortfolioCompare(c, c.Theme(), []Site{{ID: 1, WorkspaceID: 1, Key: "https://a.example/"}})
	}, 800, 300)
	old := nextPortfolioRequest(t, p)
	s.overviewDays = 90
	tt.Frame()
	_ = nextPortfolioRequest(t, p)
	select {
	case <-old.ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("切换周期没有取消旧请求")
	}
}

// portfolioFixedSource 固定返回一份结果，用于构造空结果与坏数据场景。
type portfolioFixedSource struct {
	result contracts.Result
	err    error
}

func (p portfolioFixedSource) PortfolioCompare(context.Context, contracts.Scope, json.RawMessage) (contracts.Result, error) {
	return p.result, p.err
}

// 结果只在后台解码一次；重绘（含 Draw 回调）不得再次 json.Unmarshal。
func TestPortfolioCompareDecodesResultOnce(t *testing.T) {
	// 用带标记的结果区分本用例自己的解码，避免其它用例残留的
	// 后台 goroutine 也走全局钩子时污染计数。
	const marker = `{"sites":[],"warning":"decode-once-probe"}`
	var decodes atomic.Int32
	original := portfolioDecodeView
	portfolioDecodeView = func(data json.RawMessage, view *portfolioCompareView) error {
		if string(data) == marker {
			decodes.Add(1)
		}
		return original(data, view)
	}
	t.Cleanup(func() { portfolioDecodeView = original })

	p := &portfolioFixedSource{result: contracts.Result{
		Status: contracts.StatusComplete, Data: json.RawMessage(marker),
	}}
	s := NewShell(Deps{Portfolio: p})
	t.Cleanup(s.clearPortfolio)
	tt := ui.NewTester(func(c *ui.Context) {
		s.renderPortfolioCompare(c, c.Theme(), []Site{{ID: 7, WorkspaceID: 4, Key: "https://a.example/"}})
	}, 800, 400)
	waitChat(t, tt, func() bool { return tt.HasText("跨站涨跌对比") })
	if got := decodes.Load(); got != 1 {
		t.Fatalf("结果解码次数 = %d，期望 1 次（后台解码一次）", got)
	}
	for range 10 {
		tt.Frame()
	}
	if got := decodes.Load(); got != 1 {
		t.Fatalf("跨站对比结果被解码 %d 次，期望 1 次（渲染路径必须复用缓存）", got)
	}
}

// 空结果必须显式呈现“暂未返回数据”，不能渲染成 0 行表格冒充 0 值。
func TestPortfolioCompareEmptyPayloadShowsExplicitState(t *testing.T) {
	s := NewShell(Deps{Portfolio: portfolioFixedSource{
		result: contracts.Result{Status: contracts.StatusComplete},
	}})
	tt := ui.NewTester(func(c *ui.Context) {
		s.renderPortfolioCompare(c, c.Theme(), []Site{{ID: 7, WorkspaceID: 4, Key: "https://a.example/"}})
	}, 800, 300)
	waitChat(t, tt, func() bool { return tt.HasText("跨站对比暂未返回数据") })
	for range 3 {
		tt.Frame()
	}
	if tt.HasText("跨站涨跌对比") {
		t.Fatalf("空结果被渲染成正常对比视图：%v", tt.Texts())
	}
}

// 解码失败必须呈现错误态，不能静默显示空表格。
func TestPortfolioCompareDecodeFailureShowsError(t *testing.T) {
	s := NewShell(Deps{Portfolio: portfolioFixedSource{
		result: contracts.Result{Status: contracts.StatusComplete, Data: json.RawMessage(`{"sites":`)},
	}})
	tt := ui.NewTester(func(c *ui.Context) {
		s.renderPortfolioCompare(c, c.Theme(), []Site{{ID: 7, WorkspaceID: 4, Key: "https://a.example/"}})
	}, 800, 300)
	waitChat(t, tt, func() bool { return tt.HasText("跨站对比数据解析失败") })
	if tt.HasText("跨站涨跌对比") {
		t.Fatalf("坏数据被渲染成正常对比视图：%v", tt.Texts())
	}
}
