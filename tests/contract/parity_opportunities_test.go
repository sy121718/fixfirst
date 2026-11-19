package contract_test

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/reports"
)

// 本文件为“机会与诊断”类别的 13 个报告登记合成 GSC 夹具。
// 固定 Now 与行集，断言关键字段、排序、位置边界（10/10.5/20/20.5）、
// partial 保留以及缺失指标不等于 0。

// oppFixedNow 是合成夹具统一使用的时钟。
func oppFixedNow() time.Time {
	return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
}

// oppParityScope 是报告执行所需的 site 作用域。
func oppParityScope() contracts.Scope {
	return contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 2}
}

// oppStaticData 构造一份状态为 complete 的 GSC 结果。
func oppStaticData(rows []reports.GSCRow) reports.GSCData {
	return reports.GSCData{Rows: rows, Status: contracts.StatusComplete, Source: "fixture"}
}

// oppRunReport 注册全部报告并执行单个报告，返回解码后的数据。
func oppRunReport(t *testing.T, id string, params string, deps reports.DataDeps) (contracts.Result, map[string]any) {
	t.Helper()
	runner := reports.NewRunner()
	reports.RegisterAll(runner, deps)
	result, err := runner.Run(context.Background(), oppParityScope(), id, json.RawMessage(params))
	if err != nil {
		t.Fatalf("%s 执行失败: %v", id, err)
	}
	if len(result.Data) == 0 {
		return result, nil
	}
	var data map[string]any
	if err := json.Unmarshal(result.Data, &data); err != nil {
		t.Fatalf("%s 结果不是 JSON 对象: %v\n%s", id, err, result.Data)
	}
	return result, data
}

// oppDeps 构造只注入 GSC 与固定时钟的依赖。
func oppDeps(gsc func(context.Context, contracts.Scope, reports.GSCQuery) (reports.GSCData, error)) reports.DataDeps {
	return reports.DataDeps{GSC: gsc, Now: oppFixedNow}
}

// oppRow 构造一行 query/page 数据，CTR 由点击与曝光推导。
func oppRow(query, page string, clicks, impressions, position float64) reports.GSCRow {
	ctr := 0.0
	if impressions > 0 {
		ctr = clicks / impressions
	}
	return reports.GSCRow{
		Query: query, Page: page,
		Clicks: clicks, Impressions: impressions, CTR: ctr, Position: position,
		HasClicks: true, HasImpr: true, HasCTR: true, HasPosition: true,
	}
}

// oppNumber 读取 map 中的数字。
func oppNumberValue(t *testing.T, value any, label string) float64 {
	t.Helper()
	number, ok := value.(float64)
	if !ok {
		t.Fatalf("%s 不是数字: %T", label, value)
	}
	return number
}

// oppString 读取 map 中的字符串。
func oppStringValue(t *testing.T, value any, label string) string {
	t.Helper()
	text, ok := value.(string)
	if !ok {
		t.Fatalf("%s 不是字符串: %T", label, value)
	}
	return text
}

// oppItems 读取报告 items 数组。
func oppItems(t *testing.T, data map[string]any) []any {
	t.Helper()
	items, ok := data["items"].([]any)
	if !ok {
		t.Fatalf("items 不是数组")
	}
	return items
}

// oppShift 平移日期。
func oppShift(date string, days int) string {
	parsed, err := time.Parse("2006-01-02", date)
	if err != nil {
		return date
	}
	return parsed.AddDate(0, 0, days).Format("2006-01-02")
}

// oppDailyRows 生成从 start 起的 count 天每日行；clicks 与 impressions 按天回调。
func oppDailyRows(start string, count int, clicks, impressions func(day int) float64) []reports.GSCRow {
	rows := make([]reports.GSCRow, 0, count)
	for day := 0; day < count; day++ {
		rows = append(rows, reports.GSCRow{
			Date:   oppShift(start, day),
			Clicks: clicks(day), Impressions: impressions(day),
			HasClicks: true, HasImpr: true,
		})
	}
	return rows
}

