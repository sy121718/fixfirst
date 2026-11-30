package ui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"mygo-seo/internal/automation"
	"mygo-seo/internal/dashboard"
	"mygo-seo/internal/sitefile"
)

// countingAutomation 记录档案首屏真正按站点读取的次数。
type countingAutomation struct {
	AutomationSource
	reads atomic.Int32
}

func (c *countingAutomation) ListForSite(siteKey string) []automation.Task {
	c.reads.Add(1)
	return nil
}

func TestSiteDetailHistoricalPageUnionAndAuditDrill(t *testing.T) {
	ctx := context.Background()
	db := detailTestDB(t)
	const base = "https://example.test/shop/"
	const issueURL = base + "051/"
	const gscOnly = base + "gsc?q=1"
	tasks := detailAutomationFixture{tasks: []automation.Task{{ID: "a", SiteKey: base, Title: "本站流程"}, {ID: "b", SiteKey: "sc-domain:example.test", Title: "域名属性流程"}, {ID: "global", Title: "全局流程"}}}
	snap := sitefile.SearchSnapshot{FetchedAt: time.Now(), Rows: []sitefile.SearchRow{{Value: gscOnly}, {Value: issueURL, Clicks: new(float64(0))}, {Value: "https://example.test/elsewhere/leak"}}}
	fake := detailSearchFake{cached: func(call detailCall) (sitefile.SearchSnapshot, bool, error) {
		if call.dimension == "page" {
			return snap, true, nil
		}
		return sitefile.SearchSnapshot{FetchedAt: time.Now()}, true, nil
	}}
	s, a, b := detailTestShell(t, db, Deps{Automation: tasks, DetailSearch: fake})
	store, err := sitefile.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	scope := sitefile.Scope{WorkspaceID: b.WorkspaceID, SiteKey: b.Key}
	record := func(scope sitefile.Scope, kind, target string, pages []sitefile.Page) sitefile.Run {
		t.Helper()
		r, err := store.Begin(ctx, scope, kind, target)
		if err != nil {
			t.Fatal(err)
		}
		r.Status = "succeeded"
		if err := store.Record(ctx, scope, r, pages); err != nil {
			t.Fatal(err)
		}
		return r
	}
	var batch []sitefile.Page
	for i := 1; i <= 55; i++ {
		batch = append(batch, sitefile.Page{URL: fmt.Sprintf("%s%03d/", base, i), Discovered: true, Requested: i <= 51})
	}
	batch[50].Crawled = true
	batch[50].Checked = true
	batch[50].HTTPStatus = 404
	batch[50].Issues = []string{"missing_title"}
	batch[50].Evidence = []sitefile.Issue{{RuleID: "missing_title", Detail: "第 51 页缺少标题", Severity: "high"}}
	run := record(scope, "audit-urls", base+"sitemap.xml", batch)
	record(scope, "audit-page", base+"historical", []sitefile.Page{{URL: base + "historical", Crawled: true, Checked: true, HTTPStatus: 200}})
	record(scope, "sitemap", base+"archive.xml", []sitefile.Page{{URL: base + "sitemap-only", Discovered: true}})
	for _, other := range []sitefile.Scope{{WorkspaceID: b.WorkspaceID, SiteKey: a.Key}, {WorkspaceID: b.WorkspaceID + 1, SiteKey: b.Key}} {
		record(other, "audit-page", base+"private", []sitefile.Page{{URL: base + "private", Checked: true, Crawled: true}})
	}
	s.openSiteDetail(b)
	tt := detailTestUI(s)
	auditClick(t, tt, "档案页面")
	p := s.siteDetail.root()
	if len(p.list.rows) != 58 {
		t.Fatalf("页面并集没有合并旧体检、Sitemap 和 GSC：%d", len(p.list.rows))
	}
	auditType(t, tt, "搜索已知页面", "historical")
	if !tt.HasText(base+"historical") || !tt.HasText("GSC 指标未采集") {
		t.Fatal("无 GSC 行的旧体检页被丢弃或补零")
	}
	auditType(t, tt, "搜索已知页面", "051/")
	if !tt.HasText("Sitemap / 页面体检 · GSC · 点击 0") {
		t.Fatal("未合并同一 URL 的来源或丢了真实零")
	}
	auditClick(t, tt, "查看 "+issueURL)
	if len(s.siteDetail.drawers[0].history.rows) != 1 || s.siteDetail.drawers[0].history.rows[0].key != run.ID {
		t.Fatal("逐 URL 运行混入其他工作区或未关联到本站批次")
	}
	auditClick(t, tt, "返回列表")
	auditClick(t, tt, "档案体检")
	auditClick(t, tt, "查看 全站体检 · "+base+"sitemap.xml")
	auditType(t, tt, "搜索本次运行页面", "missing_title")
	if !tt.HasText(issueURL) || !tt.HasText("1 条 · 第 1 / 1 页") {
		t.Fatal("无法在完整批次中搜索第 51 页问题")
	}
	auditClick(t, tt, "查看 "+issueURL)
	if !tt.HasText("第 51 页缺少标题") || !tt.HasText("404") {
		t.Fatal("下钻丢失当次体检原始 HTTP 或问题证据")
	}
	auditClick(t, tt, "返回上一级")
	if s.siteDetail.drawers[0].list.query != "missing_title" {
		t.Fatal("从问题返回后丢失批次内筛选")
	}
	auditClick(t, tt, "返回列表")
	auditClick(t, tt, "档案操作记录")
	if !tt.HasText("本站流程") || !tt.HasText("Sitemap 发现") || tt.HasText("全局流程") || tt.HasText("域名属性流程") || tt.HasText(base+"private") {
		t.Fatal("操作记录混入其他范围或遗漏本站来源")
	}
}

