package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/automation"
	"mygo-seo/internal/contracts"
	"mygo-seo/internal/dashboard"
	"mygo-seo/internal/docbase"
	"mygo-seo/internal/memory"
	"mygo-seo/internal/providers"
	"mygo-seo/internal/rank"
)

// 本文件是任务书 WP-02 的验收闸门：render 主线程路径禁止同步取数。
// 做法是给每个数据源方法挂原子计数器，面板"就绪"之后再连续渲染 30 帧，
// 断言相关方法在这 30 帧内的调用次数差值为 0。
//
// 注意：闸门只约束 30 帧窗口，首次进入面板时的一次后台加载不计入——
// 那正是 snapshotState / panelCache 的 stale-while-revalidate 骨架该做的事。

const (
	// perfFrames 是逐面板采样的连续帧数（任务书 WP-02 验收标准：30 帧）。
	perfFrames = 30
	// perfSettleBudget 是等待"首次加载已完成"的预算：计数连续多次采样不变即为就绪。
	perfSettleBudget = 900 * time.Millisecond
	// perfSettleStable 是判定就绪所需的连续稳定采样次数。
	perfSettleStable = 2
	// perfSiteCount 等是验收要求的数据规模：20 站点 / 200 任务 / 200 关键词 / 100 文档 / 100 记忆。
	perfSiteCount     = 20
	perfTaskCount     = 200
	perfKeywordCount  = 200
	perfDocumentCount = 100
	perfMemoryCount   = 100

	// perfFailedTaskCount 是 fixture 里失败任务的数量：警报页必须按真实告警规模度量。
	// 曾经 200 条任务全是完成态，deriveAlerts 产出 0 条警报，测到的是"没有需要处理的警报"空态页。
	perfFailedTaskCount = 100
	// perfOverviewRowCount 是热门查询、热门页面、GA4 落地页各自的条数。
	perfOverviewRowCount = 50
	// perfDayCount 是概览逐日趋势的点数（4 周）。
	perfDayCount = 28
)

// perfCounters 记录每个数据源方法的调用次数。
// 全部用 atomic 计数，渲染线程与后台加载 goroutine 会并发写入。
type perfCounters struct {
	automationList      atomic.Int64
	automationSchedules atomic.Int64
	rankKeywords        atomic.Int64
	rankPairs           atomic.Int64
	kbList              atomic.Int64
	kbCount             atomic.Int64
	documentList        atomic.Int64
	kbWiki              atomic.Int64
	memorySearch        atomic.Int64
	skillsList          atomic.Int64
	settingsLoad        atomic.Int64

	// 以下三项不在任务书的断言清单里，只用于判断首次加载是否已经完成。
	sitesList    atomic.Int64
	tasksList    atomic.Int64
	overviewLoad atomic.Int64

	// portfolioCompare 统计跨站对比取数：概览面板的每一帧都不得再触发它。
	portfolioCompare atomic.Int64
}

// perfMethod 是一条被断言的数据源方法。
type perfMethod struct {
	name string
	ctr  *atomic.Int64
}

// sample 读取一份计数器快照；键是方法名。
func (c *perfCounters) sample() map[string]int64 {
	out := make(map[string]int64, 14)
	for _, method := range c.all() {
		out[method.name] = method.ctr.Load()
	}
	return out
}

// all 返回全部计数器，供快照与差值比较使用。
func (c *perfCounters) all() []perfMethod {
	return []perfMethod{
		{"Automation.List", &c.automationList},
		{"Automation.ListSchedules", &c.automationSchedules},
		{"Rankings.ListKeywords", &c.rankKeywords},
		{"Rankings.RecentPairs", &c.rankPairs},
		{"Documents.ListKnowledgeBases", &c.kbList},
		{"Documents.CountByCategory", &c.kbCount},
		{"Documents.List", &c.documentList},
		{"Documents.Wiki", &c.kbWiki},
		{"Memory.Search", &c.memorySearch},
		{"Skills.ListSkills", &c.skillsList},
		{"Settings.LoadSettings", &c.settingsLoad},
		{"Sites.ListSites", &c.sitesList},
		{"Tasks.ListTasks", &c.tasksList},
		{"Overview.Load", &c.overviewLoad},
		{"Portfolio.Compare", &c.portfolioCompare},
	}
}

// ---- fake 数据源：真实规模的数据，零 I/O ----

// perfSites 提供 20 个站点；首次加载完成后不再被 render 路径调用。
type perfSites struct {
	c     *perfCounters
	sites []Site
}

func (f perfSites) ListSites(context.Context) ([]Site, LoadStatus, error) {
	f.c.sitesList.Add(1)
	return f.sites, StatusReady, nil
}

type perfTasks struct{ c *perfCounters }

func (f perfTasks) ListTasks(context.Context, contracts.Scope) ([]Task, LoadStatus, error) {
	f.c.tasksList.Add(1)
	return nil, StatusReady, nil
}

