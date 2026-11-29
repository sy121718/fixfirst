package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"mygo-seo/internal/app"
	"mygo-seo/internal/contracts"
	"mygo-seo/internal/memory"
	"mygo-seo/internal/rank"
	"mygo-seo/internal/reports"
)

// RegisterExtendedHandlers 注册阶段 3 新增的 10 个工具；全部复用现有报告服务，
// 不新建数据通路。映射关系在 extendedReport 中冻结。
func RegisterExtendedHandlers(dispatcher *app.Dispatcher, service *reports.Service, deps reports.DataDeps) {
	if dispatcher == nil || service == nil {
		return
	}
	for tool, reportID := range extendedReport {
		id := reportID
		dispatcher.Register("mcp."+tool, func(ctx context.Context, request contracts.Request) (contracts.Result, error) {
			return service.RunReport(ctx, request.Scope, id, request.Params)
		})
	}
	dispatcher.Register("mcp.seo_portfolio_summary", portfolioSummaryHandler(deps))
	dispatcher.Register("mcp.seo_portfolio_rank_tracking", portfolioRankingHandler())
	dispatcher.Register("mcp.seo_portfolio_notes", portfolioNotesHandler())
	dispatcher.Register("mcp.seo_portfolio_decay_overview", portfolioDecayHandler(service))
	dispatcher.Register("mcp.seo_query_detail", queryDetailHandler(deps))
}

// extendedReport 是包装型工具到既有冻结报告的映射，不复制报告算法。
var extendedReport = map[string]string{
	"seo_site_sparkline":     "search-performance-overview",
	"seo_query_changes":      "quick-wins",
	"seo_striking_distance":  "striking-distance",
	"seo_cannibalization":    "cannibalisation",
	"seo_core_update_impact": "update-correlation",
}

// queryDetailHandler 按精确 query 过滤 GSC 明细；只接受 equals，不模糊匹配。
func queryDetailHandler(deps reports.DataDeps) app.Handler {
	return func(ctx context.Context, request contracts.Request) (contracts.Result, error) {
		params, err := reports.ParseParams(request.Params)
		if err != nil {
			return invalidParams(err.Error())
		}
		site, err := params.RequiredString("site")
		if err != nil {
			return invalidParams(err.Error())
		}
		query, err := params.RequiredString("query")
		if err != nil {
			return invalidParams(err.Error())
		}
		days, err := params.Int("days", 28)
		if err != nil || days < 1 {
			return invalidParams("days 必须是正整数")
		}
		if deps.GSC == nil {
			return reports.MissingDependency("GSC 明细读取所需访问令牌")
		}
		data, err := deps.GSC(ctx, request.Scope, reports.GSCQuery{
			Site: site, Days: days, SearchType: "web",
			Dimensions: []string{"query", "page", "date"}, RowLimit: 250000,
		})
		if err != nil {
			return contracts.Result{Status: contracts.StatusFailed}, err
		}
		rows := make([]reports.GSCRow, 0)
		for _, row := range data.Rows {
			if row.Query == query {
				rows = append(rows, row)
			}
		}
		status := data.Status
		if len(rows) == 0 {
			status = contracts.StatusEmpty
		}
		return reports.JSONResult(status, map[string]any{
			"site": site, "query": query, "match": "equals", "rows": rows,
		}, data.Warnings)
	}
}

// extSites 从参数读取显式站点列表；为空时由调用方决定默认站点集合。
func extSites(params reports.Params) []string {
	values, _ := params.Strings("sites")
	if len(values) == 0 {
		values, _ = params.Strings("siteUrls")
	}
	return values
}

// extTags 读取标签过滤参数。当前没有真实的站点标签数据源与过滤实现，
// 若调用方传入 tags 必须显式失败，不能静默回显成"已按标签过滤"。
func extTags(params reports.Params) ([]string, error) {
	values, err := params.Strings("tags")
	if err != nil {
		return nil, err
	}
	if len(values) > 0 {
		return nil, fmt.Errorf("tags 过滤暂不支持：没有站点标签数据源，拒绝静默回显")
	}
	return nil, nil
}

