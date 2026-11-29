package contract_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/crawl"
	"mygo-seo/internal/performance"
	"mygo-seo/internal/reports"
	"mygo-seo/internal/research"
	"mygo-seo/internal/skills/native"
)

type nativeResearchFake struct {
	calls []research.Request
}

func (f *nativeResearchFake) Execute(_ context.Context, req research.Request) (research.Result, error) {
	f.calls = append(f.calls, req)
	return research.Result{
		Provider: req.Provider, Action: req.Action, Target: req.Target,
		Country: "us", Rows: []map[string]any{{"keyword": "example", "volume": 10}},
		Cost: &research.Cost{Currency: "USD", Actual: "0", Source: "test"},
	}, nil
}

func (f *nativeResearchFake) Poll(context.Context, contracts.Scope, string) (research.Result, error) {
	return research.Result{}, errors.New("no pending task")
}

func nativeTestDeps(t *testing.T) (native.Deps, *nativeResearchFake) {
	t.Helper()
	workDir := t.TempDir()
	reportsSvc := reports.NewService(reports.DataDeps{
		GSC: func(context.Context, contracts.Scope, reports.GSCQuery) (reports.GSCData, error) {
			return reports.GSCData{
				Status: contracts.StatusComplete, StartDate: "2026-10-01", EndDate: "2026-10-28", Source: "test",
				Rows: []reports.GSCRow{
					{
						Query: "example query", Page: "https://example.com/a",
						Clicks: 2, Impressions: 1000, CTR: 0.002, Position: 5,
						HasClicks: true, HasImpr: true, HasCTR: true, HasPosition: true,
					},
					{
						Query: "second query", Page: "https://example.com/a",
						Clicks: 1, Impressions: 400, CTR: 0.0025, Position: 12,
						HasClicks: true, HasImpr: true, HasCTR: true, HasPosition: true,
					},
				},
			}, nil
		},
		IndexSnapshot: func(context.Context, contracts.Scope, string) (reports.IndexSnapshot, error) {
			return reports.IndexSnapshot{
				Available: true, Indexed: 1, NotIndexed: 0, Total: 1,
				Reasons: map[string]int{}, ReportDate: "2026-11-18", ObservedAt: time.Now(),
				Source: "gsc-page-indexing", Scope: "site", Evidence: "snapshot",
			}, nil
		},
		SitemapURLs: func(context.Context, contracts.Scope, string) ([]string, error) {
			return []string{"https://example.com/a"}, nil
		},
		FetchPage: func(_ context.Context, url string, _ crawl.CrawlOptions) (crawl.PageEvidence, error) {
			return crawl.PageEvidence{
				RequestedURL: url, FinalURL: url, HTTPStatus: 200,
				Title: "Example page title", MetaDescription: strings.Repeat("example meta ", 6),
			}, nil
		},
		Performance: func(_ context.Context, url string) (performance.PerformanceResult, error) {
			return performance.PerformanceResult{Status: contracts.StatusComplete, URL: url, Strategy: "mobile"}, nil
		},
	})
	researchFake := &nativeResearchFake{}
	return native.Deps{
		Reports: reportsSvc, Research: researchFake, WorkDir: workDir,
		Now: func() time.Time { return time.Date(2026, 11, 19, 9, 0, 0, 0, time.UTC) },
		Performance: func(_ context.Context, url string) (performance.PerformanceResult, error) {
			return performance.PerformanceResult{Status: contracts.StatusComplete, URL: url, Strategy: "mobile"}, nil
		},
	}, researchFake
}

