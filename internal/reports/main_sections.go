package reports

// 本文件实现主报告的 7 个自定义 section（非报告型）：
// overview、ai-queries、image-search、bing、issues、progress、teardown。
// 数据只来自 reports.DataDeps；nil 依赖返回 dependency_missing，缺失指标不写成 0。
// 其余 8 个 section 仍映射到 28 报告中的处理器（见 sections.go）。

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/crawl"
	"mygo-seo/internal/providers"
)

func init() {
	AddSectionRegistrar(registerMainSections)
}

// registerMainSections 注册 7 个自定义 section 处理器。
func registerMainSections(runner *SectionRunner, deps DataDeps) {
	runner.Register("overview", mainsecOverviewHandler(deps))
	runner.Register("ai-queries", mainsecAIQueriesHandler(deps))
	runner.Register("image-search", mainsecImageSearchHandler(deps))
	runner.Register("bing", mainsecBingHandler(deps))
	runner.Register("issues", mainsecIssuesHandler(deps))
	runner.Register("progress", mainsecProgressHandler(deps))
	runner.Register("teardown", mainsecTeardownHandler(deps))
}

// ---------- 通用结构与工具 ----------

// mainsecRange 是 section 使用的日期窗口。
type mainsecRange struct {
	StartDate string `json:"startDate"`
	EndDate   string `json:"endDate"`
}

// mainsecBase 是各 section 共用的输出字段；dataStatus 只描述数据完整性。
type mainsecBase struct {
	Section     string         `json:"section"`
	Site        string         `json:"site"`
	GeneratedAt string         `json:"generatedAt"`
	Range       mainsecRange   `json:"range"`
	RangeDays   int            `json:"rangeDays,omitempty"`
	DataStatus  string         `json:"dataStatus"`
	Evidence    []string       `json:"evidence"`
	Findings    map[string]any `json:"findings"`
	Caveats     []string       `json:"caveats"`
	Provenance  map[string]any `json:"provenance"`
	Warnings    []string       `json:"warnings,omitempty"`
}

// mainsecBaseFields 组装公共字段。
func mainsecBaseFields(section, site string, now time.Time, rng mainsecRange, days int, status string,
	evidence []string, findings map[string]any, caveats []string, provenance map[string]any,
	warnings []string) mainsecBase {
	if evidence == nil {
		evidence = []string{}
	}
	if findings == nil {
		findings = map[string]any{"dataStatus": status}
	}
	if caveats == nil {
		caveats = []string{}
	}
	if provenance == nil {
		provenance = map[string]any{}
	}
	provenance["section"] = section
	provenance["generatedAt"] = now.UTC().Format(time.RFC3339)
	return mainsecBase{
		Section:     section,
		Site:        site,
		GeneratedAt: now.UTC().Format(time.RFC3339),
		Range:       rng,
		RangeDays:   days,
		DataStatus:  status,
		Evidence:    evidence,
		Findings:    findings,
		Caveats:     caveats,
		Provenance:  provenance,
		Warnings:    warnings,
	}
}

// mainsecResultStatus 把 dataStatus 映射为契约 Status。
func mainsecResultStatus(dataStatus string) string {
	switch dataStatus {
	case "empty":
		return contracts.StatusEmpty
	case "partial", "unavailable":
		return contracts.StatusPartial
	case contracts.StatusDependencyMissing:
		return contracts.StatusDependencyMissing
	default:
		return contracts.StatusComplete
	}
}

// mainsecEmit 包装统一 Result；dataStatus 与契约状态分开表达。
func mainsecEmit(dataStatus string, data any, warnings []string) (contracts.Result, error) {
	return JSONResult(mainsecResultStatus(dataStatus), data, warnings)
}

// mainsecInvalidParams 构造统一非法参数错误。
func mainsecInvalidParams(message string) (contracts.Result, error) {
	return contracts.Result{Status: contracts.StatusFailed}, &contracts.Error{
		Code:    contracts.CodeInvalidParams,
		Message: message,
	}
}

// mainsecParamsSite 解析参数并读取必填 site。
func mainsecParamsSite(raw json.RawMessage) (Params, string, error) {
	params, err := ParseParams(raw)
	if err != nil {
		return nil, "", err
	}
	site, err := params.RequiredString("site")
	if err != nil {
		return nil, "", err
	}
	return params, site, nil
}

// mainsecDays 读取天数参数；非法时返回错误。
func mainsecDays(params Params, fallback int) (int, error) {
	days, err := params.Int("days", fallback)
	if err != nil {
		return 0, err
	}
	if days <= 0 {
		days = fallback
	}
	return days, nil
}

// mainsecRefresh 读取 refresh 参数。
func mainsecRefresh(params Params) (bool, error) {
	return params.Bool("refresh", false)
}

// mainsecFinalRange 计算 GSC final 数据窗口。
func mainsecFinalRange(days int, now time.Time) mainsecRange {
	rng, err := providers.FinalDateRange(days, now, providers.GoogleLocation())
	if err != nil {
		return mainsecRange{}
	}
	return mainsecRange{StartDate: rng.StartDate, EndDate: rng.EndDate}
}

// mainsecShiftDate 按日历天平移 YYYY-MM-DD。
func mainsecShiftDate(date string, days int) string {
	parsed, err := time.Parse("2006-01-02", date)
	if err != nil {
		return date
	}
	return parsed.AddDate(0, 0, days).Format("2006-01-02")
}

// mainsecPreviousRange 返回紧邻当前窗口之前的等长窗口。
func mainsecPreviousRange(rng mainsecRange, days int) mainsecRange {
	if days <= 0 {
		days = 28
	}
	end := mainsecShiftDate(rng.StartDate, -1)
	return mainsecRange{StartDate: mainsecShiftDate(end, -(days - 1)), EndDate: end}
}

// mainsecRound 保留固定小数位。
func mainsecRound(value float64, digits int) float64 {
	factor := math.Pow(10, float64(digits))
	return math.Round(value*factor) / factor
}

// mainsecPct 计算相对变化百分比；基数为 0 时返回 nil（未知），不写成 0。
func mainsecPct(current, previous float64) *float64 {
	if previous <= 0 {
		return nil
	}
	value := mainsecRound((current-previous)/previous*100, 1)
	return &value
}

// mainsecMergeStatus 合并多个完整性状态；partial/missing 不混为 complete。
func mainsecMergeStatus(statuses ...string) string {
	result := contracts.StatusComplete
	allEmpty := len(statuses) > 0
	for _, status := range statuses {
		switch status {
		case contracts.StatusDependencyMissing:
			return contracts.StatusDependencyMissing
		case contracts.StatusFailed:
			return contracts.StatusFailed
		case contracts.StatusPartial:
			result = contracts.StatusPartial
		case contracts.StatusEmpty:
		default:
			allEmpty = false
		}
	}
	if result == contracts.StatusComplete && allEmpty {
		return contracts.StatusEmpty
	}
	return result
}

// mainsecFetchGSC 执行一次 GSC 读取；调用方负责 nil 依赖判断。
func mainsecFetchGSC(ctx context.Context, deps DataDeps, scope contracts.Scope, site string, rng mainsecRange,
	dimensions []string, searchType string, rowLimit int, refresh bool) (GSCData, error) {
	return deps.GSC(ctx, scope, GSCQuery{
		Site:        site,
		StartDate:   rng.StartDate,
		EndDate:     rng.EndDate,
		Dimensions:  dimensions,
		SearchType:  searchType,
		Aggregation: "auto",
		RowLimit:    rowLimit,
		Refresh:     refresh,
	})
}

// mainsecTotalsOf 把数据汇总为总计；缺失指标按未提供处理。
func mainsecTotalsOf(rows []GSCRow) (clicks, impressions, ctr, position float64, hasClicks, hasImpr bool) {
	for _, row := range rows {
		if row.HasClicks {
			clicks += row.Clicks
			hasClicks = true
		}
		if row.HasImpr {
			impressions += row.Impressions
			hasImpr = true
		}
		if row.HasPosition && row.HasImpr && row.Impressions > 0 {
			position += row.Position * row.Impressions
		}
	}
	if hasImpr && impressions > 0 {
		ctr = clicks / impressions
		position = position / impressions
	}
	return
}

// ---------- overview ----------

// mainsecSearchType 是 overview 中逐类型的读数；缺失类型不写 0。
type mainsecSearchType struct {
	SearchType  string   `json:"searchType"`
	Available   bool     `json:"available"`
	Status      string   `json:"status"`
	Clicks      *float64 `json:"clicks,omitempty"`
	Impressions *float64 `json:"impressions,omitempty"`
	CTR         *float64 `json:"ctr,omitempty"`
	Position    *float64 `json:"position,omitempty"`
	Reason      string   `json:"reason,omitempty"`
}

