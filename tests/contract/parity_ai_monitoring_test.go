package contract_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/crawl"
	"mygo-seo/internal/reports"
)

// parityNow 是合成夹具使用的固定时钟，确保日期窗口稳定。
var parityNow = time.Date(2026, 11, 19, 10, 0, 0, 0, time.UTC)

// parityScope 是合法的 site 作用域。
var parityScope = contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 11, SiteID: 22}

func init() {
	addParityCase("ai-search/ai-referrals", runParityAIReferrals)
	addParityCase("ai-search/ai-referrals-missing-ga4", runParityAIReferralsMissingGA4)
	addParityCase("ai-search/page-opportunities", runParityPageOpportunities)
	addParityCase("ai-search/content-optimization", runParityContentOptimization)
	addParityCase("monitoring/index-coverage", runParityIndexCoverage)
	addParityCase("monitoring/index-coverage-inconsistent", runParityIndexCoverageInconsistent)
	addParityCase("monitoring/index-coverage-missing", runParityIndexCoverageMissing)
	addParityCase("monitoring/link-recovery", runParityLinkRecovery)
	addParityCase("setup/setup-check", runParitySetupCheck)
}

// parityRun 用给定依赖执行一个报告并返回结果与解码后的对象。
func parityRun(t *testing.T, deps reports.DataDeps, id, params string) (contracts.Result, map[string]any) {
	t.Helper()
	if deps.Now == nil {
		deps.Now = func() time.Time { return parityNow }
	}
	runner := reports.NewRunner()
	reports.RegisterAll(runner, deps)
	result, err := runner.Run(context.Background(), parityScope, id, json.RawMessage(params))
	if err != nil {
		t.Fatalf("%s 执行失败: %v", id, err)
	}
	if len(result.Data) == 0 {
		return result, nil
	}
	var decoded map[string]any
	if err := json.Unmarshal(result.Data, &decoded); err != nil {
		t.Fatalf("%s 结果不是合法 JSON 对象: %v\n%s", id, err, result.Data)
	}
	return result, decoded
}

func parityObject(t *testing.T, value any, path string) map[string]any {
	t.Helper()
	object, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("%s 不是对象: %T", path, value)
	}
	return object
}

func paritySlice(t *testing.T, value any, path string) []any {
	t.Helper()
	items, ok := value.([]any)
	if !ok {
		t.Fatalf("%s 不是数组: %T", path, value)
	}
	return items
}

func parityNumber(t *testing.T, object map[string]any, key string) float64 {
	t.Helper()
	value, ok := object[key]
	if !ok {
		t.Fatalf("缺少字段 %s", key)
	}
	number, ok := value.(float64)
	if !ok {
		t.Fatalf("%s 不是数字: %T", key, value)
	}
	return number
}

func parityString(t *testing.T, object map[string]any, key string) string {
	t.Helper()
	value, ok := object[key]
	if !ok {
		t.Fatalf("缺少字段 %s", key)
	}
	text, ok := value.(string)
	if !ok {
		t.Fatalf("%s 不是字符串: %T", key, value)
	}
	return text
}

// parityRequireEnvelope 断言 evidence/caveats/provenance 与 dataStatus 存在。
func parityRequireEnvelope(t *testing.T, report map[string]any) {
	t.Helper()
	if _, ok := report["evidence"].([]any); !ok {
		t.Fatalf("报告缺少 evidence 数组")
	}
	if _, ok := report["caveats"].([]any); !ok {
		t.Fatalf("报告缺少 caveats 数组")
	}
	provenance := parityObject(t, report["provenance"], "provenance")
	if provenance["reportId"] == "" {
		t.Fatalf("provenance 缺少 reportId")
	}
	if parityString(t, report, "dataStatus") == "" {
		t.Fatalf("报告缺少 dataStatus")
	}
}

// --- ai-referrals ---

