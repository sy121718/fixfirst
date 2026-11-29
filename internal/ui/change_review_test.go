package ui

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"mygo-seo/internal/contracts"
	"mygo-seo/internal/localdb"
)

// changeImpactFake 返回固定的前后对比数据，供 UI 验证真实渲染路径。
type changeImpactFake struct {
	calls int
	last  json.RawMessage
}

func (f *changeImpactFake) ChangeImpact(_ context.Context, _ contracts.Scope, params json.RawMessage) (contracts.Result, error) {
	f.calls++
	f.last = params
	data := map[string]any{
		"site": "sc-domain:example.test", "date": "2026-11-20", "url": "https://example.test/shop/P/",
		"windows": []map[string]any{
			{"days": 7, "before": map[string]any{"start": "2026-11-13", "end": "2026-11-19", "days": 7, "clicks": 30, "impressions": 2000, "ctr": 1.5, "hasData": true},
				"after": map[string]any{"start": "2026-11-20", "end": "2026-11-26", "days": 7, "clicks": 42, "impressions": 2000, "ctr": 2.1, "hasData": true}, "complete": true},
			{"days": 14, "before": map[string]any{"start": "2026-11-06", "end": "2026-11-19", "days": 14, "clicks": 60, "impressions": 4000, "ctr": 1.5, "hasData": true},
				"after": map[string]any{"start": "2026-11-20", "end": "2026-11-26", "days": 7, "clicks": 42, "impressions": 2000, "ctr": 2.1, "hasData": true}, "complete": false},
		},
		"summary": "改动日期 2026-11-20；时间相关不等于因果。",
	}
	raw, _ := json.Marshal(data)
	return contracts.Result{Status: contracts.StatusComplete, Data: raw}, nil
}

func changeReviewDB(t *testing.T) *sql.DB {
	t.Helper()
	return detailTestDB(t)
}

func changeReviewUI(s *Shell) *ui.Tester {
	return detailTestUI(s)
}

// 登记改动写入 change_log，并在时间轴上以真实事件展示；空记录显示空状态而不是伪造事件。
func TestChangeReviewRegistrationAndTimeline(t *testing.T) {
	db := changeReviewDB(t)
	s, a, _ := detailTestShell(t, db, Deps{})
	s.NavTo(PanelSites)
	tt := changeReviewUI(s)
	auditClick(t, tt, "查看档案 "+a.Key+" · 工作区 4")
	auditClick(t, tt, "档案改动回看")
	if !tt.HasText("还没有登记的改动") {
		t.Fatalf("空状态缺失：%v", tt.Texts())
	}

	auditClick(t, tt, "登记改动")
	auditType(t, tt, "改动日期", "2026-11-20")
	auditType(t, tt, "页面 URL", "https://example.test/shop/P/")
	auditType(t, tt, "改了什么", "把标题改成更具体的产品描述")
	auditClick(t, tt, "保存改动")
	if !tt.HasText("已登记改动") {
		t.Fatalf("未显示登记成功：%v", tt.Texts())
	}
	if !tt.HasText("2026-11-20") || !tt.HasText("https://example.test/shop/P/") {
		t.Fatalf("时间轴没有展示新事件：%v", tt.Texts())
	}
	events, err := localdb.ListChanges(db, a.Key, "manual", 10)
	if err != nil || len(events) != 1 {
		t.Fatalf("change_log 未写入登记事件：%+v %v", events, err)
	}
	if events[0].RefID != "https://example.test/shop/P/" || events[0].Kind != "manual" {
		t.Fatalf("登记事件字段错误：%+v", events[0])
	}
	var detail struct {
		Kind string `json:"kind"`
		Note string `json:"note"`
	}
	if err := json.Unmarshal([]byte(events[0].Detail), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Kind != "title" || !strings.Contains(detail.Note, "标题") {
		t.Fatalf("登记详情错误：%+v", detail)
	}
}

// drift 六类字段变更来自真实 change_log 快照；无 drift 事件时显示基线静默说明。
func TestChangeReviewDriftSnapshots(t *testing.T) {
	db := changeReviewDB(t)
	siteKey := "sc-domain:example.test"
	now := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC).Unix()
	if err := localdb.AppendChange(db, siteKey, "drift:baseline", "https://example.test/shop/P/", now,
		`{"title":"旧标题","description":"旧摘要","canonical":"https://example.test/shop/P/","robots":"","sitemaps":[],"h1":["旧 H1"]}`); err != nil {
		t.Fatal(err)
	}
	changes := []struct{ kind, before, after string }{
		{"title", "旧标题", "新标题"}, {"meta", "旧摘要", "新摘要"},
		{"canonical", "https://example.test/shop/P/", "https://example.test/shop/p"},
		{"robots", "", "noindex"}, {"sitemap", "https://example.test/sitemap.xml", ""}, {"h1", "旧 H1", "新 H1"},
	}
	for _, change := range changes {
		detail, _ := json.Marshal(map[string]string{"kind": change.kind, "severity": "high", "before": change.before, "after": change.after})
		if err := localdb.AppendChange(db, siteKey, "drift:"+change.kind, "https://example.test/shop/P/", now+1, string(detail)); err != nil {
			t.Fatal(err)
		}
	}
	s, a, _ := detailTestShell(t, db, Deps{})
	s.NavTo(PanelSites)
	tt := changeReviewUI(s)
	auditClick(t, tt, "查看档案 "+a.Key+" · 工作区 4")
	auditClick(t, tt, "档案改动回看")
	for _, label := range []string{"标题", "摘要", "canonical", "robots", "sitemap", "H1"} {
		if !tt.HasText(label) {
			t.Fatalf("缺少 drift 字段 %s：%v", label, tt.Texts())
		}
	}
	if !tt.HasText("旧标题 → 新标题") || !tt.HasText("首轮基线") {
		t.Fatalf("缺少字段级前后对比或基线说明：%v", tt.Texts())
	}
}

