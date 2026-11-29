package indexing

import (
	"context"

	"mygo-seo/internal/app"
	"mygo-seo/internal/contracts"
)

// OperationPrefix 是提交动作在统一目录中的前缀：submit.<action>。
const OperationPrefix = "submit."

// Operation 返回动作对应的统一操作名。
func Operation(action string) string { return OperationPrefix + action }

// Handler 将统一请求转换为提交请求，并适配为 contracts.Result。
// 输入 schema 由 RegisterActions 统一声明，这里只做动作级映射。
func (s *Submitter) Handler(action string) func(context.Context, contracts.Request) (contracts.Result, error) {
	return func(ctx context.Context, request contracts.Request) (contracts.Result, error) {
		result, err := s.Submit(ctx, Request{
			Scope:  request.Scope,
			Action: action,
			Params: request.Params,
		})
		if err != nil {
			return contracts.Result{Status: result.Status, Text: result.Text}, err
		}
		return contracts.Result{
			Data:     result.Data,
			Text:     result.Text,
			Status:   result.Status,
			Evidence: result.Evidence,
			Warnings: result.Warnings,
		}, nil
	}
}

// RegisterActions 向注册表登记六个提交动作处理器。
func RegisterActions(register func(string, func(context.Context, contracts.Request) (contracts.Result, error)), s *Submitter) {
	for _, action := range Actions {
		register(Operation(action), s.Handler(action))
	}
}

// RegisterSubmitActions 把六个提交动作登记到统一分发器，供 CLI 与桌面共用。
func RegisterSubmitActions(dispatcher *app.Dispatcher, s *Submitter) {
	RegisterActions(func(op string, handler func(context.Context, contracts.Request) (contracts.Result, error)) {
		dispatcher.Register(op, app.Handler(handler))
	}, s)
}