// perfAutomation 是自动化任务源：200 条任务、20 个计划、3 个预设。
type perfAutomation struct {
	c         *perfCounters
	tasks     []automation.Task
	schedules []automation.Schedule
	presets   []automation.Workflow
}

func (f perfAutomation) Presets() []automation.Workflow { return f.presets }

func (f perfAutomation) List() []automation.Task {
	f.c.automationList.Add(1)
	return f.tasks
}

func (f perfAutomation) ListForSite(siteKey string) []automation.Task {
	f.c.automationList.Add(1)
	out := make([]automation.Task, 0, len(f.tasks))
	for _, task := range f.tasks {
		if task.SiteKey == siteKey {
			out = append(out, task)
		}
	}
	return out
}

func (f perfAutomation) Get(string) (automation.Task, bool) { return automation.Task{}, false }

func (f perfAutomation) Start(context.Context, Site, string) (automation.Task, error) {
	return automation.Task{}, nil
}

func (f perfAutomation) SetOnChange(func()) {}

func (f perfAutomation) ListSchedules() []automation.Schedule {
	f.c.automationSchedules.Add(1)
	return f.schedules
}

func (f perfAutomation) AddSchedule(Site, string, string, int, int) error { return nil }

func (f perfAutomation) ToggleSchedule(string, bool) {}

func (f perfAutomation) EnsureScheduler() {}

func (f perfAutomation) StopScheduler() {}

// perfRankings 同时实现 RankSource 与 RankPairsSource。
type perfRankings struct {
	c        *perfCounters
	keywords []rank.Keyword
}

func (f perfRankings) AddKeyword(Site, string, string, string) (bool, error) { return false, nil }

func (f perfRankings) ListKeywords(string) []rank.Keyword {
	f.c.rankKeywords.Add(1)
	return f.keywords
}

func (f perfRankings) RemoveKeyword(string) bool { return false }

func (f perfRankings) Latest(string) (rank.Check, bool) { return rank.Check{}, false }

func (f perfRankings) Previous(string) (rank.Check, bool) { return rank.Check{}, false }

func (f perfRankings) CheckSite(context.Context, string) ([]rank.Check, string, error) {
	return nil, "", nil
}

func (f perfRankings) RecentPairs(string) map[string][2]rank.Check {
	f.c.rankPairs.Add(1)
	return map[string][2]rank.Check{}
}

// perfDocuments 是文档知识库：1 个知识库、100 篇文档。
type perfDocuments struct {
	c      *perfCounters
	bases  []docbase.KnowledgeBase
	docs   []docbase.Document
	graph  docbase.WikiGraph
	counts []docbase.CategoryCount
}

func (f perfDocuments) DefaultDirectory() string { return "" }

func (f perfDocuments) ListKnowledgeBases(context.Context, string) ([]docbase.KnowledgeBase, error) {
	f.c.kbList.Add(1)
	return f.bases, nil
}

func (f perfDocuments) CreateKnowledgeBase(context.Context, string, string, string) (docbase.KnowledgeBase, error) {
	return docbase.KnowledgeBase{}, nil
}

func (f perfDocuments) DeleteKnowledgeBase(context.Context, string, string) error { return nil }

func (f perfDocuments) List(context.Context, string, string, string) ([]docbase.Document, error) {
	f.c.documentList.Add(1)
	return f.docs, nil
}

func (f perfDocuments) CountByCategory(context.Context, string, string) ([]docbase.CategoryCount, error) {
	f.c.kbCount.Add(1)
	return f.counts, nil
}

func (f perfDocuments) Search(context.Context, string, string, string, string, int) ([]docbase.Hit, error) {
	return nil, nil
}

func (f perfDocuments) ImportDirectory(context.Context, string, string, string, string) (docbase.ImportResult, error) {
	return docbase.ImportResult{}, nil
}

func (f perfDocuments) Add(context.Context, string, docbase.DocumentInput) (docbase.Document, error) {
	return docbase.Document{}, nil
}

func (f perfDocuments) Delete(context.Context, string) error { return nil }

func (f perfDocuments) Ask(context.Context, string, string, string, int) (docbase.Answer, error) {
	return docbase.Answer{}, nil
}

func (f perfDocuments) RebuildVectors(context.Context, string, string) (docbase.RebuildResult, error) {
	return docbase.RebuildResult{}, nil
}

func (f perfDocuments) Wiki(context.Context, string, string) (docbase.WikiGraph, error) {
	f.c.kbWiki.Add(1)
	return f.graph, nil
}

func (f perfDocuments) ReloadAI() error { return nil }

// perfMemory 是记忆库：100 条笔记。
type perfMemory struct {
	c    *perfCounters
	hits []memory.Hit
}

func (f perfMemory) Search(string, int) []memory.Hit {
	f.c.memorySearch.Add(1)
	return f.hits
}

func (f perfMemory) Add(memory.Entry) (memory.Entry, bool, error) {
	return memory.Entry{}, false, nil
}

