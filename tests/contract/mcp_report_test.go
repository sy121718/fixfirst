package contract_test

import (
	"context"
	"encoding/json"
	"testing"

	"mygo-seo/internal/app"
	"mygo-seo/internal/contracts"
	"mygo-seo/internal/mcp"
	"mygo-seo/internal/reports"
)

// TestMCPReportDispatch 验证 seo_report 经统一 Dispatcher 调用同一报告服务。
func TestMCPReportDispatch(t *testing.T) {
	deps := reports.DataDeps{
		GSC: func(context.Context, contracts.Scope, reports.GSCQuery) (reports.GSCData, error) {
			return reports.GSCData{
				Status:    contracts.StatusComplete,
				StartDate: "2026-10-01",
				EndDate:   "2026-10-28",
				Source:    "test",
				Rows: []reports.GSCRow{
					{
						Query: "example query", Page: "https://example.com/a",
						Clicks: 2, Impressions: 1000, CTR: 0.002, Position: 5,
						HasClicks: true, HasImpr: true, HasCTR: true, HasPosition: true,
					},
				},
			}, nil
		},
	}
	service := reports.NewService(deps)
	registry := contracts.NewRegistry()
	dispatcher := app.New(registry, nil)
	mcp.RegisterReportHandlers(dispatcher, service)

	scope := contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 2}
	result, err := dispatcher.Execute(context.Background(), contracts.Request{
		Scope:     scope,
		Operation: "mcp.seo_report",
		Params:    json.RawMessage(`{"site":"example.com","section":"quick-wins"}`),
	})
	if err != nil {
		t.Fatalf("seo_report 执行失败: %v", err)
	}
	if result.Status == contracts.StatusFailed {
		t.Fatalf("seo_report 返回 failed: %+v", result)
	}
	if len(result.Data) == 0 {
		t.Fatalf("seo_report 未返回结构化数据")
	}
	var payload map[string]any
	if err := json.Unmarshal(result.Data, &payload); err != nil {
		t.Fatalf("seo_report 数据不是 JSON 对象: %v", err)
	}

	degraded, err := dispatcher.Execute(context.Background(), contracts.Request{
		Scope:     scope,
		Operation: "mcp.seo_data",
		Params:    json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatalf("缺生产依赖的 MCP 工具应返回显式降级结果: %v", err)
	}
	if degraded.Status != contracts.StatusDependencyMissing {
		t.Fatalf("seo_data 缺依赖时状态 = %s，期望 dependency_missing", degraded.Status)
	}
}
