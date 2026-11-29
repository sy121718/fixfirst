package contract_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/reports"
)

// 本文件为主报告的 7 个自定义 section（overview、ai-queries、image-search、
// bing、issues、progress、teardown）登记合成夹具，并验证 15 个 section 均可路由。
// 夹具只使用 reports.DataDeps 注入的替身，不访问网络，也不调用旧 CLI。

// mainFixedNow 是主报告 section 夹具统一的时钟。
func mainFixedNow() time.Time {
	return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
}

// mainScope 是 section 执行所需的 site 作用域。
func mainScope() contracts.Scope {
	return contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 2}
}

// mainStatic 构造一份 complete 的 GSC 结果。
func mainStatic(rows []reports.GSCRow) reports.GSCData {
	return reports.GSCData{Rows: rows, Status: contracts.StatusComplete, Source: "fixture"}
}

// mainRow 构造一行 GSC 数据；CTR 由点击与曝光推导。
func mainRow(query, page, searchType string, clicks, impressions, position float64) reports.GSCRow {
	ctr := 0.0
	if impressions > 0 {
		ctr = clicks / impressions
	}
	return reports.GSCRow{
		Query: query, Page: page, SearchType: searchType,
		Clicks: clicks, Impressions: impressions, CTR: ctr, Position: position,
		HasClicks: true, HasImpr: true, HasCTR: true, HasPosition: true,
	}
}

// mainSectionRunner 构建注册了全部报告与 section 的执行器。
func mainSectionRunner(deps reports.DataDeps) *reports.SectionRunner {
	deps.Now = mainFixedNow
	runner := reports.NewRunner()
	reports.RegisterAll(runner, deps)
	return reports.NewSectionRunner(runner, deps)
}

// mainRunSection 执行一个主报告 section，返回结果与解码后的对象。
func mainRunSection(t *testing.T, runner *reports.SectionRunner, section, params string) (contracts.Result, map[string]any) {
	t.Helper()
	result, err := runner.RunSection(context.Background(), mainScope(), section, json.RawMessage(params))
	if err != nil {
		t.Fatalf("section %s 执行失败: %v", section, err)
	}
	var data map[string]any
	if len(result.Data) > 0 {
		if decodeErr := json.Unmarshal(result.Data, &data); decodeErr != nil {
			t.Fatalf("section %s 输出不是 JSON 对象: %v", section, decodeErr)
		}
	}
	return result, data
}

// mainNumber 读取数字字段。
func mainNumber(t *testing.T, value any, label string) float64 {
	t.Helper()
	number, ok := value.(float64)
	if !ok {
		t.Fatalf("%s 不是数字: %T", label, value)
	}
	return number
}

// mainString 读取字符串字段。
func mainString(t *testing.T, value any, label string) string {
	t.Helper()
	text, ok := value.(string)
	if !ok {
		t.Fatalf("%s 不是字符串: %T", label, value)
	}
	return text
}

// mainObject 读取嵌套对象。
func mainObject(t *testing.T, data map[string]any, key string) map[string]any {
	t.Helper()
	value, ok := data[key].(map[string]any)
	if !ok {
		t.Fatalf("缺少对象字段 %s: %v", key, data)
	}
	return value
}

// mainArray 读取数组字段。
func mainArray(t *testing.T, data map[string]any, key string) []any {
	t.Helper()
	value, ok := data[key].([]any)
	if !ok {
		t.Fatalf("缺少数组字段 %s: %v", key, data)
	}
	return value
}

// mainCaveats 把 caveats 拼成一串，便于断言关键说明。
func mainCaveats(t *testing.T, data map[string]any) string {
	t.Helper()
	lines := mainArray(t, data, "caveats")
	parts := make([]string, 0, len(lines))
	for _, line := range lines {
		parts = append(parts, mainString(t, line, "caveat"))
	}
	return strings.Join(parts, " | ")
}

