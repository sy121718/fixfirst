package contract_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/crawl"
	"mygo-seo/internal/performance"
	"mygo-seo/internal/reports"
)

// 本文件登记抓取/技术/性能类别（technical/*）的 9 个报告一致性用例。
// 夹具是合成的 crawl/performance 证据，不访问网络、不依赖真实账号。

// techFixedNow 固定时钟，避免生成时间进入差分。
func techFixedNow() time.Time {
	return time.Date(2026, 11, 19, 10, 0, 0, 0, time.UTC)
}

// techTestScope 返回报告要求的 site 作用域。
func techTestScope() contracts.Scope {
	return contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 2}
}

// techRunner 用给定依赖构建注册了全部报告的执行器。
func techRunner(deps reports.DataDeps) *reports.Runner {
	deps.Now = techFixedNow
	runner := reports.NewRunner()
	reports.RegisterAll(runner, deps)
	return runner
}

// techRunReport 执行报告并按通用对象返回 data，便于逐字段断言。
func techRunReport(t *testing.T, deps reports.DataDeps, id, params string) (contracts.Result, map[string]any) {
	t.Helper()
	result, err := techRunner(deps).Run(context.Background(), techTestScope(), id, json.RawMessage(params))
	if err != nil {
		t.Fatalf("%s 执行失败: %v", id, err)
	}
	if result.Status == contracts.StatusFailed {
		t.Fatalf("%s 返回 failed: %v", id, result.Warnings)
	}
	var data map[string]any
	if len(result.Data) > 0 {
		if err := json.Unmarshal(result.Data, &data); err != nil {
			t.Fatalf("%s 输出不是 JSON 对象: %v", id, err)
		}
	}
	return result, data
}

// techAssertMissingDependency 断言某报告在依赖缺失时返回 dependency_missing 而非伪造数据。
func techAssertMissingDependency(t *testing.T, id, params string) {
	t.Helper()
	result, err := techRunner(reports.DataDeps{}).Run(context.Background(), techTestScope(),
		id, json.RawMessage(params))
	if err != nil {
		t.Fatalf("%s 缺失依赖不应返回错误: %v", id, err)
	}
	if result.Status != contracts.StatusDependencyMissing {
		t.Fatalf("%s 缺失依赖状态 = %s，期望 dependency_missing", id, result.Status)
	}
	if len(result.Data) != 0 {
		t.Fatalf("%s 缺失依赖不应伪造 data", id)
	}
}

// techObject 读取嵌套对象；缺失直接失败，避免断言静默跳过。
func techObject(t *testing.T, data map[string]any, key string) map[string]any {
	t.Helper()
	value, ok := data[key].(map[string]any)
	if !ok {
		t.Fatalf("缺少对象字段 %s: %v", key, data)
	}
	return value
}

// techArray 读取数组；缺失直接失败。
func techArray(t *testing.T, data map[string]any, key string) []any {
	t.Helper()
	value, ok := data[key].([]any)
	if !ok {
		t.Fatalf("缺少数组字段 %s", key)
	}
	return value
}

// techRule 构造一条规则命中证据。
func techRule(id, category, severity, title, detail string) crawl.RuleFinding {
	return crawl.RuleFinding{ID: id, Category: category, Severity: severity, Title: title, Detail: detail}
}

// techPage 构造一个 200 OK 的已解析页面证据。
func techPage(rawURL, title, description string, rules ...crawl.RuleFinding) crawl.PageEvidence {
	return crawl.PageEvidence{
		RequestedURL:    rawURL,
		FinalURL:        rawURL,
		HTTPStatus:      200,
		ContentType:     "text/html; charset=utf-8",
		Title:           title,
		MetaDescription: description,
		Canonical:       crawl.CanonicalEvidence{Status: "single", URL: rawURL},
		Rules:           rules,
		DurationMS:      120,
	}
}

