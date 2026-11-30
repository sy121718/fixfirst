// uipreview 用隔离的演示数据走原生桌面操作流程并输出 PNG，不参与发行构建。
// MYGO_SEO_PREVIEW_DIR 可指定输出目录；默认每次新建临时目录。
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"mygo-seo/cmd/uipreview/previewenv"
	"mygo-seo/internal/aicfg"
	"mygo-seo/internal/automation"
	"mygo-seo/internal/contracts"
	"mygo-seo/internal/dashboard"
	"mygo-seo/internal/localdb"
	"mygo-seo/internal/memory"
	"mygo-seo/internal/notify"
	"mygo-seo/internal/providers"
	"mygo-seo/internal/rank"
	appui "mygo-seo/internal/ui"
)

type fakes struct{}

// 预览不持久化站点或概览；界面仍按正常的首次加载、后台完成流程更新。
func (fakes) LoadSites() ([]appui.Site, time.Time, bool, error) { return nil, time.Time{}, false, nil }
func (fakes) SaveSites([]appui.Site) error                      { return nil }
func (fakes) LoadOverview(string, int) (dashboard.Overview, time.Time, bool, error) {
	return dashboard.Overview{}, time.Time{}, false, nil
}
func (fakes) SaveOverview(string, int, dashboard.Overview) error { return nil }

func (fakes) ListSites(context.Context) ([]appui.Site, appui.LoadStatus, error) {
	return []appui.Site{
		{ID: 1, WorkspaceID: 1, Key: previewSiteKey, Domain: previewSiteKey,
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
		Database: "SQLite · 临时演示库", Model: "preview-chat", Provider: "离线演示",
		OAuth: "已登录 · demo@example.com", Browser: "HTTP 抓取（JS 渲染未启用）",
		Budget: "未配置", Schedules: "无常驻服务", Notifications: "未配置",
		Backup: "见运维文档", DataDeletion: "见运维文档",
		ConfigRoot:  os.Getenv("MYGO_SEO_HOME"),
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
	return notify.Config{Enabled: true, WebhookURL: "https://preview.invalid/hook", TelegramChatID: "42"}, nil
}
func (notificationFake) Save(notify.Config) error                      { return nil }
func (notificationFake) SendTest(context.Context, notify.Config) error { return nil }
func (notificationFake) SendMessage(context.Context, notify.Message) error {
	return nil
}
func (notificationFake) NotifyTask(automation.Task)      {}
func (notificationFake) LastStatus() (time.Time, string) { return time.Now(), "" }

func (memoryFake) Add(entry memory.Entry) (memory.Entry, bool, error) { return entry, true, nil }
func (memoryFake) SyncTasks([]automation.Task) (int, error)           { return 0, nil }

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

func (a automationFake) ListForSite(siteKey string) []automation.Task {
	var out []automation.Task
	for _, task := range a.List() {
		if task.SiteKey == siteKey {
			out = append(out, task)
		}
	}
	return out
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
	result := dashboard.Overview{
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
	}
	// 站点 B 的搜索曲线及 GA4 连接情况独立，不将两条完全重合的线当作对比图。
	if site.Key == "https://demo-b.example/" {
		result.GA4 = dashboard.GA4Overview{}
		result.Search = dashboard.SearchTotals{Clicks: 1490, Impressions: 35200, CTR: 0.0423, Position: 14.7}
		for i := range result.Daily {
			result.Daily[i].Clicks = float64(40 + i*7%29)
			result.Daily[i].Impressions = float64(1120 + i*19%380)
		}
	}
	return result, nil
}

func providersRange(start, end string) providers.DateRange {
	return providers.DateRange{StartDate: start, EndDate: end}
}

type runner struct{}

// PortfolioCompare 返回演示用的跨站涨跌对比。
func (runner) PortfolioCompare(context.Context, contracts.Scope, json.RawMessage) (contracts.Result, error) {
	data := map[string]any{
		"status": "complete",
		"total":  map[string]any{"site": "全部", "clicks": 320, "previousClicks": 360, "change": -40, "changePct": -11.1},
		"sites": []map[string]any{
			{"site": "演示站点 A", "clicks": 128, "change": -52, "changePct": -28.9, "impressions": 4210, "impressionsChangePct": -12.3, "ctr": 3.0, "position": 8.4},
			{"site": "演示站点 B", "clicks": 96, "change": 12, "changePct": 14.3, "impressions": 3320, "impressionsChangePct": 8.1, "ctr": 2.9, "position": 11.2},
			{"site": "演示站点 C", "clicks": 96, "change": 0, "changePct": 0, "impressions": 2870, "impressionsChangePct": 2.0, "ctr": 3.3, "position": 14.6},
		},
		"currentStart": "2026-11-02", "currentEnd": "2026-11-29",
	}
	raw, _ := json.Marshal(data)
	return contracts.Result{Status: contracts.StatusComplete, Data: raw}, nil
}

// Contribution 返回演示用的波动贡献拆解，供主题与布局预览。
func (runner) Contribution(context.Context, contracts.Scope, json.RawMessage) (contracts.Result, error) {
	data := map[string]any{
		"status": "complete",
		"result": map[string]any{
			"down": []map[string]any{
				{"key": "品牌词规范", "current": 12, "previous": 28, "change": -16, "share": 0.62},
				{"key": "搜索优化指南", "current": 8, "previous": 17, "change": -9, "share": 0.35},
			},
			"up": []map[string]any{
				{"key": "演示站点内容规范", "current": 21, "previous": 9, "change": 12, "share": 0.71},
				{"key": "AI 引用基线", "current": 7, "previous": 2, "change": 5, "share": 0.29},
			},
			"netChange": -8,
			"summary":   "前 2 个下跌项合计 -25，占已载入同向总跌幅 97%。",
		},
	}
	raw, _ := json.Marshal(data)
	return contracts.Result{Status: contracts.StatusComplete, Data: raw}, nil
}

// ChangeImpact 返回离线演示的 7/14/28 天对比；数字均为合成数据，界面同时显示口径声明。
func (runner) ChangeImpact(_ context.Context, _ contracts.Scope, _ json.RawMessage) (contracts.Result, error) {
	data := map[string]any{
		"site": previewSiteKey, "date": "2026-11-12", "url": previewPageURL,
		"windows": []map[string]any{
			{"days": 7, "before": map[string]any{"start": "2026-11-05", "end": "2026-11-11", "days": 7, "clicks": 168, "impressions": 5600, "ctr": 3.0, "hasData": true},
				"after": map[string]any{"start": "2026-11-12", "end": "2026-11-18", "days": 7, "clicks": 213, "impressions": 5900, "ctr": 3.6, "hasData": true}, "complete": true},
			{"days": 14, "before": map[string]any{"start": "2026-10-29", "end": "2026-11-11", "days": 14, "clicks": 330, "impressions": 11000, "ctr": 3.0, "hasData": true},
				"after": map[string]any{"start": "2026-11-12", "end": "2026-11-18", "days": 7, "clicks": 213, "impressions": 5900, "ctr": 3.6, "hasData": true}, "complete": false},
			{"days": 28, "before": map[string]any{"start": "2026-10-15", "end": "2026-11-11", "days": 28, "clicks": 640, "impressions": 22000, "ctr": 2.9, "hasData": true},
				"after": map[string]any{"start": "2026-11-12", "end": "2026-11-18", "days": 7, "clicks": 213, "impressions": 5900, "ctr": 3.6, "hasData": true}, "complete": false},
		},
		"summary": "改动日期 2026-11-12；时间相关不等于因果，不代表改动造成了变化。",
	}
	raw, _ := json.Marshal(data)
	return contracts.Result{Status: contracts.StatusComplete, Data: raw}, nil
}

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
	err := runPreview()
	if cleanup := os.RemoveAll(previewenv.Home); err == nil {
		err = cleanup
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "预览失败：", err)
		os.Exit(1)
	}
}