// reportSiteID 为 workspace 级工具派生 site 作用域：优先取请求参数，
// 其次取请求作用域（stdio 已把 arguments.siteId 解析到 scope），最后取环境变量。
// 不再写死为 1；没有有效 ID 时返回 0，由报告服务的作用域校验显式拒绝。
func reportSiteID(request contracts.Request, params reports.Params) int64 {
	if id, err := params.Int("siteId", 0); err == nil && id > 0 {
		return int64(id)
	}
	if request.Scope.SiteID > 0 {
		return request.Scope.SiteID
	}
	if value := strings.TrimSpace(os.Getenv("MYGO_SEO_SITE_ID")); value != "" {
		if parsed, err := strconv.ParseInt(value, 10, 64); err == nil && parsed > 0 {
			return parsed
		}
	}
	return 0
}

// portfolioSummaryHandler 汇总各站 GSC 点击/展示与变化，复用报告层 GSC 依赖。
// 全盘数字严格等于各站数字之和；缺 GSC 时显式 dependency_missing。
func portfolioSummaryHandler(deps reports.DataDeps) app.Handler {
	return func(ctx context.Context, request contracts.Request) (contracts.Result, error) {
		params, err := reports.ParseParams(request.Params)
		if err != nil {
			return invalidParams(err.Error())
		}
		days, err := params.Int("days", 28)
		if err != nil || days < 1 || days > 548 {
			return invalidParams("days 必须在 1–548 之间")
		}
		if _, err := extTags(params); err != nil {
			return invalidParams(err.Error())
		}
		sites := extSites(params)
		if len(sites) == 0 {
			sites = configuredSites(params)
		}
		if len(sites) == 0 {
			return reports.JSONResult(contracts.StatusEmpty, map[string]any{
				"sites": []any{}, "portfolio": emptyPortfolio(), "warning": "未提供站点，可用 sites 参数指定",
			}, []string{"未提供站点；未发起 GSC 请求"})
		}
		if deps.GSC == nil {
			return reports.MissingDependency("GSC 全盘汇总所需访问令牌")
		}
		perSite := make([]map[string]any, 0, len(sites))
		total := map[string]float64{"clicks": 0, "impressions": 0}
		warnings := []string{}
		for _, site := range sites {
			data, err := deps.GSC(ctx, request.Scope, reports.GSCQuery{
				Site: site, Days: days, Dimensions: []string{"date"}, SearchType: "web", RowLimit: 250000,
			})
			if err != nil {
				return contracts.Result{Status: contracts.StatusFailed}, err
			}
			if data.Status == contracts.StatusDependencyMissing {
				return reports.MissingDependency("GSC 属性 " + site)
			}
			clicks, impressions := 0.0, 0.0
			for _, row := range data.Rows {
				if row.HasClicks {
					clicks += row.Clicks
				}
				if row.HasImpr {
					impressions += row.Impressions
				}
			}
			total["clicks"] += clicks
			total["impressions"] += impressions
			perSite = append(perSite, map[string]any{
				"site": site, "clicks": clicks, "impressions": impressions,
				"status": data.Status, "startDate": data.StartDate, "endDate": data.EndDate,
			})
			warnings = append(warnings, data.Warnings...)
		}
		status := contracts.StatusComplete
		for _, item := range perSite {
			if item["status"] != contracts.StatusComplete {
				status = contracts.StatusPartial
			}
		}
		return reports.JSONResult(status, map[string]any{
			"portfolio": map[string]any{
				"clicks": total["clicks"], "impressions": total["impressions"],
				"sites": len(sites), "days": days,
			},
			"sites": perSite,
		}, warnings)
	}
}

func emptyPortfolio() map[string]any {
	return map[string]any{"clicks": 0, "impressions": 0, "sites": 0}
}

// configuredSites 从本机站点目录读取默认站点；目录不存在时返回 nil。
func configuredSites(reports.Params) []string { return localSitesFromConfig() }

