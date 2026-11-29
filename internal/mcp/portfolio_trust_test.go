package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"mygo-seo/internal/app"
	"mygo-seo/internal/contracts"
	"mygo-seo/internal/reports"
)

// TestTagsNotSilentlyEchoed 验证 tags 参数不能静默回显；不支持时必须显式失败。
func TestTagsNotSilentlyEchoed(t *testing.T) {
	dispatcher := app.New(contracts.NewRegistryWithExtensions())
	service := reports.NewService(reports.DataDeps{})
	RegisterExtendedHandlers(dispatcher, service, reports.DataDeps{})
	for _, operation := range []string{
		"mcp.seo_portfolio_summary", "mcp.seo_portfolio_rank_tracking",
		"mcp.seo_portfolio_notes", "mcp.seo_portfolio_decay_overview",
	} {
		t.Run(operation, func(t *testing.T) {
			request := contracts.Request{
				Scope:     contracts.Scope{Level: contracts.ScopeWorkspace, WorkspaceID: 1},
				Operation: operation,
				Params:    json.RawMessage(`{"tags":["news"]}`),
			}
			_, err := dispatcher.Execute(context.Background(), request)
			if err == nil {
				t.Fatal("tags 不支持时应显式报错，不能静默回显")
			}
			if !strings.Contains(err.Error(), "tags") {
				t.Errorf("错误信息应指明 tags: %v", err)
			}
		})
	}
}

// TestPortfolioDecayScopeFollowsRequestSiteID 验证 portfolio 工具按请求 siteId
// 派生站点作用域，而不是写死为 1。
func TestPortfolioDecayScopeFollowsRequestSiteID(t *testing.T) {
	// 用可注入 GSC 的假服务，使报告执行真的走到作用域校验。
	var gotScope contracts.Scope
	deps := reports.DataDeps{
		GSC: func(_ context.Context, scope contracts.Scope, _ reports.GSCQuery) (reports.GSCData, error) {
			gotScope = scope
			return reports.GSCData{Status: contracts.StatusComplete}, nil
		},
	}
	service := reports.NewService(deps)
	dispatcher := app.New(contracts.NewRegistryWithExtensions())
	RegisterExtendedHandlers(dispatcher, service, deps)
	// 经真实 stdio 映射：prepareToolCall 会剥离 siteId，handler 仍应从此前的
	// 请求作用域或参数中拿到 siteId，而不是写死为 1。
	server := New(nil, dispatcher)
	callRequest, err := server.prepareToolCall("seo_portfolio_decay_overview",
		json.RawMessage(`{"workspaceId":7,"siteId":42,"sites":["example.com"]}`))
	if err != nil {
		t.Fatalf("准备调用失败: %v", err)
	}
	result, err := server.Call(context.Background(), callRequest)
	if err != nil || result.Status == contracts.StatusFailed {
		t.Fatalf("执行失败: status=%s err=%v", result.Status, err)
	}
	if gotScope.SiteID != 42 {
		t.Fatalf("报告收到 siteId = %d，期望 42", gotScope.SiteID)
	}
}