// techFixturePages 返回覆盖 metadata、链接、响应、索引与性能规则的合成页面。
func techFixturePages() []crawl.PageEvidence {
	return []crawl.PageEvidence{
		techPage("https://example.com/", "Home", "Home page description"),
		techPage("https://example.com/thin", "Thin page", "",
			techRule("missing_meta_description", "metadata", "medium", "Meta description missing", "未声明 meta description"),
			techRule("h1_missing", "headings", "low", "Missing H1", "页面有 0 个 H1"),
		),
		techPage("https://example.com/noindex", "Private", "Private page",
			techRule("noindex", "indexability", "high", "Page is noindex", "meta robots 或 X-Robots-Tag 声明 noindex"),
		),
		techPage("https://example.com/slow", "Slow", "Slow page",
			techRule("slow_response", "performance", "low", "Slow response", "页面抓取耗时 3200ms"),
		),
		{
			RequestedURL: "https://example.com/gone",
			FinalURL:     "https://example.com/gone",
			HTTPStatus:   404,
			ContentType:  "text/html",
			Rules: []crawl.RuleFinding{
				techRule("client_error", "response", "high", "Client error response", "最终响应 HTTP 404"),
			},
			DurationMS: 80,
		},
	}
}

// techCrawlDeps 用固定页面集合构造 Crawl 依赖；状态与跳过项由调用方指定。
func techCrawlDeps(pages []crawl.PageEvidence, status string, skipped []crawl.SkipRecord) reports.DataDeps {
	return reports.DataDeps{
		Crawl: func(ctx context.Context, scope contracts.Scope, opts crawl.CrawlOptions) (crawl.CrawlResult, error) {
			selected := pages
			// 站点抓取（MaxDepth>0）返回全部合成页面；URL 列表审计按种子精确匹配。
			if len(opts.Seeds) > 0 && opts.MaxDepth == 0 {
				selected = make([]crawl.PageEvidence, 0, len(pages))
				wanted := map[string]bool{}
				for _, seed := range opts.Seeds {
					wanted[seed] = true
				}
				for _, page := range pages {
					if wanted[page.RequestedURL] {
						selected = append(selected, page)
					}
				}
				if len(selected) == 0 {
					selected = pages
				}
			}
			return crawl.CrawlResult{
				Status:    status,
				Pages:     selected,
				Skipped:   skipped,
				PagesRead: len(selected),
				Warnings:  []string{"合成夹具：状态由测试指定"},
			}, nil
		},
	}
}

// techFetchDeps 用单个页面证据构造 FetchPage 依赖。
func techFetchDeps(page crawl.PageEvidence) reports.DataDeps {
	return reports.DataDeps{
		FetchPage: func(ctx context.Context, rawURL string, opts crawl.CrawlOptions) (crawl.PageEvidence, error) {
			return page, nil
		},
	}
}

// techHasTopFixRule 判断队列中是否包含指定规则。
func techHasTopFixRule(items []any, ruleID string) bool {
	for _, item := range items {
		if entry, ok := item.(map[string]any); ok && entry["ruleId"] == ruleID {
			return true
		}
	}
	return false
}

// techAuditPageCase 登记 audit-page：单页证据、建议与缺失依赖降级。
func techAuditPageCase(t *testing.T) {
	page := techPage("https://example.com/thin", "Thin page", "",
		techRule("missing_meta_description", "metadata", "medium", "Meta description missing", "未声明 meta description"),
		techRule("h1_missing", "headings", "low", "Missing H1", "页面有 0 个 H1"),
	)
	result, data := techRunReport(t, techFetchDeps(page), "audit-page", `{"url":"https://example.com/thin"}`)
	if result.Status != contracts.StatusComplete {
		t.Fatalf("audit-page 状态 = %s，期望 complete", result.Status)
	}
	if data["url"] != "https://example.com/thin" {
		t.Fatalf("url 字段不符: %v", data["url"])
	}
	observed := techObject(t, data, "page")
	if techObject(t, observed, "h1")["status"] != "missing" {
		t.Fatalf("H1 状态不符: %v", observed["h1"])
	}
	if techObject(t, observed, "metaDescription")["present"] != false {
		t.Fatalf("meta description 观测不符: %v", observed["metaDescription"])
	}
	issues := techArray(t, data, "issues")
	if len(issues) != 2 || issues[0].(map[string]any)["ruleId"] != "missing_meta_description" {
		t.Fatalf("issues 不符: %v", issues)
	}
	if len(techArray(t, data, "recommendations")) != 1 {
		t.Fatalf("recommendations 应仅含 H1 建议")
	}
	techArray(t, data, "evidence")
	if techObject(t, data, "provenance")["reportId"] != "audit-page" {
		t.Fatalf("provenance.reportId 不符")
	}
	if techObject(t, data, "fetchDiagnostics")["httpStatus"].(float64) != 200 {
		t.Fatalf("fetchDiagnostics.httpStatus 不符")
	}
	techAssertMissingDependency(t, "audit-page", `{"url":"https://example.com/"}`)
}