func (f perfMemory) SyncTasks([]automation.Task) (int, error) {
	f.c.automationList.Add(1)
	return 0, nil
}

type perfSkills struct {
	c      *perfCounters
	skills []Skill
}

func (f perfSkills) ListSkills(context.Context) ([]Skill, LoadStatus, error) {
	f.c.skillsList.Add(1)
	return f.skills, StatusReady, nil
}

type perfSettings struct{ c *perfCounters }

func (f perfSettings) LoadSettings(context.Context) (Settings, LoadStatus, error) {
	f.c.settingsLoad.Add(1)
	return Settings{}, StatusReady, nil
}

// perfCache 是空的本地缓存：不命中，真实数据由各数据源提供。
type perfCache struct{}

func (perfCache) LoadSites() ([]Site, time.Time, bool, error) {
	return nil, time.Time{}, false, nil
}

func (perfCache) SaveSites([]Site) error { return nil }

func (perfCache) LoadOverview(string, int) (dashboard.Overview, time.Time, bool, error) {
	return dashboard.Overview{}, time.Time{}, false, nil
}

func (perfCache) SaveOverview(string, int, dashboard.Overview) error { return nil }

type perfOverview struct{ c *perfCounters }

func (f perfOverview) Load(_ context.Context, site dashboard.Site, days int) (dashboard.Overview, error) {
	f.c.overviewLoad.Add(1)
	return perfOverviewValue(site, days), nil
}

// perfPortfolio 返回 20 个站点的跨站对比：载荷与 CLI 报告同构，解码一次即得表格行。
type perfPortfolio struct {
	c    *perfCounters
	data json.RawMessage
}

func (f perfPortfolio) PortfolioCompare(context.Context, contracts.Scope, json.RawMessage) (contracts.Result, error) {
	f.c.portfolioCompare.Add(1)
	return contracts.Result{Status: "ok", Data: f.data}, nil
}

// perfDataset 是一份真实规模的数据集，供性能闸门与基准共用，避免两处各自漂移。
//
// 每条数据都刻意填满真实内容：面板在空数据下渲染的是空态页，
// 拿空态的耗时当结论等于没测（警报页与概览页都踩过这个坑）。
type perfDataset struct {
	sites     []Site
	schedules []automation.Schedule
	tasks     []automation.Task
	keywords  []rank.Keyword
	docs      []docbase.Document
	graph     docbase.WikiGraph
	counts    []docbase.CategoryCount
	hits      []memory.Hit
	portfolio json.RawMessage
}