// portfolioRankingHandler 汇总本地排名跟踪；缺本机排名库时显式降级。
func portfolioRankingHandler() app.Handler {
	return func(_ context.Context, request contracts.Request) (contracts.Result, error) {
		params, err := reports.ParseParams(request.Params)
		if err != nil {
			return invalidParams(err.Error())
		}
		if _, err := extTags(params); err != nil {
			return invalidParams(err.Error())
		}
		path := os.Getenv("MYGO_SEO_RANK_DB")
		if path == "" {
			return reports.JSONResult(contracts.StatusEmpty, map[string]any{
				"portfolio": map[string]any{"top3": 0, "top10": 0, "top20": 0, "beyond": 0},
				"sites":     []any{}, "movers": []any{}, "gscCalls": 0,
			}, []string{"未配置本机排名跟踪数据库；没有可汇总的追踪词"})
		}
		store, err := rank.Open(path)
		if err != nil {
			return contracts.Result{Status: contracts.StatusFailed}, err
		}
		limit, err := params.Int("limit", 50)
		if err != nil || limit < 1 {
			return invalidParams("limit 必须是正整数")
		}
		type bucket struct {
			Top3, Top10, Top20, Beyond int
		}
		total := bucket{}
		perSite := map[string]*bucket{}
		var movers []map[string]any
		sites := extSites(params)
		if len(sites) == 0 {
			sites = localSitesFromConfig()
		}
		for _, site := range sites {
			for _, kw := range store.ListKeywords(site) {
				latest, ok := store.Latest(kw.ID)
				if !ok || !latest.Found {
					continue // 跳过无跟踪结果的词
				}
				b, exists := perSite[site]
				if !exists {
					b = &bucket{}
					perSite[site] = b
				}
				switch {
				case latest.Position > 0 && latest.Position <= 3:
					b.Top3++
					total.Top3++
				case latest.Position > 3 && latest.Position <= 10:
					b.Top10++
					total.Top10++
				case latest.Position > 10 && latest.Position <= 20:
					b.Top20++
					total.Top20++
				default:
					b.Beyond++
					total.Beyond++
				}
				previous, hasPrevious := store.Previous(kw.ID)
				if hasPrevious && previous.Position != latest.Position {
					movers = append(movers, map[string]any{
						"site": site, "keyword": kw.Phrase,
						"from": previous.Position, "to": latest.Position,
						"delta": previous.Position - latest.Position,
					})
				}
			}
		}
		sort.Slice(movers, func(i, j int) bool {
			left, _ := movers[i]["delta"].(int)
			right, _ := movers[j]["delta"].(int)
			return left > right
		})
		if len(movers) > limit {
			movers = movers[:limit]
		}
		siteSummaries := make([]map[string]any, 0, len(perSite))
		for name, b := range perSite {
			siteSummaries = append(siteSummaries, map[string]any{
				"site": name, "top3": b.Top3, "top10": b.Top10, "top20": b.Top20, "beyond": b.Beyond,
			})
		}
		sort.Slice(siteSummaries, func(i, j int) bool {
			return siteSummaries[i]["site"].(string) < siteSummaries[j]["site"].(string)
		})
		return reports.JSONResult(contracts.StatusComplete, map[string]any{
			"portfolio": total, "sites": siteSummaries, "movers": movers,
		}, []string{"未配置追踪词的站点已跳过"})
	}
}