func runParityAIReferrals(t *testing.T) {
	deps := reports.DataDeps{
		GA4: func(_ context.Context, _ contracts.Scope, query reports.GA4Query) (reports.GA4Data, error) {
			if query.Property != "properties/123" {
				t.Fatalf("GA4 property = %s", query.Property)
			}
			if len(query.Dimensions) == 1 && query.Dimensions[0] == "sessionSource" {
				return reports.GA4Data{
					Status: contracts.StatusComplete,
					Rows: []reports.GA4Row{
						{SessionSource: "chatgpt.com", Sessions: 8, KeyEvents: 2},
						{SessionSource: "www.perplexity.ai", Sessions: 3, KeyEvents: 1},
						{SessionSource: "google", Sessions: 50},
					},
				}, nil
			}
			if len(query.Dimensions) == 3 {
				return reports.GA4Data{
					Status: contracts.StatusComplete,
					Rows: []reports.GA4Row{
						{Date: "20261110", SessionSource: "chatgpt.com", LandingPage: "/pricing", Sessions: 5, KeyEvents: 2},
						{Date: "20261111", SessionSource: "perplexity.ai", LandingPage: "/blog/guide", Sessions: 3, KeyEvents: 1},
						{Date: "20261112", SessionSource: "chatgpt.com", LandingPage: "/pricing", Sessions: 3},
					},
				}, nil
			}
			t.Fatalf("未预期的 GA4 查询维度: %v", query.Dimensions)
			return reports.GA4Data{}, nil
		},
	}
	result, report := parityRun(t, deps, "ai-referrals",
		`{"property":"properties/123","startDate":"28daysAgo","endDate":"yesterday","resultLimit":1}`)
	if result.Status != contracts.StatusComplete {
		t.Fatalf("ai-referrals 状态 = %s", result.Status)
	}
	parityRequireEnvelope(t, report)

	findings := parityObject(t, report["findings"], "findings")
	sources := paritySlice(t, findings["sources"], "findings.sources")
	if len(sources) != 2 {
		t.Fatalf("已知 AI 来源数量 = %d，期望 2", len(sources))
	}
	first := parityObject(t, sources[0], "sources[0]")
	if parityString(t, first, "label") != "ChatGPT" {
		t.Fatalf("来源排序不符: %v", first["label"])
	}
	if parityNumber(t, first, "sessions") != 8 {
		t.Fatalf("ChatGPT sessions = %v", first["sessions"])
	}
	// totalUsers 不可相加：保持 null，而不是 0 或行值之和。
	summary := parityObject(t, findings["summary"], "findings.summary")
	if summary["totalUsers"] != nil {
		t.Fatalf("totalUsers 应为 null，实际 %v", summary["totalUsers"])
	}
	if parityString(t, summary, "totalUsersStatus") != "not-reported" {
		t.Fatalf("totalUsersStatus = %v", summary["totalUsersStatus"])
	}
	// 固定落地页排序：按会话降序，且受 resultLimit 约束。
	landingPages := paritySlice(t, findings["landingPages"], "findings.landingPages")
	if len(landingPages) != 1 {
		t.Fatalf("resultLimit=1 时落地页数量 = %d", len(landingPages))
	}
	page := parityObject(t, landingPages[0], "landingPages[0]")
	if parityString(t, page, "landingPage") != "/pricing" {
		t.Fatalf("首个落地页 = %v", page["landingPage"])
	}
	if parityNumber(t, page, "sessions") != 8 {
		t.Fatalf("落地页会话 = %v", page["sessions"])
	}
	selection := parityObject(t, report["selection"], "selection")
	if parityNumber(t, selection, "returnedRows") != 1 || parityNumber(t, selection, "omittedRows") != 1 {
		t.Fatalf("选择约束不符: %v", selection)
	}
	methodology := parityObject(t, report["methodology"], "methodology")
	if methodology["attributionDimension"] != "sessionSource" {
		t.Fatalf("归因维度 = %v", methodology["attributionDimension"])
	}
}