// buildPerfDataset 造出 20 站点 / 200 任务（其中 100 条失败）/ 200 关键词 /
// 100 文档（4 个分类 + 关系边）/ 100 条记忆 / 20 站跨站对比。
func buildPerfDataset() perfDataset {
	var data perfDataset
	// 时间基准固定，避免每次运行的 UpdatedAt 抖动影响排序结果。
	base := time.Date(2026, time.December, 1, 9, 0, 0, 0, time.UTC)
	cats := docbase.Categories()[:4]

	data.sites = make([]Site, 0, perfSiteCount)
	data.schedules = make([]automation.Schedule, 0, perfSiteCount)
	for i := 0; i < perfSiteCount; i++ {
		key := fmt.Sprintf("https://site%02d.example.com/", i)
		data.sites = append(data.sites, Site{
			ID: int64(i + 1), WorkspaceID: 1,
			Key: key, Domain: fmt.Sprintf("site%02d.example.com", i),
			Label: fmt.Sprintf("站点 %02d", i),
		})
		data.schedules = append(data.schedules, automation.Schedule{
			ID: fmt.Sprintf("schedule-%02d", i), SiteKey: key,
			WorkflowID: "seo-daily", WorkflowTitle: "每日监测", Frequency: "daily", Hour: 8,
		})
	}

	data.tasks = make([]automation.Task, 0, perfTaskCount)
	for i := 0; i < perfTaskCount; i++ {
		site := data.sites[i%perfSiteCount]
		at := base.Add(time.Duration(i) * 20 * time.Minute)
		task := automation.Task{
			ID: fmt.Sprintf("task-%03d", i), Title: fmt.Sprintf("任务 %03d", i),
			SiteKey: site.Key, SiteLabel: site.Label,
			Workflow: "seo-daily", WorkflowTitle: "每日监测",
			Status:    automation.StatusComplete,
			CreatedAt: at, UpdatedAt: at,
		}
		// 一半任务失败：deriveAlerts 按失败态与错误信息派生告警条目，
		// 保证警报页拿到的是 ≥100 条真实告警而不是空态。
		if i%2 == 0 {
			task.Status = automation.StatusFailed
			task.Error = fmt.Sprintf("采集失败：GSC 接口返回 500（%s，第 %d 次尝试）", site.Domain, i)
		}
		data.tasks = append(data.tasks, task)
	}

	data.keywords = make([]rank.Keyword, 0, perfKeywordCount)
	for i := 0; i < perfKeywordCount; i++ {
		data.keywords = append(data.keywords, rank.Keyword{
			ID: fmt.Sprintf("kw-%03d", i), SiteKey: data.sites[0].Key,
			Phrase: fmt.Sprintf("关键词 %03d", i), Country: "us", Device: "desktop",
		})
	}

	data.docs = make([]docbase.Document, 0, perfDocumentCount)
	data.graph.Nodes = make([]docbase.WikiNode, 0, perfDocumentCount)
	data.counts = make([]docbase.CategoryCount, 0, len(cats))
	perCategory := make(map[string]int, len(cats))
	for i := 0; i < perfDocumentCount; i++ {
		cat := cats[i%len(cats)]
		id := fmt.Sprintf("doc-%03d", i)
		title := fmt.Sprintf("文档 %03d：%s", i, cat.Name)
		source := fmt.Sprintf("https://site00.example.com/blog/%03d", i)
		data.docs = append(data.docs, docbase.Document{
			ID: id, SiteKey: data.sites[0].Key, KBID: "kb-1",
			Title: title, Source: source, Kind: "html",
			Category: cat.ID, Tags: []string{cat.Name, "演示"},
			Status: "ready", Chunks: 4,
			CreatedAt: base, UpdatedAt: base,
		})
		perCategory[cat.ID]++
		node := docbase.WikiNode{
			DocumentID: id, Title: title, Source: source,
			Category: cat.ID, Tags: []string{cat.Name, "演示"},
			Summary: fmt.Sprintf("第 %03d 篇文档的摘要，用于关系索引。", i),
			Terms:   []string{fmt.Sprintf("term-%d", i%7), fmt.Sprintf("term-%d", (i+3)%7)},
		}
		for _, j := range []int{i + 1, i + 2} {
			if j < perfDocumentCount {
				node.Related = append(node.Related, docbase.WikiLink{
					DocumentID: fmt.Sprintf("doc-%03d", j),
					Title:      fmt.Sprintf("文档 %03d：%s", j, cats[j%len(cats)].Name),
					Shared:     []string{cat.Name}, Score: 0.6,
				})
			}
		}
		data.graph.Nodes = append(data.graph.Nodes, node)
	}
	for _, cat := range cats {
		data.counts = append(data.counts, docbase.CategoryCount{Category: cat, Count: perCategory[cat.ID]})
	}

	data.hits = make([]memory.Hit, 0, perfMemoryCount)
	for i := 0; i < perfMemoryCount; i++ {
		data.hits = append(data.hits, memory.Hit{
			Entry: memory.Entry{
				Kind: "note", Title: fmt.Sprintf("记忆 %03d", i),
				Text:   fmt.Sprintf("第 %03d 条记忆的正文：采集结论与下一步动作。", i),
				Source: "本机笔记",
			},
			Score:   100 - i,
			Snippet: fmt.Sprintf("…第 %03d 条记忆的命中片段…", i),
		})
	}

	view := portfolioCompareView{
		Status: "ok", CurrentStart: "2026-11-04", CurrentEnd: "2026-12-01",
		Total: portfolioSiteView{
			Site: "全部站点", Clicks: 12480, PreviousClicks: 11800,
			Change: 680, ChangePct: 5.8, Impressions: 402000, ImprChangePct: 3.4,
			CTR: 3.1, PreviousCTR: 3.0, Position: 12.4, PrevPosition: 13.1,
		},
		Sites: make([]portfolioSiteView, 0, perfSiteCount),
	}
	for i := 0; i < perfSiteCount; i++ {
		view.Sites = append(view.Sites, portfolioSiteView{
			Site:   data.sites[i].Domain,
			Clicks: 600 + float64(i*7), PreviousClicks: 640 + float64(i*6),
			Change: float64(i*2) - 40, ChangePct: float64(i) - 5.5,
			Impressions: 24000 + float64(i*300), ImprChangePct: float64(i) - 2,
			CTR: 2.4 + float64(i)/20, PreviousCTR: 2.5,
			Position: 9 + float64(i)/3, PrevPosition: 9.5 + float64(i)/3,
		})
	}
	data.portfolio = mustPerfJSON(view)
	return data
}

