package ui

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"mygo-seo/internal/automation"
	"mygo-seo/internal/dashboard"
	"mygo-seo/internal/localdb"
	"mygo-seo/internal/rank"
	"mygo-seo/internal/sitefile"
)

type detailCall struct {
	site      string
	workspace int64
	days      int
	detailSearchSpec
}
type detailSearchFake struct {
	cached  func(detailCall) (sitefile.SearchSnapshot, bool, error)
	refresh func(context.Context, detailCall) (sitefile.SearchSnapshot, error)
}

func (f detailSearchFake) Cached(_ context.Context, s Site, days int, dim, fd, filter string) (sitefile.SearchSnapshot, bool, error) {
	return f.cached(detailCall{s.Key, s.WorkspaceID, days, detailSearchSpec{dim, fd, filter}})
}
func (f detailSearchFake) Refresh(ctx context.Context, s Site, days int, dim, fd, filter string) (sitefile.SearchSnapshot, error) {
	return f.refresh(ctx, detailCall{s.Key, s.WorkspaceID, days, detailSearchSpec{dim, fd, filter}})
}

type detailAutomationFixture struct {
	AutomationSource
	tasks []automation.Task
}

func (f detailAutomationFixture) List() []automation.Task { return f.tasks }
func (f detailAutomationFixture) ListForSite(siteKey string) []automation.Task {
	var out []automation.Task
	for _, task := range f.tasks {
		if task.SiteKey == siteKey {
			out = append(out, task)
		}
	}
	return out
}

type detailCacheFixture struct {
	DataCache
	load func(string, int) (dashboard.Overview, time.Time, bool, error)
}

func (f detailCacheFixture) LoadOverview(key string, days int) (dashboard.Overview, time.Time, bool, error) {
	return f.load(key, days)
}

func detailTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := localdb.Open(filepath.Join(t.TempDir(), "site.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func detailTestShell(t *testing.T, db *sql.DB, dep Deps) (*Shell, Site, Site) {
	t.Helper()
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	a := Site{ID: 1, WorkspaceID: 4, Key: "sc-domain:example.test", Label: "演示域名", Domain: "sc-domain:example.test"}
	b := Site{ID: 2, WorkspaceID: 4, Key: "https://example.test/shop/", Label: "演示子目录", Domain: "https://example.test/shop/"}
	dep.Sites = auditDemoSites{a, b}
	dep.OpenWorkspaceDB = func() (*sql.DB, error) { return db, nil }
	s := NewShell(dep)
	if err := s.LoadSites(context.Background()); err != nil {
		t.Fatal(err)
	}
	s.SetCompareSites(a.Key, b.Key)
	t.Cleanup(s.leaveSiteDetail)
	return s, a, b
}

func detailTestUI(s *Shell) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		ui.Scroll(c).FillWidth().FillHeight().Children(func() {
			ui.Column(c).FillWidth().Padding(10).Gap(6).Children(func() {
				switch s.panel {
				case PanelSiteDetail:
					s.renderSiteDetail(c)
				case PanelSites:
					renderSiteWorkspace(c, s)
				}
			})
		})
	}, 1050, 1000)
}