// techAuditURLsCase 登记 audit-urls：计数、fix/review 分列与排序。
func techAuditURLsCase(t *testing.T) {
	deps := techCrawlDeps(techFixturePages(), contracts.StatusPartial,
		[]crawl.SkipRecord{{URL: "https://example.com/blocked", Reason: "robots_disallowed"}})
	result, data := techRunReport(t, deps, "audit-urls",
		`{"urls":["https://example.com/","https://example.com/thin","https://example.com/noindex","https://example.com/slow","https://example.com/gone"]}`)
	if result.Status != contracts.StatusPartial {
		t.Fatalf("audit-urls 状态 = %s，期望 partial", result.Status)
	}
	selection := techObject(t, data, "selection")
	if selection["requested"].(float64) != 5 || selection["attempted"].(float64) != 5 || selection["skipped"].(float64) != 1 {
		t.Fatalf("selection 计数不符: %v", selection)
	}
	summary := techObject(t, data, "summary")
	if summary["statusErrors"].(float64) != 1 {
		t.Fatalf("statusErrors = %v，期望 1（404 是响应而非抓取失败）", summary["statusErrors"])
	}
	fixes := techArray(t, data, "topFixes")
	if len(fixes) != 3 {
		t.Fatalf("topFixes 数量 = %d，期望 3（fix 类规则）", len(fixes))
	}
	if fixes[0].(map[string]any)["ruleId"] != "client_error" {
		t.Fatalf("topFixes 首项 = %v，期望 client_error", fixes[0].(map[string]any)["ruleId"])
	}
	if techHasTopFixRule(fixes, "noindex") {
		t.Fatalf("review 类规则不应进入 topFixes")
	}
	previous := 1 << 30
	for _, item := range fixes {
		if score := int(item.(map[string]any)["score"].(float64)); score > previous {
			t.Fatalf("topFixes 未按分数降序")
		} else {
			previous = score
		}
	}
	review := techArray(t, data, "reviewObservations")
	if !techHasTopFixRule(review, "noindex") || !techHasTopFixRule(review, "slow_response") {
		t.Fatalf("reviewObservations 缺少 noindex/slow_response: %v", review)
	}
	if review[0].(map[string]any)["ruleId"] != "noindex" {
		t.Fatalf("reviewObservations 首项 = %v，期望 noindex", review[0].(map[string]any)["ruleId"])
	}
	techAssertMissingDependency(t, "audit-urls", `{"urls":["https://example.com/"]}`)
}

// techSiteCrawlCase 登记 site-crawl：计数汇总、失败证据与 caveats。
func techSiteCrawlCase(t *testing.T) {
	deps := techCrawlDeps(techFixturePages(), contracts.StatusPartial,
		[]crawl.SkipRecord{{URL: "https://example.com/private", Reason: "robots_disallowed"}})
	result, data := techRunReport(t, deps, "site-crawl", `{"url":"https://example.com/","maxPages":5}`)
	if result.Status != contracts.StatusPartial {
		t.Fatalf("site-crawl 状态 = %s，期望 partial", result.Status)
	}
	summary := techObject(t, data, "summary")
	if summary["totalPages"].(float64) != 5 || summary["skipped"].(float64) != 1 {
		t.Fatalf("summary 计数不符: %v", summary)
	}
	if summary["nonIndexablePages"].(float64) != 1 || summary["highIssues"].(float64) != 2 {
		t.Fatalf("索引/严重度计数不符: %v", summary)
	}
	if data["pageLimitReached"] != true {
		t.Fatalf("达到 maxPages 时应标记 pageLimitReached")
	}
	if techObject(t, data, "config")["strategy"] != "full" {
		t.Fatalf("config.strategy 不符: %v", techObject(t, data, "config"))
	}
	fixes := techArray(t, data, "topFixes")
	for _, ruleID := range []string{"client_error", "missing_meta_description", "h1_missing"} {
		if !techHasTopFixRule(fixes, ruleID) {
			t.Fatalf("topFixes 缺少 %s", ruleID)
		}
	}
	review := techArray(t, data, "reviewObservations")
	for _, ruleID := range []string{"noindex", "slow_response"} {
		if !techHasTopFixRule(review, ruleID) {
			t.Fatalf("reviewObservations 缺少 %s", ruleID)
		}
	}
	if len(techArray(t, data, "caveats")) == 0 {
		t.Fatalf("site-crawl 必须带 caveats")
	}
	techAssertMissingDependency(t, "site-crawl", `{"url":"https://example.com/"}`)
}

