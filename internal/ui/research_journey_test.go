package ui

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/docbase"
	"mygo-seo/internal/rank"
	"mygo-seo/internal/research"
	"mygo-seo/internal/researchdata"
)

type researchFake struct {
	mu            sync.Mutex
	status        ResearchStatus
	prepareErr    error
	recent        []researchdata.Run
	runs          map[string][]researchdata.Run
	rows          map[string][]researchdata.Row
	tasks         map[string][]researchdata.Task
	diff          researchdata.Diff
	runResult     researchdata.Run
	runErr        error
	runCalls      int
	prepareCalls  int
	continueCalls int
	continued     researchdata.Run
	continuedRows []researchdata.Row
	batches       []researchdata.Batch
	batchResult   researchdata.Batch
	batchRuns     []researchdata.Run
	batchCalls    int
	projects      []researchdata.Project
	archives      []docbase.Document
}

func (f *researchFake) Status() ResearchStatus { return f.status }

func (f *researchFake) Prepare(Site, ResearchDraft) (researchdata.Preview, error) {
	f.mu.Lock()
	f.prepareCalls++
	f.mu.Unlock()
	if f.prepareErr != nil {
		return researchdata.Preview{}, f.prepareErr
	}
	return researchdata.Preview{
		Action: research.ActionSerp, Target: "example.com", Country: "us", Language: "en",
		Device: research.DeviceDesktop, Depth: 20, Limit: 100, Estimate: "0.02",
	}, nil
}

func (f *researchFake) Run(_ context.Context, site Site, draft ResearchDraft) (researchdata.Run, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runCalls++
	run := f.runResult
	if run.ID == "" {
		run = researchdata.Run{
			WorkspaceID: site.WorkspaceID, SiteKey: site.Key, ID: "run-new",
			Action: draft.Action, Target: "example.com", Country: "us", Device: research.DeviceDesktop,
			Status: researchdata.StatusSucceeded, RowsCount: 1, CostActual: "0.02",
			CostCurrency: "USD", CostSource: "endpoint", KBStatus: researchdata.KBStatusIndexed,
			StartedAt: time.Now().UTC(),
		}
	}
	return run, f.runErr
}

func (f *researchFake) Continue(_ context.Context, _ Site, runID string) (researchdata.Run, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.continueCalls++
	if f.continued.ID != "" {
		for i := range f.recent {
			if f.recent[i].ID == runID {
				f.recent[i] = f.continued
			}
		}
		f.runResult = f.continued
	}
	return f.runResult, nil
}

func (f *researchFake) RetryArchive(context.Context, Site, string) (researchdata.Run, error) {
	return f.runResult, nil
}

func (f *researchFake) Recent(Site) ([]researchdata.Run, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]researchdata.Run(nil), f.recent...), nil
}

func (f *researchFake) Get(_ Site, runID string) (researchdata.Run, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, run := range f.recent {
		if run.ID == runID {
			return run, nil
		}
	}
	return f.runResult, nil
}

func (f *researchFake) Runs(_ Site, action string, _ time.Time) ([]researchdata.Run, error) {
	if f.runs == nil {
		return nil, nil
	}
	return f.runs[action], nil
}

func (f *researchFake) Rows(_ Site, runID string) ([]researchdata.Row, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.continued.ID == runID && f.continueCalls > 0 {
		return f.continuedRows, nil
	}
	if f.rows == nil {
		return nil, nil
	}
	return f.rows[runID], nil
}

func (f *researchFake) Tasks(_ Site, runID string) ([]researchdata.Task, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.tasks == nil {
		return nil, nil
	}
	return f.tasks[runID], nil
}

func (f *researchFake) Diff(Site, researchdata.Run, researchdata.Run) (researchdata.Diff, error) {
	return f.diff, nil
}

func (f *researchFake) PrepareBatch(_ Site, draft researchdata.BatchDraft) (researchdata.BatchPreview, error) {
	preview := researchdata.BatchPreview{}
	for _, action := range draft.Actions {
		view, _ := researchdata.View(action.Action)
		label := view.Label
		if action.View == "keyword_competitors" {
			label = "关键词竞品"
		}
		preview.Items = append(preview.Items, researchdata.PreparedAction{
			Action: action, Label: label, Estimate: "0.02",
		})
	}
	return preview, nil
}

