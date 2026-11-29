package reports

import (
	"context"
	"encoding/json"

	"mygo-seo/internal/contracts"
)

// Service 组装 28 个报告与主报告 section；桌面、CLI、MCP 共用同一实例。
type Service struct {
	Runner   *Runner
	Sections *SectionRunner
	deps     DataDeps
}

// NewService 注册全部报告与 section；依赖可为空，缺失时显式降级。
func NewService(deps DataDeps) *Service {
	runner := NewRunner()
	RegisterAll(runner, deps)
	return &Service{
		Runner:   runner,
		Sections: NewSectionRunner(runner, deps),
		deps:     deps,
	}
}

// RunReport 执行单个报告。
func (s *Service) RunReport(ctx context.Context, scope contracts.Scope, id string, params json.RawMessage) (contracts.Result, error) {
	if s == nil || s.Runner == nil {
		return contracts.Result{Status: contracts.StatusFailed}, &contracts.Error{
			Code:    contracts.CodeNotImplemented,
			Message: "报告服务未初始化",
		}
	}
	return s.Runner.Run(ctx, scope, id, params)
}

// RunMain 执行主报告单 section 或全部 section。
func (s *Service) RunMain(ctx context.Context, scope contracts.Scope, params json.RawMessage) (contracts.Result, error) {
	if s == nil || s.Sections == nil {
		return contracts.Result{Status: contracts.StatusFailed}, &contracts.Error{
			Code:    contracts.CodeNotImplemented,
			Message: "主报告服务未初始化",
		}
	}
	return s.Sections.RunMain(ctx, scope, params)
}
