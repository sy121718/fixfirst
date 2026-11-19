// uipreview 在内存中渲染桌面操作面并输出 PNG，用于检查布局。
// 仅作为本地调试工具，不参与发行构建。
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"image/png"
	"os"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/automation"
	"mygo-seo/internal/contracts"
	"mygo-seo/internal/dashboard"
	"mygo-seo/internal/docbase"
	"mygo-seo/internal/memory"
	"mygo-seo/internal/notify"
	"mygo-seo/internal/providers"
	"mygo-seo/internal/rank"
	appui "mygo-seo/internal/ui"
)

type fakes struct{}

func (fakes) ListSites(context.Context) ([]appui.Site, appui.LoadStatus, error) {
	return []appui.Site{
		{ID: 1, WorkspaceID: 1, Key: "https://demo-a.example/", Domain: "https://demo-a.example/",
			Label: "演示站点 A", Connection: "GSC · siteOwner", DataDate: "2026-11-17",
			GA4Property: "properties/123"},
		{ID: 2, WorkspaceID: 1, Key: "https://demo-b.example/", Domain: "https://demo-b.example/",
			Label: "演示站点 B", Connection: "GSC · siteFullUser", DataDate: "2026-11-17"},
	}, appui.StatusReady, nil
}

func (fakes) ListSkills(context.Context) ([]appui.Skill, appui.LoadStatus, error) {
	return []appui.Skill{
		{Name: "seo", Version: "a1b2c3d4", Enabled: true, Scope: "本机", IndexState: "native"},
		{Name: "on-page-seo-checker", Version: "d4c3b2a1", Enabled: true, Scope: "本机",
			Description: "审计单个页面的标题、内容与索引证据。", IndexState: "native"},
		{Name: "geo-content-optimizer", Version: "0f1e2d3c", Enabled: true, Scope: "本机",
			Description: "把搜索与 AI 回答证据转成内容改进建议。", IndexState: "native"},
		{Name: "semrush", Version: "9a8b7c6d", Enabled: false, Scope: "本机",
			Dependencies: []string{"Semrush 账号或 API 凭据"}, IndexState: "native"},
	}, appui.StatusReady, nil
}

func (fakes) LoadSettings(context.Context) (appui.Settings, appui.LoadStatus, error) {
	return appui.Settings{
		Database: "未配置", Model: "未配置", Provider: "未连接",
		OAuth: "已登录 · demo@example.com", Browser: "HTTP 抓取（JS 渲染未启用）",
		Budget: "未配置", Schedules: "无常驻服务", Notifications: "未配置",
		Backup: "见运维文档", DataDeletion: "见运维文档",
		ConfigRoot:  "~/.config/mygo-seo",
		GA4Bindings: map[string]string{"https://demo-a.example/": "properties/123"},
	}, appui.StatusReady, nil
}

type memoryFake struct{}

func (memoryFake) Search(query string, limit int) []memory.Hit {
	entries := []memory.Entry{
		{Kind: "note", Title: "首页关键词结论", Text: "首页标题需要覆盖核心关键词，并补充从博客到产品页的内链。", Source: "本机笔记", CreatedAt: time.Date(2026, 11, 19, 9, 30, 0, 0, time.UTC)},
		{Kind: "memory", Title: "任务记忆 · 每日搜索机会检查 · 演示站点 A", Text: "结果摘要：rows：3 条；报告状态：complete。", Source: "task:task-1", CreatedAt: time.Date(2026, 11, 19, 8, 30, 0, 0, time.UTC)},
	}
	hits := make([]memory.Hit, 0, len(entries))
	for _, entry := range entries {
		hits = append(hits, memory.Hit{Entry: entry, Snippet: entry.Text})
	}
	if limit > 0 && len(hits) > limit {
		hits = hits[:limit]
	}
	return hits
}

type notificationFake struct{}