// perfOverviewValue 造一份填满的概览：28 天趋势、50 条查询/页面/落地页、非空环比。
func perfOverviewValue(site dashboard.Site, days int) dashboard.Overview {
	base := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)
	ov := dashboard.Overview{
		Site: site, Days: days, Status: "ok",
		Range: providers.DateRange{
			StartDate: base.AddDate(0, 0, -perfDayCount+1).Format("2006-01-02"),
			EndDate:   base.Format("2006-01-02"),
		},
		PrevRange: providers.DateRange{
			StartDate: base.AddDate(0, 0, -2*perfDayCount+1).Format("2006-01-02"),
			EndDate:   base.AddDate(0, 0, -perfDayCount).Format("2006-01-02"),
		},
	}
	ov.Daily = make([]dashboard.DayPoint, 0, perfDayCount)
	for i := 0; i < perfDayCount; i++ {
		clicks := 120 + float64(i*9)
		ov.Daily = append(ov.Daily, dashboard.DayPoint{
			Date:        base.AddDate(0, 0, -perfDayCount+1+i).Format("2006-01-02"),
			Clicks:      clicks,
			Impressions: clicks * 22,
			Sessions:    clicks * 1.4,
			Users:       clicks * 1.1,
			KeyEvents:   clicks * 0.08,
		})
		ov.Search.Clicks += clicks
		ov.Search.Impressions += clicks * 22
		ov.Previous.Clicks += clicks * 0.92
		ov.Previous.Impressions += clicks * 21
	}
	ov.Search.CTR = ov.Search.Clicks / ov.Search.Impressions * 100
	ov.Search.Position = 11.6
	ov.Previous.CTR = ov.Previous.Clicks / ov.Previous.Impressions * 100
	ov.Previous.Position = 12.3

	ov.Queries = make([]dashboard.QueryRow, 0, perfOverviewRowCount)
	ov.Pages = make([]dashboard.PageRow, 0, perfOverviewRowCount)
	ov.GA4.Landings = make([]dashboard.LandingRow, 0, perfOverviewRowCount)
	for i := 0; i < perfOverviewRowCount; i++ {
		ov.Queries = append(ov.Queries, dashboard.QueryRow{
			Query: fmt.Sprintf("演示关键词 %02d", i), Clicks: 180 - float64(i*2),
			Impressions: 4200 - float64(i*30), CTR: 4.4,
			Position: 6.5 + float64(i)/8, PrevPosition: 6.9 + float64(i)/8, HasPrev: true,
		})
		ov.Pages = append(ov.Pages, dashboard.PageRow{
			Page:        fmt.Sprintf("https://site00.example.com/p/%02d", i),
			Clicks:      160 - float64(i*2),
			Impressions: 3800 - float64(i*25),
		})
		ov.GA4.Landings = append(ov.GA4.Landings, dashboard.LandingRow{
			Page:     fmt.Sprintf("https://site00.example.com/l/%02d", i),
			Sessions: 90 - float64(i), Users: 70 - float64(i),
			Engaged: 55 - float64(i)/2, KeyEvents: 12 - float64(i)/5,
		})
	}
	ov.GA4.Connected = true
	ov.GA4.PropertyID = "properties/1001"
	ov.GA4.PropertyName = "演示属性 · 全部渠道"
	ov.GA4.Sessions = ov.Search.Clicks * 1.5
	ov.GA4.Users = ov.Search.Clicks * 1.2
	ov.GA4.Engaged = ov.GA4.Sessions * 0.62
	ov.GA4.KeyEvents = ov.GA4.Sessions * 0.09
	ov.GA4.PrevSessions = ov.GA4.Sessions * 0.94
	ov.GA4.PrevUsers = ov.GA4.Users * 0.95
	ov.Health = dashboard.Health{
		Known: true, Score: 82, Grade: "B",
		Factors: []string{"引荐域 24 个，环比 +3", "404 页面 2 个，已登记修复"},
	}
	return ov
}

// TestMergeAlertWindowKeepsTimeOrder 校验警报合并不做整体排序也保持时间倒序，
// 且任意窗口区间都与整表的对应切片一致——分页只能裁剪，不能改变顺序。
func TestMergeAlertWindowKeepsTimeOrder(t *testing.T) {
	base := time.Date(2026, time.December, 1, 10, 0, 0, 0, time.UTC)
	at := func(min int) time.Time { return base.Add(time.Duration(min) * time.Minute) }
	// 任务警报来自快照，已按时间倒序；数据警报只有几条，由调用方先排好。
	data := []alertItem{
		{Title: "data-old", At: at(1)},
		{Title: "data-new", At: at(9)},
	}
	tasks := []alertItem{
		{Title: "task-8", At: at(8)},
		{Title: "task-5", At: at(5)},
		{Title: "task-1", At: at(1)}, // 与 data-old 同一时刻：数据警报排在前面
		{Title: "task-0", At: at(0)},
	}
	sort.SliceStable(data, func(i, j int) bool { return data[i].At.After(data[j].At) })

	want := []string{"data-new", "task-8", "task-5", "data-old", "task-1", "task-0"}
	all := mergeAlertWindow(data, tasks, 0, len(want))
	if len(all) != len(want) {
		t.Fatalf("合并后 %d 条，期望 %d", len(all), len(want))
	}
	for i, item := range all {
		if item.Title != want[i] {
			t.Fatalf("第 %d 条是 %q，期望 %q（整表顺序：%v）", i, item.Title, want[i], want)
		}
	}
	for start := 0; start <= len(want); start++ {
		for end := start; end <= len(want); end++ {
			got := mergeAlertWindow(data, tasks, start, end)
			if len(got) != end-start {
				t.Fatalf("窗口 [%d,%d) 返回 %d 条", start, end, len(got))
			}
			for i, item := range got {
				if item.Title != want[start+i] {
					t.Fatalf("窗口 [%d,%d) 第 %d 条是 %q，期望 %q", start, end, i, item.Title, want[start+i])
				}
			}
		}
	}
	// 只有数据警报时也要正常返回，不能依赖任务流非空。
	onlyData := mergeAlertWindow(data, nil, 0, len(data))
	if len(onlyData) != len(data) || onlyData[0].Title != "data-new" {
		t.Fatalf("只有数据警报时合并结果不对：%+v", onlyData)
	}
}

