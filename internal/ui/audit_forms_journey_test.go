package ui

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/dashboard"
)

// 所有体检旅程仅注入本地夹具。不会生成实际抓取、Google 或费用请求。
type auditDemoSites []Site

func (d auditDemoSites) ListSites(context.Context) ([]Site, LoadStatus, error) {
	return d, StatusReady, nil
}

type auditDemoReports func(context.Context, contracts.Request) (contracts.Result, error)

func (run auditDemoReports) RunReport(ctx context.Context, req contracts.Request) (contracts.Result, error) {
	return run(ctx, req)
}

type auditDemoSitemap func(context.Context, string, string, int) (SitemapDiscovery, error)

func (run auditDemoSitemap) Discover(ctx context.Context, origin, target string, limit int) (SitemapDiscovery, error) {
	return run(ctx, origin, target, limit)
}

type auditDemoIndex func(context.Context, dashboard.Site, string) (dashboard.URLInspection, error)

func (run auditDemoIndex) Load(context.Context, dashboard.Site, int) (dashboard.Overview, error) {
	return dashboard.Overview{}, errors.New("体检旅程不应加载概览")
}

func (run auditDemoIndex) InspectURL(ctx context.Context, site dashboard.Site, target string) (dashboard.URLInspection, error) {
	return run(ctx, site, target)
}

