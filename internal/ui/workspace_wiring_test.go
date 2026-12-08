package ui

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"mygo-seo/internal/ai"
	"mygo-seo/internal/aicfg"
	"mygo-seo/internal/contracts"
	"mygo-seo/internal/dashboard"
	"mygo-seo/internal/datacache"
	"mygo-seo/internal/localcfg"
	"mygo-seo/internal/providers"
	"mygo-seo/internal/seoteam"
	"mygo-seo/internal/sitefile"
)

func TestWorkspaceNavOrderAndSubpage(t *testing.T) {
	var list []string
	for _, item := range Panels() {
		list = append(list, item.ID)
	}
	want := []string{PanelOverview, PanelSites, PanelAI, PanelRankings, PanelReports, PanelAlerts}
	if len(list) < len(want) || !slices.Equal(list[:len(want)], want) || slices.Contains(list, PanelSiteDetail) {
		t.Fatalf("全局导航顺序不正确：%v", list)
	}
	seen := map[string]bool{}
	for _, id := range list {
		if seen[id] {
			t.Fatalf("重复导航：%s", id)
		}
		seen[id] = true
	}
	s := NewShell(Deps{})
	s.NavTo(PanelAI)
	if s.panel != PanelAI {
		t.Fatal("AI 工作台路由缺失")
	}
	s.NavTo(PanelSiteDetail)
	if s.panel != PanelSiteDetail {
		t.Fatal("单站二级路由缺失")
	}
}