func runPreview() error {
	// 必须先覆盖调用者的配置目录；部分生产页面在绘制摘要时也会读取配置。
	home, err := os.MkdirTemp(previewenv.Home, "data-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(home)
	if err := os.Setenv("MYGO_SEO_HOME", home); err != nil {
		return err
	}
	dir, err := previewDirectory(os.Getenv("MYGO_SEO_PREVIEW_DIR"))
	if err != nil {
		return err
	}
	db, err := localdb.Open(filepath.Join(home, "preview.db"))
	if err != nil {
		return err
	}
	defer db.Close()
	docs, err := newPreviewDocuments(db, home)
	if err != nil {
		return err
	}
	// 让问答页显示真实提问入口；文档库只使用本地检索，不创建模型客户端。
	if err := aicfg.Save(aicfg.Config{Backend: "ollama", BaseURL: "https://preview.invalid", ChatModel: "preview-chat"}); err != nil {
		return err
	}
	runID, err := seedWorkspace(context.Background(), db)
	if err != nil {
		return fmt.Errorf("准备单站与团队演示记录：%w", err)
	}
	if err := renderPreviews(dir, previewDeps(db, docs), runID); err != nil {
		return err
	}
	return renderChatPreviews(dir, db)
}

func previewDeps(db *sql.DB, docs appui.DocumentSource) appui.Deps {
	auto := automationFake{}
	return appui.Deps{
		Sites: fakes{}, Skills: fakes{}, Settings: fakes{}, Reports: runner{}, Contribution: runner{}, Portfolio: runner{}, Overview: overviewFake{},
		Automation: auto, Tasks: appui.LocalTaskCenter{Automation: auto}, Events: appui.LocalTaskCenter{Automation: auto},
		Audit: appui.LocalAuditSource{Automation: auto}, Approvals: appui.LocalApprovals{},
		Memory: memoryFake{}, Rankings: rankFake{}, Research: researchFake{}, Notifications: notificationFake{}, Documents: docs, Sitemap: sitemapFake{},
		Cache: fakes{}, Preferences: appui.LivePreferences{},
		ChangeImpact:    runner{},
		OpenWorkspaceDB: func() (*sql.DB, error) { return db, nil }, DetailSearch: previewSearch{db},
	}
}
