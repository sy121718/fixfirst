// Package app 提供桌面、CLI、MCP 与模型工具共用的统一分发器。
package app

import (
	"context"

	"mygo-seo/internal/contracts"
)

// Handler 执行一个已注册操作；业务能力在后续任务按模块注册。
type Handler func(context.Context, contracts.Request) (contracts.Result, error)

// Dispatcher 校验操作契约后转交处理器；禁止绕过目录另开执行通路。
type Dispatcher struct {
	registry *contracts.ManifestRegistry
	handlers map[string]Handler
}

// New 创建分发器；桌面单机模式不依赖 PostgreSQL 存储。
func New(registry *contracts.ManifestRegistry) *Dispatcher {
	return &Dispatcher{
		registry: registry,
		handlers: make(map[string]Handler),
	}
}

// Register 注册操作处理器；重复注册直接失败，避免静默覆盖。
func (d *Dispatcher) Register(operation string, handler Handler) {
	if _, exists := d.handlers[operation]; exists {
		panic("重复注册操作: " + operation)
	}
	d.handlers[operation] = handler
}

// Execute 校验契约后执行；未接入的操作用户可见地失败。
func (d *Dispatcher) Execute(ctx context.Context, request contracts.Request) (contracts.Result, error) {
	if err := request.Validate(d.registry); err != nil {
		return contracts.Result{Status: contracts.StatusFailed}, err
	}
	handler, ok := d.handlers[request.Operation]
	if !ok {
		return contracts.Result{Status: contracts.StatusFailed}, &contracts.Error{
			Code:    contracts.CodeNotImplemented,
			Message: "操作尚未接入统一 Dispatcher: " + request.Operation,
		}
	}
	return handler(ctx, request)
}