// mainsecTopRow 是顶部页面/查询的当前与上一周期对照。
type mainsecTopRow struct {
	Key                    string   `json:"-"`
	Page                   string   `json:"page,omitempty"`
	Query                  string   `json:"query,omitempty"`
	Clicks                 float64  `json:"clicks"`
	Impressions            float64  `json:"impressions"`
	Position               *float64 `json:"position,omitempty"`
	PreviousClicks         *float64 `json:"previousClicks,omitempty"`
	PreviousImpressions    *float64 `json:"previousImpressions,omitempty"`
	ClicksChange           *float64 `json:"clicksChange,omitempty"`
	ImpressionsChangeValue *float64 `json:"impressionsChange,omitempty"`
}

// mainsecOverviewData 是 overview 的输出。
type mainsecOverviewData struct {
	mainsecBase
	ComparisonRange mainsecRange        `json:"comparisonRange"`
	Totals          map[string]any      `json:"totals"`
	Change          map[string]any      `json:"change"`
	SearchTypes     []mainsecSearchType `json:"searchTypes"`
	TopPages        []mainsecTopRow     `json:"topPages"`
	TopQueries      []mainsecTopRow     `json:"topQueries"`
	Analytics       map[string]any      `json:"analytics,omitempty"`
}

// mainsecOverviewHandler 汇总当前/上一周期 web 总计、逐类型读数与顶部页面/查询。
func mainsecOverviewHandler(deps DataDeps) Handler {
	return func(ctx context.Context, scope contracts.Scope, raw json.RawMessage) (contracts.Result, error) {
		if deps.GSC == nil {
			return MissingDependency("GSC")
		}
		params, site, err := mainsecParamsSite(raw)
		if err != nil {
			return mainsecInvalidParams(err.Error())
		}
		days, err := mainsecDays(params, 28)
		if err != nil {
			return mainsecInvalidParams(err.Error())
		}
		refresh, err := mainsecRefresh(params)
		if err != nil {
			return mainsecInvalidParams(err.Error())
		}
		now := deps.NowOr()
		rng := mainsecFinalRange(days, now)
		before := mainsecPreviousRange(rng, days)

		currentTotal, err := mainsecFetchGSC(ctx, deps, scope, site, rng, nil, "web", 1, refresh)
		if err != nil {
			return contracts.Result{Status: contracts.StatusFailed}, err
		}
		previousTotal, err := mainsecFetchGSC(ctx, deps, scope, site, before, nil, "web", 1, refresh)
		if err != nil {
			return contracts.Result{Status: contracts.StatusFailed}, err
		}
		pagesNow, err := mainsecFetchGSC(ctx, deps, scope, site, rng, []string{"page"}, "web", 5000, refresh)
		if err != nil {
			return contracts.Result{Status: contracts.StatusFailed}, err
		}
		pagesBefore, err := mainsecFetchGSC(ctx, deps, scope, site, before, []string{"page"}, "web", 5000, refresh)
		if err != nil {
			return contracts.Result{Status: contracts.StatusFailed}, err
		}
		queriesNow, err := mainsecFetchGSC(ctx, deps, scope, site, rng, []string{"query"}, "web", 5000, refresh)
		if err != nil {
			return contracts.Result{Status: contracts.StatusFailed}, err
		}
		queriesBefore, err := mainsecFetchGSC(ctx, deps, scope, site, before, []string{"query"}, "web", 5000, refresh)
		if err != nil {
			return contracts.Result{Status: contracts.StatusFailed}, err
		}

		curClicks, curImpr, curCTR, curPos, _, _ := mainsecTotalsOf(currentTotal.Rows)
		prevClicks, prevImpr, prevCTR, prevPos, _, _ := mainsecTotalsOf(previousTotal.Rows)
		totals := map[string]any{
			"clicks":              curClicks,
			"impressions":         curImpr,
			"ctr":                 mainsecRound(curCTR, 4),
			"position":            mainsecRound(curPos, 1),
			"previousClicks":      prevClicks,
			"previousImpressions": prevImpr,
			"previousCtr":         mainsecRound(prevCTR, 4),
			"previousPosition":    mainsecRound(prevPos, 1),
		}
		change := map[string]any{
			"clicks":         curClicks - prevClicks,
			"impressions":    curImpr - prevImpr,
			"position":       mainsecRound(curPos-prevPos, 1),
			"clicksPct":      mainsecPct(curClicks, prevClicks),
			"impressionsPct": mainsecPct(curImpr, prevImpr),
		}

		statuses := []string{currentTotal.Status, previousTotal.Status, pagesNow.Status, queriesNow.Status}
		searchTypes := []mainsecSearchType{{
			SearchType: "web", Available: true, Status: currentTotal.Status,
			Clicks: mainsecFloatPtr(curClicks), Impressions: mainsecFloatPtr(curImpr),
			CTR: mainsecFloatPtr(mainsecRound(curCTR, 4)), Position: mainsecFloatPtr(mainsecRound(curPos, 1)),
		}}
		warnings := append([]string(nil), currentTotal.Warnings...)
		for _, searchType := range []string{"image", "video", "news", "discover", "googleNews"} {
			entry := mainsecSearchType{SearchType: searchType}
			data, fetchErr := mainsecFetchGSC(ctx, deps, scope, site, rng, nil, searchType, 1, refresh)
			switch {
			case fetchErr != nil:
				entry.Available = false
				entry.Status = "unavailable"
				entry.Reason = fmt.Sprintf("%s 搜索类型读取失败：%v；保持未采集，不按 0 计算", searchType, fetchErr)
				statuses = append(statuses, contracts.StatusPartial)
				warnings = append(warnings, entry.Reason)
			case data.Status == contracts.StatusDependencyMissing:
				entry.Available = false
				entry.Status = contracts.StatusDependencyMissing
				entry.Reason = fmt.Sprintf("%s 搜索类型缺少连接或权限；保持未采集，不按 0 计算", searchType)
				statuses = append(statuses, contracts.StatusPartial)
			case len(data.Rows) == 0:
				entry.Available = true
				entry.Status = "empty"
				entry.Reason = fmt.Sprintf("%s 在窗口内没有返回行；这不等于已确认为 0，仅表示 GSC 未返回数据", searchType)
			default:
				clicks, impr, ctr, pos, hasClicks, hasImpr := mainsecTotalsOf(data.Rows)
				entry.Available = true
				entry.Status = data.Status
				if hasClicks {
					entry.Clicks = mainsecFloatPtr(clicks)
				}
				if hasImpr {
					entry.Impressions = mainsecFloatPtr(impr)
					entry.CTR = mainsecFloatPtr(mainsecRound(ctr, 4))
					entry.Position = mainsecFloatPtr(mainsecRound(pos, 1))
				}
				statuses = append(statuses, data.Status)
			}
			searchTypes = append(searchTypes, entry)
		}

		dataStatus := mainsecMergeStatus(statuses...)
		if len(currentTotal.Rows) == 0 && dataStatus == contracts.StatusComplete {
			dataStatus = "empty"
		}

		report := mainsecOverviewData{
			mainsecBase: mainsecBaseFields("overview", site, now, rng, days, dataStatus,
				[]string{
					fmt.Sprintf("GSC web 总计：%s 至 %s；对照窗口 %s 至 %s。", rng.StartDate, rng.EndDate, before.StartDate, before.EndDate),
					fmt.Sprintf("顶部页面 %d 条、顶部查询 %d 条（各最多 5000 行）。", len(pagesNow.Rows), len(queriesNow.Rows)),
				},
				map[string]any{
					"dataStatus": dataStatus,
					"totals":     totals,
				},
				[]string{
					"无维度的总计包含 Search Console 因隐私隐藏的查询；顶部页面/查询只覆盖各周期前 5000 行。",
					"image/video/news/discover/googleNews 逐类型展示；读取失败或未返回时标注 unavailable/empty，不写成 0。",
					"GA4 sessions 为可选数据；未配置时本 section 不引入 GA4。",
				},
				map[string]any{
					"sources": []string{"google.gsc.search-analytics"},
					"method":  "current_vs_previous_final_range",
				},
				warnings),
			ComparisonRange: before,
			Totals:          totals,
			Change:          change,
			SearchTypes:     searchTypes,
			TopPages:        mainsecCompareRows(pagesNow.Rows, pagesBefore.Rows, true, 15),
			TopQueries:      mainsecCompareRows(queriesNow.Rows, queriesBefore.Rows, false, 15),
		}

		if deps.GA4 != nil {
			if property, _ := params.String("property"); property != "" {
				ga, gaErr := deps.GA4(ctx, scope, GA4Query{
					Property:   property,
					StartDate:  rng.StartDate,
					EndDate:    rng.EndDate,
					Dimensions: []string{"date"},
					Limit:      1000,
					Refresh:    refresh,
				})
				if gaErr != nil {
					report.Caveats = append(report.Caveats, "GA4 已配置但读取失败："+gaErr.Error()+"；sessions 保持未采集，不写成 0。")
				} else {
					var sessions float64
					var hasSessions bool
					for _, row := range ga.Rows {
						if row.Sessions > 0 || row.LandingPage != "" || row.Date != "" {
							sessions += row.Sessions
							hasSessions = true
						}
					}
					analytics := map[string]any{
						"status":   ga.Status,
						"property": property,
					}
					if hasSessions {
						analytics["sessions"] = sessions
					}
					report.Analytics = analytics
				}
			} else {
				report.Caveats = append(report.Caveats, "GA4 已配置但未提供 property 参数，未引入 sessions。")
			}
		}

		return mainsecEmit(dataStatus, report, report.Warnings)
	}
}