// 最近 final 日期固定为 2026-03-11；下方常量据此推导窗口。
const (
	oppEnd28   = "2026-03-11"
	oppStart28 = "2026-02-12"
	oppEnd60   = "2026-03-11"
	oppStart60 = "2026-01-11"
	oppEnd90   = "2026-03-11"
	oppStart90 = "2025-12-12"
	oppPrev28s = "2026-01-15"
	oppPrev28e = "2026-02-11"
)

func init() {
	// quick-wins：位置 4–10 边界，排序按 CTR 缺口。
	addParityCase("opportunities/quick-wins", func(t *testing.T) {
		rows := []reports.GSCRow{
			oppRow("alpha shoes", "https://example.com/a", 30, 1000, 4),
			oppRow("beta shoes", "https://example.com/b", 10, 1000, 3.5),
			oppRow("gamma shoes", "https://example.com/c", 5, 1000, 10.5),
			oppRow("delta shoes", "https://example.com/d", 10, 2000, 10),
		}
		result, data := oppRunReport(t, "quick-wins", `{"site":"example.com","days":28}`,
			oppDeps(func(context.Context, contracts.Scope, reports.GSCQuery) (reports.GSCData, error) {
				return oppStaticData(rows), nil
			}))
		if result.Status != contracts.StatusComplete {
			t.Fatalf("quick-wins status = %s，期望 complete", result.Status)
		}
		items := oppItems(t, data)
		if len(items) != 2 {
			t.Fatalf("quick-wins items = %d，期望 2（位置 3.5/10.5 应被排除）", len(items))
		}
		first := items[0].(map[string]any)
		second := items[1].(map[string]any)
		if got := oppStringValue(t, first["query"], "items[0].query"); got != "alpha shoes" {
			t.Fatalf("首个 quick-win = %s，期望 alpha shoes", got)
		}
		if got := oppStringValue(t, second["query"], "items[1].query"); got != "delta shoes" {
			t.Fatalf("第二个 quick-win = %s，期望 delta shoes", got)
		}
		// 位置 10 应被保留（目标 CTR 来自内置曲线 0.012）。
		if target := oppNumberValue(t, second["targetCtr"], "items[1].targetCtr"); math.Abs(target-0.012) > 1e-9 {
			t.Fatalf("位置 10 目标 CTR = %v，期望 0.012", target)
		}
		// 位置 3.5 不得出现。
		for _, item := range items {
			if oppStringValue(t, item.(map[string]any)["query"], "query") == "beta shoes" {
				t.Fatalf("位置 3.5 的行不应进入 quick-wins")
			}
		}
	})

	// ctr-underperformers：位置低于 4，阈值 0.6 倍期望 CTR。
	addParityCase("opportunities/ctr-underperformers", func(t *testing.T) {
		rows := []reports.GSCRow{
			oppRow("eta shoes", "https://example.com/e", 20, 1000, 3.5),
			oppRow("theta shoes", "https://example.com/f", 5, 1000, 4),
			oppRow("iota shoes", "https://example.com/g", 100, 500, 2),
		}
		_, data := oppRunReport(t, "ctr-underperformers", `{"site":"example.com"}`,
			oppDeps(func(context.Context, contracts.Scope, reports.GSCQuery) (reports.GSCData, error) {
				return oppStaticData(rows), nil
			}))
		items := oppItems(t, data)
		if len(items) != 1 {
			t.Fatalf("ctr-underperformers items = %d，期望 1（位置 4 应归 quick-wins）", len(items))
		}
		item := items[0].(map[string]any)
		if got := oppStringValue(t, item["query"], "query"); got != "eta shoes" {
			t.Fatalf("underperformer = %s，期望 eta shoes", got)
		}
		if expected := oppNumberValue(t, item["expectedCtr"], "expectedCtr"); math.Abs(expected-0.07) > 1e-9 {
			t.Fatalf("位置 3.5 期望 CTR = %v，期望 0.07", expected)
		}
	})

	// striking-distance：位置 10/10.5/20/20.5 边界与排序。
	addParityCase("opportunities/striking-distance", func(t *testing.T) {
		rows := []reports.GSCRow{
			oppRow("kappa guide", "https://example.com/k", 10, 1000, 10.5),
			oppRow("lambda guide", "https://example.com/l", 10, 1000, 10),
			oppRow("mu guide", "https://example.com/m", 10, 1000, 20),
			oppRow("nu guide", "https://example.com/n", 10, 1000, 20.5),
		}
		_, data := oppRunReport(t, "striking-distance", `{"site":"example.com"}`,
			oppDeps(func(context.Context, contracts.Scope, reports.GSCQuery) (reports.GSCData, error) {
				return oppStaticData(rows), nil
			}))
		items := oppItems(t, data)
		if len(items) != 2 {
			t.Fatalf("striking-distance items = %d，期望 2", len(items))
		}
		want := []string{"kappa guide", "mu guide"}
		for index, item := range items {
			entry := item.(map[string]any)
			if got := oppStringValue(t, entry["query"], "query"); got != want[index] {
				t.Fatalf("items[%d] = %s，期望 %s", index, got, want[index])
			}
		}
		// 位置 20 的接近度下限为 0.1，分数应为 100。
		score := oppNumberValue(t, items[1].(map[string]any)["priority"].(map[string]any)["score"], "score")
		if math.Abs(score-100) > 1e-6 {
			t.Fatalf("位置 20 的优先级 = %v，期望 100", score)
		}
	})

	// second-page：页面聚合、最小曝光在聚合后应用。
	addParityCase("opportunities/second-page", func(t *testing.T) {
		rows := []reports.GSCRow{
			oppRow("xi guide", "https://example.com/a", 30, 600, 11),
			oppRow("omicron guide", "https://example.com/a", 10, 400, 15),
			oppRow("pi guide", "https://example.com/b", 20, 1000, 10),
			oppRow("rho guide", "https://example.com/c", 10, 1000, 20.5),
			oppRow("sigma guide", "https://example.com/d", 5, 100, 20),
		}
		_, data := oppRunReport(t, "second-page", `{"site":"example.com","range":28,"minImpressions":50}`,
			oppDeps(func(context.Context, contracts.Scope, reports.GSCQuery) (reports.GSCData, error) {
				return oppStaticData(rows), nil
			}))
		items := oppItems(t, data)
		if len(items) != 2 {
			t.Fatalf("second-page items = %d，期望 2（10/20.5 应被排除）", len(items))
		}
		first := items[0].(map[string]any)
		if got := oppStringValue(t, first["url"], "url"); got != "https://example.com/a" {
			t.Fatalf("首个页面 = %s，期望 https://example.com/a", got)
		}
		if count := oppNumberValue(t, first["queryCount"], "queryCount"); count != 2 {
			t.Fatalf("页面 A 查询数 = %v，期望 2", count)
		}
		if impressions := oppNumberValue(t, first["impressions"], "impressions"); math.Abs(impressions-1000) > 1e-6 {
			t.Fatalf("页面 A 曝光 = %v，期望 1000", impressions)
		}
	})

	// cannibalisation：同查询多页面，最大份额 60%。
	addParityCase("opportunities/cannibalisation", func(t *testing.T) {
		rows := []reports.GSCRow{
			oppRow("tau topic", "https://example.com/p1", 60, 600, 5),
			oppRow("tau topic", "https://example.com/p2", 20, 400, 8),
			oppRow("upsilon topic", "https://example.com/p3", 10, 100, 6),
		}
		_, data := oppRunReport(t, "cannibalisation", `{"site":"example.com","minImpressions":50}`,
			oppDeps(func(context.Context, contracts.Scope, reports.GSCQuery) (reports.GSCData, error) {
				return oppStaticData(rows), nil
			}))
		items := oppItems(t, data)
		if len(items) != 1 {
			t.Fatalf("cannibalisation items = %d，期望 1", len(items))
		}
		item := items[0].(map[string]any)
		if count := oppNumberValue(t, item["pageCount"], "pageCount"); count != 2 {
			t.Fatalf("pageCount = %v，期望 2", count)
		}
		if owner := oppStringValue(t, item["suggestedOwnerUrl"], "suggestedOwnerUrl"); owner != "https://example.com/p1" {
			t.Fatalf("建议主页面 = %s，期望 p1", owner)
		}
	})

	// query-clusters：Jaccard 0.5 的两条查询聚为一组。
	addParityCase("opportunities/query-clusters", func(t *testing.T) {
		rows := []reports.GSCRow{
			oppRow("red running shoes", "https://example.com/r1", 10, 300, 5),
			oppRow("red running shoe", "https://example.com/r2", 5, 200, 6),
			oppRow("blue hat", "https://example.com/h", 5, 100, 8),
		}
		_, data := oppRunReport(t, "query-clusters", `{"site":"example.com"}`,
			oppDeps(func(context.Context, contracts.Scope, reports.GSCQuery) (reports.GSCData, error) {
				return oppStaticData(rows), nil
			}))
		items := oppItems(t, data)
		if len(items) != 2 {
			t.Fatalf("clusters = %d，期望 2", len(items))
		}
		first := items[0].(map[string]any)
		queries, ok := first["queries"].([]any)
		if !ok || len(queries) != 2 {
			t.Fatalf("首个聚类查询数异常: %v", first["queries"])
		}
	})

	// decaying-pages：前后窗口与缺失当前行保留为 partial。
	addParityCase("opportunities/decaying-pages", func(t *testing.T) {
		current := []reports.GSCRow{
			oppRow("phi shoes", "https://example.com/decay", 20, 800, 6),
		}
		previous := []reports.GSCRow{
			oppRow("phi shoes", "https://example.com/decay", 100, 900, 4),
			oppRow("chi shoes", "https://example.com/gone", 50, 600, 5),
		}
		_, data := oppRunReport(t, "decaying-pages", `{"site":"example.com","days":28}`,
			oppDeps(func(_ context.Context, _ contracts.Scope, query reports.GSCQuery) (reports.GSCData, error) {
				if query.StartDate == oppStart28 {
					return oppStaticData(current), nil
				}
				return oppStaticData(previous), nil
			}))
		items := oppItems(t, data)
		if len(items) != 1 {
			t.Fatalf("decay items = %d，期望 1", len(items))
		}
		item := items[0].(map[string]any)
		if got := oppStringValue(t, item["diagnosis"], "diagnosis"); got != "lost_position" {
			t.Fatalf("diagnosis = %s，期望 lost_position", got)
		}
		if loss := oppNumberValue(t, item["clickLoss"], "clickLoss"); math.Abs(loss-80) > 1e-6 {
			t.Fatalf("clickLoss = %v，期望 80", loss)
		}
		// 当前窗口缺失的上期行必须保留为 partial，而不是按 0 计算。
		if status := oppStringValue(t, data["dataStatus"], "dataStatus"); status != "partial" {
			t.Fatalf("dataStatus = %s，期望 partial", status)
		}
	})

	// traffic-anomaly：每日缺失行不补 0；显著下降被识别。
	addParityCase("opportunities/traffic-anomaly", func(t *testing.T) {
		daily := oppDailyRows(oppStart60, 60, func(day int) float64 {
			if day >= 53 {
				return 20
			}
			return 100
		}, func(int) float64 { return 1000 })
		// 人为制造一个缺失日（保留真实缺失，不补 0）。
		daily = append(daily[:10], daily[11:]...)
		result, data := oppRunReport(t, "traffic-anomaly", `{"site":"example.com","days":60,"recentDays":7}`,
			oppDeps(func(_ context.Context, _ contracts.Scope, query reports.GSCQuery) (reports.GSCData, error) {
				if len(query.Dimensions) != 1 || query.Dimensions[0] != "date" {
					return reports.GSCData{}, fmt.Errorf("traffic-anomaly 应按 date 维度取数")
				}
				return oppStaticData(daily), nil
			}))
		if result.Status != contracts.StatusPartial {
			t.Fatalf("缺失日应产生 partial，实际 %s", result.Status)
		}
		anomalies, ok := data["anomalies"].([]any)
		if !ok || len(anomalies) != 2 {
			t.Fatalf("anomalies 数异常: %v", data["anomalies"])
		}
		clicks := anomalies[0].(map[string]any)
		if metric := oppStringValue(t, clicks["metric"], "metric"); metric != "clicks" {
			t.Fatalf("首个异常指标 = %s，期望 clicks", metric)
		}
		if direction := oppStringValue(t, clicks["direction"], "direction"); direction != "drop" {
			t.Fatalf("clicks 方向 = %s，期望 drop", direction)
		}
		if significant, _ := clicks["significant"].(bool); !significant {
			t.Fatalf("clicks 变化应显著")
		}
		coverage := data["coverage"].(map[string]any)
		if missing := oppNumberValue(t, coverage["missingDays"], "missingDays"); missing != 1 {
			t.Fatalf("missingDays = %v，期望 1", missing)
		}
	})

	// segment-impact：匹配分段变化，单窗口分段保留为 unmatched 和 partial。
	addParityCase("opportunities/segment-impact", func(t *testing.T) {
		before := []reports.GSCRow{
			{Page: "https://example.com/a", Clicks: 100, Impressions: 1000, Position: 5, HasClicks: true, HasImpr: true, HasPosition: true},
			{Page: "https://example.com/b", Clicks: 50, Impressions: 500, Position: 6, HasClicks: true, HasImpr: true, HasPosition: true},
		}
		after := []reports.GSCRow{
			{Page: "https://example.com/a", Clicks: 60, Impressions: 900, Position: 6, HasClicks: true, HasImpr: true, HasPosition: true},
		}
		_, data := oppRunReport(t, "segment-impact", `{"site":"example.com","days":28,"dimension":"page"}`,
			oppDeps(func(_ context.Context, _ contracts.Scope, query reports.GSCQuery) (reports.GSCData, error) {
				if query.StartDate == oppStart28 {
					return oppStaticData(after), nil
				}
				return oppStaticData(before), nil
			}))
		if status := oppStringValue(t, data["dataStatus"], "dataStatus"); status != "partial" {
			t.Fatalf("segment-impact dataStatus = %s，期望 partial", status)
		}
		items, _ := data["items"].([]any)
		if len(items) != 1 {
			t.Fatalf("matched items = %d，期望 1", len(items))
		}
		entry := items[0].(map[string]any)
		if delta := oppNumberValue(t, entry["clickDelta"], "clickDelta"); math.Abs(delta-(-40)) > 1e-6 {
			t.Fatalf("clickDelta = %v，期望 -40", delta)
		}
		unmatched, _ := data["unmatchedSegments"].([]any)
		if len(unmatched) != 1 {
			t.Fatalf("unmatched = %d，期望 1", len(unmatched))
		}
		if reason := oppStringValue(t, unmatched[0].(map[string]any)["reason"], "reason"); reason != "not-retained-in-other-window" {
			t.Fatalf("unmatched reason = %s", reason)
		}
	})

	// search-performance-overview：组合每日异常与顶部维度。
	addParityCase("opportunities/search-performance-overview", func(t *testing.T) {
		daily := oppDailyRows(oppStart28, 28, func(int) float64 { return 100 }, func(int) float64 { return 1000 })
		queryRows := []reports.GSCRow{
			oppRow("overview query", "https://example.com/o", 50, 1000, 6),
		}
		pageRows := []reports.GSCRow{
			{Page: "https://example.com/o", Clicks: 50, Impressions: 1000, Position: 6, HasClicks: true, HasImpr: true, HasPosition: true},
		}
		_, data := oppRunReport(t, "search-performance-overview", `{"site":"example.com","days":28,"recentDays":7}`,
			oppDeps(func(_ context.Context, _ contracts.Scope, query reports.GSCQuery) (reports.GSCData, error) {
				joined := strings.Join(query.Dimensions, ",")
				switch joined {
				case "date":
					return oppStaticData(daily), nil
				case "query,page":
					return oppStaticData(queryRows), nil
				case "page":
					return oppStaticData(pageRows), nil
				}
				return reports.GSCData{}, fmt.Errorf("未预期的维度 %s", joined)
			}))
		topQueries, _ := data["topQueries"].([]any)
		if len(topQueries) != 1 {
			t.Fatalf("topQueries = %d，期望 1", len(topQueries))
		}
		nextReports, _ := data["nextReports"].([]any)
		if len(nextReports) == 0 {
			t.Fatalf("应给出下一份报告建议")
		}
	})

	// refresh-priorities：组合队列非空且分数自洽。
	addParityCase("opportunities/refresh-priorities", func(t *testing.T) {
		current := []reports.GSCRow{
			oppRow("priority alpha", "https://example.com/pa", 30, 1000, 5),
			oppRow("priority beta", "https://example.com/pb", 5, 1000, 12),
		}
		previous := []reports.GSCRow{
			oppRow("priority alpha", "https://example.com/pa", 90, 1000, 5),
		}
		_, data := oppRunReport(t, "refresh-priorities", `{"site":"example.com","days":28}`,
			oppDeps(func(_ context.Context, _ contracts.Scope, query reports.GSCQuery) (reports.GSCData, error) {
				if query.StartDate == oppStart28 {
					return oppStaticData(current), nil
				}
				return oppStaticData(previous), nil
			}))
		queue, _ := data["queue"].([]any)
		if len(queue) == 0 {
			t.Fatalf("refresh-priorities 队列为空")
		}
		for _, entry := range queue {
			item := entry.(map[string]any)
			if score := oppNumberValue(t, item["score"], "score"); score < 0 {
				t.Fatalf("优先级分数不应为负: %v", score)
			}
			if category := oppStringValue(t, item["category"], "category"); category == "" {
				t.Fatalf("队列项缺少 category")
			}
		}
	})

	// update-correlation：现状突变与官方更新窗口重叠，但归因保持未建立。
	addParityCase("opportunities/update-correlation", func(t *testing.T) {
		// 前 70 天 100 次点击，自 2026-02-20 起降至 20。
		daily := oppDailyRows(oppStart90, 90, func(day int) float64 {
			if day >= 70 {
				return 20
			}
			return 100
		}, func(day int) float64 {
			if day >= 70 {
				return 200
			}
			return 1000
		})
		_, data := oppRunReport(t, "update-correlation", `{"site":"example.com","days":90,"recentDays":7}`,
			oppDeps(func(_ context.Context, _ contracts.Scope, query reports.GSCQuery) (reports.GSCData, error) {
				if len(query.Dimensions) != 1 || query.Dimensions[0] != "date" {
					return reports.GSCData{}, fmt.Errorf("update-correlation 应按 date 维度取数")
				}
				return oppStaticData(daily), nil
			}))
		if attribution := oppStringValue(t, data["attribution"], "attribution"); attribution != "not-established" {
			t.Fatalf("attribution = %s，期望 not-established", attribution)
		}
		if confidence := oppStringValue(t, data["confidence"], "confidence"); confidence != "none" {
			t.Fatalf("confidence = %s，期望 none", confidence)
		}
		classification := oppStringValue(t, data["classification"], "classification")
		allowed := map[string]bool{
			"significant-movement-with-update-overlap":    true,
			"update-overlap-without-significant-movement": true,
			"no-update-overlap":                           true,
			"insufficient-data":                           true,
		}
		if !allowed[classification] {
			t.Fatalf("classification = %s 不在允许集合", classification)
		}
		if classification != "significant-movement-with-update-overlap" {
			t.Fatalf("合成夹具应与 2026-02 Ranking 更新重叠，实际 %s", classification)
		}
		overlapping, _ := data["overlappingUpdates"].([]any)
		if len(overlapping) == 0 {
			t.Fatalf("应检测到官方更新重叠")
		}
	})

	// update-postmortem：四维度复盘、原因未建立。
	addParityCase("opportunities/update-postmortem", func(t *testing.T) {
		daily := oppDailyRows(oppStart28, 28, func(day int) float64 {
			if day >= 20 {
				return 20
			}
			return 100
		}, func(int) float64 { return 1000 })
		type dimFixture struct {
			before []reports.GSCRow
			after  []reports.GSCRow
		}
		pageFixture := dimFixture{
			before: []reports.GSCRow{
				{Page: "https://example.com/lost", Clicks: 100, Impressions: 1000, Position: 5, HasClicks: true, HasImpr: true, HasPosition: true},
				{Page: "https://example.com/won", Clicks: 10, Impressions: 200, Position: 9, HasClicks: true, HasImpr: true, HasPosition: true},
			},
			after: []reports.GSCRow{
				{Page: "https://example.com/lost", Clicks: 40, Impressions: 900, Position: 7, HasClicks: true, HasImpr: true, HasPosition: true},
				{Page: "https://example.com/won", Clicks: 60, Impressions: 400, Position: 6, HasClicks: true, HasImpr: true, HasPosition: true},
			},
		}
		queryFixture := dimFixture{
			before: []reports.GSCRow{
				{Query: "postmortem lost", Clicks: 90, Impressions: 900, Position: 4, HasClicks: true, HasImpr: true, HasPosition: true},
			},
			after: []reports.GSCRow{
				{Query: "postmortem lost", Clicks: 30, Impressions: 800, Position: 6, HasClicks: true, HasImpr: true, HasPosition: true},
				{Query: "postmortem won", Clicks: 50, Impressions: 400, Position: 3, HasClicks: true, HasImpr: true, HasPosition: true},
			},
		}
		deviceFixture := dimFixture{
			before: []reports.GSCRow{
				{Device: "DESKTOP", Clicks: 80, Impressions: 800, Position: 5, HasClicks: true, HasImpr: true, HasPosition: true},
			},
			after: []reports.GSCRow{
				{Device: "DESKTOP", Clicks: 40, Impressions: 700, Position: 6, HasClicks: true, HasImpr: true, HasPosition: true},
			},
		}
		countryFixture := dimFixture{
			before: []reports.GSCRow{
				{Country: "USA", Clicks: 70, Impressions: 700, Position: 5, HasClicks: true, HasImpr: true, HasPosition: true},
			},
			after: []reports.GSCRow{
				{Country: "USA", Clicks: 30, Impressions: 600, Position: 7, HasClicks: true, HasImpr: true, HasPosition: true},
			},
		}
		fixtures := map[string]dimFixture{
			"page": pageFixture, "query": queryFixture, "device": deviceFixture, "country": countryFixture,
		}
		_, data := oppRunReport(t, "update-postmortem", `{"site":"example.com","days":28,"recentDays":7}`,
			oppDeps(func(_ context.Context, _ contracts.Scope, query reports.GSCQuery) (reports.GSCData, error) {
				if len(query.Dimensions) == 1 && query.Dimensions[0] == "date" {
					return oppStaticData(daily), nil
				}
				if len(query.Dimensions) != 1 {
					return reports.GSCData{}, fmt.Errorf("未预期维度 %v", query.Dimensions)
				}
				fixture, ok := fixtures[query.Dimensions[0]]
				if !ok {
					return reports.GSCData{}, fmt.Errorf("未预期维度 %s", query.Dimensions[0])
				}
				if query.StartDate == oppStart28 {
					return oppStaticData(fixture.after), nil
				}
				return oppStaticData(fixture.before), nil
			}))
		insights, _ := data["insights"].([]any)
		if len(insights) != 4 {
			t.Fatalf("insights = %d，期望 4", len(insights))
		}
		summary := oppStringValue(t, data["summary"], "summary")
		if !strings.Contains(summary, "原因未建立") {
			t.Fatalf("summary 应说明原因未建立: %s", summary)
		}
		update, _ := data["update"].(map[string]any)
		if attribution := oppStringValue(t, update["attribution"], "update.attribution"); attribution != "not-established" {
			t.Fatalf("update.attribution = %s，期望 not-established", attribution)
		}
	})

	// 缺失指标与 partial：缺失值不补 0，partial 必须保留。
	addParityCase("opportunities/partial-preserved", func(t *testing.T) {
		rows := []reports.GSCRow{
			oppRow("alpha shoes", "https://example.com/a", 30, 1000, 4),
			// 缺少曝光：必须排除，不能当作 CTR 0 的机会。
			{Query: "missing impressions", Page: "https://example.com/missing", Clicks: 10, Position: 5, HasClicks: true, HasPosition: true},
			// 缺少点击：同样排除，不补 0。
			{Query: "missing clicks", Page: "https://example.com/missing2", Impressions: 1000, Position: 6, HasImpr: true, HasPosition: true},
		}
		result, data := oppRunReport(t, "quick-wins", `{"site":"example.com"}`,
			oppDeps(func(context.Context, contracts.Scope, reports.GSCQuery) (reports.GSCData, error) {
				return reports.GSCData{
					Rows: rows, Status: contracts.StatusPartial,
					Warnings: []string{"上游返回可能被截断"},
				}, nil
			}))
		if result.Status != contracts.StatusPartial {
			t.Fatalf("partial 被改写为 %s", result.Status)
		}
		if len(result.Warnings) == 0 {
			t.Fatalf("partial 必须保留警告")
		}
		items := oppItems(t, data)
		if len(items) != 1 {
			t.Fatalf("items = %d，期望只保留 1 条有效行", len(items))
		}
		for _, item := range items {
			query := oppStringValue(t, item.(map[string]any)["query"], "query")
			if strings.HasPrefix(query, "missing") {
				t.Fatalf("缺失指标的行被误当作机会: %s", query)
			}
		}
	})
}