func (f *researchFake) RunBatch(_ context.Context, site Site, draft researchdata.BatchDraft, progress func(researchdata.Run)) (researchdata.Batch, error) {
	f.mu.Lock()
	f.batchCalls++
	f.mu.Unlock()
	if f.batchResult.ID == "" {
		batch := researchdata.Batch{
			WorkspaceID: site.WorkspaceID, SiteKey: site.Key, ID: "batch-new",
			Title: draft.Title, Status: researchdata.BatchStatusComplete,
			CostEstimated: "0.02", CostActual: "0.020000", CostCurrency: "USD",
			CreatedAt: time.Now().UTC(),
		}
		if len(draft.Actions) > 0 {
			f.batchRuns = []researchdata.Run{{
				WorkspaceID: site.WorkspaceID, SiteKey: site.Key, ID: "batch-run",
				Action: draft.Actions[0].Action, View: draft.Actions[0].View, Target: draft.Target,
				Status: researchdata.StatusSucceeded, RowsCount: 1, CostActual: "0.020000",
				CostCurrency: "USD", StartedAt: time.Now().UTC(),
			}}
			batch.ActionsJSON = `[{"action":"serp"}]`
		}
		if progress != nil {
			for _, run := range f.batchRuns {
				progress(run)
			}
		}
		return batch, nil
	}
	if progress != nil {
		for _, run := range f.batchRuns {
			progress(run)
		}
	}
	return f.batchResult, nil
}

func (f *researchFake) Batches(Site, int) ([]researchdata.Batch, error) {
	return append([]researchdata.Batch(nil), f.batches...), nil
}

func (f *researchFake) Batch(_ Site, id string) (researchdata.Batch, error) {
	if f.batchResult.ID == id {
		return f.batchResult, nil
	}
	for _, batch := range f.batches {
		if batch.ID == id {
			return batch, nil
		}
	}
	return researchdata.Batch{}, nil
}

func (f *researchFake) RunsByBatch(Site, string) ([]researchdata.Run, error) {
	return append([]researchdata.Run(nil), f.batchRuns...), nil
}

func (f *researchFake) Projects(context.Context, int64) ([]researchdata.Project, error) {
	return append([]researchdata.Project(nil), f.projects...), nil
}

func (f *researchFake) CreateProject(_ context.Context, workspaceID int64, domain string) (researchdata.Project, error) {
	project := researchdata.Project{
		ID: "project-1", WorkspaceID: workspaceID, Domain: domain,
		SiteKey: "research:" + domain, Label: domain, CreatedAt: time.Now().UTC(), LastUsedAt: time.Now().UTC(),
	}
	f.projects = append(f.projects, project)
	return project, nil
}

func (f *researchFake) Archives(context.Context, Site) ([]docbase.Document, error) {
	return append([]docbase.Document(nil), f.archives...), nil
}

func (f *researchFake) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.runCalls
}

type researchJourney struct {
	*ui.Tester
	t *testing.T
	s *Shell
}

func newResearchJourney(t *testing.T, fake *researchFake) researchJourney {
	t.Helper()
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	s := NewShell(Deps{Research: fake, Sites: opsDemoSites{
		{ID: 1, WorkspaceID: 1, Key: "sc-domain:a.example", Label: "演示 A"},
		{ID: 2, WorkspaceID: 1, Key: "sc-domain:b.example", Label: "演示 B"},
	}})
	if err := s.LoadSites(t.Context()); err != nil {
		t.Fatal(err)
	}
	s.siteCacheAt = time.Now()
	s.NavTo(PanelReports)
	return researchJourney{ui.NewTester(s.Render, 1280, 800), t, s}
}

func (v researchJourney) openSiteResearch() {
	v.t.Helper()
	if v.s.currentSite == nil {
		v.t.Fatal("没有当前站点")
	}
	v.s.openSiteDetail(*v.s.currentSite)
	v.s.selectDetailTab(detailResearchTab)
	v.Frame()
}

func (v researchJourney) openAnalysisHistory() {
	v.t.Helper()
	v.s.NavTo(PanelReports)
	v.s.research.tab = 1
	v.Frame()
}

func (v researchJourney) waitFor(ready func() bool) {
	v.t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !ready() {
		if time.Now().After(deadline) {
			v.t.Fatal("研究状态没有在预期时间内完成")
		}
		v.Frame()
		time.Sleep(10 * time.Millisecond)
	}
	v.Frame()
}