func (notificationFake) Load() (notify.Config, error) {
	return notify.Config{Enabled: true, WebhookURL: "https://example.com/hook", TelegramChatID: "42"}, nil
}
func (notificationFake) Save(notify.Config) error                      { return nil }
func (notificationFake) SendTest(context.Context, notify.Config) error { return nil }
func (notificationFake) SendMessage(context.Context, notify.Message) error {
	return nil
}
func (notificationFake) NotifyTask(automation.Task)      {}
func (notificationFake) LastStatus() (time.Time, string) { return time.Now(), "" }

type themePrefs struct {
	themeID string
	mode    string
}

func (p themePrefs) Load() (appui.Preferences, error) {
	return appui.Preferences{ThemeID: p.themeID, Theme: p.mode, OverviewDays: 28}, nil
}
func (themePrefs) Save(appui.Preferences) error { return nil }

func (memoryFake) Add(entry memory.Entry) (memory.Entry, bool, error) { return entry, true, nil }
func (memoryFake) SyncTasks([]automation.Task) (int, error)           { return 0, nil }

type docFake struct{}

func (docFake) DefaultDirectory() string { return "~/.config/mygo-seo/knowledge" }
func (docFake) ListKnowledgeBases(context.Context, string) ([]docbase.KnowledgeBase, error) {
	return []docbase.KnowledgeBase{
		{ID: "kb-default-demo", Name: "默认知识库"},
		{ID: "kb-brand-demo", Name: "品牌资料", Description: "品牌术语与规范"},
	}, nil
}
func (docFake) CreateKnowledgeBase(_ context.Context, siteKey, name, description string) (docbase.KnowledgeBase, error) {
	return docbase.KnowledgeBase{ID: "kb-new-demo", SiteKey: siteKey, Name: name, Description: description}, nil
}
func (docFake) DeleteKnowledgeBase(context.Context, string, string) error { return nil }
func (docFake) List(_ context.Context, _, _, _ string) ([]docbase.Document, error) {
	now := time.Date(2026, 11, 19, 9, 0, 0, 0, time.UTC)
	return []docbase.Document{
		{ID: "doc-1", Title: "品牌词规范", Source: "knowledge/brand.md", Category: "brand", Tags: []string{"品牌", "术语"}, VersionNo: 2, Chunks: 3, UpdatedAt: now, CreatedAt: now.Add(-24 * time.Hour)},
		{ID: "doc-2", Title: "演示站点内容规范", Source: "knowledge/content.md", Category: "content", Tags: []string{"内链", "标题"}, VersionNo: 1, Chunks: 5, UpdatedAt: now.Add(-2 * time.Hour), CreatedAt: now.Add(-48 * time.Hour)},
	}, nil
}
func (docFake) CountByCategory(context.Context, string, string) ([]docbase.CategoryCount, error) {
	var out []docbase.CategoryCount
	for _, category := range docbase.Categories() {
		count := 0
		if category.ID == "brand" || category.ID == "content" {
			count = 1
		}
		out = append(out, docbase.CategoryCount{Category: category, Count: count})
	}
	return out, nil
}
func (docFake) Search(_ context.Context, _, _, _, _ string, _ int) ([]docbase.Hit, error) {
	return []docbase.Hit{{
		DocumentID: "doc-1", Title: "品牌词规范", Source: "knowledge/brand.md", Category: "brand",
		Citation: docbase.Citation{DocumentID: "doc-1", VersionID: "ver-1", VersionNo: 2, ChunkID: "chunk-1", ChunkNo: 1, Start: 120, End: 460},
		Snippet:  "品牌词必须使用统一写法，标题中优先出现完整品牌名，避免拆分为多个近似词。",
		Score:    8,
	}}, nil
}
func (docFake) ImportDirectory(context.Context, string, string, string, string) (docbase.ImportResult, error) {
	return docbase.ImportResult{Imported: 1}, nil
}
func (docFake) Add(context.Context, string, docbase.DocumentInput) (docbase.Document, error) {
	return docbase.Document{ID: "doc-new", Title: "新文档", VersionNo: 1, Chunks: 1}, nil
}
func (docFake) Delete(context.Context, string) error { return nil }
func (docFake) Ask(_ context.Context, _, _, _ string, _ int) (docbase.Answer, error) {
	return docbase.Answer{
		Text: "根据《品牌词规范》，品牌词应使用统一写法，并在标题中优先出现完整品牌名 [1]。",
		Hits: []docbase.Hit{{
			DocumentID: "doc-1", Title: "品牌词规范", Source: "knowledge/brand.md",
			Citation:  docbase.Citation{DocumentID: "doc-1", VersionNo: 2, ChunkNo: 1, Start: 120, End: 300},
			ChunkText: "品牌词必须使用统一写法，标题中优先出现完整品牌名。",
		}},
	}, nil
}
func (docFake) RebuildVectors(context.Context, string, string) (docbase.RebuildResult, error) {
	return docbase.RebuildResult{Documents: 2, Chunks: 8, Space: "demo:test"}, nil
}
func (docFake) Wiki(context.Context, string, string) (docbase.WikiGraph, error) {
	return docbase.WikiGraph{Nodes: []docbase.WikiNode{
		{DocumentID: "doc-1", Title: "品牌词规范", Source: "knowledge/brand.md", Category: "brand",
			Tags: []string{"品牌", "术语"}, Summary: "品牌词必须使用统一写法，标题中优先出现完整品牌名。",
			Terms:   []string{"品牌", "标题"},
			Related: []docbase.WikiLink{{DocumentID: "doc-2", Title: "演示站点内容规范", Shared: []string{"标题", "品牌"}, Score: 0.42}}},
		{DocumentID: "doc-2", Title: "演示站点内容规范", Source: "knowledge/content.md", Category: "content",
			Tags: []string{"内链", "标题"}, Summary: "内容规范覆盖标题、内链与页面结构。",
			Terms:   []string{"标题", "内链"},
			Related: []docbase.WikiLink{{DocumentID: "doc-1", Title: "品牌词规范", Shared: []string{"标题", "品牌"}, Score: 0.42}}},
	}}, nil
}
func (docFake) ReloadAI() error { return nil }

