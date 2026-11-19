package mcp

import (
	"context"

	"mygo-seo/internal/app"
	"mygo-seo/internal/contracts"
	"mygo-seo/internal/reports"
)

// RegisterReportHandlers 把 15 个标准 MCP 工具全部接入统一 Dispatcher。
// 报告型工具复用同一报告服务；生产数据尚未注入时显式 dependency_missing。
func RegisterReportHandlers(dispatcher *app.Dispatcher, service *reports.Service) {
	if dispatcher == nil || service == nil {
		return
	}
	report := func(id string) app.Handler {
		return func(ctx context.Context, request contracts.Request) (contracts.Result, error) {
			return service.RunReport(ctx, request.Scope, id, request.Params)
		}
	}
	missing := func(label string) app.Handler {
		return func(context.Context, contracts.Request) (contracts.Result, error) {
			return reports.MissingDependency(label)
		}
	}

	dispatcher.Register("mcp.seo_report", func(ctx context.Context, request contracts.Request) (contracts.Result, error) {
		return service.RunMain(ctx, request.Scope, request.Params)
	})
	dispatcher.Register("mcp.seo_next", report("search-performance-overview"))
	dispatcher.Register("mcp.seo_compare", report("segment-impact"))
	dispatcher.Register("mcp.seo_index", report("index-coverage"))
	dispatcher.Register("mcp.seo_crawl", report("site-crawl"))
	dispatcher.Register("mcp.seo_internal_links", report("internal-links"))

	dispatcher.Register("mcp.seo_sites", missing("GSC 属性列表的生产适配器"))
	dispatcher.Register("mcp.seo_page", missing("单页实时事实的生产适配器"))
	dispatcher.Register("mcp.seo_data", missing("GSC/GA4 原始数据的生产适配器"))
	dispatcher.Register("mcp.seo_lint", missing("本地内容规则服务"))
	dispatcher.Register("mcp.seo_submit", missing("IndexNow/Index My Site 凭据"))
	dispatcher.Register("mcp.seo_research", missing("DataForSEO/Ahrefs 凭据"))
	dispatcher.Register("mcp.seo_list_providers", missing("提供方连接状态"))
	dispatcher.Register("mcp.seo_describe_provider", missing("提供方连接状态"))
	dispatcher.Register("mcp.seo_run_provider", missing("提供方连接状态"))
}

// RegisterAllReportOperations 把 28 个报告注册为 report.<id>，供桌面/内部调用。
func RegisterAllReportOperations(dispatcher *app.Dispatcher, service *reports.Service) {
	if dispatcher == nil || service == nil {
		return
	}
	for _, spec := range reports.Catalog() {
		id := spec.ID
		dispatcher.Register("report."+id, func(ctx context.Context, request contracts.Request) (contracts.Result, error) {
			return service.RunReport(ctx, request.Scope, id, request.Params)
		})
	}
}