// floatPtr 返回浮点指针。
func mainsecFloatPtr(value float64) *float64 {
	return &value
}

// mainsecCompareRows 生成按点击数排序的顶部行，并附上一周期对照。
func mainsecCompareRows(current, previous []GSCRow, byPage bool, limit int) []mainsecTopRow {
	previousByKey := make(map[string]GSCRow, len(previous))
	for _, row := range previous {
		key := row.Page
		if !byPage {
			key = row.Query
		}
		previousByKey[mainsecRowKey(key, byPage)] = row
	}
	rows := make([]mainsecTopRow, 0, len(current))
	for _, row := range current {
		key := row.Page
		label := row.Page
		if !byPage {
			key = row.Query
			label = row.Query
		}
		if strings.TrimSpace(key) == "" {
			continue
		}
		entry := mainsecTopRow{
			Key:         key,
			Clicks:      row.Clicks,
			Impressions: row.Impressions,
		}
		if row.HasPosition {
			position := mainsecRound(row.Position, 1)
			entry.Position = &position
		}
		if byPage {
			entry.Page = label
		} else {
			entry.Query = label
		}
		if earlier, ok := previousByKey[mainsecRowKey(key, byPage)]; ok {
			previousClicks := earlier.Clicks
			previousImpressions := earlier.Impressions
			clicksChange := row.Clicks - previousClicks
			impressionsChange := row.Impressions - previousImpressions
			entry.PreviousClicks = &previousClicks
			entry.PreviousImpressions = &previousImpressions
			entry.ClicksChange = &clicksChange
			entry.ImpressionsChangeValue = &impressionsChange
		}
		rows = append(rows, entry)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Clicks != rows[j].Clicks {
			return rows[i].Clicks > rows[j].Clicks
		}
		if rows[i].Impressions != rows[j].Impressions {
			return rows[i].Impressions > rows[j].Impressions
		}
		return rows[i].Key < rows[j].Key
	})
	if limit > 0 && len(rows) > limit {
		rows = rows[:limit]
	}
	return rows
}

// mainsecRowKey 归一化对照键。
func mainsecRowKey(value string, byPage bool) string {
	value = strings.TrimSpace(value)
	if byPage {
		return value
	}
	return strings.ToLower(value)
}

// ---------- ai-queries ----------

// mainsecAIKindDef 是一种 AI 形态查询的识别规则。
type mainsecAIKindDef struct {
	Kind        string
	Description string
	Pattern     *regexp.Regexp
}

// mainsecAIRules 按顺序匹配；第一条命中即定类（启发式，不是 Google 确认数据）。
var mainsecAIRules = []mainsecAIKindDef{
	{Kind: "agent_prompt", Description: "代理提示词形态，例如 search the web for", Pattern: regexp.MustCompile(`^(search the web for|browse the web|find sources)|do not invent|return the [0-9]+ most relevant|include source urls|context: location|do not include location|question: |reply only with|the model you are using`)},
	{Kind: "tracker", Description: "可见性工具探测，例如 my location is", Pattern: regexp.MustCompile(`\. ?my location is |\?\. ?my( |$)|^evaluate the .+ on `)},
	{Kind: "reply", Description: "裸回复，例如 yes 或 tell me more", Pattern: regexp.MustCompile(`^(yes|yeah|yep|ok|okay|sure|yes please|go on|continue|keep going|tell me more|why not|how so|really|exactly|show me|and then|thanks|thank you|got it|what else|anything else)[?!.,]*$`)},
	{Kind: "follow_up", Description: "对话式追问，例如 what about …", Pattern: regexp.MustCompile(`^(what|how) about .{1,40}$|^(and|so|ok so|okay so|but) (what|which|how|why) `)},
	{Kind: "operator", Description: "搜索操作符，例如 site:、before: 或 \"a\" or \"b\"", Pattern: regexp.MustCompile(`(^|\s)-?(site|before|after|intitle|inurl|intext|filetype):|"[^"]*" or "`)},
	{Kind: "chat", Description: "对话措辞，例如 can you 或 should i", Pattern: regexp.MustCompile(`\b(please|can you|could you|give me|show me|tell me|i want|i need|i have|i am|should i|do i need|is it worth|help me|walk me through)\b`)},
	{Kind: "long", Description: "十个及以上单词的长查询", Pattern: regexp.MustCompile(`^(\S+\s+){9,}\S+$`)},
}

// mainsecPronounRe 匹配代词。
var mainsecPronounRe = regexp.MustCompile(`\b(it|its|they|them|their|this|these|those)\b`)

// mainsecPronounTimeRe 匹配时间词，用于排除“this week”这类非指代用法。
var mainsecPronounTimeRe = regexp.MustCompile(`\b(this|these|those) (morning|evening|afternoon|night|day|date|week|weekend|month|year|time)\b`)

// mainsecPronounDummyRe 匹配时间、天气、距离等无先行词的 it。
var mainsecPronounDummyRe = regexp.MustCompile(`\bit (take|takes|took)\b.*\b(to|for)\b|\b(far|miles|km) (is|was) it (to|from|around|between)\b|\bis it (\S+ )?(safe|legal|illegal|possible|ok|okay|bad|good|better|best|hard|easy|normal|necessary|true|cheaper|rude|wise) (to|for|if)\b`)

// mainsecAIQueryKind 返回查询的启发式类型；不属于任何形态时返回空。
func mainsecAIQueryKind(query string) (string, string) {
	text := strings.ToLower(strings.TrimSpace(query))
	if text == "" {
		return "", ""
	}
	for _, rule := range mainsecAIRules {
		if rule.Pattern.MatchString(text) {
			return rule.Kind, rule.Description
		}
	}
	if len(strings.Fields(text)) < 10 && mainsecPronounRe.MatchString(text) &&
		!mainsecPronounTimeRe.MatchString(text) && !mainsecPronounDummyRe.MatchString(text) {
		return "pronoun", "未指明对象的代词，例如 how much is it，可能是对话中的追问"
	}
	return "", ""
}

// mainsecAIGroup 是一个查询形态分组。
type mainsecAIGroup struct {
	Kind                    string           `json:"kind"`
	Description             string           `json:"description"`
	Queries                 int              `json:"queries"`
	RepresentativeQuestions []string         `json:"representativeQuestions"`
	TopPages                []map[string]any `json:"topPages"`
	Impressions             float64          `json:"impressions"`
	Clicks                  float64          `json:"clicks"`
	Position                float64          `json:"position"`
}

// mainsecAIQueriesData 是 ai-queries 的输出。
type mainsecAIQueriesData struct {
	mainsecBase
	Summary map[string]any    `json:"summary"`
	Kinds   map[string]string `json:"kinds"`
	Groups  []mainsecAIGroup  `json:"groups"`
}