func (v researchJourney) clickRole(role ui.Role, label string) {
	v.t.Helper()
	item, ok := v.AccessByRole(role, label)
	if !ok {
		v.t.Fatalf("找不到 %v %q", role, label)
	}
	v.ClickAt(item.Bounds.X+item.Bounds.W/2, item.Bounds.Y+item.Bounds.H/2)
	v.Frame()
}

func (v researchJourney) button(label string) ui.AccessInfo {
	v.t.Helper()
	item, ok := v.AccessByRole(ui.RoleButton, label)
	if !ok {
		v.t.Fatalf("找不到按钮 %q", label)
	}
	return item
}

func TestResearchTabBrowsesWithoutCallingProvider(t *testing.T) {
	now := time.Now().UTC()
	run := researchdata.Run{
		WorkspaceID: 1, SiteKey: "sc-domain:a.example", ID: "run-serp",
		Action: research.ActionSerp, Target: "a.example", Country: "us", Device: research.DeviceDesktop,
		Status: researchdata.StatusSucceeded, RowsCount: 1, CostActual: "0.02", CostCurrency: "USD",
		CostSource: "endpoint", KBStatus: researchdata.KBStatusIndexed, StartedAt: now,
	}
	fake := &researchFake{
		status: ResearchStatus{Configured: true, Path: "/tmp/config.local.json"},
		recent: []researchdata.Run{run},
		runs:   map[string][]researchdata.Run{"": {run}},
		rows: map[string][]researchdata.Row{
			run.ID: {{RowNo: 1, Action: research.ActionSerp, EntityKey: "keyword\nhttps://a.example/x",
				Keyword: "keyword", URL: "https://a.example/x", Domain: "a.example",
				Position: int64Ptr(3), Data: map[string]any{"keyword": "keyword", "position": 3, "url": "https://a.example/x", "domain": "a.example"}}},
		},
	}
	v := newResearchJourney(t, fake)
	v.openSiteResearch()
	if !v.HasText("研究动作台") || !v.HasText("关键词机会") || !v.HasText("竞品与外链") {
		t.Fatal("站点研究页没有列出方案")
	}
	if fake.calls() != 0 {
		t.Fatal("浏览研究页发起了付费调用")
	}
	v.openAnalysisHistory()
	v.clickRole(ui.RoleButton, "查看研究运行 run-serp")
	if !v.HasText("结果行数") || fake.calls() != 0 {
		t.Fatal("打开历史结果不应调用提供方")
	}
}

func TestResearchRunRequiresConsentAndKeepsSite(t *testing.T) {
	fake := &researchFake{status: ResearchStatus{Configured: true}}
	v := newResearchJourney(t, fake)
	v.SetSize(1280, 1400)
	v.openSiteResearch()
	v.clickRole(ui.RoleButton, "打开高级单项研究")
	v.clickRole(ui.RoleButton, "打开单项 SERP 结果")
	if fake.calls() != 0 {
		t.Fatal("打开运行抽屉就发起了调用")
	}
	submit := v.button("确认付费并运行")
	if !submit.Disabled {
		t.Fatal("未确认费用前不应允许运行")
	}
	v.clickRole(ui.RoleCheckBox, "我确认本次运行会产生 DataForSEO 费用")
	submit = v.button("确认付费并运行")
	if submit.Disabled {
		t.Fatal("确认费用后仍被禁用")
	}
	v.ClickAt(submit.Bounds.X+submit.Bounds.W/2, submit.Bounds.Y+submit.Bounds.H/2)
	v.Frame()
	v.waitFor(func() bool { return fake.calls() == 1 })
	if v.s.currentSite == nil || v.s.currentSite.Key != "sc-domain:a.example" {
		t.Fatal("运行研究改变了当前站点")
	}
}

func TestResearchDraftClearsOnSiteSwitch(t *testing.T) {
	fake := &researchFake{status: ResearchStatus{Configured: true}}
	v := newResearchJourney(t, fake)
	v.SetSize(1280, 1400)
	v.openSiteResearch()
	v.clickRole(ui.RoleButton, "打开高级单项研究")
	v.clickRole(ui.RoleButton, "打开单项 SERP 结果")
	field, ok := v.AccessByRole(ui.RoleTextField, "关键词或问题")
	if !ok {
		t.Fatal("找不到关键词输入")
	}
	v.ClickAt(field.Bounds.X+field.Bounds.W/2, field.Bounds.Y+field.Bounds.H/2)
	v.Type("fixture keyword")
	v.Frame()
	if err := v.s.SelectSite(t.Context(), 2); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if v.s.actionOpen(researchRunDrawer) || v.s.research.keywords != "" {
		t.Fatal("切站后研究草稿没有清除")
	}
	if fake.calls() != 0 {
		t.Fatal("切站或浏览发起了付费调用")
	}
}