// 验证所有外发证据都是已选对象的数值摘要；源 URL 和私有词只能由本机同站回查。
func TestLocalTeamEvidenceScopeAndDrillback(t *testing.T) {
	ctx := t.Context()
	db := detailTestDB(t)
	const term = "private-fixture-query"
	s, a, b := detailTestShell(t, db, Deps{DetailSearch: detailSearchFake{
		cached: func(c detailCall) (sitefile.SearchSnapshot, bool, error) {
			if c.site != "https://example.test/shop/" || c.workspace != 4 || c.days != 7 || c.dimension != "query" {
				t.Errorf("查询范围错误：%+v", c)
			}
			return sitefile.SearchSnapshot{Rows: []sitefile.SearchRow{{Value: term, Clicks: new(7.0), Position: new(2.3)}, {Value: "other", Clicks: new(9898.0)}}, Start: "2026-10-01", End: "2026-10-07", Partial: true}, true, nil
		}, refresh: func(context.Context, detailCall) (sitefile.SearchSnapshot, error) {
			return sitefile.SearchSnapshot{}, errors.New("预览不得请求 Google")
		},
	}})
	ev, err := s.teamEvidence(ctx, b, 7, "query", term)
	if err != nil || len(ev) != 1 {
		t.Fatalf("准备证据失败：%v %+v", err, ev)
	}
	e := ev[0]
	if e.Scope != aiScope(b) || !strings.HasPrefix(e.Target, "ref-") || !strings.Contains(e.Summary, "clicks=7") || !strings.Contains(e.Summary, "partial=1") {
		t.Fatalf("错误证据：%+v", e)
	}
	for _, v := range []string{term, "9898", "impressions=", "ctr=", b.Domain} {
		if strings.Contains(e.Summary, v) {
			t.Fatalf("摘要夹带原始值或缺失值：%v", e)
		}
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM site_ai_locators WHERE workspace_id=? AND site_key=? AND id=?`, a.WorkspaceID, a.Key, e.Target).Scan(&count); err != nil || count != 0 {
		t.Fatal("另一属性不应持有引用", err)
	}
	s.NavTo(PanelAI)
	s.openAIEvidence(a, e)
	if s.panel != PanelAI {
		t.Fatal("跨站引用打开了详情")
	}
	// 生产投影与模型引擎的实际验证器必须兼容，partial 不得导致无法开始分析。
	ledger, err := s.teamRecords()
	if err != nil {
		t.Fatal(err)
	}
	_, err = ledger.Start(ctx, seoteam.Request{Scope: e.Scope, Engine: seoteam.EngineSingle, Template: "opportunities", Question: "应优先检查什么？", Analyst: "fixture", Confirmed: true, Evidence: ev}, aiFixtureModel(func(_ context.Context, _, _, user string) (seoteam.Reply, error) {
		if strings.Contains(user, term) || strings.Contains(user, b.Key) || strings.Contains(user, e.Target) {
			t.Error("发送给分析员的输入含私有定位")
			return seoteam.Reply{}, errors.New("夹具拒绝")
		}
		return seoteam.Reply{Model: "local-test", Text: `{"findings":[{"kind":"fact","point":"observed","evidence_ids":["E1"]}]}`}, nil
	}))
	if err != nil {
		t.Fatalf("生产摘要不能作为团队输入：%v", err)
	}
	s.openAIEvidence(b, e)
	if s.panel != PanelSiteDetail || s.siteDetail.site.Key != b.Key || s.siteDetail.days != 7 || len(s.siteDetail.drawers) != 1 || s.siteDetail.drawers[0].key != term || s.currentSite.Key != a.Key {
		t.Fatal("报告没有返回原窗、原词、原属性，或改变了当前操作站点")
	}
	if _, err := s.teamEvidence(ctx, b, 7, "page", "https://example.test/private/x"); err == nil {
		t.Fatal("不允许用前缀以外的页面准备证据")
	}
}

// 向不同角色发送前绑定模型快照，端点被改动不能沿用旧的费用/数据授权。
func TestRunBindsTheApprovedModelEndpoint(t *testing.T) {
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	var calls [2]atomic.Int32
	server := func(i int) *httptest.Server {
		fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls[i].Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"model":"actual","message":{"content":"ok"},"eval_count":4}`))
		}))
		t.Cleanup(fake.Close)
		return fake
	}
	first, second := server(0), server(1)
	p, err := (aicfg.ProfileEditor{Name: "演示只读模型", Backend: ai.BackendOllama, Model: "fixture", BaseURL: first.URL}).Save()
	if err != nil {
		t.Fatal(err)
	}
	opts, err := localTeamProfiles()
	if err != nil {
		t.Fatal(err)
	}
	s := NewShell(Deps{TeamModel: localTeamModels{}})
	s.aiWork.draft = aiRunDraft{profiles: opts, engine: seoteam.EngineSingle}
	s.aiWork.draft.routes[0] = p.ID
	r := s.teamRunner(seoteam.Request{}, nil)
	if r == nil {
		t.Fatal("第一次确认未冻结模型")
	}
	ed, err := aicfg.EditProfile(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	ed.BaseURL = second.URL
	if _, err := ed.Save(); err != nil {
		t.Fatal(err)
	}
	if s.teamRunner(seoteam.Request{}, nil) != nil {
		t.Fatal("新端点沿用了旧确认")
	}
	if _, err := r.Chat(t.Context(), p.ID, "规则", "只读摘要"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Chat(t.Context(), "unapproved", "规则", "只读摘要"); err == nil {
		t.Fatal("未授权配置被执行")
	}
	if calls[0].Load() != 1 || calls[1].Load() != 0 {
		t.Fatal("运行中的路由未固定")
	}
}

func TestOfficialCacheCannotCarryAnotherAccountOrLegacySnapshot(t *testing.T) {
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	db := detailTestDB(t)
	store := datacache.New(db)
	local := &LocalDataCache{store: store}
	cfg, err := localcfg.Open()
	if err != nil {
		t.Fatal(err)
	}
	setGrant := func(id string) {
		t.Helper()
		if err := cfg.SaveTokens(localcfg.Tokens{RefreshToken: id, Email: "demo@example.test"}); err != nil {
			t.Fatal(err)
		}
	}
	setGrant("local-fixture-a")
	a := Site{WorkspaceID: 1, ID: 1, Key: "sc-domain:example.test", GrantID: currentOverviewGrant()}
	o := dashboard.Overview{Site: dashboard.Site{WorkspaceID: 1, Key: a.Key}, GrantID: a.GrantID, Days: 7, Range: providers.DateRange{StartDate: "2026-10-01", EndDate: "2026-10-07"}, Search: dashboard.SearchTotals{Clicks: 12, Impressions: 120, Position: 3, CTR: .1}, Status: contracts.StatusComplete}
	if err := local.SaveSites([]Site{a}); err != nil {
		t.Fatal(err)
	}
	if err := local.SaveOverview(a.Key, o.Days, o); err != nil {
		t.Fatal(err)
	}
	s := NewShell(Deps{OpenWorkspaceDB: func() (*sql.DB, error) { return db, nil }, Cache: local})
	good, err := s.teamEvidence(t.Context(), a, 7, "site", "")
	if err != nil || len(good) != 1 {
		t.Fatal("应可使用本次授权的本站汇总", err)
	}
	// 旧键即使包含同名站点也不回填给新账号。
	if err := store.PutJSON(t.Context(), "sites-v1", []Site{a}, time.Now()); err != nil {
		t.Fatal(err)
	}
	setGrant("local-fixture-b")
	if _, _, ok, err := local.LoadSites(); err != nil || ok {
		t.Fatal("站点跨账号", err)
	}
	if _, _, ok, err := local.LoadOverview(a.Key, 7); err != nil || ok {
		t.Fatal("概览跨账号", err)
	}
	if err := local.SaveSites([]Site{a}); err == nil {
		t.Fatal("旧清单迟到后写入新账号")
	}
	if err := local.SaveOverview(a.Key, 7, o); err == nil {
		t.Fatal("旧概览迟到后写入新账号")
	}
	none, err := s.teamEvidence(t.Context(), a, 7, "site", "")
	if err != nil || len(none) != 0 {
		t.Fatal("错误地准备了另一个账号的报告摘要", err)
	}
}