func runParityAIReferralsMissingGA4(t *testing.T) {
	result, _ := parityRun(t, reports.DataDeps{}, "ai-referrals", `{"property":"properties/123"}`)
	if result.Status != contracts.StatusDependencyMissing {
		t.Fatalf("无 GA4 时状态 = %s，期望 dependency_missing", result.Status)
	}
	if len(result.Warnings) == 0 || !strings.Contains(result.Warnings[0], contracts.StatusDependencyMissing) {
		t.Fatalf("缺少降级警告: %v", result.Warnings)
	}
}

// --- page-opportunities / content-optimization ---

func parityPageDeps(t *testing.T) reports.DataDeps {
	t.Helper()
	return reports.DataDeps{
		GSC: func(_ context.Context, _ contracts.Scope, query reports.GSCQuery) (reports.GSCData, error) {
			if len(query.Dimensions) != 2 {
				t.Fatalf("GSC 维度 = %v", query.Dimensions)
			}
			return reports.GSCData{
				Status:    contracts.StatusComplete,
				StartDate: query.StartDate,
				EndDate:   query.EndDate,
				Rows: []reports.GSCRow{
					{Query: "seo audit tool", Page: "https://example.com/tools/audit", Clicks: 2, Impressions: 1000, CTR: 0.002, Position: 3, HasClicks: true, HasImpr: true, HasCTR: true, HasPosition: true},
					{Query: "example brand", Page: "https://example.com/tools/audit", Clicks: 5, Impressions: 50, CTR: 0.1, Position: 1, HasClicks: true, HasImpr: true, HasCTR: true, HasPosition: true},
					{Query: "tiny volume query", Page: "https://example.com/tools/audit", Clicks: 0, Impressions: 2, CTR: 0, Position: 8, HasClicks: true, HasImpr: true, HasCTR: true, HasPosition: true},
					{Query: "other page query", Page: "https://example.com/other", Clicks: 1, Impressions: 500, CTR: 0.002, Position: 5, HasClicks: true, HasImpr: true, HasCTR: true, HasPosition: true},
				},
			}, nil
		},
		FetchPage: func(_ context.Context, rawURL string, _ crawl.CrawlOptions) (crawl.PageEvidence, error) {
			if rawURL != "https://example.com/tools/audit" {
				t.Fatalf("抓取 URL = %s", rawURL)
			}
			return crawl.PageEvidence{
				RequestedURL:    rawURL,
				FinalURL:        rawURL,
				HTTPStatus:      200,
				Title:           "SEO audit tool",
				MetaDescription: "Best SEO audit tool for teams",
				Canonical:       crawl.CanonicalEvidence{Status: "single", URL: rawURL},
			}, nil
		},
	}
}

func runParityPageOpportunities(t *testing.T) {
	deps := parityPageDeps(t)
	result, report := parityRun(t, deps, "page-opportunities",
		`{"site":"https://example.com/","url":"https://example.com/tools/audit","days":28,"minImpressions":10}`)
	if result.Status != contracts.StatusComplete {
		t.Fatalf("page-opportunities 状态 = %s", result.Status)
	}
	parityRequireEnvelope(t, report)

	selection := parityObject(t, report["selection"], "selection")
	if parityNumber(t, selection, "sourceRows") != 4 {
		t.Fatalf("sourceRows = %v", selection["sourceRows"])
	}
	if parityNumber(t, selection, "wrongPageRows") != 1 {
		t.Fatalf("wrongPageRows = %v", selection["wrongPageRows"])
	}
	if parityNumber(t, selection, "belowMinimumRows") != 1 {
		t.Fatalf("belowMinimumRows = %v", selection["belowMinimumRows"])
	}
	if parityNumber(t, selection, "brandRows") != 1 {
		t.Fatalf("brandRows = %v", selection["brandRows"])
	}

	verification := parityObject(t, report["verification"], "verification")
	if verification["status"] != "verified" {
		t.Fatalf("页面验证状态 = %v", verification["status"])
	}

	findings := parityObject(t, report["findings"], "findings")
	items := paritySlice(t, findings["items"], "findings.items")
	if len(items) != 1 {
		t.Fatalf("items = %d，期望 1", len(items))
	}
	item := parityObject(t, items[0], "items[0]")
	if parityString(t, item, "query") != "seo audit tool" {
		t.Fatalf("查询 = %v", item["query"])
	}
	if parityString(t, item, "opportunityType") != "ctr" {
		t.Fatalf("机会类型 = %v", item["opportunityType"])
	}
	if parityString(t, item, "recommendation") == "" {
		t.Fatalf("缺少改进建议")
	}
	// 方向性缺口允许存在，但不得出现点击或排名承诺。
	for _, banned := range []string{"guarantee", "will increase clicks", "保证提升"} {
		if strings.Contains(strings.ToLower(parityString(t, item, "recommendation")), banned) {
			t.Fatalf("建议包含承诺性措辞: %s", item["recommendation"])
		}
	}
	if _, ok := item["estimatedCtrClickShortfall"]; !ok {
		t.Fatalf("缺少方向性缺口字段")
	}
}

