package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"mygo-seo/internal/app"
	"mygo-seo/internal/contracts"
	"mygo-seo/internal/localcfg"
	"mygo-seo/internal/providers"
	"mygo-seo/internal/reports"
)

// fixtureToolDeps 提供有数据的站点列表与提供方数据集。
func fixtureToolDeps() ToolDeps {
	return ToolDeps{
		Sites: func(context.Context) ([]GSCSite, error) {
			return []GSCSite{
				{SiteURL: "sc-domain:example.com", PermissionLevel: "owner"},
				{SiteURL: "https://other.com/", PermissionLevel: "user"},
			}, nil
		},
		Connections: func() (map[string]localcfg.Connection, error) {
			return map[string]localcfg.Connection{
				"provider:bing": {Key: "provider:bing", Provider: "bing", Installed: true, Connected: true},
			}, nil
		},
		Datasets: map[string]DatasetFetch{
			"bing": func(_ context.Context, _ contracts.Scope, _ json.RawMessage) (providers.Dataset, error) {
				return providers.Dataset{
					Status: contracts.StatusComplete, Source: "bing",
					Rows: []providers.Row{{Keys: []string{"example"}, Metrics: map[string]float64{"clicks": 5}}},
				}, nil
			},
		},
	}
}

func wiredDispatcher(t *testing.T) (*app.Dispatcher, reports.DataDeps) {
	t.Helper()
	registry := contracts.NewRegistryWithExtensions()
	dispatcher := app.New(registry)
	deps := testDeps()
	service := reports.NewService(deps)
	RegisterReportHandlersWithDeps(dispatcher, service, deps, fixtureToolDeps())
	RegisterExtendedHandlers(dispatcher, service, deps)
	return dispatcher, deps
}

func executeOK(t *testing.T, dispatcher *app.Dispatcher, operation string, scope contracts.Scope, params any) contracts.Result {
	t.Helper()
	result, err := dispatcher.Execute(context.Background(), contracts.Request{
		Scope: scope, Operation: "mcp." + operation, Params: mustParams(params),
	})
	if err != nil || result.Status == contracts.StatusFailed {
		t.Fatalf("%s 执行失败: status=%s err=%v", operation, result.Status, err)
	}
	if result.Status == contracts.StatusDependencyMissing {
		t.Fatalf("%s 仍返回 dependency_missing: %v", operation, result.Warnings)
	}
	return result
}

var siteScope = contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 2}
var workspaceScope = contracts.Scope{Level: contracts.ScopeWorkspace, WorkspaceID: 1}

// 9 个桩工具接线验证：都返回真实数据而非 dependency_missing。
func TestNineStubToolsWired(t *testing.T) {
	dispatcher, _ := wiredDispatcher(t)
	t.Run("seo_sites", func(t *testing.T) {
		result := executeOK(t, dispatcher, "seo_sites", workspaceScope, map[string]any{})
		if !strings.Contains(string(result.Data), "sc-domain:example.com") {
			t.Errorf("seo_sites 未返回 GSC 属性: %s", result.Data)
		}
	})
	t.Run("seo_page", func(t *testing.T) {
		result := executeOK(t, dispatcher, "seo_page", siteScope, map[string]any{"url": "https://example.com/a"})
		if !strings.Contains(string(result.Data), "https://example.com/a") {
			t.Errorf("seo_page 未返回页面证据: %s", result.Data)
		}
	})
	t.Run("seo_data", func(t *testing.T) {
		result := executeOK(t, dispatcher, "seo_data", siteScope, map[string]any{"site": "sc-domain:example.com"})
		if !strings.Contains(string(result.Data), "alpha") {
			t.Errorf("seo_data 未返回原始行: %s", result.Data)
		}
	})
	t.Run("seo_lint", func(t *testing.T) {
		result := executeOK(t, dispatcher, "seo_lint", siteScope, map[string]any{"text": "delve into the landscape"})
		if !strings.Contains(string(result.Data), "hits") {
			t.Errorf("seo_lint 未返回规则结果: %s", result.Data)
		}
	})
	t.Run("seo_submit", func(t *testing.T) {
		// confirm=false 只返回审批要求，不写库；验证不再返回 dependency_missing。
		result := executeOK(t, dispatcher, "seo_submit", siteScope, map[string]any{"action": "indexnow"})
		if !strings.Contains(string(result.Data), "approvalRequired") {
			t.Errorf("seo_submit 未返回审批要求: %s", result.Data)
		}
	})
	t.Run("seo_research", func(t *testing.T) {
		result := executeOK(t, dispatcher, "seo_research", siteScope, map[string]any{"action": "keyword_metrics"})
		if !strings.Contains(string(result.Data), "approvalRequired") {
			t.Errorf("seo_research 未返回审批要求: %s", result.Data)
		}
	})
	t.Run("seo_list_providers", func(t *testing.T) {
		result := executeOK(t, dispatcher, "seo_list_providers", workspaceScope, map[string]any{})
		if !strings.Contains(string(result.Data), "dataforseo") {
			t.Errorf("seo_list_providers 未返回提供方目录: %s", result.Data)
		}
	})
	t.Run("seo_describe_provider", func(t *testing.T) {
		result := executeOK(t, dispatcher, "seo_describe_provider", workspaceScope, map[string]any{"provider": "bing"})
		if !strings.Contains(string(result.Data), "queries") {
			t.Errorf("seo_describe_provider 未返回动作清单: %s", result.Data)
		}
	})
	t.Run("seo_run_provider", func(t *testing.T) {
		result := executeOK(t, dispatcher, "seo_run_provider", siteScope, map[string]any{"provider": "bing", "kind": "queries"})
		if !strings.Contains(string(result.Data), "example") {
			t.Errorf("seo_run_provider 未返回数据集: %s", result.Data)
		}
	})
}