// 真实 MyGo 交互：打开子目录不改主站，多页之后可按原文联查、在抽屉中反查，再回到原列表。
func TestSiteDetailExactDrillAndBack(t *testing.T) {
	const phrase = "测试 051 : case"
	const url = "https://example.test/shop/P/?b=2&a=1"
	var calls []detailCall
	src := detailSearchFake{cached: func(call detailCall) (sitefile.SearchSnapshot, bool, error) {
		calls = append(calls, call)
		snap := sitefile.SearchSnapshot{FetchedAt: time.Now(), Start: "2025-01-01", End: "2025-01-28"}
		switch call.detailSearchSpec {
		case detailSearchSpec{dimension: "query"}:
			for i := 1; i <= 65; i++ {
				snap.Rows = append(snap.Rows, sitefile.SearchRow{Value: fmt.Sprintf("测试 %03d : case", i), Clicks: new(float64(0))})
			}
		case detailSearchSpec{"page", "query", phrase}:
			snap.Rows = []sitefile.SearchRow{{Value: url}}
		case detailSearchSpec{"query", "page", url}:
			snap.Rows = []sitefile.SearchRow{{Value: "反查关键词"}}
		default:
			t.Fatalf("错误的精确过滤：%+v", call)
		}
		return snap, true, nil
	}, refresh: func(context.Context, detailCall) (sitefile.SearchSnapshot, error) {
		return sitefile.SearchSnapshot{}, errors.New("新鲜快照不得刷新")
	}}
	s, a, b := detailTestShell(t, detailTestDB(t), Deps{DetailSearch: src})
	s.NavTo(PanelSites)
	tt := detailTestUI(s)
	domainLabel := "打开站点工作区 " + b.Key + " · 工作区 4"
	if _, ok := tt.AccessByRole(ui.RoleButton, domainLabel); !ok {
		t.Fatal("域名本身不是可访问的档案入口")
	}
	auditClick(t, tt, domainLabel)
	if s.panel != PanelSiteDetail || s.siteDetail.site.Key != b.Key || s.currentSite.Key != a.Key || !slices.Equal(s.compareSiteKeys, []string{a.Key, b.Key}) {
		t.Fatal("点击域名没有打开独立工作区，或改变了首页选择")
	}
	auditClick(t, tt, "返回站点组合")
	auditClick(t, tt, "查看档案 "+b.Key+" · 工作区 4")
	if s.panel != PanelSiteDetail || s.siteDetail.site.Key != b.Key || s.currentSite.Key != a.Key || !slices.Equal(s.compareSiteKeys, []string{a.Key, b.Key}) {
		t.Fatalf("档案改动了首页范围：%s %+v %v", s.panel, s.siteDetail.site, s.compareSiteKeys)
	}
	auditClick(t, tt, "档案关键词")
	auditType(t, tt, "搜索GSC 关键词", "case")
	auditClick(t, tt, "GSC 关键词下一页")
	auditClick(t, tt, "GSC 关键词下一页")
	if !tt.HasText(phrase) || !tt.HasText("第 3 / 4 页") {
		t.Fatal("没有在全量 65 条中翻到第 51 条")
	}
	auditClick(t, tt, "查看 "+phrase)
	auditClick(t, tt, "查看 "+url)
	if !tt.HasText("反查关键词") || len(calls) != 3 {
		t.Fatalf("未按关键词/URL 原文精确联查：%v", calls)
	}
	for _, call := range calls {
		if call.site != b.Key || call.workspace != b.WorkspaceID || call.days != 28 {
			t.Fatalf("联查范围错误：%+v", call)
		}
	}
	auditClick(t, tt, "返回上一级")
	auditClick(t, tt, "返回列表")
	l := &s.siteDetail.root().list
	if l.page != 2 || l.query != "case" || !tt.HasText(phrase) {
		t.Fatalf("返回丢失列表：页 %d 筛选 %q", l.page, l.query)
	}
	auditType(t, tt, "搜索GSC 关键词", "065")
	if l.page != 0 || !tt.HasText("测试 065 : case") || tt.HasText(phrase) {
		t.Fatal("搜索只筛选了当前页")
	}
}

// 有界缓存刷新不会随重绘重发；失败保留原快照，取消后即使提供方无视取消晚回也不能复用结果。
func TestSiteDetailSearchTTLAndCancellation(t *testing.T) {
	t0 := time.Now()
	var reads, calls atomic.Int32
	gate, release := auditGate(t)
	started := make(chan context.Context, 2)
	done := make(chan struct{}, 2)
	stale := sitefile.SearchSnapshot{FetchedAt: t0, Rows: []sitefile.SearchRow{{Value: "已有缓存"}}}
	f := detailSearchFake{cached: func(detailCall) (sitefile.SearchSnapshot, bool, error) { reads.Add(1); return stale, true, nil }, refresh: func(ctx context.Context, call detailCall) (sitefile.SearchSnapshot, error) {
		calls.Add(1)
		started <- ctx
		if call.days == 28 {
			<-gate
			return sitefile.SearchSnapshot{Rows: []sitefile.SearchRow{{Value: "早先的 28 天"}}}, nil
		}
		return sitefile.SearchSnapshot{}, errors.New("演示读取失败")
	}}
	s, _, b := detailTestShell(t, detailTestDB(t), Deps{DetailSearch: f})
	s.openSiteDetail(b)
	s.selectDetailTab(1)
	p := s.siteDetail.root()
	spec, _ := detailSpec(p)
	invalidate := func() { done <- struct{}{} }
	if !p.search.update(f, b, 28, spec, t0.Add(14*time.Minute), nil) || calls.Load() != 0 {
		t.Fatal("新鲜缓存不应请求上游")
	}
	p.search.update(f, b, 28, spec, t0.Add(15*time.Minute), invalidate)
	ctx := auditReceive(t, started)
	for range 8 {
		p.search.update(f, b, 28, spec, t0.Add(16*time.Minute), invalidate)
	}
	if calls.Load() != 1 || reads.Load() != 1 {
		t.Fatalf("重绘重复请求：%d/%d", reads.Load(), calls.Load())
	}
	s.setDetailDays(7)
	auditReceive(t, ctx.Done())
	p = s.siteDetail.root()
	spec, _ = detailSpec(p)
	p.search.update(f, b, 7, spec, t0.Add(17*time.Minute), invalidate)
	auditReceive(t, started)
	auditReceive(t, done)
	p.search.update(f, b, 7, spec, t0.Add(17*time.Minute), nil)
	release()
	auditReceive(t, done)
	for range 5 {
		p.search.update(f, b, 7, spec, t0.Add(18*time.Minute), nil)
	}
	if s.siteDetail.days != 7 || calls.Load() != 2 || reads.Load() != 2 || p.search.snapshot.Rows[0].Value != "已有缓存" || !strings.Contains(p.search.notice, "演示读取失败") {
		t.Fatalf("失败重试风暴或旧结果覆盖：%d/%d %+v", reads.Load(), calls.Load(), p.search)
	}
}