func int64Ptr(value int64) *int64 { return &value }

func TestResearchRankedKeywordsBulkAddToTracking(t *testing.T) {
	now := time.Now().UTC()
	run := researchdata.Run{
		WorkspaceID: 1, SiteKey: "sc-domain:a.example", ID: "run-ranked",
		Action: research.ActionRankedKeywords, Target: "a.example", Country: "us", Device: research.DeviceDesktop,
		Status: researchdata.StatusSucceeded, RowsCount: 3, CostActual: "0.05", CostCurrency: "USD",
		StartedAt: now, KBStatus: researchdata.KBStatusLocalOnly,
	}
	rows := researchdata.NormalizeRows(research.ActionRankedKeywords, []map[string]any{
		{"keyword": "alpha", "position": 3, "url": "https://a.example/a", "domain": "a.example"},
		{"keyword": "beta", "position": 6, "url": "https://a.example/b", "domain": "a.example"},
		{"keyword": "alpha", "position": 9, "url": "https://a.example/c", "domain": "a.example"},
	})
	fake := &researchFake{
		status: ResearchStatus{Configured: true}, recent: []researchdata.Run{run},
		runs: map[string][]researchdata.Run{"": {run}}, rows: map[string][]researchdata.Row{run.ID: rows},
	}
	rankStub := &opsRankStub{words: map[string][]rank.Keyword{}}
	v := newResearchJourney(t, fake)
	v.s.dep.Rankings = rankStub
	v.openAnalysisHistory()
	v.clickRole(ui.RoleButton, "查看研究运行 run-ranked")
	v.clickRole(ui.RoleButton, "加入已有关键词到排名跟踪")
	if rankStub.adds != 2 {
		t.Fatalf("加入排名跟踪次数 = %d，期望去重后的 2 次", rankStub.adds)
	}
	if !v.HasText("新增 2 个") {
		t.Fatal("没有显示加入结果提示")
	}
}

func TestResearchPendingTasksContinueForFree(t *testing.T) {
	now := time.Now().UTC()
	pending := researchdata.Run{
		WorkspaceID: 1, SiteKey: "sc-domain:a.example", ID: "run-pending",
		Action: research.ActionAIAnswers, Target: "a.example", Country: "us",
		Status: researchdata.StatusPending, RowsCount: 0, CostActual: "0.05", CostCurrency: "USD", StartedAt: now,
	}
	completed := pending
	completed.Status = researchdata.StatusSucceeded
	completed.RowsCount = 1
	completed.KBStatus = researchdata.KBStatusLocalOnly
	rows := researchdata.NormalizeRows(research.ActionAIAnswers, []map[string]any{
		{"question": "what is seo", "url": "https://a.example/guide", "domain": "a.example", "title": "Guide"},
	})
	fake := &researchFake{
		status: ResearchStatus{Configured: true},
		recent: []researchdata.Run{pending},
		runs:   map[string][]researchdata.Run{"": {pending}},
		tasks: map[string][]researchdata.Task{pending.ID: {
			{TaskID: "t1", Question: "what is seo", Status: researchdata.TaskPending},
		}},
		continued: completed, continuedRows: rows,
	}
	v := newResearchJourney(t, fake)
	v.openAnalysisHistory()
	v.SetSize(1280, 2200)
	v.Frame()
	v.clickRole(ui.RoleButton, "查看研究运行 run-pending")
	if !v.s.actionOpen(researchResultDrawer) {
		t.Fatalf("结果抽屉未打开，当前操作=%q", v.s.action.id)
	}
	if len(v.s.research.tasks) != 1 || v.s.research.tasks[0].Status != researchdata.TaskPending {
		t.Fatalf("任务未加载：run=%+v tasks=%+v", v.s.research.resultRun, v.s.research.tasks)
	}
	v.clickRole(ui.RoleButton, "继续获取（不计费）")
	v.waitFor(func() bool {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		return fake.continueCalls == 1
	})
	v.waitFor(func() bool { return v.HasText("what is seo") })
	if fake.calls() != 0 {
		t.Fatal("免费续取不应重新发起付费运行")
	}
}