func init() {
	// overview：当前/上一周期 web 总计、image 类型存在、video 读取失败必须显式标注，
	// news 返回空行也不写成 0。
	addParityCase("main/overview", func(t *testing.T) {
		gsc := func(_ context.Context, _ contracts.Scope, q reports.GSCQuery) (reports.GSCData, error) {
			switch q.SearchType {
			case "image":
				return mainStatic([]reports.GSCRow{
					mainRow("", "", "image", 5, 400, 3.2),
				}), nil
			case "video":
				return reports.GSCData{}, errors.New("video 搜索类型不可用")
			case "news", "discover", "googleNews":
				return reports.GSCData{Rows: nil, Status: contracts.StatusEmpty, Source: "fixture"}, nil
			}
			previous := q.StartDate == "2026-01-15"
			if len(q.Dimensions) == 0 {
				if previous {
					return mainStatic([]reports.GSCRow{
						mainRow("", "", "web", 100, 4000, 9),
					}), nil
				}
				return mainStatic([]reports.GSCRow{
					mainRow("", "", "web", 150, 5000, 8),
				}), nil
			}
			if q.Dimensions[0] == "page" {
				if previous {
					return mainStatic([]reports.GSCRow{
						mainRow("", "https://example.com/a", "web", 40, 900, 5),
						mainRow("", "https://example.com/b", "web", 10, 300, 12),
					}), nil
				}
				return mainStatic([]reports.GSCRow{
					mainRow("", "https://example.com/b", "web", 20, 500, 11),
					mainRow("", "https://example.com/a", "web", 60, 1200, 4),
				}), nil
			}
			return mainStatic([]reports.GSCRow{
				mainRow("running shoes", "", "web", 90, 2000, 4.2),
				mainRow("trail shoes", "", "web", 30, 900, 7.5),
			}), nil
		}
		result, data := mainRunSection(t, mainSectionRunner(reports.DataDeps{GSC: gsc}),
			"overview", `{"site":"example.com"}`)
		if result.Status != contracts.StatusComplete && result.Status != contracts.StatusPartial {
			t.Fatalf("overview status = %s，期望 complete/partial", result.Status)
		}
		totals := mainObject(t, data, "totals")
		if got := mainNumber(t, totals["clicks"], "totals.clicks"); got != 150 {
			t.Fatalf("totals.clicks = %v，期望 150", got)
		}
		change := mainObject(t, data, "change")
		if got := mainNumber(t, change["clicksPct"], "change.clicksPct"); got != 50 {
			t.Fatalf("change.clicksPct = %v，期望 50", got)
		}
		pages := mainArray(t, data, "topPages")
		if len(pages) == 0 {
			t.Fatalf("topPages 为空")
		}
		if got := mainString(t, pages[0].(map[string]any)["page"], "topPages[0].page"); got != "https://example.com/a" {
			t.Fatalf("topPages[0] = %s，期望按点击排序的 /a", got)
		}
		types := mainArray(t, data, "searchTypes")
		var video map[string]any
		var image map[string]any
		for _, entry := range types {
			item := entry.(map[string]any)
			switch item["searchType"] {
			case "video":
				video = item
			case "image":
				image = item
			}
		}
		if video == nil {
			t.Fatalf("缺少 video 类型条目")
		}
		if available, _ := video["available"].(bool); available {
			t.Fatalf("video 读取失败必须标记为不可用")
		}
		if _, exists := video["clicks"]; exists {
			t.Fatalf("video 缺失点击必须省略字段，不能写成 0")
		}
		if image == nil {
			t.Fatalf("缺少 image 类型条目")
		}
		if available, _ := image["available"].(bool); !available {
			t.Fatalf("image 有行时必须标记为可用")
		}
		if got := mainNumber(t, image["impressions"], "image.impressions"); got != 400 {
			t.Fatalf("image.impressions = %v，期望 400", got)
		}
		status := mainString(t, data["dataStatus"], "dataStatus")
		if status != "partial" && status != "complete" {
			t.Fatalf("dataStatus = %s", status)
		}
	})

	// ai-queries：长查询、追问、代词、操作符必须归类，并明确标注启发式。
	addParityCase("main/ai-queries", func(t *testing.T) {
		rows := []reports.GSCRow{
			mainRow("what about trail running shoes for wide feet", "https://example.com/trail", "web", 3, 300, 6),
			mainRow("how much is it", "https://example.com/pricing", "web", 1, 120, 9),
			mainRow("site:example.com return policy", "https://example.com/returns", "web", 2, 80, 5),
			mainRow("how do i choose running shoes for marathon training with flat feet", "https://example.com/guide", "web", 4, 500, 7),
			mainRow("running shoes", "https://example.com/shoes", "web", 50, 5000, 3),
		}
		gsc := func(context.Context, contracts.Scope, reports.GSCQuery) (reports.GSCData, error) {
			return mainStatic(rows), nil
		}
		result, data := mainRunSection(t, mainSectionRunner(reports.DataDeps{GSC: gsc}),
			"ai-queries", `{"site":"example.com"}`)
		if result.Status != contracts.StatusComplete {
			t.Fatalf("ai-queries status = %s，期望 complete", result.Status)
		}
		summary := mainObject(t, data, "summary")
		if heuristic, _ := summary["heuristic"].(bool); !heuristic {
			t.Fatalf("summary.heuristic 必须为 true")
		}
		if got := mainNumber(t, summary["queries"], "summary.queries"); got != 4 {
			t.Fatalf("summary.queries = %v，期望 4（普通查询不计入）", got)
		}
		groups := mainArray(t, data, "groups")
		kinds := map[string]bool{}
		for _, entry := range groups {
			group := entry.(map[string]any)
			kinds[mainString(t, group["kind"], "group.kind")] = true
			if len(mainArray(t, group, "representativeQuestions")) == 0 {
				t.Fatalf("分组 %v 缺少代表问题", group["kind"])
			}
			if len(mainArray(t, group, "topPages")) == 0 {
				t.Fatalf("分组 %v 缺少顶部页面", group["kind"])
			}
			mainNumber(t, group["impressions"], "group.impressions")
			mainNumber(t, group["clicks"], "group.clicks")
			mainNumber(t, group["position"], "group.position")
		}
		for _, kind := range []string{"follow_up", "pronoun", "operator", "long"} {
			if !kinds[kind] {
				t.Fatalf("缺少 %s 分组: %v", kind, kinds)
			}
		}
		// 口径必须跟上 2026-08-31 全量的官方 Generative AI performance report：
		// 仅展示、1,000 行限制、与总体报告重复计数，且本产品仍是查询文本启发式、未接入官方数据。
		caveats := mainCaveats(t, data)
		if strings.Contains(caveats, "GSC 不标记 AI Mode 或 AI Overviews") {
			t.Fatalf("caveats 仍含过期口径（GSC 完全不标记 AI）: %s", caveats)
		}
		for _, fact := range []string{
			"2026-08-31",
			"Generative AI performance report",
			"AI Overviews",
			"AI Mode",
			"展示次数",
			"没有点击",
			"1,000 行",
			"重复计数",
			"尚未接入",
			"查询文本启发式",
		} {
			if !strings.Contains(caveats, fact) {
				t.Fatalf("ai-queries caveats 缺少关键事实 %q: %s", fact, caveats)
			}
		}
	})

	// image-search：按图片曝光排序；缺少 FetchPage 时显式 unavailable，不伪造 alt。
	addParityCase("main/image-search", func(t *testing.T) {
		gsc := func(_ context.Context, _ contracts.Scope, q reports.GSCQuery) (reports.GSCData, error) {
			if q.SearchType != "image" {
				return mainStatic([]reports.GSCRow{mainRow("", "", "web", 10, 1000, 3)}), nil
			}
			if q.StartDate == "2026-01-15" {
				return mainStatic([]reports.GSCRow{
					mainRow("", "https://example.com/b", "image", 1, 50, 8),
				}), nil
			}
			if len(q.Dimensions) == 0 {
				return mainStatic([]reports.GSCRow{mainRow("", "", "image", 8, 900, 6)}), nil
			}
			return mainStatic([]reports.GSCRow{
				mainRow("", "https://example.com/b", "image", 2, 200, 9),
				mainRow("", "https://example.com/a", "image", 6, 700, 5),
			}), nil
		}
		result, data := mainRunSection(t, mainSectionRunner(reports.DataDeps{GSC: gsc}),
			"image-search", `{"site":"example.com"}`)
		if result.Status != contracts.StatusComplete {
			t.Fatalf("image-search status = %s，期望 complete", result.Status)
		}
		items := mainArray(t, data, "items")
		if len(items) != 2 {
			t.Fatalf("image-search items = %d，期望 2", len(items))
		}
		if got := mainString(t, items[0].(map[string]any)["page"], "items[0].page"); got != "https://example.com/a" {
			t.Fatalf("items[0] = %s，期望按图片曝光排序的 /a", got)
		}
		checks := mainObject(t, data, "checks")
		if got := mainString(t, checks["status"], "checks.status"); got != "unavailable" {
			t.Fatalf("缺少 FetchPage 时 checks.status = %s，期望 unavailable", got)
		}
		first := items[0].(map[string]any)
		evidence := mainObject(t, first, "imageEvidence")
		if got := mainString(t, evidence["status"], "imageEvidence.status"); got != "unavailable" {
			t.Fatalf("imageEvidence.status = %s，期望 unavailable", got)
		}
		for key := range first {
			if strings.Contains(strings.ToLower(key), "alt") {
				t.Fatalf("不得伪造 alt 证据字段: %s", key)
			}
		}
	})

	// bing：Bing 缺失返回 dependency_missing；有数据时输出双引擎计数与单引擎独有页面。
	addParityCase("main/bing", func(t *testing.T) {
		result, data := mainRunSection(t, mainSectionRunner(reports.DataDeps{
			GSC: func(context.Context, contracts.Scope, reports.GSCQuery) (reports.GSCData, error) {
				return mainStatic(nil), nil
			},
		}), "bing", `{"site":"example.com"}`)
		if result.Status != contracts.StatusDependencyMissing {
			t.Fatalf("缺少 Bing 时 status = %s，期望 dependency_missing", result.Status)
		}
		if len(result.Data) != 0 {
			t.Fatalf("缺少 Bing 时不得伪造 data")
		}
		_ = data

		bing := func(_ context.Context, _ contracts.Scope, q reports.GSCQuery) (reports.GSCData, error) {
			if len(q.Dimensions) > 0 && q.Dimensions[0] == "page" {
				return mainStatic([]reports.GSCRow{
					mainRow("", "https://example.com/bing-only", "web", 2, 40, 6),
					mainRow("", "https://example.com/a", "web", 5, 90, 4),
				}), nil
			}
			return mainStatic([]reports.GSCRow{
				mainRow("shoes", "", "web", 5, 90, 4),
				mainRow("bing only query", "", "web", 2, 40, 6),
			}), nil
		}
		gsc := func(_ context.Context, _ contracts.Scope, q reports.GSCQuery) (reports.GSCData, error) {
			if len(q.Dimensions) > 0 && q.Dimensions[0] == "page" {
				return mainStatic([]reports.GSCRow{
					mainRow("", "https://example.com/a", "web", 10, 200, 3),
					mainRow("", "https://example.com/google-only", "web", 4, 60, 9),
				}), nil
			}
			return mainStatic([]reports.GSCRow{
				mainRow("shoes", "", "web", 10, 200, 3),
				mainRow("google only query", "", "web", 4, 60, 9),
			}), nil
		}
		result, data = mainRunSection(t, mainSectionRunner(reports.DataDeps{GSC: gsc, Bing: bing}),
			"bing", `{"site":"example.com"}`)
		if result.Status != contracts.StatusComplete {
			t.Fatalf("bing status = %s，期望 complete", result.Status)
		}
		summary := mainObject(t, data, "summary")
		if got := mainNumber(t, summary["bingQueries"], "summary.bingQueries"); got != 2 {
			t.Fatalf("bingQueries = %v，期望 2", got)
		}
		if got := mainNumber(t, summary["sharedQueries"], "summary.sharedQueries"); got != 1 {
			t.Fatalf("sharedQueries = %v，期望 1", got)
		}
		gap := mainObject(t, data, "gap")
		bingOnly := mainArray(t, gap, "bingOnlyPages")
		if len(bingOnly) != 1 {
			t.Fatalf("bingOnlyPages = %d，期望 1", len(bingOnly))
		}
		if got := mainString(t, bingOnly[0].(map[string]any)["page"], "bingOnlyPages[0].page"); got != "https://example.com/bing-only" {
			t.Fatalf("bingOnlyPages[0] = %s", got)
		}
		caveats := mainCaveats(t, data)
		if !strings.Contains(caveats, "不能相加") && !strings.Contains(caveats, "并列") {
			t.Fatalf("caveats 必须说明双引擎计数不能相加: %s", caveats)
		}
	})

	// issues：saved 清单可列出与标记；未接入本机存储时必须明确 caveat；
	// 非法 saved 必须失败，不能当作空清单。
	addParityCase("main/issues", func(t *testing.T) {
		runner := mainSectionRunner(reports.DataDeps{GSC: func(context.Context, contracts.Scope, reports.GSCQuery) (reports.GSCData, error) {
			return mainStatic(nil), nil
		}})
		result, _ := mainRunSection(t, runner, "issues", `{"site":"example.com"}`)
		if result.Status != contracts.StatusDependencyMissing {
			t.Fatalf("无 saved 且未接本机存储时 status = %s，期望 dependency_missing", result.Status)
		}
		saved := `{"version":1,"sites":{"example.com":[` +
			`{"id":"aaaa1111","status":"open","note":null,"firstFound":"2026-02-01"},` +
			`{"id":"bbbb2222","status":"fixed","note":"已修复","firstFound":"2026-01-10"}]}}`
		params, _ := json.Marshal(map[string]any{"site": "example.com", "saved": saved})
		result, data := mainRunSection(t, runner, "issues", string(params))
		if result.Status != contracts.StatusComplete {
			t.Fatalf("saved 清单 status = %s，期望 complete", result.Status)
		}
		counts := mainObject(t, data, "counts")
		if got := mainNumber(t, counts["open"], "counts.open"); got != 1 {
			t.Fatalf("counts.open = %v，期望 1", got)
		}
		if got := mainNumber(t, counts["fixed"], "counts.fixed"); got != 1 {
			t.Fatalf("counts.fixed = %v，期望 1", got)
		}
		if caveats := mainCaveats(t, data); !strings.Contains(caveats, "本机 issues 存储未接入") {
			t.Fatalf("caveats 必须说明本机 issues 存储未接入: %s", caveats)
		}
		markParams, _ := json.Marshal(map[string]any{
			"site": "example.com", "saved": saved, "mark": "ignored", "issues": []string{"aaaa1111"}, "note": "暂不处理",
		})
		result, data = mainRunSection(t, runner, "issues", string(markParams))
		if result.Status != contracts.StatusComplete {
			t.Fatalf("标记结果 status = %s，期望 complete", result.Status)
		}
		marked := mainArray(t, data, "issues")
		if len(marked) != 1 {
			t.Fatalf("标记结果 issues = %d，期望 1", len(marked))
		}
		if got := mainString(t, marked[0].(map[string]any)["status"], "marked.status"); got != "ignored" {
			t.Fatalf("标记后 status = %s，期望 ignored", got)
		}
		if got := mainString(t, mainObject(t, data, "save")["sites"].(map[string]any)["example.com"].([]any)[0].(map[string]any)["status"], "save.status"); got != "ignored" {
			t.Fatalf("save 清单未保存标记结果: %s", got)
		}

		// 直接传问题对象数组也应被接受（参数层面不必套 version/sites 外壳）。
		arrayParams, _ := json.Marshal(map[string]any{
			"site": "example.com",
			"saved": []map[string]any{
				{"id": "cccc3333", "status": "open", "firstFound": "2026-03-01"},
			},
		})
		result, data = mainRunSection(t, runner, "issues", string(arrayParams))
		if result.Status != contracts.StatusComplete {
			t.Fatalf("问题对象数组 status = %s，期望 complete", result.Status)
		}
		if got := mainNumber(t, mainObject(t, data, "counts")["total"], "counts.total"); got != 1 {
			t.Fatalf("问题对象数组 counts.total = %v，期望 1", got)
		}

		badParams, _ := json.Marshal(map[string]any{"site": "example.com", "saved": `{"version":1,"sites":{}}`})
		_, err := runner.RunSection(context.Background(), mainScope(), "issues", badParams)
		if err == nil {
			t.Fatalf("非法 saved 清单必须失败")
		}
		var contractErr *contracts.Error
		if !errors.As(err, &contractErr) || contractErr.Code != contracts.CodeInvalidParams {
			t.Fatalf("非法 saved 清单错误码 = %v，期望 invalid_params", err)
		}
	})

	// progress：没有基线时必须 dependency_missing；有基线时与当前 GSC 比较。
	addParityCase("main/progress", func(t *testing.T) {
		gsc := func(context.Context, contracts.Scope, reports.GSCQuery) (reports.GSCData, error) {
			return mainStatic([]reports.GSCRow{mainRow("", "", "web", 120, 3000, 6)}), nil
		}
		runner := mainSectionRunner(reports.DataDeps{GSC: gsc})
		result, _ := mainRunSection(t, runner, "progress", `{"site":"example.com"}`)
		if result.Status != contracts.StatusDependencyMissing {
			t.Fatalf("无基线时 status = %s，期望 dependency_missing", result.Status)
		}
		baseline, _ := json.Marshal(map[string]any{
			"clicks": 80, "impressions": 2000, "position": 8, "endDate": "2026-01-31",
		})
		params, _ := json.Marshal(map[string]any{"site": "example.com", "baseline": string(baseline)})
		result, data := mainRunSection(t, runner, "progress", string(params))
		if result.Status != contracts.StatusComplete {
			t.Fatalf("有基线时 status = %s，期望 complete", result.Status)
		}
		change := mainObject(t, data, "change")
		if got := mainNumber(t, change["clicks"], "change.clicks"); got != 40 {
			t.Fatalf("change.clicks = %v，期望 40", got)
		}
		if caveats := mainCaveats(t, data); !strings.Contains(caveats, "基线") {
			t.Fatalf("caveats 必须说明基线来源: %s", caveats)
		}
	})

	// teardown：只组织简报与数据，供 Agent 撰写；不得输出结论或排名承诺。
	addParityCase("main/teardown", func(t *testing.T) {
		gsc := func(_ context.Context, _ contracts.Scope, q reports.GSCQuery) (reports.GSCData, error) {
			if len(q.Dimensions) > 0 && q.Dimensions[0] == "page" {
				return mainStatic([]reports.GSCRow{
					mainRow("", "https://example.com/a", "web", 30, 900, 4),
				}), nil
			}
			if len(q.Dimensions) > 0 && q.Dimensions[0] == "query" {
				return mainStatic([]reports.GSCRow{
					mainRow("running shoes", "", "web", 30, 900, 4),
				}), nil
			}
			return mainStatic([]reports.GSCRow{mainRow("", "", "web", 30, 900, 4)}), nil
		}
		result, data := mainRunSection(t, mainSectionRunner(reports.DataDeps{GSC: gsc}),
			"teardown", `{"site":"example.com"}`)
		if result.Status != contracts.StatusComplete && result.Status != contracts.StatusPartial {
			t.Fatalf("teardown status = %s", result.Status)
		}
		brief := mainObject(t, data, "brief")
		if len(mainArray(t, brief, "questions")) == 0 {
			t.Fatalf("brief.questions 不能为空")
		}
		if len(mainArray(t, data, "topPages")) == 0 {
			t.Fatalf("teardown 缺少 topPages 数据")
		}
		pageFacts := mainObject(t, data, "pageFacts")
		if got := mainString(t, pageFacts["status"], "pageFacts.status"); got != "unavailable" {
			t.Fatalf("缺少 FetchPage 时 pageFacts.status = %s，期望 unavailable", got)
		}
		if caveats := mainCaveats(t, data); !strings.Contains(caveats, "不生成结论") && !strings.Contains(caveats, "不输出结论") {
			t.Fatalf("caveats 必须说明本 section 不生成结论: %s", caveats)
		}
	})
}