// 列表只读本地市场/设备组合，抽屉列出全部位置、URL、费用；分析按钮只进入当前日期的准备页。
func TestSiteDetailRankDrawerAndAIPreparation(t *testing.T) {
	db := detailTestDB(t)
	store, err := rank.OpenSQLite(db, "")
	if err != nil {
		t.Fatal(err)
	}
	svc := rank.NewService(store, nil)
	s, a, b := detailTestShell(t, db, Deps{Rankings: &LiveRankings{service: svc}})
	word, _, err := svc.AddKeyword(rank.Site{Key: b.Key}, "独立测试词", "jp", "desktop")
	if err != nil {
		t.Fatal(err)
	}
	outside, _, err := svc.AddKeyword(rank.Site{Key: a.Key}, "域名属性专属词", "jp", "desktop")
	if err != nil {
		t.Fatal(err)
	}
	var history []rank.Check
	for i := 1; i <= 54; i++ {
		history = append(history, rank.Check{KeywordID: word.ID, At: time.Unix(int64(i), 0), Position: i, Found: true, URL: fmt.Sprintf("%sresult-%02d", b.Key, i), Cost: "0.0123"})
	}
	history = append(history, rank.Check{KeywordID: outside.ID, At: time.Now(), URL: "独立外站记录"})
	if err := store.AddChecks(history); err != nil {
		t.Fatal(err)
	}
	s.openSiteDetail(b)
	s.setDetailDays(7)
	tt := detailTestUI(s)
	auditClick(t, tt, "档案排名")
	if tt.HasText("域名属性专属词") || !tt.HasText("日本 / 桌面 · 最新 54 · 上次 53") {
		t.Fatal("未正确显示独立排名或错误混站")
	}
	auditClick(t, tt, "查看 独立测试词")
	auditType(t, tt, "搜索全部位置历史", "result-01")
	if !tt.HasText("SERP 位次 1 · URL "+b.Key+"result-01") || !tt.HasText("0.0123") || tt.HasText("独立外站记录") {
		t.Fatal("旧位置、URL、费用或归属错误")
	}
	auditClick(t, tt, "用 AI 分析所选行")
	if s.panel != PanelAI || s.aiWork.view != "prepare" || s.aiWork.target != word.Phrase || s.aiWork.kind != "query" || s.aiWork.days != 7 || s.currentSite.Key != a.Key {
		t.Fatal("未按档案日期和对象进入只读 AI 准备页")
	}
}

func TestSiteDetailSafeRankHistory(t *testing.T) {
	db := detailTestDB(t)
	sqlite, err := rank.OpenSQLite(db, "")
	if err != nil {
		t.Fatal(err)
	}
	jsonStore, err := rank.Open(filepath.Join(t.TempDir(), "rank.json"))
	if err != nil {
		t.Fatal(err)
	}
	for name, store := range map[string]*rank.Store{"SQLite": sqlite, "旧本地文件": jsonStore} {
		t.Run(name, func(t *testing.T) {
			svc := rank.NewService(store, nil)
			live := &LiveRankings{service: svc}
			a, _, err := svc.AddKeyword(rank.Site{Key: "sc-domain:example.test"}, "同一短语", "us", "mobile")
			if err != nil {
				t.Fatal(err)
			}
			b, _, err := svc.AddKeyword(rank.Site{Key: "https://example.test/shop/"}, "同一短语", "us", "mobile")
			if err != nil {
				t.Fatal(err)
			}
			var checks []rank.Check
			for i := 1; i <= 63; i++ {
				checks = append(checks, rank.Check{KeywordID: a.ID, At: time.Unix(int64(i), 0), Position: i, Found: true})
			}
			checks = append(checks, rank.Check{KeywordID: b.ID, At: time.Now(), URL: "本站外检查"})
			if err := store.AddChecks(checks); err != nil {
				t.Fatal(err)
			}
			hist, err := live.History(a.SiteKey, a.ID)
			if err != nil || len(hist) != 63 || hist[0].Position != 63 || hist[62].Position != 1 {
				t.Fatalf("全部历史不完整或顺序错误：%d %v", len(hist), err)
			}
			for _, pair := range [][2]string{{a.SiteKey, b.ID}, {b.SiteKey, a.ID}, {"", a.ID}, {a.SiteKey, ""}} {
				if rows, _ := live.History(pair[0], pair[1]); len(rows) > 0 {
					t.Fatalf("跨站查询返回 %d 次检查", len(rows))
				}
			}
		})
	}
}