func TestSiteDetailPermissionAndOverviewCache(t *testing.T) {
	var keys []string
	cache := detailCacheFixture{load: func(key string, days int) (dashboard.Overview, time.Time, bool, error) {
		keys = append(keys, key)
		return dashboard.Overview{Site: dashboard.Site{Key: "sc-domain:example.test"}, Days: days, Search: dashboard.SearchTotals{Clicks: 99999}}, time.Now(), true, nil
	}}
	s, a, b := detailTestShell(t, detailTestDB(t), Deps{Cache: cache})
	s.openSiteDetail(b)
	tt := detailTestUI(s)
	if !slices.Equal(keys, []string{b.Key}) || !tt.HasText("尚无本站概览缓存") || tt.HasText("99,999") {
		t.Fatal("总览借用了首页或其他属性的概览")
	}
	oldID := b.ID
	b.ID = 77
	if err := s.applySites(context.Background(), []Site{b, a}, StatusReady, nil); err != nil {
		t.Fatal(err)
	}
	s.syncSiteDetail()
	if s.siteDetail.site.ID != 77 || s.siteDetail.site.ID == oldID {
		t.Fatal("属性重排后按旧序号绑定")
	}
	s.openDetailRow(detailRow{kind: "query", key: "站点秘密", title: "站点秘密"})
	s.siteDetail.root().list.query = "旧档案筛选"
	other := b
	other.WorkspaceID++
	other.ID = oldID
	if err := s.applySites(context.Background(), []Site{other, a}, StatusReady, nil); err != nil {
		t.Fatal(err)
	}
	s.syncSiteDetail()
	if s.siteDetail.site.Key != "" || s.panel == PanelSiteDetail || len(s.siteDetail.drawers) != 0 || s.action.id == detailDrawerAction {
		t.Fatal("相同域名或列表 ID 继承了已失去权限的页面")
	}
	s.showSiteEvidence(b, "query", "站点秘密")
	if s.siteDetail.site.Key != "" {
		t.Fatal("AI 回看重新打开已失去权限的对象")
	}
	s.openSiteDetail(other)
	if s.siteDetail.root().list.query != "" {
		t.Fatal("新工作区保留了旧筛选")
	}
}

// 站点列表刷新但身份不变时档案缓存保留；显式重读才再次按站点读取。
func TestSiteDetailLocalCacheSurvivesSiteRefresh(t *testing.T) {
	auto := &countingAutomation{}
	s, _, b := detailTestShell(t, detailTestDB(t), Deps{Automation: auto})
	s.openSiteDetail(b)
	tt := detailTestUI(s)
	if !tt.HasText("本站档案记录") || auto.reads.Load() != 1 {
		t.Fatalf("首次进入未按站点读取一次：%d", auto.reads.Load())
	}
	// 同一身份的站点列表刷新不应清空已读档案。
	if err := s.applySites(t.Context(), []Site{b}, StatusReady, nil); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if auto.reads.Load() != 1 || s.siteDetail.local == nil {
		t.Fatalf("身份未变却重读了档案：%d", auto.reads.Load())
	}
	// 用户显式重读则重新读取。
	auditClick(t, tt, "重读本地记录")
	if auto.reads.Load() != 2 {
		t.Fatalf("显式重读未生效：%d", auto.reads.Load())
	}
}

// 排序须以数值而不是格式化文本比较。未知永远在末尾，而已观测零可以排序、显示。
func TestSiteDetailListNumericOrder(t *testing.T) {
	l := detailList{}
	l.setRows([]detailRow{{title: "缺失"}, {title: "零", metrics: sitefile.SearchRow{Clicks: new(0.0)}}, {title: "十", metrics: sitefile.SearchRow{Clicks: new(10.0)}}, {title: "二", metrics: sitefile.SearchRow{Clicks: new(2.0)}}})
	l.setOrder("点击")
	for i, want := range [][]string{{"十", "二", "零", "缺失"}, {"零", "二", "十", "缺失"}} {
		rows, _ := l.window()
		for j, row := range rows {
			if row.title != want[j] {
				t.Fatalf("排序 %d:%d %v", i, j, rows)
			}
		}
		l.desc, l.valid = !l.desc, false
	}
	if summary := detailSearchSummary(sitefile.SearchRow{Clicks: new(0.0)}); !strings.Contains(summary, "点击 0 · 展示 未采集") {
		t.Fatal(summary)
	}
}