// mainsecAIQueriesHandler 基于 GSC query 行做启发式分组。
func mainsecAIQueriesHandler(deps DataDeps) Handler {
	return func(ctx context.Context, scope contracts.Scope, raw json.RawMessage) (contracts.Result, error) {
		if deps.GSC == nil {
			return MissingDependency("GSC")
		}
		params, site, err := mainsecParamsSite(raw)
		if err != nil {
			return mainsecInvalidParams(err.Error())
		}
		days, err := mainsecDays(params, 90)
		if err != nil {
			return mainsecInvalidParams(err.Error())
		}
		refresh, err := mainsecRefresh(params)
		if err != nil {
			return mainsecInvalidParams(err.Error())
		}
		now := deps.NowOr()
		rng := mainsecFinalRange(days, now)
		source, err := mainsecFetchGSC(ctx, deps, scope, site, rng, []string{"query", "page"}, "web", 25000, refresh)
		if err != nil {
			return contracts.Result{Status: contracts.StatusFailed}, err
		}

		type groupState struct {
			description string
			queries     map[string]float64
			pages       map[string]float64
			pageClicks  map[string]float64
			pagePos     map[string]float64
			impressions float64
			clicks      float64
			positionSum float64
			positionW   float64
		}
		groups := map[string]*groupState{}
		order := []string{}
		matched := 0
		for _, row := range source.Rows {
			if row.HasImpr && row.Impressions == 0 && !row.HasClicks {
				continue
			}
			kind, description := mainsecAIQueryKind(row.Query)
			if kind == "" {
				continue
			}
			matched++
			state, ok := groups[kind]
			if !ok {
				state = &groupState{
					description: description,
					queries:     map[string]float64{},
					pages:       map[string]float64{},
					pageClicks:  map[string]float64{},
					pagePos:     map[string]float64{},
				}
				groups[kind] = state
				order = append(order, kind)
			}
			state.queries[row.Query] += row.Impressions
			if row.Page != "" {
				state.pages[row.Page] += row.Impressions
				state.pageClicks[row.Page] += row.Clicks
				if row.HasPosition && row.Impressions > 0 {
					state.pagePos[row.Page] += row.Position * row.Impressions
				}
			}
			state.impressions += row.Impressions
			state.clicks += row.Clicks
			if row.HasPosition && row.Impressions > 0 {
				state.positionSum += row.Position * row.Impressions
				state.positionW += row.Impressions
			}
		}

		items := make([]mainsecAIGroup, 0, len(order))
		kinds := map[string]string{}
		var totalImpressions, totalClicks float64
		for _, kind := range order {
			state := groups[kind]
			questions := mainsecTopKeys(state.queries, 3)
			pageKeys := mainsecTopKeys(state.pages, 5)
			topPages := make([]map[string]any, 0, len(pageKeys))
			for _, page := range pageKeys {
				entry := map[string]any{
					"page":        page,
					"impressions": state.pages[page],
					"clicks":      state.pageClicks[page],
				}
				if state.pages[page] > 0 && state.pagePos[page] > 0 {
					entry["position"] = mainsecRound(state.pagePos[page]/state.pages[page], 1)
				}
				topPages = append(topPages, entry)
			}
			position := 0.0
			if state.positionW > 0 {
				position = mainsecRound(state.positionSum/state.positionW, 1)
			}
			kinds[kind] = state.description
			totalImpressions += state.impressions
			totalClicks += state.clicks
			items = append(items, mainsecAIGroup{
				Kind:                    kind,
				Description:             state.description,
				Queries:                 len(state.queries),
				RepresentativeQuestions: questions,
				TopPages:                topPages,
				Impressions:             state.impressions,
				Clicks:                  state.clicks,
				Position:                position,
			})
		}
		sort.SliceStable(items, func(i, j int) bool {
			if items[i].Impressions != items[j].Impressions {
				return items[i].Impressions > items[j].Impressions
			}
			return items[i].Kind < items[j].Kind
		})

		dataStatus := source.Status
		if len(source.Rows) == 0 {
			dataStatus = "empty"
		} else if matched == 0 && dataStatus == contracts.StatusComplete {
			dataStatus = "empty"
		}
		shareOfImpressions := any(nil)
		allClicks, allImpr, _, _, _, _ := mainsecTotalsOf(source.Rows)
		if allImpr > 0 {
			shareOfImpressions = mainsecRound(totalImpressions/allImpr*100, 1)
		}
		summary := map[string]any{
			"heuristic":             true,
			"queries":               len(mainsecMatchedQueries(source.Rows)),
			"groups":                len(items),
			"impressions":           totalImpressions,
			"clicks":                totalClicks,
			"siteClicks":            allClicks,
			"shareOfImpressionsPct": shareOfImpressions,
		}
		report := mainsecAIQueriesData{
			mainsecBase: mainsecBaseFields("ai-queries", site, now, rng, days, dataStatus,
				[]string{
					fmt.Sprintf("GSC query/page 行 %d 条，窗口 %s 至 %s。", len(source.Rows), rng.StartDate, rng.EndDate),
					"类型由查询文本正则匹配得出，第一条命中即定类；同一问题未做跨行合并。",
				},
				map[string]any{"dataStatus": dataStatus, "summary": summary},
				[]string{
					"本报告仍为查询文本启发式：按 GSC 标准报告的查询形态归类，用户也会输入类似查询，不是 Google 确认的 AI 会话。",
					"口径已更新：Google 自 2026-08-31 起向全球所有网站提供独立的 Generative AI performance report，覆盖 AI Overviews 与 AI Mode 的展示次数（impressions），没有点击数据，并沿用 1,000 行限制。",
					"本产品尚未接入上述官方报告；官方 AI 展示数据已包含在 GSC 总体报告中，与本报告的查询行会重复计数，不能相加。",
					"结果是下限：GSC 隐藏罕见查询，这类查询本身也较少。",
					"pronoun 仅统计不足十个单词且未指明对象的代词；时间、天气与距离等无先行词的 it 不计入。",
					"分组按命中的查询形态归类，不是 Google 确认的 AI 会话。",
				},
				map[string]any{
					"sources": []string{"google.gsc.search-analytics"},
					"method":  "query_text_shape_heuristic",
				},
				source.Warnings),
			Summary: summary,
			Kinds:   kinds,
			Groups:  items,
		}
		return mainsecEmit(dataStatus, report, report.Warnings)
	}
}

// mainsecTopKeys 按值降序、键升序取前 n 个键。
func mainsecTopKeys(values map[string]float64, n int) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if values[keys[i]] != values[keys[j]] {
			return values[keys[i]] > values[keys[j]]
		}
		return keys[i] < keys[j]
	})
	if n > 0 && len(keys) > n {
		keys = keys[:n]
	}
	return keys
}

// mainsecMatchedQueries 返回命中任一 AI 形态的去重查询文本。
func mainsecMatchedQueries(rows []GSCRow) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, row := range rows {
		if kind, _ := mainsecAIQueryKind(row.Query); kind != "" && !seen[row.Query] {
			seen[row.Query] = true
			out = append(out, row.Query)
		}
	}
	return out
}

// ---------- image-search ----------

// mainsecImageItem 是图片搜索中的页面行。
type mainsecImageItem struct {
	Page                string         `json:"page"`
	Impressions         float64        `json:"impressions"`
	Clicks              float64        `json:"clicks"`
	CTR                 float64        `json:"ctr"`
	Position            *float64       `json:"position,omitempty"`
	PreviousImpressions *float64       `json:"previousImpressions,omitempty"`
	PreviousClicks      *float64       `json:"previousClicks,omitempty"`
	ImageEvidence       map[string]any `json:"imageEvidence"`
}

// mainsecImageSearchData 是 image-search 的输出。
type mainsecImageSearchData struct {
	mainsecBase
	Verdict string             `json:"verdict"`
	Summary map[string]any     `json:"summary"`
	Checks  map[string]any     `json:"checks"`
	Items   []mainsecImageItem `json:"items"`
}