// TestNativeSkillWorkflows 验证 15 个 SEO Skills 全部注册、步骤可解析、基本执行不依赖旧运行时。
func TestNativeSkillWorkflows(t *testing.T) {
	deps, researchFake := nativeTestDeps(t)
	registry := native.NewRegistry(deps)
	workflows := registry.Workflows()
	if len(workflows) != 15 {
		t.Fatalf("原生工作流 = %d，期望 15", len(workflows))
	}
	contractRegistry := contracts.NewRegistry()
	expected := map[string]bool{
		"seo": true, "seo-daily-monitoring": true, "seo-site-onboarding": true,
		"wp-gsc-seo": true, "content-writer": true, "content-auditor": true,
		"keyword-research": true, "serp-analysis": true, "competitor-analysis": true,
		"content-gap-analysis": true, "on-page-seo-checker": true, "geo": true,
		"geo-content-optimizer": true, "pagespeed-audit": true, "avoid-ai-writing": true,
	}
	for _, workflow := range workflows {
		if !expected[workflow.Skill] {
			t.Fatalf("出现未预期的 Skill: %s", workflow.Skill)
		}
		for _, step := range workflow.Steps {
			if _, ok := contractRegistry.Lookup(step); !ok {
				t.Fatalf("%s 的步骤未注册: %s", workflow.Skill, step)
			}
		}
	}
	scope := contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 2}
	baseParams := map[string]any{"site": "example.com", "url": "https://example.com/a", "runDir": "run"}
	rawBase, _ := json.Marshal(baseParams)
	cases := []struct {
		skill  string
		params string
	}{
		{"seo", `{}`},
		{"seo-daily-monitoring", string(rawBase)},
		{"seo-site-onboarding", string(rawBase)},
		{"wp-gsc-seo", string(rawBase)},
		{"keyword-research", `{"site":"example.com","keywords":["vape"],"target":"example.com"}`},
		{"serp-analysis", `{"site":"example.com","keywords":["vape"],"target":"example.com"}`},
		{"competitor-analysis", `{"site":"example.com","target":"example.com","competitors":["a.com","b.com"]}`},
		{"content-gap-analysis", `{"site":"example.com","target":"example.com","competitors":["a.com","b.com"]}`},
		{"on-page-seo-checker", string(rawBase)},
		{"geo-content-optimizer", string(rawBase)},
		{"pagespeed-audit", `{"url":"https://example.com/a"}`},
		{"geo", `{"site":"example.com","records":[{"week":"2026-W46","question":"q1","mentioned":true,"cited":true,"competitors":["a.com"]}]}`},
		{"avoid-ai-writing", `{"text":"We delve into this comprehensive tapestry. I hope this helps. [insert source]"}`},
	}
	for _, tc := range cases {
		result, err := registry.Run(context.Background(), tc.skill, native.Input{
			Scope: scope, Params: json.RawMessage(tc.params),
		})
		if err != nil {
			t.Fatalf("%s 执行失败: %v", tc.skill, err)
		}
		if result.Status == contracts.StatusFailed {
			t.Fatalf("%s 返回 failed: %+v", tc.skill, result)
		}
	}
	if len(researchFake.calls) == 0 {
		t.Fatalf("研究类工作流没有调用研究服务")
	}

	if _, err := registry.Run(context.Background(), "not-a-skill", native.Input{Scope: scope}); err == nil {
		t.Fatalf("未知 Skill 应失败")
	}
}

// TestNativeDailyMonitoring 验证日检产物、门禁与 partial 保留。
func TestNativeDailyMonitoring(t *testing.T) {
	deps, _ := nativeTestDeps(t)
	registry := native.NewRegistry(deps)
	scope := contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 2}
	result, err := registry.Run(context.Background(), "seo-daily-monitoring", native.Input{
		Scope: scope, Params: json.RawMessage(`{"site":"example.com","outputDir":"daily"}`),
	})
	if err != nil {
		t.Fatalf("日检失败: %v", err)
	}
	var payload struct {
		OutputDir string   `json:"outputDir"`
		Files     []string `json:"files"`
	}
	if err := json.Unmarshal(result.Data, &payload); err != nil {
		t.Fatalf("日检结果不是 JSON: %v", err)
	}
	for _, name := range []string{"quick-wins.md", "index-coverage.md", "search-performance-overview.md", "refresh-priorities.md", "daily.md", "gate.json"} {
		if _, err := os.Stat(filepath.Join(payload.OutputDir, name)); err != nil {
			t.Fatalf("缺少日检产物 %s: %v", name, err)
		}
	}
	gateBytes, _ := os.ReadFile(filepath.Join(payload.OutputDir, "gate.json"))
	var gate struct {
		Status  string            `json:"status"`
		Reports map[string]string `json:"reports"`
	}
	if err := json.Unmarshal(gateBytes, &gate); err != nil || gate.Status == "" || len(gate.Reports) != 4 {
		t.Fatalf("门禁结构不符: %v / %+v", err, gate)
	}
	if gate.Status == contracts.StatusComplete {
		for id, status := range gate.Reports {
			if status != contracts.StatusComplete {
				t.Fatalf("门禁在 %s=%s 时仍为 complete", id, status)
			}
		}
	}
}