type rankFake struct{}

var demoKeywords = []rank.Keyword{
	{ID: "kw-1", Phrase: "演示关键词 A", Domain: "https://demo-a.example/", SiteKey: "https://demo-a.example/", Country: "us", Device: "mobile"},
	{ID: "kw-2", Phrase: "演示关键词 B", Domain: "https://demo-a.example/", SiteKey: "https://demo-a.example/", Country: "us", Device: "mobile"},
	{ID: "kw-3", Phrase: "演示关键词 C", Domain: "https://demo-a.example/", SiteKey: "https://demo-a.example/", Country: "gb", Device: "desktop"},
}

func (rankFake) AddKeyword(appui.Site, string, string, string) (bool, error) { return true, nil }
func (rankFake) ListKeywords(string) []rank.Keyword                          { return demoKeywords }
func (rankFake) RemoveKeyword(string) bool                                   { return true }
func (rankFake) Latest(id string) (rank.Check, bool) {
	positions := map[string]int{"kw-1": 4, "kw-2": 12}
	position, ok := positions[id]
	return rank.Check{KeywordID: id, At: time.Now().Add(-time.Hour), Position: position, Found: ok}, true
}
func (rankFake) Previous(id string) (rank.Check, bool) {
	positions := map[string]int{"kw-1": 7, "kw-2": 12}
	position, ok := positions[id]
	return rank.Check{KeywordID: id, At: time.Now().Add(-24 * time.Hour), Position: position, Found: ok}, true
}
func (rankFake) CheckSite(context.Context, string) ([]rank.Check, string, error) {
	return nil, "", nil
}

type automationFake struct{}

func (automationFake) Presets() []automation.Workflow { return automation.Workflows() }