// GSC 未注入时显式 dependency_missing，不展示任何数字。
func TestChangeReviewGscDependencyMissing(t *testing.T) {
	db := changeReviewDB(t)
	siteKey := "sc-domain:example.test"
	if err := localdb.AppendChange(db, siteKey, "manual", "https://example.test/shop/P/",
		time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC).Unix(), `{"kind":"title","note":"改标题"}`); err != nil {
		t.Fatal(err)
	}
	s, a, _ := detailTestShell(t, db, Deps{})
	s.NavTo(PanelSites)
	tt := changeReviewUI(s)
	auditClick(t, tt, "查看档案 "+a.Key+" · 工作区 4")
	auditClick(t, tt, "档案改动回看")
	if !tt.HasText("依赖缺失") || !tt.HasText("效果对比需要 GSC 数据") {
		t.Fatalf("缺少 dependency_missing 说明：%v", tt.Texts())
	}
}

// 登记改动后可展开 7/14/28 天对比；界面显示原始数字与日期，不替用户下结论。
func TestChangeReviewShowsImpactComparison(t *testing.T) {
	db := changeReviewDB(t)
	siteKey := "sc-domain:example.test"
	if err := localdb.AppendChange(db, siteKey, "manual", "https://example.test/shop/P/",
		time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC).Unix(), `{"kind":"title","note":"改标题"}`); err != nil {
		t.Fatal(err)
	}
	impact := &changeImpactFake{}
	s, a, _ := detailTestShell(t, db, Deps{ChangeImpact: impact})
	s.NavTo(PanelSites)
	tt := changeReviewUI(s)
	auditClick(t, tt, "查看档案 "+a.Key+" · 工作区 4")
	auditClick(t, tt, "档案改动回看")
	for _, text := range []string{"7 天后", "14 天后", "30 → 42 次点击", "1.5% → 2.1%", "时间相关不等于因果"} {
		if !tt.HasText(text) {
			t.Fatalf("缺少对比内容 %q：%v", text, tt.Texts())
		}
	}
	if impact.calls == 0 {
		t.Fatal("没有调用效果对比数据源")
	}
	var params struct {
		Site string `json:"site"`
		Date string `json:"date"`
		URL  string `json:"url"`
	}
	if err := json.Unmarshal(impact.last, &params); err != nil {
		t.Fatal(err)
	}
	if params.Site != a.Key || params.Date != "2026-11-20" || params.URL != "https://example.test/shop/P/" {
		t.Fatalf("对比请求参数错误：%+v", params)
	}
}