// TestMainReportSections 验证 15 个主报告 section 全部可路由：
// 8 个映射报告与 7 个自定义 section 都不得落到未实现或未知 section。
func TestMainReportSections(t *testing.T) {
	deps := reports.DataDeps{
		GSC: func(_ context.Context, _ contracts.Scope, q reports.GSCQuery) (reports.GSCData, error) {
			if len(q.Dimensions) > 0 && q.Dimensions[0] == "page" {
				return mainStatic([]reports.GSCRow{
					mainRow("", "https://example.com/a", "web", 30, 900, 4),
				}), nil
			}
			if len(q.Dimensions) > 0 && q.Dimensions[0] == "query" {
				return mainStatic([]reports.GSCRow{
					mainRow("running shoes", "", "web", 30, 900, 4),
				}), nil
			}
			return mainStatic([]reports.GSCRow{mainRow("", "", "web", 30, 900, 4)}), nil
		},
		Bing: func(_ context.Context, _ contracts.Scope, _ reports.GSCQuery) (reports.GSCData, error) {
			return mainStatic([]reports.GSCRow{mainRow("shoes", "", "web", 3, 60, 5)}), nil
		},
	}
	// 为 traffic-drop / google-updates（每日日期维度）补齐连续日行。
	mainGSC := deps.GSC
	deps.GSC = func(ctx context.Context, scope contracts.Scope, q reports.GSCQuery) (reports.GSCData, error) {
		if len(q.Dimensions) == 1 && q.Dimensions[0] == "date" {
			rows := make([]reports.GSCRow, 0, 90)
			start, errStart := time.Parse("2006-01-02", q.StartDate)
			end, errEnd := time.Parse("2006-01-02", q.EndDate)
			if errStart == nil && errEnd == nil {
				for day := start; !day.After(end); day = day.AddDate(0, 0, 1) {
					row := mainRow("", "", "web", 3, 60, 5)
					row.Date = day.Format("2006-01-02")
					rows = append(rows, row)
				}
			}
			return mainStatic(rows), nil
		}
		return mainGSC(ctx, scope, q)
	}
	runner := mainSectionRunner(deps)
	custom := map[string]bool{
		"overview": true, "ai-queries": true, "image-search": true,
		"bing": true, "issues": true, "progress": true, "teardown": true,
	}
	sections := reports.Sections()
	if len(sections) != 15 {
		t.Fatalf("主报告 section = %d，期望 15", len(sections))
	}
	routedCustom := 0
	for _, spec := range sections {
		result, data := mainRunSection(t, runner, spec.ID, `{"site":"example.com"}`)
		if result.Status == contracts.StatusFailed {
			t.Fatalf("section %s 落到了失败状态", spec.ID)
		}
		if custom[spec.ID] {
			routedCustom++
			// issues/progress 在缺少本机存储或基线时保持 dependency_missing 且不带 data；
			// 其余自定义 section 必须由自定义处理器返回 section 字段。
			if len(result.Data) > 0 {
				if got := mainString(t, data["section"], spec.ID+".section"); got != spec.ID {
					t.Fatalf("自定义 section %s 未路由到自定义处理器（data.section=%s）", spec.ID, got)
				}
			} else if result.Status != contracts.StatusDependencyMissing {
				t.Fatalf("自定义 section %s 没有数据却不是 dependency_missing: %s", spec.ID, result.Status)
			}
		} else if spec.ReportID != "" {
			if len(result.Data) == 0 {
				t.Fatalf("映射 section %s 没有返回报告数据", spec.ID)
			}
		}
	}
	if routedCustom != 7 {
		t.Fatalf("自定义 section 路由数 = %d，期望 7", routedCustom)
	}
}