func runParityContentOptimization(t *testing.T) {
	deps := parityPageDeps(t)
	result, report := parityRun(t, deps, "content-optimization",
		`{"site":"https://example.com/","url":"https://example.com/tools/audit","days":28,"minImpressions":10}`)
	if result.Status != contracts.StatusComplete {
		t.Fatalf("content-optimization 状态 = %s", result.Status)
	}
	parityRequireEnvelope(t, report)

	findings := parityObject(t, report["findings"], "findings")
	summary := parityObject(t, findings["summary"], "findings.summary")
	if parityNumber(t, summary, "queries") != 1 {
		t.Fatalf("brief 查询数 = %v", summary["queries"])
	}
	brief := parityObject(t, findings["brief"], "findings.brief")
	if parityString(t, brief, "titleAngle") == "" || parityString(t, brief, "metaAngle") == "" {
		t.Fatalf("brief 缺少标题或描述角度: %v", brief)
	}
	actions := paritySlice(t, findings["topActions"], "findings.topActions")
	if len(actions) == 0 {
		t.Fatalf("topActions 为空")
	}
	firstAction := parityObject(t, actions[0], "topActions[0]")
	if parityString(t, firstAction, "action") == "" {
		t.Fatalf("topActions 缺少 action")
	}
	source := parityObject(t, report["source"], "source")
	if source["url"] != "https://example.com/tools/audit" {
		t.Fatalf("source.url = %v", source["url"])
	}
	caveats := paritySlice(t, report["caveats"], "caveats")
	caveatText, _ := json.Marshal(caveats)
	if !strings.Contains(string(caveatText), "启发式") {
		t.Fatalf("caveats 未说明启发式: %s", caveatText)
	}
}

// --- index-coverage ---

func parityIndexSnapshot(available bool) reports.IndexSnapshot {
	if !available {
		return reports.IndexSnapshot{Available: false, Source: "gsc-page-indexing", Scope: "property"}
	}
	return reports.IndexSnapshot{
		Available:  true,
		Indexed:    8,
		NotIndexed: 2,
		Total:      10,
		Reasons:    map[string]int{"Crawled - currently not indexed": 2},
		ReportDate: "2026-11-15",
		ObservedAt: parityNow,
		Source:     "gsc-page-indexing",
		Scope:      "property",
		Evidence:   "Search Console Page Indexing 导出",
	}
}

func paritySitemapDeps() reports.DataDeps {
	return reports.DataDeps{
		IndexSnapshot: func(context.Context, contracts.Scope, string) (reports.IndexSnapshot, error) {
			return parityIndexSnapshot(true), nil
		},
		SitemapURLs: func(context.Context, contracts.Scope, string) ([]string, error) {
			return []string{
				"https://example.com/",
				"https://example.com/tools/audit",
				"https://example.com/tools/audit/",
				"not-a-url",
			}, nil
		},
	}
}