// TestAlertsPaginationTracksRealInbox 证明警报页按 20 条一页在真实告警上生效：
// 夹具的 100 条告警进入分页状态，翻页后窗口区间随之移动。
func TestAlertsPaginationTracksRealInbox(t *testing.T) {
	c := &perfCounters{}
	s := newPerfShell(c)
	tt := ui.NewTester(func(ctx *ui.Context) { s.Render(ctx) }, 1280, 900)
	waitCurrentSite(t, s, tt)

	s.NavTo(PanelAlerts)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && s.alertsPage.total < perfFailedTaskCount {
		tt.Frame()
		time.Sleep(5 * time.Millisecond)
	}
	tt.Frame()
	if s.alertsPage.total < perfFailedTaskCount {
		t.Fatalf("警报分页只统计到 %d 条，期望 ≥%d", s.alertsPage.total, perfFailedTaskCount)
	}
	cur, pages := s.alertsPage.PageInfo()
	if pages < 2 {
		t.Fatalf("100 条告警应至少 2 页，实际 %d 页", pages)
	}
	firstStart, firstEnd := s.alertsPage.Window()
	if firstEnd-firstStart > TaskPageSize {
		t.Fatalf("首页渲染了 %d 条，超过每页 %d", firstEnd-firstStart, TaskPageSize)
	}
	s.alertsPage.Next()
	tt.Frame()
	secondStart, secondEnd := s.alertsPage.Window()
	if secondStart == firstStart {
		t.Fatalf("翻页后窗口没动：[%d,%d)", secondStart, secondEnd)
	}
	t.Logf("警报分页：共 %d 条 %d 页（当前第 %d 页）；首页窗口 [%d,%d)，第二页窗口 [%d,%d)",
		s.alertsPage.total, pages, cur, firstStart, firstEnd, secondStart, secondEnd)
}

// TestPerfFixtureIsRealScale 证明性能夹具渲染的是真实规模的页面而不是空态页。
//
// 这是本文件的自我防护：警报页曾因 200 条任务全是完成态而产出 0 条警报，
// 基准把 0.11ms/帧 记成"警报面板很快"，据此得出"无需分页"的错误结论。
func TestPerfFixtureIsRealScale(t *testing.T) {
	data := buildPerfDataset()

	if got := len(deriveAlerts(data.tasks)); got < perfFailedTaskCount {
		t.Fatalf("警报夹具只派生 %d 条告警，期望 ≥%d", got, perfFailedTaskCount)
	}
	ov := perfOverviewValue(dashboard.Site{Key: data.sites[0].Key, Domain: data.sites[0].Domain}, 28)
	if got := len(ov.Daily); got != perfDayCount {
		t.Fatalf("概览趋势 %d 天，期望 %d", got, perfDayCount)
	}
	if len(ov.Queries) != perfOverviewRowCount || len(ov.Pages) != perfOverviewRowCount ||
		len(ov.GA4.Landings) != perfOverviewRowCount {
		t.Fatalf("概览表格行数不对：查询=%d 页面=%d 落地页=%d，期望各 %d",
			len(ov.Queries), len(ov.Pages), len(ov.GA4.Landings), perfOverviewRowCount)
	}
	if ov.Search.Clicks == 0 || ov.Previous.Clicks == 0 {
		t.Fatalf("概览搜索合计与环比不能为空：当期=%.1f 上期=%.1f", ov.Search.Clicks, ov.Previous.Clicks)
	}
	if got := len(data.graph.Nodes); got != perfDocumentCount {
		t.Fatalf("知识图谱 %d 个节点，期望 %d", got, perfDocumentCount)
	}
	cats := map[string]struct{}{}
	for _, node := range data.graph.Nodes {
		cats[node.Category] = struct{}{}
	}
	if len(cats) < 3 {
		t.Fatalf("知识图谱只覆盖 %d 个分类，期望 ≥3", len(cats))
	}
	if len(data.portfolio) == 0 {
		t.Fatal("跨站对比载荷为空：Deps.Portfolio 的表格不会渲染")
	}
	view := &portfolioCompareView{}
	if err := json.Unmarshal(data.portfolio, view); err != nil {
		t.Fatalf("跨站对比载荷解码失败：%v", err)
	}
	if len(view.Sites) != perfSiteCount {
		t.Fatalf("跨站对比 %d 个站点，期望 %d", len(view.Sites), perfSiteCount)
	}
	t.Logf("夹具规模：告警 %d 条 / 趋势 %d 天 / 查询·页面·落地页各 %d 行 / 图谱 %d 节点 %d 分类 / 跨站对比 %d 站",
		len(deriveAlerts(data.tasks)), len(ov.Daily), len(ov.Queries), len(data.graph.Nodes), len(cats), len(view.Sites))
}

