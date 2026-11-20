package ui

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/docbase"
	"mygo-seo/internal/research"
	"mygo-seo/internal/researchdata"
)

type planningProvider struct {
	reply string
	calls int
}

func (p *planningProvider) EmbeddingReady() bool { return false }
func (p *planningProvider) ChatReady() bool      { return true }
func (p *planningProvider) RerankReady() bool    { return false }
func (p *planningProvider) Embed(context.Context, []string) ([][]float32, string, error) {
	return nil, "", nil
}
func (p *planningProvider) Chat(context.Context, string, string) (string, error) {
	p.calls++
	return p.reply, nil
}
func (p *planningProvider) Rerank(context.Context, string, []string) ([]int, error) {
	return nil, nil
}

func TestResearchHubBatchConfirmsOnceAndRuns(t *testing.T) {
	fake := &researchFake{status: ResearchStatus{Configured: true}}
	v := newResearchJourney(t, fake)
	v.SetSize(1280, 1800)
	v.openSiteResearch()
	v.clickRole(ui.RoleButton, "选择方案 关键词机会")
	if !v.s.actionOpen(researchBatchAction) {
		t.Fatalf("批次抽屉未打开：%q", v.s.action.id)
	}
	if !v.HasText("关键词建议") || !v.HasText("关键词竞品") {
		t.Fatal("方案没有带入动作")
	}
	submit := v.button("确认付费并运行 2 项")
	if !submit.Disabled {
		t.Fatal("未确认费用前可以运行批次")
	}
	v.clickRole(ui.RoleCheckBox, "我确认本次运行会产生 DataForSEO 费用")
	submit = v.button("确认付费并运行 2 项")
	if submit.Disabled {
		t.Fatal("确认费用后批次仍被禁用")
	}
	v.ClickAt(submit.Bounds.X+submit.Bounds.W/2, submit.Bounds.Y+submit.Bounds.H/2)
	v.waitFor(func() bool {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		return fake.batchCalls == 1
	})
	if fake.calls() != 0 {
		t.Fatal("批次确认后不应再走单项付费入口")
	}
	v.Frame()
	if !v.HasText("最近批次：完成") {
		t.Fatal("批次完成后没有回显状态")
	}
}

func TestResearchProjectCanBeCreatedWithoutGSC(t *testing.T) {
	fake := &researchFake{status: ResearchStatus{Configured: true}}
	v := newResearchJourney(t, fake)
	v.s.NavTo(PanelReports)
	v.s.research.tab = 2
	v.Frame()
	v.clickRole(ui.RoleButton, "新建本地研究项目")
	field, ok := v.AccessByRole(ui.RoleTextField, "研究项目域名")
	if !ok {
		t.Fatal("找不到研究项目域名输入")
	}
	v.ClickAt(field.Bounds.X+field.Bounds.W/2, field.Bounds.Y+field.Bounds.H/2)
	v.Type("competitor.example")
	v.Frame()
	v.clickRole(ui.RoleButton, "创建并进入")
	v.Frame()
	if v.s.research.projectActive.Domain != "competitor.example" {
		t.Fatalf("研究项目未进入：%+v", v.s.research.projectActive)
	}
	if !v.HasText("研究动作台") || !v.HasText("未接入 GSC/GA4") {
		t.Fatal("研究项目页没有动作台或来源说明")
	}
}

func TestResearchAIPlanBecomesBatchOnlyAfterConsent(t *testing.T) {
	provider := &planningProvider{reply: `{"actions":["keyword_ideas","keyword_competitors"],"keywords":["crm"],"country":"us","device":"desktop","rationale":"先扩展关键词再按 SERP 找竞品"}`}
	old := loadResearchPlanner
	loadResearchPlanner = func() (docbase.AIProvider, error) { return provider, nil }
	t.Cleanup(func() { loadResearchPlanner = old })

	fake := &researchFake{status: ResearchStatus{Configured: true}}
	v := newResearchJourney(t, fake)
	v.SetSize(1280, 1800)
	v.openSiteResearch()
	v.clickRole(ui.RoleButton, "让 AI 生成研究方案")
	field, ok := v.AccessByRole(ui.RoleTextField, "研究目标")
	if !ok {
		t.Fatal("找不到 AI 研究目标输入")
	}
	v.ClickAt(field.Bounds.X+field.Bounds.W/2, field.Bounds.Y+field.Bounds.H/2)
	v.Type("找 CRM 关键词和竞品")
	v.Frame()
	v.clickRole(ui.RoleButton, "生成研究方案")
	v.waitFor(func() bool { return v.s.actionOpen(researchBatchAction) })
	if provider.calls != 1 {
		t.Fatalf("AI 方案调用次数 = %d，期望 1", provider.calls)
	}
	if !v.HasText("AI 方案") || !v.HasText("先扩展关键词再按 SERP 找竞品") {
		t.Fatal("AI 方案理由没有进入确认抽屉")
	}
	if fake.batchCalls != 0 || fake.calls() != 0 {
		t.Fatal("AI 只生成方案时不应调用 DataForSEO")
	}
	submit := v.button("确认付费并运行 2 项")
	if !submit.Disabled {
		t.Fatal("AI 方案未经费用确认即可运行")
	}
}

func TestResearchCompetitorViewOffersFollowupBatch(t *testing.T) {
	now := time.Now().UTC()
	run := researchdata.Run{
		WorkspaceID: 1, SiteKey: "sc-domain:a.example", ID: "run-comp",
		Action: research.ActionSerp, View: "keyword_competitors", Target: "a.example", TargetDomain: "a.example",
		Status: researchdata.StatusSucceeded, RowsCount: 3, CostActual: "0.02", CostCurrency: "USD", StartedAt: now,
	}
	rows := researchdata.NormalizeRows(research.ActionSerp, []map[string]any{
		{"keyword": "crm", "position": 2, "url": "https://one.test/1", "domain": "one.test"},
		{"keyword": "crm", "position": 4, "url": "https://two.test/1", "domain": "two.test"},
		{"keyword": "crm", "position": 6, "url": "https://a.example/1", "domain": "a.example"},
	})
	fake := &researchFake{
		status: ResearchStatus{Configured: true}, recent: []researchdata.Run{run},
		runs: map[string][]researchdata.Run{"": {run}}, rows: map[string][]researchdata.Row{run.ID: rows},
	}
	v := newResearchJourney(t, fake)
	v.SetSize(1280, 1800)
	v.openAnalysisHistory()
	v.clickRole(ui.RoleButton, "查看研究运行 run-comp")
	if !v.HasText("竞品站点") || !v.HasText("one.test") || !v.HasText("two.test") {
		t.Fatal("竞品汇总表没有显示")
	}
	v.clickRole(ui.RoleButton, "分析前 3 个竞品关键词")
	if !v.s.actionOpen(researchBatchAction) {
		t.Fatal("竞品跟进没有打开批次确认")
	}
	if len(v.s.research.batchExtra) != 2 {
		t.Fatalf("竞品跟进动作数 = %d", len(v.s.research.batchExtra))
	}
}