// TestPartialReportPreserved 验证 partial 数据与缺失指标不会被显示成 complete 或 0。
func TestPartialReportPreserved(t *testing.T) {
	rows := []reports.GSCRow{
		oppRow("alpha shoes", "https://example.com/a", 30, 1000, 4),
		// 缺失曝光：不得按 0 计算。
		{Query: "no impressions", Page: "https://example.com/n", Clicks: 5, Position: 5, HasClicks: true, HasPosition: true},
	}
	result, data := oppRunReport(t, "quick-wins", `{"site":"example.com"}`,
		oppDeps(func(context.Context, contracts.Scope, reports.GSCQuery) (reports.GSCData, error) {
			return reports.GSCData{
				Rows:              rows,
				Status:            contracts.StatusPartial,
				PossiblyTruncated: true,
				Warnings:          []string{"结果可能被截断"},
			}, nil
		}))
	if result.Status != contracts.StatusPartial {
		t.Fatalf("partial 状态未保留: %s", result.Status)
	}
	if data == nil {
		t.Fatalf("partial 结果仍应包含数据")
	}
	if status := oppStringValue(t, data["dataStatus"], "dataStatus"); status != "partial" {
		t.Fatalf("dataStatus = %s，期望 partial", status)
	}
	items := oppItems(t, data)
	if len(items) != 1 {
		t.Fatalf("缺失指标不应成为机会: items = %d", len(items))
	}
	selection, _ := data["provenance"].(map[string]any)["selection"].(map[string]any)
	if selection == nil {
		t.Fatalf("缺少 provenance.selection")
	}
	if invalid := oppNumberValue(t, selection["invalidRows"], "invalidRows"); invalid < 1 {
		t.Fatalf("缺失指标行应计入 invalidRows，实际 %v", invalid)
	}
}

// TestOpportunitiesMissingDependency 验证 GSC 缺失时返回 dependency_missing 而非伪造数据。
func TestOpportunitiesMissingDependency(t *testing.T) {
	ids := []string{
		"quick-wins", "ctr-underperformers", "striking-distance", "second-page",
		"cannibalisation", "query-clusters", "decaying-pages", "traffic-anomaly",
		"segment-impact", "search-performance-overview", "refresh-priorities",
		"update-correlation", "update-postmortem",
	}
	for _, id := range ids {
		runner := reports.NewRunner()
		reports.RegisterAll(runner, reports.DataDeps{})
		result, err := runner.Run(context.Background(), oppParityScope(), id, json.RawMessage(`{"site":"example.com"}`))
		if err != nil {
			t.Fatalf("%s 返回错误: %v", id, err)
		}
		if result.Status != contracts.StatusDependencyMissing {
			t.Fatalf("%s status = %s，期望 dependency_missing", id, result.Status)
		}
	}
}