func runParityIndexCoverage(t *testing.T) {
	result, report := parityRun(t, paritySitemapDeps(), "index-coverage", `{"site":"example.com"}`)
	if result.Status != contracts.StatusComplete {
		t.Fatalf("index-coverage 状态 = %s", result.Status)
	}
	parityRequireEnvelope(t, report)

	findings := parityObject(t, report["findings"], "findings")
	snapshot := parityObject(t, findings["snapshot"], "findings.snapshot")
	if snapshot["available"] != true || snapshot["collected"] != true {
		t.Fatalf("快照状态不符: %v", snapshot)
	}
	if parityNumber(t, snapshot, "total") != 10 || parityNumber(t, snapshot, "indexed") != 8 {
		t.Fatalf("快照计数不符: %v", snapshot)
	}
	conservation := parityObject(t, findings["conservation"], "findings.conservation")
	if conservation["consistent"] != true {
		t.Fatalf("守恒校验不符: %v", conservation)
	}
	exposure := parityObject(t, findings["sitemapExposure"], "findings.sitemapExposure")
	if exposure["discoveryHint"] != true {
		t.Fatalf("Sitemap 必须标记为发现提示: %v", exposure)
	}
	// 规范化后 /tools/audit 与 /tools/audit/ 视为同一 URL，非法 URL 被忽略。
	if parityNumber(t, exposure, "uniqueUrls") != 2 {
		t.Fatalf("sitemap uniqueUrls = %v", exposure["uniqueUrls"])
	}
}

func runParityIndexCoverageInconsistent(t *testing.T) {
	deps := reports.DataDeps{
		IndexSnapshot: func(context.Context, contracts.Scope, string) (reports.IndexSnapshot, error) {
			// 原因合计与 notIndexed 不守恒：保留原始值，标记 partial。
			return reports.IndexSnapshot{
				Available:  true,
				Indexed:    5,
				NotIndexed: 5,
				Total:      10,
				Reasons:    map[string]int{"Crawled - currently not indexed": 3},
				ReportDate: "2026-11-15",
				Source:     "gsc-page-indexing",
			}, nil
		},
	}
	result, report := parityRun(t, deps, "index-coverage", `{"site":"example.com"}`)
	if result.Status != contracts.StatusPartial {
		t.Fatalf("不守恒快照状态 = %s，期望 partial", result.Status)
	}
	findings := parityObject(t, report["findings"], "findings")
	conservation := parityObject(t, findings["conservation"], "findings.conservation")
	if conservation["consistent"] != false {
		t.Fatalf("不守恒快照被误判为一致: %v", conservation)
	}
	if parityNumber(t, conservation, "reasonSum") != 3 {
		t.Fatalf("原因合计 = %v", conservation["reasonSum"])
	}
	if len(result.Warnings) == 0 {
		t.Fatalf("不守恒快照应附带警告")
	}
}

func runParityIndexCoverageMissing(t *testing.T) {
	deps := reports.DataDeps{
		IndexSnapshot: func(context.Context, contracts.Scope, string) (reports.IndexSnapshot, error) {
			return parityIndexSnapshot(false), nil
		},
		SitemapURLs: func(context.Context, contracts.Scope, string) ([]string, error) {
			return []string{"https://example.com/", "https://example.com/a"}, nil
		},
	}
	result, report := parityRun(t, deps, "index-coverage", `{"site":"example.com"}`)
	if result.Status != contracts.StatusEmpty {
		t.Fatalf("未采集快照状态 = %s，期望 empty", result.Status)
	}
	findings := parityObject(t, report["findings"], "findings")
	snapshot := parityObject(t, findings["snapshot"], "findings.snapshot")
	if snapshot["available"] != false || snapshot["collected"] != false {
		t.Fatalf("未采集快照被显示为已采集: %v", snapshot)
	}
	for _, key := range []string{"indexed", "notIndexed", "total", "reasons"} {
		if _, exists := snapshot[key]; exists {
			t.Fatalf("未采集快照不应有 %s: %v", key, snapshot[key])
		}
	}
	if _, exists := findings["conservation"]; exists {
		t.Fatalf("未采集时不应出现守恒结论")
	}
}

// --- link-recovery ---