// TestNativeContentWorkflows 验证内容初始化、确定性门禁与独立审核。
func TestNativeContentWorkflows(t *testing.T) {
	deps, _ := nativeTestDeps(t)
	registry := native.NewRegistry(deps)
	scope := contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 2}
	run := func(skill, params string) (contracts.Result, error) {
		return registry.Run(context.Background(), skill, native.Input{Scope: scope, Params: json.RawMessage(params)})
	}
	if _, err := run("content-writer", `{"runDir":"content","action":"init","site":"example.com","writer":"w1"}`); err != nil {
		t.Fatalf("内容初始化失败: %v", err)
	}
	if _, err := run("content-writer", `{"runDir":"content","action":"init","site":"example.com"}`); err != nil {
		t.Fatalf("重复初始化应幂等: %v", err)
	}
	initial, err := run("content-writer", `{"runDir":"content","action":"validate"}`)
	if err != nil || initial.Status == contracts.StatusComplete {
		t.Fatalf("空模板不应通过门禁: %+v (%v)", initial, err)
	}

	runDir := filepath.Join(deps.WorkDir, "content")
	writeJSON(t, filepath.Join(runDir, "state.json"), map[string]any{
		"schemaVersion": 2, "status": "draft", "site": "example.com", "writer": "w1",
	})
	writeJSON(t, filepath.Join(runDir, "sources.json"), []map[string]any{{
		"id": "s1", "url": "https://example.com/source", "title": "Example source", "accessedAt": "2026-11-19",
	}})
	writeJSON(t, filepath.Join(runDir, "claims.json"), []map[string]any{{
		"id": "c1", "text": "A supported claim", "sourceIds": []string{"s1"}, "verified": true,
	}})
	writeJSON(t, filepath.Join(runDir, "links.json"), []map[string]any{{
		"url": "https://example.com/next", "anchor": "next page",
	}})
	writeJSON(t, filepath.Join(runDir, "metadata.json"), map[string]any{
		"title": "A useful SEO example", "metaDescription": strings.Repeat("useful description ", 4),
		"slug": "useful-seo-example",
	})
	for name, body := range map[string]string{
		"research.md": "# Research\n\nEvidence\n", "brief.md": "# Brief\n\nIntent\n",
		"draft.md": "# Draft\n\nBody\n", "policy.md": "# Policy\n\nRules\n",
	} {
		if err := os.WriteFile(filepath.Join(runDir, name), []byte(body), 0o644); err != nil {
			t.Fatalf("写入 %s 失败: %v", name, err)
		}
	}
	validated, err := run("content-writer", `{"runDir":"content","action":"validate"}`)
	if err != nil || validated.Status != contracts.StatusComplete {
		t.Fatalf("合法内容应通过门禁: %+v (%v)", validated, err)
	}

	if _, err := run("content-auditor", `{"runDir":"content","auditor":"w1","role":"auditor"}`); err == nil {
		t.Fatalf("writer 自审必须失败")
	}
	audited, err := run("content-auditor", `{"runDir":"content","auditor":"a1","role":"auditor"}`)
	if err != nil || audited.Status != contracts.StatusComplete {
		t.Fatalf("独立审核应通过: %+v (%v)", audited, err)
	}
	if _, err := os.Stat(filepath.Join(runDir, "audit.json")); err != nil {
		t.Fatalf("审核未落盘: %v", err)
	}

	if _, err := run("content-writer", `{"runDir":"../escape","action":"validate"}`); err == nil {
		t.Fatalf("路径穿越必须拒绝")
	}
}