func (automationFake) List() []automation.Task {
	now := time.Date(2026, 11, 19, 10, 30, 0, 0, time.UTC)
	result := contracts.Result{
		Status: contracts.StatusComplete,
		Data:   []byte(`{"rows":[{"query":"演示关键词 A","clicks":320,"impressions":5100}]}`),
	}
	return []automation.Task{
		{
			ID: "task-1", SiteKey: "https://demo-a.example/", Title: "每日搜索机会检查", SiteLabel: "演示站点 A",
			Workflow: "daily-opportunities", WorkflowTitle: "每日搜索机会检查",
			Status: automation.StatusComplete, Trigger: automation.TriggerManual,
			CreatedAt: now.Add(-2 * time.Hour), UpdatedAt: now.Add(-time.Hour),
			Steps: []automation.Step{
				{Title: "读取数据并运行报告", Status: automation.StatusComplete, Detail: "报告返回状态：complete"},
				{Title: "整理证据与缺失状态", Status: automation.StatusComplete, Detail: "整理 2 条证据"},
				{Title: "完成", Status: automation.StatusComplete, Detail: "任务完成"},
			},
			Evidence: []automation.Evidence{
				{Label: "报告数据", Detail: "rows: 1 条搜索机会", At: now.Add(-time.Hour)},
			},
			Result: &result,
		},
		{
			ID: "task-2", SiteKey: "https://demo-a.example/", Title: "索引覆盖检查", SiteLabel: "演示站点 A",
			Workflow: "index-health", WorkflowTitle: "索引覆盖检查",
			Status: automation.StatusRunning, Trigger: automation.TriggerScheduled,
			CreatedAt: now.Add(-30 * time.Minute), UpdatedAt: now.Add(-5 * time.Minute),
			Steps: []automation.Step{
				{Title: "读取数据并运行报告", Status: automation.StatusRunning, Detail: "正在调用统一 Dispatcher"},
				{Title: "整理证据与缺失状态", Status: automation.StatusQueued},
				{Title: "完成", Status: automation.StatusQueued},
			},
		},
		{
			ID: "task-3", SiteKey: "https://demo-b.example/", Title: "内容衰减检查", SiteLabel: "演示站点 B",
			Workflow: "content-decay", WorkflowTitle: "内容衰减检查",
			Status: automation.StatusFailed, Trigger: automation.TriggerManual,
			CreatedAt: now.Add(-26 * time.Hour), UpdatedAt: now.Add(-25 * time.Hour),
			Error: "Search Console 返回 403",
			Steps: []automation.Step{
				{Title: "读取数据并运行报告", Status: automation.StatusFailed, Detail: "Search Console 返回 403"},
				{Title: "整理证据与缺失状态", Status: automation.StatusQueued},
				{Title: "完成", Status: automation.StatusQueued},
			},
		},
	}
}

func (automationFake) Get(id string) (automation.Task, bool) {
	for _, task := range (automationFake{}).List() {
		if task.ID == id {
			return task, true
		}
	}
	return automation.Task{}, false
}

func (automationFake) Start(context.Context, appui.Site, string) (automation.Task, error) {
	return automation.Task{}, nil
}

func (automationFake) SetOnChange(func()) {}

func (automationFake) ListSchedules() []automation.Schedule {
	return []automation.Schedule{{
		ID: "plan-1", SiteKey: "https://demo-a.example/", SiteLabel: "演示站点 A",
		WorkflowID: "daily-monitoring-skill", WorkflowTitle: "每日监控（原生 Skill）",
		Frequency: "daily", Hour: 9, Minute: 0, Enabled: true,
		NextRun: time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC),
	}}
}

func (automationFake) AddSchedule(appui.Site, string, string, int, int) error { return nil }
func (automationFake) ToggleSchedule(string, bool)                            {}
func (automationFake) EnsureScheduler()                                       {}
func (automationFake) StopScheduler()                                         {}

type overviewFake struct{}

