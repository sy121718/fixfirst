package contract_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"mygo-seo/internal/app"
	"mygo-seo/internal/contracts"
	"mygo-seo/internal/mcp"
	"mygo-seo/internal/reports"
)

// TestMCPAllToolsRegistered 验证 15 个 MCP 工具都有处理器，且缺依赖时显式降级。
func TestMCPAllToolsRegistered(t *testing.T) {
	registry := contracts.NewRegistry()
	dispatcher := app.New(registry, nil)
	mcp.RegisterReportHandlers(dispatcher, reports.NewService(reports.DataDeps{}))
	server := mcp.New(registry, dispatcher)
	tools := server.ListTools()
	if len(tools) != 15 {
		t.Fatalf("MCP 工具 = %d，期望 15", len(tools))
	}
	scope := contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 2}
	for _, tool := range tools {
		_, err := dispatcher.Execute(context.Background(), contracts.Request{
			Scope:     scope,
			Operation: "mcp." + tool.Name,
			Params:    json.RawMessage(`{"site":"example.com","url":"https://example.com"}`),
		})
		if err == nil {
			continue
		}
		var apiErr *contracts.Error
		if errors.As(err, &apiErr) && apiErr.Code == contracts.CodeNotImplemented {
			t.Fatalf("%s 未注册处理器", tool.Name)
		}
	}
}

// TestWeeklyAuditSection 验证托管 weekly-audit section 可经统一报告服务运行。
func TestWeeklyAuditSection(t *testing.T) {
	deps := reports.DataDeps{
		GSC: func(context.Context, contracts.Scope, reports.GSCQuery) (reports.GSCData, error) {
			return reports.GSCData{
				Status: contracts.StatusComplete,
				Rows: []reports.GSCRow{{
					Query: "weekly", Page: "https://example.com/a",
					Clicks: 3, Impressions: 300, CTR: 0.01, Position: 6,
					HasClicks: true, HasImpr: true, HasCTR: true, HasPosition: true,
				}},
			}, nil
		},
	}
	service := reports.NewService(deps)
	scope := contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 2}
	result, err := service.RunMain(context.Background(), scope,
		json.RawMessage(`{"site":"example.com","section":"weekly-audit"}`))
	if err != nil {
		t.Fatalf("weekly-audit 执行失败: %v", err)
	}
	if result.Status == contracts.StatusFailed || len(result.Data) == 0 {
		t.Fatalf("weekly-audit 结果不符: %+v", result)
	}
}
