package reports

import (
	"context"
	"encoding/json"
	"errors"

	"mygo-seo/internal/contracts"
)

// Handler 执行一个报告；实现由各报告模块注册。
type Handler func(context.Context, contracts.Scope, json.RawMessage) (contracts.Result, error)

// Runner 校验报告契约并调用处理器。
type Runner struct {
	handlers map[string]Handler
}

// NewRunner 创建报告执行器。
func NewRunner() *Runner {
	return &Runner{handlers: make(map[string]Handler)}
}

// Register 注册报告处理器；重复注册直接失败。
func (r *Runner) Register(id string, handler Handler) {
	if _, exists := r.handlers[id]; exists {
		panic("重复注册报告: " + id)
	}
	r.handlers[id] = handler
}

// Run 校验作用域与参数后执行报告；未实现的报告显式失败。
func (r *Runner) Run(ctx context.Context, scope contracts.Scope, id string, params json.RawMessage) (contracts.Result, error) {
	spec, err := Describe(id)
	if err != nil {
		return contracts.Result{Status: contracts.StatusFailed}, &contracts.Error{
			Code:    contracts.CodeUnknownOperation,
			Message: err.Error(),
		}
	}
	if err := scope.Validate(); err != nil {
		return contracts.Result{Status: contracts.StatusFailed}, err
	}
	if scope.Level != contracts.ScopeSite {
		return contracts.Result{Status: contracts.StatusFailed}, &contracts.Error{
			Code:    contracts.CodeScopeMismatch,
			Message: "报告执行需要 site 作用域",
		}
	}
	if err := ValidateParams(spec, params); err != nil {
		return contracts.Result{Status: contracts.StatusFailed}, &contracts.Error{
			Code:    contracts.CodeInvalidParams,
			Message: err.Error(),
		}
	}
	handler, ok := r.handlers[id]
	if !ok {
		return contracts.Result{Status: contracts.StatusFailed}, &contracts.Error{
			Code:    contracts.CodeNotImplemented,
			Message: "报告尚未接入: " + id,
		}
	}
	return handler(ctx, scope, params)
}

// HasHandler 判断报告是否已实现，供矩阵与测试使用。
func (r *Runner) HasHandler(id string) bool {
	_, ok := r.handlers[id]
	return ok
}

// ErrReportNotFound 保留给调用方判断报告不存在。
var ErrReportNotFound = errors.New("报告不存在")