// mainsecImageSearchHandler 读取 SearchType=image 的行并按图片曝光排序。
func mainsecImageSearchHandler(deps DataDeps) Handler {
	return func(ctx context.Context, scope contracts.Scope, raw json.RawMessage) (contracts.Result, error) {
		if deps.GSC == nil {
			return MissingDependency("GSC")
		}
		params, site, err := mainsecParamsSite(raw)
		if err != nil {
			return mainsecInvalidParams(err.Error())
		}
		days, err := mainsecDays(params, 28)
		if err != nil {
			return mainsecInvalidParams(err.Error())
		}
		refresh, err := mainsecRefresh(params)
		if err != nil {
			return mainsecInvalidParams(err.Error())
		}
		now := deps.NowOr()
		rng := mainsecFinalRange(days, now)
		before := mainsecPreviousRange(rng, days)

		nowRows, err := mainsecFetchGSC(ctx, deps, scope, site, rng, []string{"page"}, "image", 5000, refresh)
		if err != nil {
			return contracts.Result{Status: contracts.StatusFailed}, err
		}
		previousRows, err := mainsecFetchGSC(ctx, deps, scope, site, before, []string{"page"}, "image", 5000, refresh)
		if err != nil {
			return contracts.Result{Status: contracts.StatusFailed}, err
		}
		imageTotal, err := mainsecFetchGSC(ctx, deps, scope, site, rng, nil, "image", 1, refresh)
		if err != nil {
			return contracts.Result{Status: contracts.StatusFailed}, err
		}
		webTotal, err := mainsecFetchGSC(ctx, deps, scope, site, rng, nil, "web", 1, refresh)
		if err != nil {
			return contracts.Result{Status: contracts.StatusFailed}, err
		}

		previousByPage := map[string]GSCRow{}
		for _, row := range previousRows.Rows {
			previousByPage[row.Page] = row
		}
		evidenceStatus := "unavailable"
		evidenceReason := "页面抓取 (FetchPage) 未配置，无法检查图片 alt 与文件名证据"
		checked := 0
		if deps.FetchPage != nil {
			evidenceReason = "PageEvidence 不提供 alt、文件名、背景图或 og:image 字段，无法校验图片证据；保持 unavailable"
			limit := len(nowRows.Rows)
			if limit > 10 {
				limit = 10
			}
			for index := 0; index < limit; index++ {
				page := nowRows.Rows[index].Page
				if page == "" {
					continue
				}
				if _, fetchErr := deps.FetchPage(ctx, page, crawl.CrawlOptions{}); fetchErr != nil {
					continue
				}
				checked++
			}
		}
		checks := map[string]any{
			"status":  evidenceStatus,
			"reason":  evidenceReason,
			"checked": checked,
		}
		imageEvidence := map[string]any{
			"status": evidenceStatus,
			"reason": evidenceReason,
		}

		items := make([]mainsecImageItem, 0, len(nowRows.Rows))
		for _, row := range nowRows.Rows {
			if row.Page == "" {
				continue
			}
			item := mainsecImageItem{
				Page:          row.Page,
				Impressions:   row.Impressions,
				Clicks:        row.Clicks,
				CTR:           mainsecRound(row.CTR, 4),
				ImageEvidence: imageEvidence,
			}
			if row.HasPosition {
				position := mainsecRound(row.Position, 1)
				item.Position = &position
			}
			if earlier, ok := previousByPage[row.Page]; ok {
				previousImpressions := earlier.Impressions
				previousClicks := earlier.Clicks
				item.PreviousImpressions = &previousImpressions
				item.PreviousClicks = &previousClicks
			}
			items = append(items, item)
		}
		sort.SliceStable(items, func(i, j int) bool {
			if items[i].Impressions != items[j].Impressions {
				return items[i].Impressions > items[j].Impressions
			}
			if items[i].Clicks != items[j].Clicks {
				return items[i].Clicks > items[j].Clicks
			}
			return items[i].Page < items[j].Page
		})

		imageClicks, imageImpressions, _, _, _, _ := mainsecTotalsOf(imageTotal.Rows)
		_, webImpressions, _, _, _, _ := mainsecTotalsOf(webTotal.Rows)
		share := any(nil)
		if webImpressions > 0 {
			share = mainsecRound(imageImpressions/webImpressions*100, 1)
		}
		verdict := "这些日期内没有记录到图片搜索曝光。"
		if imageImpressions > 0 {
			verdict = fmt.Sprintf("Google 图片在窗口内展示站点 %v 次并带来 %v 次点击；%d 个页面有图片曝光。",
				imageImpressions, imageClicks, len(items))
		}
		summary := map[string]any{
			"impressions":    imageImpressions,
			"clicks":         imageClicks,
			"webImpressions": webImpressions,
			"sharePct":       share,
			"pages":          len(items),
		}

		dataStatus := mainsecMergeStatus(nowRows.Status, previousRows.Status, imageTotal.Status)
		if len(imageTotal.Rows) == 0 && dataStatus == contracts.StatusComplete {
			dataStatus = "empty"
		}
		report := mainsecImageSearchData{
			mainsecBase: mainsecBaseFields("image-search", site, now, rng, days, dataStatus,
				[]string{
					fmt.Sprintf("GSC image 类型页面行 %d 条，对照窗口 %s 至 %s。", len(nowRows.Rows), before.StartDate, before.EndDate),
					"图片证据检查状态：" + evidenceStatus + "（" + evidenceReason + "）。",
				},
				map[string]any{"dataStatus": dataStatus, "summary": summary},
				[]string{
					"排序只按图片曝光，不推断图片在页面中的位置或质量。",
					"缺少 FetchPage 或 PageEvidence 无图片字段时，图片证据显式 unavailable，不伪造 alt 或文件名证据。",
					"图片搜索的点击与曝光独立于 web 搜索，不能与 web 指标相加。",
				},
				map[string]any{
					"sources": []string{"google.gsc.search-analytics.image"},
					"method":  "sort_by_image_impressions",
				},
				nowRows.Warnings),
			Verdict: verdict,
			Summary: summary,
			Checks:  checks,
			Items:   items,
		}
		return mainsecEmit(dataStatus, report, report.Warnings)
	}
}

// ---------- bing ----------

// mainsecBingAggregate 是按查询或页面聚合后的 Bing 行。
type mainsecBingAggregate struct {
	Key         string
	Clicks      float64
	Impressions float64
	Position    *float64
}

// mainsecBingAggregateRows 聚合 Bing 行；位置按曝光加权。
func mainsecBingAggregateRows(rows []GSCRow, byPage bool) []mainsecBingAggregate {
	type state struct {
		clicks    float64
		impr      float64
		posSum    float64
		posWeight float64
	}
	states := map[string]*state{}
	order := []string{}
	for _, row := range rows {
		key := row.Page
		if !byPage {
			key = row.Query
		}
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		normalized := mainsecBingKey(key, byPage)
		entry, ok := states[normalized]
		if !ok {
			entry = &state{}
			states[normalized] = entry
			order = append(order, normalized)
		}
		entry.clicks += row.Clicks
		entry.impr += row.Impressions
		if row.HasPosition && row.Impressions > 0 {
			entry.posSum += row.Position * row.Impressions
			entry.posWeight += row.Impressions
		}
	}
	out := make([]mainsecBingAggregate, 0, len(order))
	labels := map[string]string{}
	for _, row := range rows {
		key := row.Page
		if !byPage {
			key = row.Query
		}
		labels[mainsecBingKey(key, byPage)] = key
	}
	for _, normalized := range order {
		entry := states[normalized]
		aggregate := mainsecBingAggregate{
			Key:         labels[normalized],
			Clicks:      entry.clicks,
			Impressions: entry.impr,
		}
		if entry.posWeight > 0 {
			position := mainsecRound(entry.posSum/entry.posWeight, 1)
			aggregate.Position = &position
		}
		out = append(out, aggregate)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Clicks != out[j].Clicks {
			return out[i].Clicks > out[j].Clicks
		}
		if out[i].Impressions != out[j].Impressions {
			return out[i].Impressions > out[j].Impressions
		}
		return out[i].Key < out[j].Key
	})
	return out
}

// mainsecBingKey 归一化查询（小写去空白）或页面（去掉 fragment）。
func mainsecBingKey(value string, byPage bool) string {
	value = strings.TrimSpace(value)
	if byPage {
		if parsed, err := url.Parse(value); err == nil && parsed.Host != "" {
			parsed.Fragment = ""
			return parsed.String()
		}
		return strings.Split(value, "#")[0]
	}
	return strings.ToLower(value)
}

// mainsecBingData 是 bing 的输出。
type mainsecBingData struct {
	mainsecBase
	BingSite string           `json:"bingSite"`
	Summary  map[string]any   `json:"summary"`
	Gap      map[string]any   `json:"gap,omitempty"`
	Items    []map[string]any `json:"items"`
	TopPages []map[string]any `json:"topPages"`
}