// mustPerfJSON 编码夹具载荷；夹具内容是确定的，编码失败说明结构写错了，直接中止。
func mustPerfJSON(value any) json.RawMessage {
	data, err := json.Marshal(value)
	if err != nil {
		panic(fmt.Sprintf("性能夹具 JSON 编码失败：%v", err))
	}
	return data
}

// newPerfShell 用真实规模的数据集装配 Shell；性能闸门与基准共用同一份装配。
func newPerfShell(c *perfCounters) *Shell {
	data := buildPerfDataset()
	s := NewShell(Deps{
		Sites: perfSites{c: c, sites: data.sites},
		Tasks: perfTasks{c: c},
		Cache: perfCache{},
		Automation: perfAutomation{
			c: c, tasks: data.tasks, schedules: data.schedules,
			presets: []automation.Workflow{
				{ID: "seo-daily", Title: "每日监测", Description: "采集 GSC 与站点体检", Kind: "report"},
				{ID: "geo", Title: "GEO 监测", Description: "AI 引用与提及", Kind: "skill", Skill: "geo"},
			},
		},
		Rankings: perfRankings{c: c, keywords: data.keywords},
		Documents: perfDocuments{
			c:     c,
			bases: []docbase.KnowledgeBase{{ID: "kb-1", SiteKey: data.sites[0].Key, Name: "默认知识库"}},
			docs:  data.docs, graph: data.graph, counts: data.counts,
		},
		Memory:    perfMemory{c: c, hits: data.hits},
		Skills:    perfSkills{c: c, skills: []Skill{{Name: "geo", Version: "1.0.0", Enabled: true}}},
		Settings:  perfSettings{c: c},
		Overview:  perfOverview{c: c},
		Portfolio: perfPortfolio{c: c, data: data.portfolio},
	})
	// 概览面板只在 ticker 就绪后才取数；与 overview_loading_test 的做法一致。
	s.overviewTickerOnce = true
	return s
}

// newPerfFixture 组装一份满足 WP-02 数据规模的 Shell 与计数器。
func newPerfFixture(t *testing.T) (*Shell, *ui.Tester, *perfCounters) {
	t.Helper()
	c := &perfCounters{}
	s := newPerfShell(c)

	tt := ui.NewTester(func(ctx *ui.Context) { s.Render(ctx) }, 1280, 900)
	return s, tt, c
}