// techTopFixesCase 登记 top-fixes：limit、category 过滤与未接入数据源标注。
func techTopFixesCase(t *testing.T) {
	deps := techCrawlDeps(techFixturePages(), contracts.StatusPartial, nil)
	_, data := techRunReport(t, deps, "top-fixes", `{"url":"https://example.com/","limit":2,"category":"metadata"}`)
	fixes := techArray(t, data, "topFixes")
	if len(fixes) != 1 || fixes[0].(map[string]any)["ruleId"] != "missing_meta_description" {
		t.Fatalf("metadata 分类 topFixes 不符: %v", fixes)
	}
	factors := fixes[0].(map[string]any)["scoreFactors"].(map[string]any)
	for _, key := range []string{"searchVisibleUrls", "clicks", "impressions", "sessions"} {
		if _, exists := factors[key]; exists {
			t.Fatalf("未接入 GSC/GA4 时不应写入 %s（不按 0 计）", key)
		}
	}
	sources := techObject(t, data, "dataSources")
	if techObject(t, sources, "searchConsole")["status"] != "unavailable" ||
		techObject(t, sources, "analytics")["status"] != "unavailable" {
		t.Fatalf("未接入数据源必须显式标注 unavailable: %v", sources)
	}
	_, all := techRunReport(t, deps, "top-fixes", `{"url":"https://example.com/","limit":2}`)
	if len(techArray(t, all, "topFixes")) != 2 {
		t.Fatalf("limit=2 未生效")
	}
	techAssertMissingDependency(t, "top-fixes", `{"url":"https://example.com/"}`)
}

// techInternalLinksCase 登记 internal-links：目标核验与缺证据时的显式降级。
func techInternalLinksCase(t *testing.T) {
	deps := techCrawlDeps(techFixturePages(), contracts.StatusPartial, nil)
	_, data := techRunReport(t, deps, "internal-links",
		`{"site":"https://example.com/","targetUrl":"https://example.com/noindex"}`)
	if data["mode"] != "url" {
		t.Fatalf("mode = %v，期望 url", data["mode"])
	}
	target := techObject(t, data, "target")
	if target["status"] != "target-not-linkable" || target["indexable"] != false {
		t.Fatalf("目标核验不符: %v", target)
	}
	if len(techArray(t, data, "gaps")) != 1 {
		t.Fatalf("gaps 应为 1")
	}
	for _, key := range []string{"linkGraph", "anchorEvidence", "placementEvidence"} {
		if techObject(t, data, key)["status"] != "unavailable" {
			t.Fatalf("%s 缺证据时必须标 unavailable", key)
		}
	}
	if techObject(t, data, "summary")["pagesCrawled"].(float64) != 5 {
		t.Fatalf("pagesCrawled 不符: %v", techObject(t, data, "summary")["pagesCrawled"])
	}
	techAssertMissingDependency(t, "internal-links", `{"site":"https://example.com/"}`)
}