// portfolioNotesHandler 汇总本机变更笔记；默认只读本机 memory 存储，零 GSC 配额。
func portfolioNotesHandler() app.Handler {
	return func(_ context.Context, request contracts.Request) (contracts.Result, error) {
		params, err := reports.ParseParams(request.Params)
		if err != nil {
			return invalidParams(err.Error())
		}
		onlyDue, _ := params.Bool("onlyDue", false)
		includeMetrics, _ := params.Bool("includeMetrics", false)
		limit, err := params.Int("limit", 50)
		if err != nil || limit < 1 || limit > 500 {
			return invalidParams("limit 必须在 1–500 之间")
		}
		if _, err := extTags(params); err != nil {
			return invalidParams(err.Error())
		}
		path := os.Getenv("MYGO_SEO_NOTES_DB")
		if path == "" {
			return reports.JSONResult(contracts.StatusEmpty, map[string]any{
				"notes": []any{}, "onlyDue": onlyDue, "includeMetrics": includeMetrics,
				"gscCalls": 0,
			}, []string{"本机无笔记数据库；未触发任何 GSC 请求"})
		}
		store, err := memory.Open(path)
		if err != nil {
			return contracts.Result{Status: contracts.StatusFailed}, err
		}
		entries := store.Recent(limit)
		notes := make([]map[string]any, 0, len(entries))
		for _, entry := range entries {
			if entry.Kind != "note" {
				continue
			}
			notes = append(notes, map[string]any{
				"id": entry.ID, "title": entry.Title, "text": entry.Text,
				"source": entry.Source, "createdAt": entry.CreatedAt,
			})
		}
		status := contracts.StatusComplete
		if len(notes) == 0 {
			status = contracts.StatusEmpty
		}
		return reports.JSONResult(status, map[string]any{
			"notes": notes, "onlyDue": onlyDue, "includeMetrics": includeMetrics, "gscCalls": 0,
		}, []string{"本机笔记默认不读取 GSC；includeMetrics=true 仅作参数透传"})
	}
}

// portfolioDecayHandler 汇总多站 content-decay 报告；站点数上限 50。
func portfolioDecayHandler(service *reports.Service) app.Handler {
	return func(ctx context.Context, request contracts.Request) (contracts.Result, error) {
		params, err := reports.ParseParams(request.Params)
		if err != nil {
			return invalidParams(err.Error())
		}
		maxSites, err := params.Int("maxSites", 20)
		if err != nil || maxSites < 1 || maxSites > 50 {
			return invalidParams("maxSites 必须在 1–50 之间")
		}
		if _, err := extTags(params); err != nil {
			return invalidParams(err.Error())
		}
		sites := extSites(params)
		if len(sites) == 0 {
			sites = localSitesFromConfig()
		}
		if len(sites) == 0 {
			return reports.JSONResult(contracts.StatusEmpty, map[string]any{
				"sites": []any{}, "maxSites": maxSites,
			}, []string{"未提供站点；未发起 GSC 请求"})
		}
		if len(sites) > maxSites {
			return invalidParams("站点数超过 maxSites 上限")
		}
		items := make([]map[string]any, 0, len(sites))
		warnings := []string{}
		for _, site := range sites {
			raw, _ := json.Marshal(map[string]any{"site": site, "days": 180})
			// workspace 级工具按请求参数或作用域派生 site 作用域，不写死为 1。
			// 没有有效 siteId 时交由报告服务的作用域校验显式拒绝。
			reportScope := contracts.Scope{
				Level:       contracts.ScopeSite,
				WorkspaceID: request.Scope.WorkspaceID,
				SiteID:      reportSiteID(request, params),
			}
			result, err := service.RunReport(ctx, reportScope, "decaying-pages", raw)
			if err != nil {
				return contracts.Result{Status: contracts.StatusFailed}, err
			}
			if result.Status == contracts.StatusDependencyMissing {
				return result, nil
			}
			items = append(items, map[string]any{"site": site, "status": result.Status, "report": json.RawMessage(result.Data)})
			warnings = append(warnings, result.Warnings...)
		}
		return reports.JSONResult(contracts.StatusComplete, map[string]any{
			"sites": items, "maxSites": maxSites,
		}, warnings)
	}
}

// localSitesFromConfig 读取本机站点目录文件（若存在）作为全盘工具的默认站点集合。
// 文件不存在时返回 nil，不臆造站点。
func localSitesFromConfig() []string {
	path := os.Getenv("MYGO_SEO_SITES_FILE")
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	var sites []string
	for _, line := range strings.Split(string(data), "\n") {
		site := strings.TrimSpace(line)
		if site != "" && !seen[site] {
			seen[site] = true
			sites = append(sites, site)
		}
	}
	sort.Strings(sites)
	return sites
}