// mainsecBingHandler 并列 Bing 与 GSC 同查询/同页面数据。
func mainsecBingHandler(deps DataDeps) Handler {
	return func(ctx context.Context, scope contracts.Scope, raw json.RawMessage) (contracts.Result, error) {
		if deps.Bing == nil {
			return MissingDependency("Bing Webmaster Tools")
		}
		params, site, err := mainsecParamsSite(raw)
		if err != nil {
			return mainsecInvalidParams(err.Error())
		}
		days, err := mainsecDays(params, 28)
		if err != nil {
			return mainsecInvalidParams(err.Error())
		}
		refresh, err := mainsecRefresh(params)
		if err != nil {
			return mainsecInvalidParams(err.Error())
		}
		now := deps.NowOr()
		rng := mainsecFinalRange(days, now)

		bingQueries, err := deps.Bing(ctx, scope, GSCQuery{
			Site: site, StartDate: rng.StartDate, EndDate: rng.EndDate,
			Dimensions: []string{"query"}, SearchType: "web", RowLimit: 25000, Refresh: refresh,
		})
		if err != nil {
			return contracts.Result{Status: contracts.StatusFailed}, err
		}
		bingPages, err := deps.Bing(ctx, scope, GSCQuery{
			Site: site, StartDate: rng.StartDate, EndDate: rng.EndDate,
			Dimensions: []string{"page"}, SearchType: "web", RowLimit: 25000, Refresh: refresh,
		})
		if err != nil {
			return contracts.Result{Status: contracts.StatusFailed}, err
		}
		if strings.EqualFold(bingQueries.Status, contracts.StatusDependencyMissing) ||
			strings.EqualFold(bingPages.Status, contracts.StatusDependencyMissing) {
			return MissingDependency("Bing Webmaster Tools")
		}

		var googleQueries, googlePages []GSCRow
		googleAvailable := deps.GSC != nil
		caveats := []string{
			"Bing 与 Google 的点击、曝光和位置计数方式不同，这里并列展示，不能相加。",
			"Bing 只列出其顶部查询与页面；Bing 列表中缺失的查询或页面是未知，不是 0。",
		}
		if googleAvailable {
			queryRead, queryErr := mainsecFetchGSC(ctx, deps, scope, site, rng, []string{"query"}, "web", 25000, refresh)
			pageRead, pageErr := mainsecFetchGSC(ctx, deps, scope, site, rng, []string{"page"}, "web", 25000, refresh)
			if queryErr != nil || pageErr != nil {
				googleAvailable = false
				caveats = append(caveats, "Search Console 读取失败，Google 列保持未知，不写成 0。")
			} else {
				googleQueries = queryRead.Rows
				googlePages = pageRead.Rows
			}
		} else {
			caveats = append(caveats, "未配置 Search Console，Google 列保持未知，不写成 0。")
		}

		bingQueryRows := mainsecBingAggregateRows(bingQueries.Rows, false)
		bingPageRows := mainsecBingAggregateRows(bingPages.Rows, true)

		googleQueryMap := map[string]GSCRow{}
		for _, row := range googleQueries {
			googleQueryMap[mainsecBingKey(row.Query, false)] = row
		}
		googlePageMap := map[string]GSCRow{}
		for _, row := range googlePages {
			googlePageMap[mainsecBingKey(row.Page, true)] = row
		}

		items := make([]map[string]any, 0, len(bingQueryRows))
		shared := 0
		for _, row := range bingQueryRows {
			normalized := mainsecBingKey(row.Key, false)
			entry := map[string]any{
				"query":           row.Key,
				"bingClicks":      row.Clicks,
				"bingImpressions": row.Impressions,
				"bingPosition":    row.Position,
			}
			if googleAvailable {
				if googleRow, ok := googleQueryMap[normalized]; ok {
					shared++
					entry["googleClicks"] = googleRow.Clicks
					entry["googleImpressions"] = googleRow.Impressions
					entry["googlePosition"] = mainsecRound(googleRow.Position, 1)
				}
			}
			items = append(items, entry)
		}
		topPages := make([]map[string]any, 0, len(bingPageRows))
		for _, row := range bingPageRows {
			normalized := mainsecBingKey(row.Key, true)
			entry := map[string]any{
				"page":            row.Key,
				"bingClicks":      row.Clicks,
				"bingImpressions": row.Impressions,
				"bingPosition":    row.Position,
			}
			if googleAvailable {
				if googleRow, ok := googlePageMap[normalized]; ok {
					entry["googleClicks"] = googleRow.Clicks
					entry["googleImpressions"] = googleRow.Impressions
					entry["googlePosition"] = mainsecRound(googleRow.Position, 1)
				}
			}
			topPages = append(topPages, entry)
		}

		summary := map[string]any{
			"bingQueries":   len(bingQueryRows),
			"bingPages":     len(bingPageRows),
			"sharedQueries": shared,
		}
		if googleAvailable {
			summary["googleQueries"] = len(googleQueryMap)
			summary["googlePages"] = len(googlePageMap)
		}

		gap := map[string]any{"heuristic": true}
		bingOnlyPages := []map[string]any{}
		for _, row := range bingPageRows {
			if row.Impressions <= 0 {
				continue
			}
			if _, ok := googlePageMap[mainsecBingKey(row.Key, true)]; ok {
				continue
			}
			entry := map[string]any{
				"page":            row.Key,
				"bingClicks":      row.Clicks,
				"bingImpressions": row.Impressions,
				"bingPosition":    row.Position,
			}
			bingOnlyPages = append(bingOnlyPages, entry)
		}
		googleOnlyPages := []map[string]any{}
		for _, row := range googlePages {
			if row.Clicks <= 0 {
				continue
			}
			present := false
			for _, bingRow := range bingPageRows {
				if mainsecBingKey(bingRow.Key, true) == mainsecBingKey(row.Page, true) {
					present = true
					break
				}
			}
			if present {
				continue
			}
			googleOnlyPages = append(googleOnlyPages, map[string]any{
				"page":              row.Page,
				"googleClicks":      row.Clicks,
				"googleImpressions": row.Impressions,
				"googlePosition":    mainsecRound(row.Position, 1),
			})
		}
		gap["bingOnlyPages"] = bingOnlyPages
		gap["googleOnlyPages"] = googleOnlyPages
		if googleAvailable && len(bingQueryRows) > 0 {
			gap["googleToBingQueryRatio"] = mainsecRound(float64(len(googleQueryMap))/float64(len(bingQueryRows)), 1)
			gap["ratioHeuristic"] = true
		}

		dataStatus := mainsecMergeStatus(bingQueries.Status, bingPages.Status)
		if len(bingQueries.Rows) == 0 && len(bingPages.Rows) == 0 && dataStatus == contracts.StatusComplete {
			dataStatus = "empty"
			caveats = append(caveats, "Bing 在这些日期没有返回查询或页面；新验证站点通常需要几天才有数据。")
		}
		caveats = append(caveats, fmt.Sprintf("窗口：%s 至 %s；Bing 行按查询/页面聚合，位置按曝光加权。", rng.StartDate, rng.EndDate))
		report := mainsecBingData{
			mainsecBase: mainsecBaseFields("bing", site, now, rng, days, dataStatus,
				[]string{
					fmt.Sprintf("Bing 查询行 %d、页面行 %d。", len(bingQueries.Rows), len(bingPages.Rows)),
					fmt.Sprintf("GSC 对照：查询 %d 行、页面 %d 行。", len(googleQueries), len(googlePages)),
				},
				map[string]any{"dataStatus": dataStatus, "summary": summary, "gap": gap},
				caveats,
				map[string]any{
					"sources": []string{"bing.webmaster", "google.gsc.search-analytics"},
					"method":  "side_by_side_per_engine",
				},
				append(append([]string(nil), bingQueries.Warnings...), bingPages.Warnings...)),
			BingSite: site,
			Summary:  summary,
			Gap:      gap,
			Items:    items,
			TopPages: topPages,
		}
		return mainsecEmit(dataStatus, report, report.Warnings)
	}
}

// ---------- issues ----------

// mainsecIssue 是本机 issues 清单的一项。
type mainsecIssue struct {
	ID         string `json:"id"`
	Status     string `json:"status"`
	Note       string `json:"note,omitempty"`
	FirstFound string `json:"firstFound"`
	MarkedAt   string `json:"markedAt,omitempty"`
}

// mainsecIssuesData 是 issues 的输出。
type mainsecIssuesData struct {
	mainsecBase
	Counts map[string]int `json:"counts"`
	Issues []mainsecIssue `json:"issues"`
	Stored bool           `json:"stored"`
	Save   map[string]any `json:"save,omitempty"`
}

// mainsecIssueMarks 是允许的问题标记。
var mainsecIssueMarks = map[string]bool{"open": true, "fixed": true, "ignored": true}

// mainsecSavedPayload 取出 saved 的 JSON 文本；既接受字符串也接受直接对象/数组。
func mainsecSavedPayload(params Params, key string) (json.RawMessage, bool) {
	raw, ok := params[key]
	if !ok {
		return nil, false
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return json.RawMessage(strings.TrimSpace(text)), true
	}
	return raw, true
}

// mainsecParseSavedIssues 解析调用方传入的 saved 清单；形状非法即失败。
// 支持完整文件 {"version":1,"sites":{...}} 或直接的问题对象数组。
func mainsecParseSavedIssues(saved json.RawMessage, site string) ([]mainsecIssue, error) {
	var file struct {
		Version int                        `json:"version"`
		Sites   map[string]json.RawMessage `json:"sites"`
	}
	if err := json.Unmarshal(saved, &file); err == nil && file.Sites != nil {
		if file.Version != 1 {
			return nil, fmt.Errorf("saved 需要 version 1 与 sites")
		}
		raw, ok := file.Sites[site]
		if !ok {
			return nil, fmt.Errorf("saved 中没有站点 %s 的清单", site)
		}
		saved = raw
	}
	var entries []struct {
		ID         string  `json:"id"`
		Status     string  `json:"status"`
		Note       *string `json:"note"`
		FirstFound string  `json:"firstFound"`
	}
	if err := json.Unmarshal(saved, &entries); err != nil {
		return nil, fmt.Errorf("saved 清单不是问题对象数组: %w", err)
	}
	issues := make([]mainsecIssue, 0, len(entries))
	for index, entry := range entries {
		if strings.TrimSpace(entry.ID) == "" {
			return nil, fmt.Errorf("saved 第 %d 项缺少 id", index+1)
		}
		if !mainsecIssueMarks[entry.Status] {
			return nil, fmt.Errorf("saved 第 %d 项的 status 必须是 open/fixed/ignored", index+1)
		}
		if strings.TrimSpace(entry.FirstFound) == "" {
			return nil, fmt.Errorf("saved 第 %d 项缺少 firstFound", index+1)
		}
		issue := mainsecIssue{
			ID:         entry.ID,
			Status:     entry.Status,
			FirstFound: entry.FirstFound,
		}
		if entry.Note != nil {
			issue.Note = *entry.Note
		}
		issues = append(issues, issue)
	}
	return issues, nil
}