// techCrawlerRulesCase 登记 crawler-rules：目录、分类过滤与空结果。
func techCrawlerRulesCase(t *testing.T) {
	_, data := techRunReport(t, reports.DataDeps{}, "crawler-rules", `{}`)
	if len(techArray(t, data, "rules")) != 22 || len(techArray(t, data, "ruleIds")) != 22 {
		t.Fatalf("规则目录数量不符")
	}
	first := techArray(t, data, "rules")[0].(map[string]any)
	if first["id"] != "missing_title" || first["severity"] != "high" {
		t.Fatalf("首条规则不符: %v", first)
	}
	if len(first["evidenceFields"].([]any)) == 0 {
		t.Fatalf("规则必须声明证据要求")
	}
	_, canonical := techRunReport(t, reports.DataDeps{}, "crawler-rules", `{"category":"canonical"}`)
	if len(techArray(t, canonical, "rules")) != 6 {
		t.Fatalf("canonical 规则数量不符")
	}
	empty, data := techRunReport(t, reports.DataDeps{}, "crawler-rules", `{"category":"images"}`)
	if empty.Status != contracts.StatusEmpty || len(techArray(t, data, "rules")) != 0 {
		t.Fatalf("无匹配分类应返回 empty 且无规则")
	}
}

// techExplainCrawlIssueCase 登记 explain-crawl-issue：单规则解释与未知规则拒绝。
func techExplainCrawlIssueCase(t *testing.T) {
	_, data := techRunReport(t, reports.DataDeps{}, "explain-crawl-issue", `{"ruleId":"missing_title"}`)
	if data["ruleId"] != "missing_title" || data["category"] != "metadata" {
		t.Fatalf("规则解释字段不符: %v", data)
	}
	if data["howToFix"] == "" || data["howToVerify"] == "" {
		t.Fatalf("解释必须给出修复与验证步骤")
	}
	_, err := techRunner(reports.DataDeps{}).Run(context.Background(), techTestScope(),
		"explain-crawl-issue", json.RawMessage(`{"ruleId":"no_such_rule"}`))
	contractErr, ok := err.(*contracts.Error)
	if !ok || contractErr.Code != contracts.CodeInvalidParams {
		t.Fatalf("未知规则错误码不符: %v", err)
	}
}

// techRedirectTraceCase 登记 redirect-trace：逐跳链、最终页核验与 canonical 不一致。
func techRedirectTraceCase(t *testing.T) {
	page := crawl.PageEvidence{
		RequestedURL: "https://example.com/old",
		FinalURL:     "https://example.com/new",
		HTTPStatus:   200,
		ContentType:  "text/html",
		Title:        "New page",
		Canonical: crawl.CanonicalEvidence{
			Status:   "single",
			URL:      "https://example.com/canonical-target",
			Mismatch: true,
		},
		RedirectChain: []crawl.RedirectHop{
			{From: "https://example.com/old", Status: 301, Location: "https://example.com/new"},
		},
		DurationMS: 150,
	}
	result, data := techRunReport(t, techFetchDeps(page), "redirect-trace", `{"url":"https://example.com/old"}`)
	if result.Status != contracts.StatusComplete {
		t.Fatalf("redirect-trace 状态 = %s，期望 complete", result.Status)
	}
	summary := techObject(t, data, "summary")
	if summary["hops"].(float64) != 1 || summary["outcome"] != "done" || summary["finalStatus"].(float64) != 200 {
		t.Fatalf("summary 不符: %v", summary)
	}
	issues := summary["issues"].([]any)
	if len(issues) != 1 || issues[0] != "canonical-mismatch" {
		t.Fatalf("issues = %v，期望 [canonical-mismatch]", issues)
	}
	if len(techArray(t, data, "chain")) != 2 {
		t.Fatalf("chain 应含跳转与最终页")
	}
	final := techObject(t, data, "finalPage")
	if final["canonical"] != "https://example.com/canonical-target" || final["indexable"] != true {
		t.Fatalf("finalPage 不符: %v", final)
	}
	techAssertMissingDependency(t, "redirect-trace", `{"url":"https://example.com/old"}`)
}