// 扩展工具都有处理器与契约定义，且返回真实数据或显式空态。
func TestExtendedToolsWired(t *testing.T) {
	dispatcher, _ := wiredDispatcher(t)
	cases := []struct {
		name   string
		scope  contracts.Scope
		params any
	}{
		{"seo_portfolio_summary", workspaceScope, map[string]any{"sites": []string{"sc-domain:example.com"}, "days": 28}},
		{"seo_portfolio_rank_tracking", workspaceScope, map[string]any{"sites": []string{"example.com"}}},
		{"seo_portfolio_notes", workspaceScope, map[string]any{}},
		{"seo_portfolio_decay_overview", workspaceScope, map[string]any{"siteId": 2, "sites": []string{"sc-domain:example.com"}, "maxSites": 20}},
		{"seo_site_sparkline", siteScope, map[string]any{"site": "example.com", "days": 91}},
		{"seo_query_changes", siteScope, map[string]any{"site": "example.com"}},
		{"seo_striking_distance", siteScope, map[string]any{"site": "example.com"}},
		{"seo_cannibalization", siteScope, map[string]any{"site": "example.com"}},
		{"seo_core_update_impact", siteScope, map[string]any{"site": "example.com"}},
		{"seo_query_detail", siteScope, map[string]any{"site": "example.com", "query": "alpha"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result, err := dispatcher.Execute(context.Background(), contracts.Request{
				Scope: tc.scope, Operation: "mcp." + tc.name, Params: mustParams(tc.params),
			})
			if err != nil || result.Status == contracts.StatusFailed {
				t.Fatalf("%s 执行失败: status=%s err=%v", tc.name, result.Status, err)
			}
			if result.Status == contracts.StatusDependencyMissing {
				t.Fatalf("%s 仍返回 dependency_missing: %v", tc.name, result.Warnings)
			}
			if len(result.Data) == 0 {
				t.Errorf("%s 未返回结构化数据", tc.name)
			}
		})
	}
}

func TestPortfolioSummarySumsSites(t *testing.T) {
	var calls []string
	deps := testDeps()
	deps.GSC = func(_ context.Context, _ contracts.Scope, q reports.GSCQuery) (reports.GSCData, error) {
		calls = append(calls, q.Site)
		return reports.GSCData{
			Status: contracts.StatusComplete,
			Rows:   []reports.GSCRow{{Clicks: 2, Impressions: 20, HasClicks: true, HasImpr: true}},
		}, nil
	}
	registry := contracts.NewRegistryWithExtensions()
	dispatcher := app.New(registry)
	service := reports.NewService(deps)
	RegisterExtendedHandlers(dispatcher, service, deps)
	result, err := dispatcher.Execute(context.Background(), contracts.Request{
		Scope: workspaceScope, Operation: "mcp.seo_portfolio_summary",
		Params: mustParams(map[string]any{"sites": []string{"a.com", "b.com"}}),
	})
	if err != nil || result.Status != contracts.StatusComplete {
		t.Fatalf("portfolio summary 失败: %s %v", result.Status, err)
	}
	var payload struct {
		Portfolio struct {
			Clicks      float64 `json:"clicks"`
			Impressions float64 `json:"impressions"`
		} `json:"portfolio"`
	}
	if err := json.Unmarshal(result.Data, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Portfolio.Clicks != 4 || payload.Portfolio.Impressions != 40 {
		t.Errorf("汇总不符: %+v", payload.Portfolio)
	}
	if len(calls) != 2 {
		t.Errorf("站点读取次数 = %d，期望 2", len(calls))
	}
}

func TestPortfolioDecayMax50(t *testing.T) {
	dispatcher, _ := wiredDispatcher(t)
	sites := make([]string, 51)
	for i := range sites {
		sites[i] = "site" + string(rune('a'+i%26))
	}
	_, err := dispatcher.Execute(context.Background(), contracts.Request{
		Scope: workspaceScope, Operation: "mcp.seo_portfolio_decay_overview",
		Params: mustParams(map[string]any{"sites": sites, "maxSites": 50}),
	})
	if err == nil {
		t.Fatal("超过 50 站点应失败")
	}
}

func TestToolCountAndSchemas(t *testing.T) {
	registry := contracts.NewRegistryWithExtensions()
	server := New(registry, nil)
	tools := server.ListTools()
	if len(tools) < 25 {
		t.Fatalf("工具数 = %d，期望 ≥25", len(tools))
	}
	frozen := 0
	for _, name := range expectedToolNames {
		found := false
		for _, tool := range tools {
			if tool.Name == name {
				found = true
				break
			}
		}
		if found {
			frozen++
		}
	}
	if frozen != 15 {
		t.Errorf("冻结 15 工具保留数 = %d", frozen)
	}
	for _, tool := range tools {
		var schema struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(tool.InputSchema, &schema); err != nil || schema.Type != "object" {
			t.Errorf("%s 的 inputSchema 非法: %s", tool.Name, tool.InputSchema)
		}
	}
}

var expectedToolNames = []string{
	"seo_sites", "seo_next", "seo_report", "seo_page", "seo_compare",
	"seo_index", "seo_submit", "seo_research", "seo_data", "seo_lint",
	"seo_crawl", "seo_internal_links", "seo_list_providers",
	"seo_describe_provider", "seo_run_provider",
}