// TestNativeGeoSummary 验证 GEO 汇总、竞品占位与跨周趋势。
func TestNativeGeoSummary(t *testing.T) {
	registry := native.NewRegistry(native.Deps{})
	scope := contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 2}
	params := `{"site":"example.com","records":[
		{"week":"2026-W45","question":"q1","mentioned":true,"cited":true,"competitors":["a.com"]},
		{"week":"2026-W45","question":"q2","mentioned":false,"cited":false,"competitors":["a.com","b.com"]},
		{"week":"2026-W46","question":"q1","mentioned":true,"cited":true,"competitors":["b.com"]}
	]}`
	result, err := registry.Run(context.Background(), "geo", native.Input{Scope: scope, Params: json.RawMessage(params)})
	if err != nil {
		t.Fatalf("GEO 汇总失败: %v", err)
	}
	var summary native.GeoSummary
	if err := json.Unmarshal(result.Data, &summary); err != nil {
		t.Fatalf("GEO 结果解析失败: %v", err)
	}
	if summary.Totals.Questions != 3 || summary.Totals.Mentions != 2 {
		t.Fatalf("GEO 总计不符: %+v", summary.Totals)
	}
	if summary.Trend == nil || summary.Trend.ToWeek != "2026-W46" {
		t.Fatalf("跨周趋势不符: %+v", summary.Trend)
	}
	if len(summary.Competitors) == 0 || summary.Competitors[0].Name != "a.com" {
		t.Fatalf("竞品占位排序不符: %+v", summary.Competitors)
	}
}

// TestNativeAvoidAIWriting 验证 AI 写作检测的主要类别、去重与稳定评分。
func TestNativeAvoidAIWriting(t *testing.T) {
	text := "We delve into this comprehensive tapestry. I hope this helps. [insert source] " +
		"Studies show it works. Furthermore, it is a game-changer. Delve again."
	report := native.AnalyzeAIWriting(text)
	if len(report.Hits) == 0 || report.Score == 0 || report.RawScore == 0 {
		t.Fatalf("AI 套话未命中: %+v", report)
	}
	kinds := make(map[string]bool)
	delves := 0
	for _, hit := range report.Hits {
		kinds[hit.Type] = true
		if strings.EqualFold(hit.Text, "delve") {
			delves++
		}
	}
	if !kinds["tier1-vocabulary"] || !kinds["chatbot-artifact"] || !kinds["placeholder"] || !kinds["vague-attribution"] {
		t.Fatalf("主要类别未覆盖: %+v", kinds)
	}
	if delves != 1 {
		t.Fatalf("重复命中未去重: delve=%d", delves)
	}
	normal := native.AnalyzeAIWriting("The page lists three product limits and links to the official documentation.")
	if normal.Score != 0 {
		t.Fatalf("正常文本不应被判为 AI 套话: %+v", normal)
	}
}

// TestNativeDepsNoUnusedFields 确保原生工作流依赖表不保留未消费的注入字段。
// Browser/Crawl/FetchPage/HTTPClient 未被任何工作流使用，保留只会制造可注入的假象。
func TestNativeDepsNoUnusedFields(t *testing.T) {
	typ := reflect.TypeOf(native.Deps{})
	for _, name := range []string{"Browser", "Crawl", "FetchPage", "HTTPClient"} {
		if _, ok := typ.FieldByName(name); ok {
			t.Errorf("native.Deps.%s 已无消费者，应删除", name)
		}
	}
}

func writeJSON(t *testing.T, path string, value any) {
	t.Helper()
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatalf("序列化 %s 失败: %v", path, err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("写入 %s 失败: %v", path, err)
	}
}