// mainsecIssueCounts 统计各标记数量。
func mainsecIssueCounts(issues []mainsecIssue) map[string]int {
	counts := map[string]int{"open": 0, "fixed": 0, "ignored": 0, "total": len(issues)}
	for _, issue := range issues {
		counts[issue.Status]++
	}
	return counts
}

// mainsecIssueSave 构造可回传的 saved 文件对象。
func mainsecIssueSave(site string, issues []mainsecIssue) map[string]any {
	return map[string]any{
		"version": 1,
		"sites": map[string]any{
			site: issues,
		},
	}
}

// mainsecIssuesHandler 解析 saved 清单，列出或标记问题。
func mainsecIssuesHandler(deps DataDeps) Handler {
	return func(ctx context.Context, scope contracts.Scope, raw json.RawMessage) (contracts.Result, error) {
		params, site, err := mainsecParamsSite(raw)
		if err != nil {
			return mainsecInvalidParams(err.Error())
		}
		saved, hasSaved := mainsecSavedPayload(params, "saved")
		if !hasSaved || len(saved) == 0 {
			return MissingDependency("本机 issues 存储（请把 issues section 返回的 saved 清单原样传入）")
		}
		issues, err := mainsecParseSavedIssues(saved, site)
		if err != nil {
			return mainsecInvalidParams(err.Error())
		}
		now := deps.NowOr()
		rng := mainsecFinalRange(28, now)
		caveats := []string{
			"本机 issues 存储未接入；清单来自调用方传入的 saved，本 section 不持久化，也不伪造已保存清单。",
			"问题来自清单本身，不是本次重新运行检查得出的结论。",
		}
		provenance := map[string]any{
			"sources": []string{"caller.saved_issues"},
			"method":  "list_or_mark_saved_issues",
		}

		mark, hasMark := params.String("mark")
		if hasMark && mark != "" {
			ids, err := mainsecIssueIDs(params)
			if err != nil {
				return mainsecInvalidParams(err.Error())
			}
			if !mainsecIssueMarks[mark] {
				return mainsecInvalidParams("mark 必须是 open/fixed/ignored")
			}
			if len(ids) == 0 {
				return mainsecInvalidParams("标记问题时 issues 至少需要一个 id")
			}
			note, _ := params.String("note")
			byID := make(map[string]int, len(issues))
			for index := range issues {
				byID[issues[index].ID] = index
			}
			for _, id := range ids {
				if _, ok := byID[id]; !ok {
					return mainsecInvalidParams("清单中没有 id 为 " + id + " 的问题")
				}
			}
			markedAt := now.UTC().Format(time.RFC3339)
			changed := make([]mainsecIssue, 0, len(ids))
			for _, id := range ids {
				index := byID[id]
				issues[index].Status = mark
				if mark == "open" {
					issues[index].Note = ""
					issues[index].MarkedAt = ""
				} else {
					issues[index].Note = note
					issues[index].MarkedAt = markedAt
				}
			}
			for _, issue := range issues {
				for _, id := range ids {
					if issue.ID == id {
						changed = append(changed, issue)
					}
				}
			}
			counts := mainsecIssueCounts(issues)
			report := mainsecIssuesData{
				mainsecBase: mainsecBaseFields("issues", site, now, rng, 28, contracts.StatusComplete,
					[]string{fmt.Sprintf("标记 %d 个问题为 %s。", len(changed), mark)},
					map[string]any{"dataStatus": contracts.StatusComplete, "counts": counts},
					caveats, provenance, nil),
				Counts: counts,
				Issues: changed,
				Stored: false,
				Save:   mainsecIssueSave(site, issues),
			}
			return mainsecEmit(contracts.StatusComplete, report, nil)
		}

		counts := mainsecIssueCounts(issues)
		report := mainsecIssuesData{
			mainsecBase: mainsecBaseFields("issues", site, now, rng, 28, contracts.StatusComplete,
				[]string{fmt.Sprintf("读取 saved 清单 %d 项。", len(issues))},
				map[string]any{"dataStatus": contracts.StatusComplete, "counts": counts},
				caveats, provenance, nil),
			Counts: counts,
			Issues: issues,
			Stored: false,
			Save:   mainsecIssueSave(site, issues),
		}
		return mainsecEmit(contracts.StatusComplete, report, nil)
	}
}

// mainsecIssueIDs 读取 issues 参数：字符串数组或逗号分隔字符串。
func mainsecIssueIDs(params Params) ([]string, error) {
	raw, ok := params["issues"]
	if !ok {
		return nil, nil
	}
	var list []string
	if err := json.Unmarshal(raw, &list); err == nil {
		return mainsecTrimIDs(list), nil
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return mainsecTrimIDs(strings.Split(text, ",")), nil
	}
	return nil, fmt.Errorf("参数 issues 必须是字符串数组或逗号分隔字符串")
}

// mainsecTrimIDs 去空白与空项。
func mainsecTrimIDs(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			out = append(out, value)
		}
	}
	return out
}

// ---------- progress ----------

// mainsecBaseline 是调用方传入的基线。
type mainsecBaseline struct {
	Clicks      float64 `json:"clicks"`
	Impressions float64 `json:"impressions"`
	Position    float64 `json:"position"`
	EndDate     string  `json:"endDate,omitempty"`
}

// mainsecProgressData 是 progress 的输出。
type mainsecProgressData struct {
	mainsecBase
	Baseline map[string]any `json:"baseline"`
	Current  map[string]any `json:"current"`
	Change   map[string]any `json:"change"`
}

// mainsecProgressHandler 用调用方基线比较当前 GSC 数据。
func mainsecProgressHandler(deps DataDeps) Handler {
	return func(ctx context.Context, scope contracts.Scope, raw json.RawMessage) (contracts.Result, error) {
		params, site, err := mainsecParamsSite(raw)
		if err != nil {
			return mainsecInvalidParams(err.Error())
		}
		baselineRaw, ok := mainsecSavedPayload(params, "baseline")
		if !ok || len(baselineRaw) == 0 {
			return MissingDependency("进度基线（需要先保存基线或接入常驻进度服务）")
		}
		var baseline mainsecBaseline
		if err := json.Unmarshal(baselineRaw, &baseline); err != nil {
			return mainsecInvalidParams("baseline 必须是合法 JSON: " + err.Error())
		}
		if deps.GSC == nil {
			return MissingDependency("GSC")
		}
		days, err := mainsecDays(params, 28)
		if err != nil {
			return mainsecInvalidParams(err.Error())
		}
		refresh, err := mainsecRefresh(params)
		if err != nil {
			return mainsecInvalidParams(err.Error())
		}
		now := deps.NowOr()
		rng := mainsecFinalRange(days, now)
		current, err := mainsecFetchGSC(ctx, deps, scope, site, rng, nil, "web", 1, refresh)
		if err != nil {
			return contracts.Result{Status: contracts.StatusFailed}, err
		}
		clicks, impressions, ctr, position, _, _ := mainsecTotalsOf(current.Rows)

		dataStatus := current.Status
		if len(current.Rows) == 0 && dataStatus == contracts.StatusComplete {
			dataStatus = "empty"
		}
		baselineView := map[string]any{
			"clicks":      baseline.Clicks,
			"impressions": baseline.Impressions,
			"position":    mainsecRound(baseline.Position, 1),
			"endDate":     baseline.EndDate,
			"source":      "caller.baseline",
		}
		currentView := map[string]any{
			"clicks":      clicks,
			"impressions": impressions,
			"ctr":         mainsecRound(ctr, 4),
			"position":    mainsecRound(position, 1),
			"endDate":     rng.EndDate,
		}
		change := map[string]any{
			"clicks":         clicks - baseline.Clicks,
			"impressions":    impressions - baseline.Impressions,
			"position":       mainsecRound(position-baseline.Position, 1),
			"clicksPct":      mainsecPct(clicks, baseline.Clicks),
			"impressionsPct": mainsecPct(impressions, baseline.Impressions),
		}
		report := mainsecProgressData{
			mainsecBase: mainsecBaseFields("progress", site, now, rng, days, dataStatus,
				[]string{
					fmt.Sprintf("基线 endDate=%s；当前窗口 %s 至 %s。", baseline.EndDate, rng.StartDate, rng.EndDate),
					fmt.Sprintf("GSC web 总计：clicks=%v、impressions=%v。", clicks, impressions),
				},
				map[string]any{"dataStatus": dataStatus, "change": change},
				[]string{
					"基线来自调用方传入的 baseline 参数；本机常驻进度存储未接入，未保存周度点。",
					"进展只比较总计，不推断原因；GSC 隐藏的查询与抽样会影响可比性。",
				},
				map[string]any{
					"sources": []string{"google.gsc.search-analytics", "caller.baseline"},
					"method":  "baseline_vs_current_totals",
				},
				current.Warnings),
			Baseline: baselineView,
			Current:  currentView,
			Change:   change,
		}
		return mainsecEmit(dataStatus, report, report.Warnings)
	}
}