func runParityLinkRecovery(t *testing.T) {
	deps := reports.DataDeps{
		GSC: func(_ context.Context, _ contracts.Scope, query reports.GSCQuery) (reports.GSCData, error) {
			row := func(page string, clicks, impressions float64) reports.GSCRow {
				return reports.GSCRow{Page: page, Clicks: clicks, Impressions: impressions, Position: 4,
					HasClicks: true, HasImpr: true, HasCTR: true, HasPosition: true}
			}
			return reports.GSCData{
				Status:    contracts.StatusComplete,
				StartDate: query.StartDate,
				EndDate:   query.EndDate,
				Rows: []reports.GSCRow{
					row("https://example.com/old-page", 20, 900),
					row("https://example.com/moved", 3, 400),
					row("https://example.com/healthy", 15, 800),
				},
			}, nil
		},
		FetchPage: func(_ context.Context, rawURL string, _ crawl.CrawlOptions) (crawl.PageEvidence, error) {
			switch rawURL {
			case "https://example.com/old-page":
				return crawl.PageEvidence{
					RequestedURL: rawURL,
					FinalURL:     rawURL,
					HTTPStatus:   404,
					Rules: []crawl.RuleFinding{
						{ID: "client_error", Category: "response", Severity: "high", Title: "Client error response"},
					},
				}, nil
			case "https://example.com/moved":
				return crawl.PageEvidence{
					RequestedURL:  rawURL,
					FinalURL:      "https://example.com/new",
					HTTPStatus:    301,
					RedirectChain: []crawl.RedirectHop{{From: rawURL, Status: 301, Location: "https://example.com/new"}},
					Rules: []crawl.RuleFinding{
						{ID: "redirected_url", Category: "response", Severity: "low", Title: "URL redirects elsewhere"},
					},
				}, nil
			default:
				return crawl.PageEvidence{RequestedURL: rawURL, FinalURL: rawURL, HTTPStatus: 200}, nil
			}
		},
	}
	result, report := parityRun(t, deps, "link-recovery", `{"site":"example.com","days":90,"limit":10}`)
	if result.Status != contracts.StatusComplete {
		t.Fatalf("link-recovery 状态 = %s", result.Status)
	}
	parityRequireEnvelope(t, report)

	findings := parityObject(t, report["findings"], "findings")
	summary := parityObject(t, findings["summary"], "findings.summary")
	if parityNumber(t, summary, "checked") != 3 {
		t.Fatalf("checked = %v", summary["checked"])
	}
	if parityNumber(t, summary, "recoverable") != 1 {
		t.Fatalf("仅 404 页面应可恢复，recoverable = %v", summary["recoverable"])
	}
	items := paritySlice(t, findings["items"], "findings.items")
	item := parityObject(t, items[0], "items[0]")
	if parityString(t, item, "url") != "https://example.com/old-page" {
		t.Fatalf("首个可恢复 URL = %v", item["url"])
	}
	if parityString(t, item, "issue") != "final-4xx" {
		t.Fatalf("issue = %v", item["issue"])
	}
	if parityString(t, item, "severity") != "high" {
		t.Fatalf("severity = %v", item["severity"])
	}
	recommendation := parityObject(t, item["recommendation"], "recommendation")
	if parityString(t, recommendation, "action") == "" {
		t.Fatalf("缺少恢复建议")
	}
	if parityNumber(t, summary, "clicksAtRisk") != 20 {
		t.Fatalf("clicksAtRisk = %v", summary["clicksAtRisk"])
	}
}

// --- setup-check ---