// techPerformanceAuditCase 登记 performance-audit：lab/field/fallback 严格分列。
func techPerformanceAuditCase(t *testing.T) {
	fieldP75 := 2100.0
	deps := reports.DataDeps{
		Performance: func(ctx context.Context, rawURL string) (performance.PerformanceResult, error) {
			return performance.PerformanceResult{
				Status:   contracts.StatusPartial,
				URL:      rawURL,
				Strategy: "mobile",
				Lab: performance.LabData{
					LabStatus: performance.LabStatus{
						Provider:    "lighthouse",
						Status:      contracts.StatusDependencyMissing,
						Reason:      "未找到 Lighthouse/浏览器运行时",
						FailureCode: "binary_missing",
					},
				},
				Field: performance.FieldReport{
					FieldStatus: performance.FieldStatus{Provider: "crux", Status: "available", FormFactor: "PHONE"},
					Metrics: map[string]performance.FieldMetric{
						"largest_contentful_paint": {P75: &fieldP75, Unit: "ms", Rating: "good"},
					},
				},
				Fallback: &performance.FallbackEvidence{
					RequestedURL: rawURL,
					FinalURL:     rawURL,
					HTTPStatus:   200,
					DurationMS:   240,
				},
				Caveats: []string{"Lighthouse lab 数据不可用；回退证据仅为未评分的 HTTP 传输数据。"},
			}, nil
		},
	}
	result, data := techRunReport(t, deps, "performance-audit", `{"url":"https://example.com/"}`)
	if result.Status != contracts.StatusPartial || data["source"] != "fetch-fallback" {
		t.Fatalf("performance-audit 状态/source 不符: %s/%v", result.Status, data["source"])
	}
	if _, exists := data["score"]; exists {
		t.Fatalf("浏览器缺失时不应输出 score（必须为 nil）")
	}
	if _, exists := data["labMetrics"]; exists {
		t.Fatalf("lab 不可用时不应输出 labMetrics")
	}
	lab := techObject(t, data, "labDataStatus")
	if lab["status"] != contracts.StatusDependencyMissing || lab["failureCode"] != "binary_missing" {
		t.Fatalf("lab 状态不符: %v", lab)
	}
	if techObject(t, data, "fieldDataStatus")["status"] != "available" {
		t.Fatalf("field 状态不符")
	}
	lcp := techObject(t, techObject(t, data, "fieldMetrics"), "largest_contentful_paint")
	if lcp["p75"].(float64) != 2100 {
		t.Fatalf("field p75 不符: %v", lcp["p75"])
	}
	if techObject(t, data, "fallback")["durationMs"].(float64) != 240 {
		t.Fatalf("fallback 耗时不符")
	}

	// lab 可用时 score 与 labMetrics 分列输出，field 仍独立存在。
	score := 87
	labDeps := reports.DataDeps{
		Performance: func(ctx context.Context, rawURL string) (performance.PerformanceResult, error) {
			return performance.PerformanceResult{
				Status:   contracts.StatusComplete,
				URL:      rawURL,
				Strategy: "mobile",
				Lab: performance.LabData{
					LabStatus: performance.LabStatus{Provider: "lighthouse", Status: "available"},
					Score:     &score,
				},
				Field: performance.FieldReport{
					FieldStatus: performance.FieldStatus{Provider: "crux", Status: "not_configured"},
				},
			}, nil
		},
	}
	labResult, labData := techRunReport(t, labDeps, "performance-audit",
		`{"url":"https://example.com/","strategy":"mobile"}`)
	if labResult.Status != contracts.StatusComplete || labData["source"] != "lighthouse" {
		t.Fatalf("lab 可用状态/source 不符: %s/%v", labResult.Status, labData["source"])
	}
	if labData["score"].(float64) != 87 {
		t.Fatalf("score = %v，期望 87", labData["score"])
	}
	techAssertMissingDependency(t, "performance-audit", `{"url":"https://example.com/"}`)
}

func init() {
	addParityCase("technical/audit-page", techAuditPageCase)
	addParityCase("technical/audit-urls", techAuditURLsCase)
	addParityCase("technical/site-crawl", techSiteCrawlCase)
	addParityCase("technical/top-fixes", techTopFixesCase)
	addParityCase("technical/internal-links", techInternalLinksCase)
	addParityCase("technical/crawler-rules", techCrawlerRulesCase)
	addParityCase("technical/explain-crawl-issue", techExplainCrawlIssueCase)
	addParityCase("technical/redirect-trace", techRedirectTraceCase)
	addParityCase("technical/performance-audit", techPerformanceAuditCase)
}