// ---------- teardown ----------

// mainsecTeardownData 是 teardown 的输出。
type mainsecTeardownData struct {
	mainsecBase
	Brief      map[string]any  `json:"brief"`
	Totals     map[string]any  `json:"totals"`
	TopPages   []mainsecTopRow `json:"topPages"`
	TopQueries []mainsecTopRow `json:"topQueries"`
	PageFacts  map[string]any  `json:"pageFacts"`
}

// mainsecTeardownHandler 组织拆解简报与数据，供 Agent 撰写正文。
func mainsecTeardownHandler(deps DataDeps) Handler {
	return func(ctx context.Context, scope contracts.Scope, raw json.RawMessage) (contracts.Result, error) {
		if deps.GSC == nil {
			return MissingDependency("GSC")
		}
		params, site, err := mainsecParamsSite(raw)
		if err != nil {
			return mainsecInvalidParams(err.Error())
		}
		days, err := mainsecDays(params, 28)
		if err != nil {
			return mainsecInvalidParams(err.Error())
		}
		refresh, err := mainsecRefresh(params)
		if err != nil {
			return mainsecInvalidParams(err.Error())
		}
		now := deps.NowOr()
		rng := mainsecFinalRange(days, now)
		before := mainsecPreviousRange(rng, days)

		currentTotal, err := mainsecFetchGSC(ctx, deps, scope, site, rng, nil, "web", 1, refresh)
		if err != nil {
			return contracts.Result{Status: contracts.StatusFailed}, err
		}
		previousTotal, err := mainsecFetchGSC(ctx, deps, scope, site, before, nil, "web", 1, refresh)
		if err != nil {
			return contracts.Result{Status: contracts.StatusFailed}, err
		}
		pageRows, err := mainsecFetchGSC(ctx, deps, scope, site, rng, []string{"page"}, "web", 5000, refresh)
		if err != nil {
			return contracts.Result{Status: contracts.StatusFailed}, err
		}
		queryRows, err := mainsecFetchGSC(ctx, deps, scope, site, rng, []string{"query"}, "web", 5000, refresh)
		if err != nil {
			return contracts.Result{Status: contracts.StatusFailed}, err
		}

		topPages := mainsecCompareRows(pageRows.Rows, nil, true, 15)
		topQueries := mainsecCompareRows(queryRows.Rows, nil, false, 15)

		pageFacts := map[string]any{
			"status": "unavailable",
			"reason": "页面抓取 (FetchPage) 与 Crawl 均未配置，无法读取顶部页面的标题等实时证据",
			"pages":  []any{},
		}
		var fetched []map[string]any
		if deps.FetchPage != nil {
			limit := len(topPages)
			if limit > 5 {
				limit = 5
			}
			for index := 0; index < limit; index++ {
				evidence, fetchErr := deps.FetchPage(ctx, topPages[index].Page, crawl.CrawlOptions{})
				if fetchErr != nil {
					continue
				}
				fetched = append(fetched, map[string]any{
					"page":      topPages[index].Page,
					"status":    evidence.HTTPStatus,
					"finalUrl":  evidence.FinalURL,
					"title":     evidence.Title,
					"canonical": evidence.Canonical,
				})
			}
			pageFacts = map[string]any{
				"status": "available",
				"pages":  fetched,
				"note":   "只读取标题、状态与 canonical；PageEvidence 不提供 H1 或图片字段。",
			}
		} else if deps.Crawl != nil && len(topPages) > 0 {
			seeds := make([]string, 0, 5)
			for index := 0; index < len(topPages) && index < 5; index++ {
				seeds = append(seeds, topPages[index].Page)
			}
			result, crawlErr := deps.Crawl(ctx, scope, crawl.CrawlOptions{Seeds: seeds, MaxPages: len(seeds)})
			if crawlErr != nil {
				pageFacts["reason"] = "Crawl 读取失败：" + crawlErr.Error()
			} else {
				for _, evidence := range result.Pages {
					fetched = append(fetched, map[string]any{
						"page":      evidence.RequestedURL,
						"status":    evidence.HTTPStatus,
						"finalUrl":  evidence.FinalURL,
						"title":     evidence.Title,
						"canonical": evidence.Canonical,
					})
				}
				pageFacts = map[string]any{
					"status": "available",
					"pages":  fetched,
					"note":   "Crawl 只读取标题、状态与 canonical；不提供 H1 或图片字段。",
				}
			}
		}

		curClicks, curImpr, curCTR, curPos, _, _ := mainsecTotalsOf(currentTotal.Rows)
		prevClicks, prevImpr, _, prevPos, _, _ := mainsecTotalsOf(previousTotal.Rows)
		totals := map[string]any{
			"clicks":              curClicks,
			"impressions":         curImpr,
			"ctr":                 mainsecRound(curCTR, 4),
			"position":            mainsecRound(curPos, 1),
			"previousClicks":      prevClicks,
			"previousImpressions": prevImpr,
			"previousPosition":    mainsecRound(prevPos, 1),
			"clicksPct":           mainsecPct(curClicks, prevClicks),
			"impressionsPct":      mainsecPct(curImpr, prevImpr),
		}
		brief := map[string]any{
			"objective": "为站点组织拆解简报：机会、流量落点与改进顺序的可用数据均由 Agent 依据下列证据撰写。",
			"questions": []string{
				"该站在 Google 中当前能赢下哪些查询，哪些页面承接了最多点击？",
				"非品牌查询与品牌查询的点击分布如何，缺口来自哪里？",
				"顶部页面在上一周期是增长还是下滑，变化最大的页面是哪些？",
				"图片搜索或其他搜索类型是否带来额外曝光？",
			},
			"dataNeeded": []string{
				"当前与上一周期 web 总计",
				"顶部页面与顶部查询（含上一周期对照）",
				"顶部页面的实时标题与 canonical 证据（可用时）",
			},
			"agentOwnsWriting": true,
		}

		dataStatus := mainsecMergeStatus(currentTotal.Status, previousTotal.Status, pageRows.Status, queryRows.Status)
		if len(currentTotal.Rows) == 0 && dataStatus == contracts.StatusComplete {
			dataStatus = "empty"
		}
		report := mainsecTeardownData{
			mainsecBase: mainsecBaseFields("teardown", site, now, rng, days, dataStatus,
				[]string{
					fmt.Sprintf("GSC web 总计与顶部页面/查询，窗口 %s 至 %s；对照 %s 至 %s。", rng.StartDate, rng.EndDate, before.StartDate, before.EndDate),
					"页面事实状态：" + mainsecString(pageFacts["status"]),
				},
				map[string]any{"dataStatus": dataStatus, "totals": totals},
				[]string{
					"本 section 只组织简报与数据，不生成结论，也不承诺排名或流量结果。",
					"拆解正文由 Agent 撰写，必须引用这里的证据，不得补充未验证事实。",
					"缺少 FetchPage/Crawl 时页面事实为 unavailable，不用标题或 H1 猜测内容。",
				},
				map[string]any{
					"sources": []string{"google.gsc.search-analytics", "crawl.fetch-page"},
					"method":  "brief_and_data_only",
				},
				currentTotal.Warnings),
			Brief:      brief,
			Totals:     totals,
			TopPages:   topPages,
			TopQueries: topQueries,
			PageFacts:  pageFacts,
		}
		return mainsecEmit(dataStatus, report, report.Warnings)
	}
}

// mainsecString 把 any 转为字符串；非字符串返回空。
func mainsecString(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}