func (overviewFake) Load(_ context.Context, site dashboard.Site, days int) (dashboard.Overview, error) {
	start := time.Date(2026, 10, 23, 0, 0, 0, 0, time.UTC)
	daily := make([]dashboard.DayPoint, 0, 28)
	for i := 0; i < 28; i++ {
		day := start.AddDate(0, 0, i)
		clicks := float64(72 + (i*13)%41)
		impressions := float64(2100 + (i*37)%900)
		sessions := float64(140 + (i*17)%70)
		daily = append(daily, dashboard.DayPoint{
			Date: day.Format("2006-01-02"), Clicks: clicks, Impressions: impressions,
			Sessions: sessions, Users: sessions * 0.76, KeyEvents: 5 + float64(i%4),
		})
	}
	return dashboard.Overview{
		Site: site, Days: days,
		Range:     providersRange("2026-10-23", "2026-11-19"),
		PrevRange: providersRange("2026-09-25", "2026-10-22"),
		Search:    dashboard.SearchTotals{Clicks: 2680, Impressions: 58400, CTR: 0.0459, Position: 12.4},
		Previous:  dashboard.SearchTotals{Clicks: 2410, Impressions: 55100, CTR: 0.0437, Position: 13.1},
		Daily:     daily,
		Queries: []dashboard.QueryRow{
			{Query: "演示关键词 A", Clicks: 320, Impressions: 5100, CTR: 0.0627, Position: 4.2},
			{Query: "演示关键词 B", Clicks: 268, Impressions: 4300, CTR: 0.0623, Position: 5.8},
			{Query: "演示关键词 C", Clicks: 214, Impressions: 3900, CTR: 0.0549, Position: 7.1},
			{Query: "演示关键词 D", Clicks: 176, Impressions: 3400, CTR: 0.0518, Position: 8.4},
			{Query: "演示关键词 E", Clicks: 142, Impressions: 2900, CTR: 0.049, Position: 9.6},
		},
		Pages: []dashboard.PageRow{
			{Page: "https://demo-a.example/", Clicks: 520, Impressions: 9800},
			{Page: "https://demo-a.example/guide", Clicks: 388, Impressions: 7600},
			{Page: "https://demo-a.example/blog/a", Clicks: 214, Impressions: 4100},
			{Page: "https://demo-a.example/blog/b", Clicks: 160, Impressions: 3200},
		},
		GA4: dashboard.GA4Overview{
			Connected: true, PropertyID: "properties/123", PropertyName: "演示站点 A — GA4",
			Sessions: 5210, Users: 3980, Engaged: 3520, KeyEvents: 143,
			PrevSessions: 4930, PrevUsers: 3770, Daily: daily,
			Landings: []dashboard.LandingRow{
				{Page: "/", Sessions: 2100, Users: 1620, KeyEvents: 62},
				{Page: "/guide", Sessions: 1280, Users: 980, KeyEvents: 34},
				{Page: "/blog/a", Sessions: 640, Users: 510, KeyEvents: 21},
				{Page: "/blog/b", Sessions: 420, Users: 350, KeyEvents: 12},
			},
		},
		Health: dashboard.Health{
			Known: true, Score: 92, Grade: "优秀",
			Factors: []string{"当前周期没有明显异常信号"},
		},
		Status: contracts.StatusComplete,
	}, nil
}

func providersRange(start, end string) providers.DateRange {
	return providers.DateRange{StartDate: start, EndDate: end}
}

type runner struct{}

func (runner) RunReport(context.Context, contracts.Request) (contracts.Result, error) {
	data := map[string]any{
		"status": "complete",
		"rows": []map[string]any{
			{"query": "演示关键词 A", "clicks": 128, "impressions": 4210, "ctr": "3.0%", "position": 8.4},
			{"query": "演示关键词 B", "clicks": 96, "impressions": 3320, "ctr": "2.9%", "position": 11.2},
			{"query": "演示关键词 C", "clicks": 71, "impressions": 2870, "ctr": "2.5%", "position": 14.6},
		},
	}
	raw, _ := json.Marshal(data)
	return contracts.Result{Status: contracts.StatusComplete, Data: raw}, nil
}

