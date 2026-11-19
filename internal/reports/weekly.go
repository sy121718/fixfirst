package reports

import (
	"context"
	"encoding/json"

	"mygo-seo/internal/contracts"
)

// weekly-audit 由托管周审计触发；桌面关闭且无常驻服务时由 service 显示暂停。
func init() {
	AddSectionRegistrar(func(runner *SectionRunner, deps DataDeps) {
		runner.Register("weekly-audit", func(ctx context.Context, scope contracts.Scope, params json.RawMessage) (contracts.Result, error) {
			if runner.main == nil {
				return MissingDependency("周审计报告执行器")
			}
			return runner.main.Run(ctx, scope, "search-performance-overview",
				reportParams("search-performance-overview", params))
		})
	})
}