// waitCurrentSite 等到站点列表加载完成并自动选中首个站点。
func waitCurrentSite(t *testing.T, s *Shell, tt *ui.Tester) {
	t.Helper()
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
		tt.Frame()
		if s.currentSite != nil && s.sitesStatus == StatusReady {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("站点列表未在预期时间内加载完成：status=%s sites=%d", s.sitesStatus, len(s.sites))
}

// settleCounts 渲染到计数器连续多次采样不变，表示首次后台加载已完成。
// 若面板仍是同步取数（每帧都在调数据源），这里会一直等到预算耗尽，
// 然后按当前计数继续测量，失败信息里就能看到真实的每帧调用次数。
func settleCounts(t *testing.T, tt *ui.Tester, c *perfCounters, panel string) map[string]int64 {
	t.Helper()
	deadline := time.Now().Add(perfSettleBudget)
	var last map[string]int64
	stable := 0
	for time.Now().Before(deadline) {
		tt.Frame()
		time.Sleep(2 * time.Millisecond)
		current := c.sample()
		if sameCounts(current, last) {
			stable++
			if stable >= perfSettleStable {
				return current
			}
		} else {
			stable = 0
		}
		last = current
	}
	t.Logf("面板 %s 的数据源调用在 %v 内始终在变化：首次加载仍是同步取数，按当前计数继续 30 帧测量", panel, perfSettleBudget)
	return c.sample()
}

func sameCounts(a, b map[string]int64) bool {
	if a == nil || b == nil || len(a) != len(b) {
		return false
	}
	for name, value := range a {
		if b[name] != value {
			return false
		}
	}
	return true
}

// formatDeltas 生成 "方法=次数" 的可读行，失败时直接看出每个方法的真实调用次数。
func formatDeltas(methods []perfMethod, base, after map[string]int64) string {
	out := ""
	for _, method := range methods {
		out += fmt.Sprintf("%s=%d ", method.name, after[method.name]-base[method.name])
	}
	return out
}

// perfPanelCase 是一个被测量的面板：如何进入、断言哪些方法。
type perfPanelCase struct {
	name  string
	enter func(s *Shell)
	// methods 返回该面板渲染路径上不得再取数的方法。
	methods func(c *perfCounters) []perfMethod
}

// perfPanels 覆盖任务书点名的 5 个核心面板，外加 Skills 与设置页
// （清单里的 Skills.ListSkills / Settings.LoadSettings 只在各自面板取数）。
// 知识库页按 tab 拆分：文档资料、知识 Wiki、记忆笔记分别取不同的数据源方法。
func perfPanels() []perfPanelCase {
	kb := func(tabIndex int) func(*Shell) {
		return func(s *Shell) {
			s.NavTo(PanelKnowledge)
			s.knowledgeTab = tabIndex
		}
	}
	return []perfPanelCase{
		{
			// 概览不该取用任何其它面板的数据：整份清单都断言为 0，
			// 外加跨站对比（概览的表格区在用，且它有自己的快照缓存）。
			name:  "概览",
			enter: func(s *Shell) { s.NavTo(PanelOverview) },
			methods: func(c *perfCounters) []perfMethod {
				return append(c.all()[:11], perfMethod{"Portfolio.Compare", &c.portfolioCompare})
			},
		},
		{
			// 站点组合曾对每个站点各调一次 Automation.List（N+1）。
			name:  "站点组合",
			enter: func(s *Shell) { s.NavTo(PanelSites) },
			methods: func(c *perfCounters) []perfMethod {
				return []perfMethod{{"Automation.List", &c.automationList}}
			},
		},
		{
			name:  "自动化",
			enter: func(s *Shell) { s.NavTo(PanelAutomation) },
			methods: func(c *perfCounters) []perfMethod {
				return []perfMethod{
					{"Automation.List", &c.automationList},
					{"Automation.ListSchedules", &c.automationSchedules},
				}
			},
		},
		{
			name:  "警报",
			enter: func(s *Shell) { s.NavTo(PanelAlerts) },
			methods: func(c *perfCounters) []perfMethod {
				return []perfMethod{{"Automation.List", &c.automationList}}
			},
		},
		{
			name:  "排名",
			enter: func(s *Shell) { s.NavTo(PanelRankings) },
			methods: func(c *perfCounters) []perfMethod {
				return []perfMethod{
					{"Rankings.ListKeywords", &c.rankKeywords},
					{"Rankings.RecentPairs", &c.rankPairs},
				}
			},
		},
		{
			name:  "知识库/文档资料",
			enter: kb(0),
			methods: func(c *perfCounters) []perfMethod {
				return []perfMethod{
					{"Documents.ListKnowledgeBases", &c.kbList},
					{"Documents.CountByCategory", &c.kbCount},
					{"Documents.List", &c.documentList},
				}
			},
		},
		{
			name:  "知识库/知识 Wiki",
			enter: kb(2),
			methods: func(c *perfCounters) []perfMethod {
				return []perfMethod{
					{"Documents.ListKnowledgeBases", &c.kbList},
					{"Documents.Wiki", &c.kbWiki},
				}
			},
		},
		{
			name:  "知识库/记忆笔记",
			enter: kb(3),
			methods: func(c *perfCounters) []perfMethod {
				return []perfMethod{{"Memory.Search", &c.memorySearch}}
			},
		},
		{
			name:  "Skills",
			enter: func(s *Shell) { s.NavTo(PanelSkills) },
			methods: func(c *perfCounters) []perfMethod {
				return []perfMethod{{"Skills.ListSkills", &c.skillsList}}
			},
		},
		{
			name:  "设置",
			enter: func(s *Shell) { s.NavTo(PanelSettings) },
			methods: func(c *perfCounters) []perfMethod {
				return []perfMethod{{"Settings.LoadSettings", &c.settingsLoad}}
			},
		},
	}
}

// TestRenderNoPerFrameIO 是任务书 WP-02 的验收闸门：
// 各核心面板就绪后连续渲染 30 帧，相关数据源方法的调用次数差值必须为 0。
// 改造未完成时本用例会是红的——失败行即改造前每 30 帧的真实调用次数基线。
func TestRenderNoPerFrameIO(t *testing.T) {
	s, tt, c := newPerfFixture(t)
	waitCurrentSite(t, s, tt)

	for _, panel := range perfPanels() {
		panel := panel
		t.Run(panel.name, func(t *testing.T) {
			panel.enter(s)
			// 让首帧触发的后台加载跑完，再开始采样窗口。
			base := settleCounts(t, tt, c, panel.name)
			for i := 0; i < perfFrames; i++ {
				tt.Frame()
			}
			after := c.sample()
			methods := panel.methods(c)
			t.Logf("面板 %s 的 30 帧调用次数：%s", panel.name, formatDeltas(methods, base, after))
			for _, method := range methods {
				if n := after[method.name] - base[method.name]; n != 0 {
					t.Errorf("面板 %s 在 30 帧内调用了 %s %d 次", panel.name, method.name, n)
				}
			}
		})
	}
}
