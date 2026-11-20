package ui

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/dashboard"
	"mygo-seo/internal/localdb"
	"mygo-seo/internal/sitefile"
)

func auditHistoryFixture(t *testing.T, dep Deps) (*Shell, *ui.Tester, *sitefile.Store, *sql.DB) {
	t.Helper()
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	db, err := localdb.Open(filepath.Join(t.TempDir(), "demo.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	store, err := sitefile.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	dep.OpenWorkspaceDB = func() (*sql.DB, error) { return db, nil }
	dep.Sites = auditDemoSites{
		{WorkspaceID: 7, ID: 1, Key: "https://demo.test/shop/", Domain: "https://demo.test/shop/", Label: "演示前缀", GA4Property: "properties/123"},
		{WorkspaceID: 7, ID: 2, Key: "sc-domain:demo.test", Domain: "sc-domain:demo.test", Label: "演示域名", GA4Property: "properties/456"},
	}
	s := NewShell(dep)
	if err := s.SelectSite(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	s.NavTo(PanelReports)
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Scroll(c).FillWidth().FillHeight().Children(func() { ui.Column(c).FillWidth().Padding(12).Gap(8).Children(func() { renderReportCenter(c, s) }) })
	}, 1100, 760)
	return s, tt, store, db
}

const auditOpaqueFixture = "opaque-fixture-not-for-archive"

func assertAuditSecretsAbsent(t *testing.T, db *sql.DB) {
	t.Helper()
	var count int
	if err := db.QueryRow(`SELECT (SELECT count(*) FROM site_history_runs WHERE instr(target||note,?)>0) + (SELECT count(*) FROM site_history_pages WHERE instr(url||facts,?)>0)`, auditOpaqueFixture, auditOpaqueFixture).Scan(&count); err != nil || count != 0 {
		t.Fatalf("未授权的原始字段进入历史：%d, %v", count, err)
	}
}

func TestAuditHistoryHardBounds(t *testing.T) {
	const prefix = "https://demo.test/shop/"
	urls := make([]string, 20001)
	for i := range urls {
		urls[i] = fmt.Sprintf("%s%d", prefix, i)
	}
	site := Site{WorkspaceID: 7, Key: prefix, Domain: prefix}
	s := NewShell(Deps{Sitemap: auditDemoSitemap(func(_ context.Context, _, _ string, limit int) (SitemapDiscovery, error) {
		if limit != 20000 {
			t.Fatalf("发现上限改变：%d", limit)
		}
		return SitemapDiscovery{URLs: urls}, nil
	})})
	d, err := s.discoverSitemap(t.Context(), site, prefix+"sitemap.xml")
	if err != nil || !d.Truncated || len(d.knownURLs) != 20000 || len(d.URLs) != 20000 {
		t.Fatalf("超大发现：%d, %v, %v", len(d.knownURLs), d.Truncated, err)
	}
	r := auditReportRequest{limit: 10000}
	if err := r.prepareURLs(d); err != nil {
		t.Fatal(err)
	}
	var p struct {
		URLs     []string
		MaxPages int
	}
	if err := json.Unmarshal(r.params, &p); err != nil || len(p.URLs) != 10000 || p.MaxPages != 10000 {
		t.Fatal("体检硬上限改变", err)
	}
	if _, err := reportURLs(site, "audit-urls", map[string]json.RawMessage{"urls": mustJSON(urls[:10001])}); err == nil {
		t.Fatal("直接提交绕过了送检硬上限")
	}
}

// 在假报告仍阻塞时直接读档案，验证发现/送检先落库，网络请求不持有数据库事务。
func TestAuditHistoryFullBeforeDispatchAndLatePage51(t *testing.T) {
	ctx := t.Context()
	gate, release := auditGate(t)
	dispatched := make(chan contracts.Request, 1)
	finished := make(chan (<-chan struct{}), 1)
	const key = "https://demo.test/shop/"
	urls := make([]string, 0, 60)
	for i := 1; i <= 55; i++ {
		urls = append(urls, fmt.Sprintf("%s%03d/?q=x", key, i))
	}
	urls = append(urls, urls[50]+"#same", key+"feed/", "https://demo.test/shopping/", key+"a?access_token="+auditOpaqueFixture)
	s, tt, store, db := auditHistoryFixture(t, Deps{
		Sitemap: auditDemoSitemap(func(_ context.Context, base, _ string, limit int) (SitemapDiscovery, error) {
			if limit != 20000 || base != "https://demo.test/shop" {
				return SitemapDiscovery{}, errors.New("发现范围错误")
			}
			return SitemapDiscovery{URLs: urls, Truncated: true, Sitemaps: 1}, nil
		}),
		Reports: auditDemoReports(func(ctx context.Context, r contracts.Request) (contracts.Result, error) {
			dispatched <- r
			finished <- ctx.Done()
			select {
			case <-gate:
			case <-ctx.Done():
				return contracts.Result{}, ctx.Err()
			}
			var pages []map[string]any
			for _, u := range urls[:51] {
				pages = append(pages, map[string]any{"url": u, "httpStatus": 200})
			}
			p := pages[50]
			p["url"] = urls[50] + "#dup"
			p["finalUrl"] = "https://cdn.demo.test/final"
			p["canonical"] = map[string]string{"url": "https://demo.test/canonical"}
			p["title"] = map[string]any{"present": true, "value": "演示标题"}
			p["indexability"] = map[string]any{"noindex": true}
			p["raw"] = auditOpaqueFixture
			issues := []map[string]string{{"url": urls[50], "ruleId": "demo_noindex", "title": "演示规则", "detail": "已观测到不索引指令"}}
			return contracts.Result{Status: contracts.StatusComplete, Text: auditOpaqueFixture, Warnings: []string{auditOpaqueFixture}, Data: mustJSON(map[string]any{"pages": pages, "issues": issues, "raw": auditOpaqueFixture})}, nil
		}),
	})
	a := sitefile.Scope{WorkspaceID: 7, SiteKey: key}
	b := sitefile.Scope{WorkspaceID: 7, SiteKey: "sc-domain:demo.test"}
	auditClick(t, tt, "全站体检")
	auditType(t, tt, "最多体检页数", "51")
	auditClick(t, tt, "开始体检")
	req := auditReceive(t, dispatched)
	var args struct {
		URLs                  []string
		MaxPages, Concurrency int
	}
	if err := json.Unmarshal(req.Params, &args); err != nil || len(args.URLs) != 51 || args.MaxPages != 51 || args.Concurrency != 4 || args.URLs[50] != urls[50] {
		t.Fatalf("送检范围不符：%+v, %v", args, err)
	}
	runs, err := store.Runs(ctx, a)
	if err != nil || len(runs) != 1 || runs[0].Status != "running" || runs[0].Discovered == nil || *runs[0].Discovered != 56 || runs[0].Requested == nil || *runs[0].Requested != 51 || runs[0].Checked != nil {
		t.Fatalf("执行前发现与送检状态丢失：%+v, %v", runs, err)
	}
	if p, e := store.Pages(ctx, a, runs[0].ID); e != nil || len(p) != 56 || !p[50].Crawled || p[50].Checked || p[51].Requested || !p[55].Discovered {
		t.Fatalf("清单提前被裁切：%d, %v", len(p), e)
	}
	if err := s.SelectSite(ctx, 2); err != nil {
		t.Fatal(err)
	}
	release()
	auditReceive(t, auditReceive(t, finished))
	history, err := store.PageHistory(ctx, a, urls[50])
	if err != nil || len(history) != 1 || history[0].Status != "partial" || history[0].Checked == nil || *history[0].Checked != 51 {
		t.Fatalf("原前缀迟到运行：%+v, %v", history, err)
	}
	pages, err := store.PagesPage(ctx, a, history[0].ID, 50, 1)
	if err != nil || len(pages) != 1 {
		t.Fatal("第 51 页不可读", err)
	}
	p := pages[0]
	if p.URL != urls[50] || p.FinalURL != "https://cdn.demo.test/final" || p.Canonical != "https://demo.test/canonical" || p.Title != "演示标题" || !strings.Contains(p.Robots, "noindex") || len(p.Evidence) != 1 || p.Evidence[0].Detail != "已观测到不索引指令" || len(p.Issues) != 1 || !p.Checked {
		t.Fatalf("第 51 页证据错误：%+v", p)
	}
	if r, e := store.Runs(ctx, b); e != nil || len(r) != 0 {
		t.Fatalf("迟到结果写进域属性：%+v, %v", r, e)
	}
	assertAuditSecretsAbsent(t, db)
}

func TestAuditHistoryDiscoveryInspectionAndRegularReport(t *testing.T) {
	ctx := t.Context()
	const key = "https://demo.test/shop/"
	const target = key + "page/?q=1"
	gate, release := auditGate(t)
	entered := make(chan string, 1)
	var calls atomic.Int32
	s, tt, store, db := auditHistoryFixture(t, Deps{
		Sitemap: auditDemoSitemap(func(context.Context, string, string, int) (SitemapDiscovery, error) {
			return SitemapDiscovery{URLs: []string{target + "#top"}, Sitemaps: 1, Errors: []string{auditOpaqueFixture}}, errors.New(auditOpaqueFixture)
		}),
		Overview: auditDemoIndex(func(ctx context.Context, site dashboard.Site, url string) (dashboard.URLInspection, error) {
			entered <- url
			select {
			case <-gate:
			case <-ctx.Done():
				return dashboard.URLInspection{}, ctx.Err()
			}
			return dashboard.URLInspection{Verdict: "PASS", RobotsTxtState: "ALLOWED", CoverageState: "演示索引证据", Raw: mustJSON(auditOpaqueFixture)}, nil
		}),
		Reports: auditDemoReports(func(context.Context, contracts.Request) (contracts.Result, error) {
			if calls.Add(1) > 1 {
				return contracts.Result{}, errors.New(auditOpaqueFixture)
			}
			return contracts.Result{Status: contracts.StatusComplete, Data: mustJSON(map[string]any{"omit": auditOpaqueFixture}), Text: auditOpaqueFixture}, nil
		}),
	})
	a := sitefile.Scope{WorkspaceID: 7, SiteKey: key}
	b := sitefile.Scope{WorkspaceID: 7, SiteKey: "sc-domain:demo.test"}
	auditClick(t, tt, "全站体检")
	auditClick(t, tt, "发现页面")
	auditReceive(t, s.sitemapRead.done)
	tt.Frame()
	r, err := store.Runs(ctx, a)
	if err != nil || len(r) != 1 || r[0].Status != "failed" || r[0].Discovered == nil || *r[0].Discovered != 1 || r[0].Requested != nil {
		t.Fatalf("部分发现发生错误时未归档：%+v, %v", r, err)
	}
	auditClick(t, tt, "关闭")
	auditClick(t, tt, "查 URL")
	auditType(t, tt, "页面 URL", "https://demo.test/shopping/not-in-prefix")
	auditClick(t, tt, "Google 索引检查")
	if len(entered) > 0 || !tt.HasText("必须属于当前站点属性") {
		t.Fatal("未在调用前拦下越界 URL")
	}
	auditType(t, tt, "页面 URL", target+"#top")
	auditClick(t, tt, "Google 索引检查")
	done := s.indexRead.done
	if u := auditReceive(t, entered); u != target {
		t.Fatal("请求关联了片段或丢失 query", u)
	}
	if err := s.SelectSite(ctx, 2); err != nil {
		t.Fatal(err)
	}
	release()
	auditReceive(t, done)
	if err := s.RunReportForCurrentSite(ctx, "ai-referrals"); err != nil {
		t.Fatal(err)
	}
	if err := s.RunReportForCurrentSite(ctx, "ai-referrals"); err == nil {
		t.Fatal("应返回实际报告错误")
	}
	ps, err := store.Pages(ctx, a, "")
	if err != nil || len(ps) != 1 || !ps[0].Discovered || !ps[0].Inspected || ps[0].Crawled || !ps[0].Checked || ps[0].Verdict != "PASS" || ps[0].RobotsTxtState != "ALLOWED" {
		t.Fatalf("Google 与 Sitemap 来源丢失：%+v, %v", ps, err)
	}
	r, err = store.Runs(ctx, b)
	if err != nil || len(r) != 2 || r[0].Status != "failed" || r[1].Status != "succeeded" || r[0].ID == r[1].ID || r[1].Checked != nil {
		t.Fatalf("普通报告或未知计数错误：%+v, %v", r, err)
	}
	assertAuditSecretsAbsent(t, db)
}

// 单页规则有时以最终 URL 为 location，不能错挂到跳转目标；没有观测值不能写零。
func TestAuditHistorySingleRequestedPageAndUnknown(t *testing.T) {
	const target = "https://demo.test/shop/演示/"
	const final = "https://cdn.demo.test/landing"
	wireTarget, _ := url.Parse(target)
	var calls int
	s, _, store, _ := auditHistoryFixture(t, Deps{Reports: auditDemoReports(func(context.Context, contracts.Request) (contracts.Result, error) {
		calls++
		if calls == 2 {
			return contracts.Result{Status: contracts.StatusPartial, Data: mustJSON(map[string]any{"url": target, "page": map[string]string{"url": target}})}, nil
		}
		return contracts.Result{Status: contracts.StatusComplete, Data: mustJSON(map[string]any{
			"url": target, "page": map[string]any{"title": map[string]any{"present": false}},
			"fetchDiagnostics": map[string]any{"requestedUrl": wireTarget.String(), "finalUrl": final, "httpStatus": 200},
			"issues":           []map[string]string{{"url": final, "ruleId": "missing_title", "detail": "演示缺少标题"}},
		})}, nil
	})})
	scope := sitefile.Scope{WorkspaceID: 7, SiteKey: "https://demo.test/shop/"}
	ctx := t.Context()
	for i := 0; i < 2; i++ {
		if err := s.runReportForSiteWithParams(ctx, *s.currentSite, "audit-page", mustJSON(map[string]string{"url": target + "#view"}), s.reportToken); err != nil {
			t.Fatal(err)
		}
	}
	r, err := store.PageHistory(ctx, scope, target)
	if err != nil || len(r) != 2 || r[0].Checked != nil || r[0].Failed != nil || r[0].Status != "partial" || r[1].Checked == nil || *r[1].Checked != 1 {
		t.Fatalf("无观测的运行或单页状态错误：%+v, %v", r, err)
	}
	p, err := store.Pages(ctx, scope, "")
	if err != nil || len(p) != 1 || p[0].URL != target || p[0].FinalURL != final || !p[0].Checked || p[0].TitlePresent == nil || *p[0].TitlePresent || len(p[0].Issues) != 1 || p[0].Issues[0] != "missing_title" {
		t.Fatalf("请求页证据丢失或异常覆盖：%+v, %v", p, err)
	}
}

func TestAuditHistoryOpenFailurePreventsSending(t *testing.T) {
	var calls int
	s, _, _, db := auditHistoryFixture(t, Deps{Reports: auditDemoReports(func(context.Context, contracts.Request) (contracts.Result, error) {
		calls++
		return contracts.Result{}, nil
	})})
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	err := s.RunReportForCurrentSite(t.Context(), "ai-referrals")
	if err == nil || !strings.Contains(err.Error(), "历史") || s.reportErr == "" || calls != 0 {
		t.Fatalf("归档不可用时没有可见错误或仍发送：%v, %d", err, calls)
	}
}

func TestAuditHistoryCheckpointFailureDoesNotCountAsSent(t *testing.T) {
	var calls int
	s, _, store, db := auditHistoryFixture(t, Deps{Reports: auditDemoReports(func(context.Context, contracts.Request) (contracts.Result, error) {
		calls++
		return contracts.Result{}, nil
	})})
	if _, err := db.Exec(`CREATE TRIGGER demo_fail_before_page BEFORE INSERT ON site_history_pages BEGIN SELECT RAISE(FAIL,'demo refused'); END;`); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	err := s.runReportForSiteWithParams(ctx, *s.currentSite, "audit-page", mustJSON(map[string]string{"url": "https://demo.test/shop/p/"}), s.reportToken)
	if err == nil || calls != 0 {
		t.Fatalf("清单未能保存仍发出请求：%v, %d", err, calls)
	}
	r, err := store.Runs(ctx, sitefile.Scope{WorkspaceID: 7, SiteKey: s.currentSite.Key})
	if err != nil || len(r) != 1 || r[0].Status != "failed" || r[0].Requested != nil {
		t.Fatalf("事务失败后冒报已送检：%+v, %v", r, err)
	}
}

func TestAuditLateArchiveWarningOnlyOnOriginalSite(t *testing.T) {
	gate, release := auditGate(t)
	entered := make(chan (<-chan struct{}), 1)
	s, tt, _, db := auditHistoryFixture(t, Deps{Reports: auditDemoReports(func(ctx context.Context, _ contracts.Request) (contracts.Result, error) {
		entered <- ctx.Done()
		select {
		case <-gate:
		case <-ctx.Done():
		}
		return contracts.Result{Status: contracts.StatusComplete}, nil
	})})
	auditClick(t, tt, "运行 AI 引荐流量")
	done := auditReceive(t, entered)
	if err := s.SelectSite(t.Context(), 2); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	release()
	auditReceive(t, done)
	tt.Frame()
	if tt.HasText("有未完整归档的运行") {
		t.Fatal("后台写入错误污染了新站目录")
	}
	if err := s.SelectSite(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	awaitAuditText(t, tt, "有未完整归档的运行")
	auditClick(t, tt, "知道了，关闭归档提醒")
	if tt.HasText("有未完整归档的运行") {
		t.Fatal("确认后的提醒没有移除")
	}
}

// 请求即使已超时，SQLite 也要独立完成终态记录，不伪造成功页数。
func TestAuditHistoryCanceledReport(t *testing.T) {
	s, _, store, _ := auditHistoryFixture(t, Deps{Reports: auditDemoReports(func(context.Context, contracts.Request) (contracts.Result, error) {
		return contracts.Result{}, context.DeadlineExceeded
	})})
	ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	if err := s.RunReportForCurrentSite(ctx, "ai-referrals"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("超时错误未传回", err)
	}
	r, err := store.Runs(t.Context(), sitefile.Scope{WorkspaceID: 7, SiteKey: "https://demo.test/shop/"})
	if err != nil || len(r) != 1 || r[0].Status != "failed" || r[0].Note != "请求超时" || r[0].Checked != nil {
		t.Fatalf("超时运行未正确归档：%+v, %v", r, err)
	}
}