func (overviewFake) ListGA4Properties(context.Context) ([]dashboard.PropertyOption, error) {
	return []dashboard.PropertyOption{
		{ID: "properties/123", Name: "演示站点 A — GA4"},
		{ID: "properties/456", Name: "演示站点 B — GA4"},
	}, nil
}

func (overviewFake) InspectURL(_ context.Context, _ dashboard.Site, target string) (dashboard.URLInspection, error) {
	return dashboard.URLInspection{
		Verdict: "PASS", CoverageState: "Submitted and indexed",
		RobotsTxtState: "ALLOWED", IndexingState: "INDEXING_ALLOWED",
		PageFetchState: "SUCCESSFUL", LastCrawlTime: "2026-11-18T09:12:00Z",
		GoogleCanonical: target, UserCanonical: target,
		Warnings: []string{"URL Inspection 是只读状态；inspection 结果不代表提交或已收录。"},
	}, nil
}

type sitemapFake struct{}

func (sitemapFake) Discover(context.Context, string, string, int) (appui.SitemapDiscovery, error) {
	urls := []string{
		"https://demo-a.example/",
		"https://demo-a.example/guide",
		"https://demo-a.example/blog/a",
		"https://demo-a.example/blog/b",
	}
	return appui.SitemapDiscovery{URLs: urls, Sitemaps: 3, Excluded: 12}, nil
}

type failingSites struct{}

func (failingSites) ListSites(context.Context) ([]appui.Site, appui.LoadStatus, error) {
	return nil, appui.StatusError,
		fmt.Errorf(`provider_unavailable: GSC sites 网络请求失败: Get "https://www.googleapis.com/webmasters/v3/sites": EOF`)
}