func auditJourney(t *testing.T, dep Deps, width int) (*Shell, *ui.Tester) {
	t.Helper()
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	dep.Sites = auditDemoSites{
		{WorkspaceID: 4, ID: 1, Key: "demo-a", Domain: "sc-domain:a.example", Label: "演示 A", GA4Property: "properties/123"},
		{WorkspaceID: 4, ID: 2, Key: "demo-b", Domain: "sc-domain:b.example", Label: "演示 B", GA4Property: "properties/456"},
	}
	s := NewShell(dep)
	if err := s.SelectSite(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	s.NavTo(PanelReports)
	return s, ui.NewTester(func(c *ui.Context) {
		ui.Scroll(c).FillWidth().FillHeight().Children(func() {
			ui.Column(c).FillWidth().Padding(12).Gap(8).Children(func() { renderReportCenter(c, s) })
		})
	}, width, 760)
}

func auditClick(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	if err := tt.Click(name); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
}

func auditType(t *testing.T, tt *ui.Tester, label, value string) {
	t.Helper()
	field, ok := tt.AccessByRole(ui.RoleTextField, label)
	if !ok {
		t.Fatalf("未找到字段 %q", label)
	}
	r := field.Bounds
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(value)
	tt.Frame()
}

func awaitAuditText(t *testing.T, tt *ui.Tester, text string) {
	t.Helper()
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
		tt.Frame()
		if tt.HasText(text) {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("界面未显示 %q", text)
}

// 缺少报告通道时目录仍可浏览，各提交入口说明自己的依赖，不冒用另一条通道。
func TestAuditMissingDependencies(t *testing.T) {
	_, tt := auditJourney(t, Deps{}, 720)
	if !tt.HasText("报告目录") || !tt.HasText("报告执行通道未接入") {
		t.Fatal("未提供可浏览目录或缺少依赖说明")
	}
	for _, step := range []struct {
		open, reason string
		buttons      []string
	}{
		{"全站体检", "Sitemap 数据源未接入", []string{"发现页面", "开始体检"}},
		{"查 URL", "Google URL Inspection 未接入", []string{"页面抓取体检", "Google 索引检查"}},
	} {
		auditClick(t, tt, step.open)
		if !tt.HasText(step.reason) {
			t.Fatalf("缺少依赖提示 %q", step.reason)
		}
		for _, button := range step.buttons {
			if b, ok := tt.AccessByRole(ui.RoleButton, button); !ok || !b.Disabled {
				t.Fatalf("%q 未禁用", button)
			}
		}
		auditClick(t, tt, "取消")
	}
}

// 普通目录报告也沿用原执行通道，失败时按当时的站点/参数重试。
func TestAuditCatalogReportRetry(t *testing.T) {
	calls := make(chan contracts.Request, 3)
	var attempts atomic.Int32
	_, tt := auditJourney(t, Deps{Reports: auditDemoReports(func(_ context.Context, req contracts.Request) (contracts.Result, error) {
		calls <- req
		if attempts.Add(1) == 1 {
			return contracts.Result{Status: contracts.StatusFailed}, nil
		}
		return contracts.Result{Status: contracts.StatusComplete, Data: json.RawMessage(`{"proof":"演示目录证据"}`)}, nil
	})}, 1000)
	auditClick(t, tt, "运行 AI 引荐流量")
	awaitAuditText(t, tt, "执行失败")
	auditClick(t, tt, "重试")
	awaitAuditText(t, tt, "演示目录证据")
	first, retry := auditReceive(t, calls), auditReceive(t, calls)
	if first.Operation != "report.ai-referrals" || first.Scope.SiteID != 1 || first.Operation != retry.Operation || first.Scope.SiteID != retry.Scope.SiteID || string(first.Params) != string(retry.Params) {
		t.Fatalf("普通报告重试与原提交不符：%+v / %+v", first, retry)
	}
}

// 从目录到右抽屉，先发现，再按上限执行。失败后重试必须使用同一份送检清单。
func TestAuditDirectoryDiscoveryAndExactRetry(t *testing.T) {
	const sitemapURL = "https://a.example/prepared.xml"
	var discoveries atomic.Int32
	calls := make(chan contracts.Request, 3)
	var attempts atomic.Int32
	dep := Deps{
		Sitemap: auditDemoSitemap(func(_ context.Context, origin, target string, limit int) (SitemapDiscovery, error) {
			discoveries.Add(1)
			if origin != "https://a.example" || target != sitemapURL || limit != 20000 {
				return SitemapDiscovery{}, errors.New("发现参数或范围错误")
			}
			return SitemapDiscovery{URLs: []string{"https://a.example/first", "https://a.example/second", "https://a.example/feed/"},
				Truncated: true, Errors: []string{"演示子图读取失败"}}, nil
		}),
		Reports: auditDemoReports(func(_ context.Context, r contracts.Request) (contracts.Result, error) {
			calls <- r
			if attempts.Add(1) == 1 {
				return contracts.Result{}, errors.New("演示抓取失败")
			}
			return contracts.Result{Status: contracts.StatusComplete, Data: json.RawMessage(`{"proof":"本次清单演示证据"}`)}, nil
		}),
	}
	_, tt := auditJourney(t, dep, 1160)
	if !tt.HasText("报告目录") || !tt.HasText("运行") {
		t.Fatal("默认没有可浏览的报告目录")
	}
	if _, visible := tt.AccessByRole(ui.RoleTextField, ""); visible {
		t.Fatal("默认目录不应挂载体检输入框")
	}
	auditClick(t, tt, "全站体检")
	dialog, ok := tt.AccessByRole(ui.RoleDialog, "全站体检 · 演示 A")
	if !ok || dialog.Bounds.X <= 0 || dialog.Bounds.X+dialog.Bounds.W != 1160 {
		t.Fatalf("体检没有贴右打开：%+v", dialog)
	}
	auditType(t, tt, "Sitemap URL", sitemapURL)
	auditType(t, tt, "最多体检页数", "0")
	auditClick(t, tt, "开始体检")
	if !tt.HasText("1 至 10000") || discoveries.Load() != 0 || len(calls) != 0 {
		t.Fatal("非法页数未在发起请求前拦下")
	}
	auditType(t, tt, "最多体检页数", "1")
	auditClick(t, tt, "发现页面")
	awaitAuditText(t, tt, "演示子图读取失败")
	if !tt.HasText("从已发现的 2 页中送检 1 页") || !tt.HasText("清单不完整") || len(calls) != 0 {
		t.Fatal("发现没有明确披露抽样范围，或意外开始抓取")
	}
	auditClick(t, tt, "开始体检")
	awaitAuditText(t, tt, "重试")
	auditClick(t, tt, "重试")
	awaitAuditText(t, tt, "本次清单演示证据")
	if !tt.HasText("另有 1 页因体检上限未送检") || !tt.HasText("部分范围") || tt.HasText("完整数据") {
		t.Fatal("受限范围被显示为全站完整")
	}
	if discoveries.Load() != 1 || attempts.Load() != 2 {
		t.Fatalf("发现 %d 次，执行 %d 次", discoveries.Load(), attempts.Load())
	}
	first, retry := <-calls, <-calls
	if first.Operation != "report.audit-urls" || first.Scope.SiteID != 1 || first.Scope.WorkspaceID != 4 ||
		first.Operation != retry.Operation || first.Scope.SiteID != retry.Scope.SiteID || string(first.Params) != string(retry.Params) {
		t.Fatalf("重试未复用原始请求：%+v / %+v", first, retry)
	}
	var p struct {
		Site                        string
		URLs                        []string
		MaxPages, Concurrency       int
		IncludePages, IncludeIssues bool
	}
	if err := json.Unmarshal(retry.Params, &p); err != nil || p.Site != "sc-domain:a.example" || len(p.URLs) != 1 || p.URLs[0] != "https://a.example/first" || p.MaxPages != 1 || p.Concurrency != 4 || !p.IncludePages || !p.IncludeIssues {
		t.Fatalf("实际体检参数不符：%s", retry.Params)
	}
	auditClick(t, tt, "返回报告列表")
	if !tt.HasText("报告目录") || tt.HasText("本次清单演示证据") {
		t.Fatal("未返回目录")
	}
}

// 短弹窗不混用页面抓取和 Google 调用，保留失败输入，取消/放弃不提交。
func TestAuditURLChecksAndCancel(t *testing.T) {
	const target = "https://a.example/detail"
	var indexCalls atomic.Int32
	var reports atomic.Int32
	dep := Deps{
		Reports: auditDemoReports(func(_ context.Context, r contracts.Request) (contracts.Result, error) {
			if r.Operation != "report.audit-page" || r.Scope.SiteID != 1 || !strings.Contains(string(r.Params), target) {
				return contracts.Result{}, errors.New("单页体检使用了错误的站点或 URL")
			}
			if reports.Add(1) == 1 {
				return contracts.Result{}, errors.New("演示单页失败")
			}
			return contracts.Result{Status: contracts.StatusPartial, Data: json.RawMessage(`{"status":"complete","evidence":"演示单页证据"}`)}, nil
		}),
		Overview: auditDemoIndex(func(_ context.Context, s dashboard.Site, url string) (dashboard.URLInspection, error) {
			if s.Key != "demo-a" || url != target {
				return dashboard.URLInspection{}, errors.New("只读查询目标错误")
			}
			if indexCalls.Add(1) == 1 {
				return dashboard.URLInspection{}, errors.New("演示配额错误")
			}
			return dashboard.URLInspection{CoverageState: "演示索引证据", Verdict: "PASS"}, nil
		}),
	}
	_, tt := auditJourney(t, dep, 480)
	auditClick(t, tt, "查 URL")
	dialog, ok := tt.AccessByRole(ui.RoleDialog, "查 URL · 演示 A")
	if !ok || dialog.Bounds.W >= 480 || !tt.HasText("URL Inspection 配额") {
		t.Fatal("不是独立的短弹窗或漏了只读配额说明")
	}
	auditType(t, tt, "页面 URL", "not-a-url")
	auditClick(t, tt, "页面抓取体检")
	if !tt.HasText("不含凭据的 http(s) URL") {
		t.Fatal("未显示 URL 校验错误")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	auditClick(t, tt, "放弃修改")
	if !tt.Focused("查 URL") {
		t.Fatal("关闭弹窗后焦点未返回查 URL 入口")
	}
	if indexCalls.Load() != 0 || reports.Load() != 0 {
		t.Fatal("取消或校验失败仍然发起了调用")
	}
	auditClick(t, tt, "查 URL")
	field, _ := tt.AccessByRole(ui.RoleTextField, "页面 URL")
	if field.Value == "not-a-url" {
		t.Fatal("新会话继承了已放弃的输入")
	}
	auditType(t, tt, "页面 URL", target)
	auditClick(t, tt, "Google 索引检查")
	awaitAuditText(t, tt, "演示配额错误")
	auditClick(t, tt, "重试索引检查")
	awaitAuditText(t, tt, "演示索引证据")
	if indexCalls.Load() != 2 || reports.Load() != 0 {
		t.Fatal("只读查询误用了报告执行通道")
	}
	auditClick(t, tt, "页面抓取体检")
	awaitAuditText(t, tt, "重试")
	auditClick(t, tt, "重试")
	awaitAuditText(t, tt, "演示单页证据")
	if indexCalls.Load() != 2 || reports.Load() != 2 || !tt.HasText("部分数据") || tt.HasText("演示索引证据") {
		t.Fatal("单页抓取重试丢失参数、混入索引证据或误报完整")
	}
}
