package mcp

import (
	"context"

	"mygo-seo/internal/app"
	"mygo-seo/internal/contracts"
	"mygo-seo/internal/reports"
)

// RegisterReportHandlers 把 seo_report 接入统一 Dispatcher。
// 未提供的工具保持未注册，调用时显式 not_implemented。
func RegisterReportHandlers(dispatcher *app.Dispatcher, service *reports.Service) {
	if dispatcher == nil || service == nil {
		return
	}
	dispatcher.Register("mcp.seo_report", func(ctx context.Context, request contracts.Request) (contracts.Result, error) {
		return service.RunMain(ctx, request.Scope, request.Params)
	})
}