func main() {
	shotSize := func(name string, view func(*ui.Context), width, height int) {
		tester := ui.NewTester(view, width, height)
		time.Sleep(100 * time.Millisecond)
		tester.Frame()
		img := tester.Image()
		file, err := os.Create("/tmp/" + name + ".png")
		if err != nil {
			panic(err)
		}
		defer file.Close()
		if err := png.Encode(file, img); err != nil {
			panic(err)
		}
		fmt.Println("/tmp/" + name + ".png")
	}
	shot := func(name string, view func(*ui.Context)) {
		shotSize(name, view, 1180, 760)
	}
	shotClick := func(name string, view func(*ui.Context), text string) {
		tester := ui.NewTester(view, 1180, 900)
		time.Sleep(100 * time.Millisecond)
		tester.Frame()
		if err := tester.Click(text); err != nil {
			fmt.Println("click", text, ":", err)
		}
		tester.Frame()
		img := tester.Image()
		file, err := os.Create("/tmp/" + name + ".png")
		if err != nil {
			panic(err)
		}
		defer file.Close()
		if err := png.Encode(file, img); err != nil {
			panic(err)
		}
		fmt.Println("/tmp/" + name + ".png")
	}

	auto := automationFake{}
	dep := appui.Deps{
		Sites: fakes{}, Skills: fakes{}, Settings: fakes{}, Reports: runner{}, Overview: overviewFake{},
		Automation:    auto,
		Tasks:         appui.LocalTaskCenter{Automation: auto},
		Events:        appui.LocalTaskCenter{Automation: auto},
		Audit:         appui.LocalAuditSource{Automation: auto},
		Approvals:     appui.LocalApprovals{},
		Memory:        memoryFake{},
		Rankings:      rankFake{},
		Notifications: notificationFake{},
		Documents:     docFake{},
		Sitemap:       sitemapFake{},
	}
	shell := appui.NewShell(dep)
	_ = shell.LoadSites(context.Background())

	shell.NavTo(appui.PanelOverview)
	shot("preview-overview", shell.Render)
	picker := appui.NewShell(dep)
	_ = picker.LoadSites(context.Background())
	picker.NavTo(appui.PanelOverview)
	picker.OpenSitePicker()
	shot("preview-site-picker", picker.Render)
	shotClick("preview-site-picker-done", picker.Render, "完成")
	picker.SetCompareSites("https://demo-a.example/", "https://demo-b.example/")
	time.Sleep(300 * time.Millisecond)
	shotSize("preview-overview-compare", picker.Render, 1180, 1500)
	shell.NavTo(appui.PanelRankings)
	shot("preview-rankings", shell.Render)
	shotSize("preview-overview-tall", shell.Render, 1180, 2000)
	shotSize("preview-overview-compact", shell.Render, 760, 1000)
	shell.NavTo(appui.PanelAlerts)
	shot("preview-alerts", shell.Render)
	shell.NavTo(appui.PanelTasks)
	shot("preview-tasks", shell.Render)
	shotClick("preview-task-detail", shell.Render, "打开")
	shell.NavTo(appui.PanelAutomation)
	shot("preview-automation", shell.Render)
	shotSize("preview-automation-tall", shell.Render, 1180, 1600)
	shotSize("preview-automation-compact", shell.Render, 760, 1200)
	shell.NavTo(appui.PanelSites)
	shot("preview-sites", shell.Render)
	shell.NavTo(appui.PanelReports)
	shot("preview-reports-catalog", shell.Render)
	shotSize("preview-reports-catalog-tall", shell.Render, 1180, 1500)
	_ = shell.RunReportForCurrentSite(context.Background(), "quick-wins")
	shot("preview-reports-result", shell.Render)
	shell.NavTo(appui.PanelTools)
	shot("preview-tools", shell.Render)
	shell.NavTo(appui.PanelKnowledge)
	shot("preview-knowledge", shell.Render)
	shotClick("preview-knowledge-qa", shell.Render, "知识问答")
	shotClick("preview-knowledge-wiki", shell.Render, "知识 Wiki")
	shell.NavTo(appui.PanelSkills)
	shot("preview-skills", shell.Render)
	shotSize("preview-skills-wide", shell.Render, 1800, 1200)
	shell.NavTo(appui.PanelCapabilities)
	shot("preview-capabilities", shell.Render)
	shotSize("preview-capabilities-tall", shell.Render, 1180, 1400)
	shell.NavTo(appui.PanelSettings)
	shot("preview-settings", shell.Render)
	shotClick("preview-settings-account", shell.Render, "账号与授权")
	shotClick("preview-settings-sources", shell.Render, "数据源")
	shotClick("preview-settings-ai", shell.Render, "AI 与向量")
	shotClick("preview-settings-data", shell.Render, "数据与存储")
	shotClick("preview-settings-notify", shell.Render, "通知")
	shotSize("preview-settings-compact", shell.Render, 760, 1000)

	broken := appui.NewShell(appui.Deps{Sites: failingSites{}, Skills: fakes{}, Settings: fakes{}, Overview: overviewFake{}})
	shot("preview-error", broken.Render)

	for _, theme := range []struct {
		name, id, mode string
	}{
		{"preview-theme-celadon", "celadon", "light"},
		{"preview-theme-vermilion", "vermilion", "light"},
		{"preview-theme-ink-dark", "ink-gold", "dark"},
	} {
		themeShell := appui.NewShell(appui.Deps{
			Sites: fakes{}, Skills: fakes{}, Settings: fakes{}, Reports: runner{},
			Overview: overviewFake{}, Automation: automationFake{}, Memory: memoryFake{},
			Preferences: themePrefs{themeID: theme.id, mode: theme.mode},
		})
		_ = themeShell.LoadSites(context.Background())
		themeShell.NavTo(appui.PanelOverview)
		shot(theme.name, themeShell.Render)
	}
}