func runParitySetupCheck(t *testing.T) {
	deps := reports.DataDeps{
		SetupStatus: func(context.Context, contracts.Scope, string) (reports.SetupStatus, error) {
			return reports.SetupStatus{
				LoggedIn:   true,
				Scopes:     []string{"https://www.googleapis.com/auth/webmasters.readonly"},
				ConfigOK:   true,
				DefaultsOK: false,
				Missing:    []string{"GA4 属性"},
			}, nil
		},
	}
	result, report := parityRun(t, deps, "setup-check", `{}`)
	if result.Status != contracts.StatusComplete {
		t.Fatalf("setup-check 状态 = %s", result.Status)
	}
	parityRequireEnvelope(t, report)

	findings := parityObject(t, report["findings"], "findings")
	if findings["ok"] != false {
		t.Fatalf("缺少 scope 时 ok 应为 false")
	}
	if findings["loggedIn"] != true || findings["configOk"] != true || findings["defaultsOk"] != false {
		t.Fatalf("设置状态映射不符: %v", findings)
	}
	checks := paritySlice(t, findings["checks"], "findings.checks")
	statusByID := map[string]string{}
	for _, raw := range checks {
		check := parityObject(t, raw, "checks[]")
		statusByID[parityString(t, check, "id")] = parityString(t, check, "status")
	}
	if statusByID["google-login"] != "pass" {
		t.Fatalf("google-login = %v", statusByID["google-login"])
	}
	if statusByID["scope:https://www.googleapis.com/auth/analytics.readonly"] != "fail" {
		t.Fatalf("缺失 scope 未标记 fail: %v", statusByID)
	}
	if statusByID["saved-defaults"] != "warn" {
		t.Fatalf("缺省默认值应为 warn: %v", statusByID["saved-defaults"])
	}
	if statusByID["missing"] != "fail" {
		t.Fatalf("缺失配置项应为 fail: %v", statusByID["missing"])
	}
}

// TestMissingIndexSnapshot 断言未采集的 GSC Page Indexing 快照不会被
// Sitemap 或其它来源回填成 0 或全通过。
func TestMissingIndexSnapshot(t *testing.T) {
	cases := []struct {
		name string
		deps reports.DataDeps
		want string
	}{
		{
			name: "依赖缺失",
			deps: reports.DataDeps{
				SitemapURLs: func(context.Context, contracts.Scope, string) ([]string, error) {
					return []string{"https://example.com/", "https://example.com/a", "https://example.com/b"}, nil
				},
			},
			want: contracts.StatusDependencyMissing,
		},
		{
			name: "快照未采集",
			deps: reports.DataDeps{
				IndexSnapshot: func(context.Context, contracts.Scope, string) (reports.IndexSnapshot, error) {
					return reports.IndexSnapshot{Available: false}, nil
				},
				SitemapURLs: func(context.Context, contracts.Scope, string) ([]string, error) {
					return []string{"https://example.com/", "https://example.com/a", "https://example.com/b"}, nil
				},
			},
			want: contracts.StatusEmpty,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			result, report := parityRun(t, c.deps, "index-coverage", `{"site":"example.com"}`)
			if result.Status != c.want {
				t.Fatalf("状态 = %s，期望 %s", result.Status, c.want)
			}
			if result.Status == contracts.StatusComplete {
				t.Fatalf("未采集快照不得返回 complete")
			}
			findings := parityObject(t, report["findings"], "findings")
			snapshot := parityObject(t, findings["snapshot"], "findings.snapshot")
			if snapshot["available"] != false {
				t.Fatalf("快照被标记为可用: %v", snapshot)
			}
			// 关键断言：计数与原因必须保持缺失，不能出现 0 或全通过。
			for _, key := range []string{"indexed", "notIndexed", "total", "reasons"} {
				if _, exists := snapshot[key]; exists {
					t.Fatalf("未采集快照被回填 %s=%v", key, snapshot[key])
				}
			}
			if _, exists := findings["conservation"]; exists {
				t.Fatalf("未采集时不得输出守恒/全通过结论")
			}
			caveats, _ := json.Marshal(report["caveats"])
			if !strings.Contains(string(caveats), "未采集") {
				t.Fatalf("caveats 未说明未采集: %s", caveats)
			}
			// Sitemap 只能作为独立暴露信息出现，绝不进入收录计数。
			if exposure, ok := findings["sitemapExposure"].(map[string]any); ok {
				if exposure["discoveryHint"] != true {
					t.Fatalf("Sitemap 暴露未标记为发现提示: %v", exposure)
				}
			}
		})
	}
}
