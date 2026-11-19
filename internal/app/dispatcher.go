// Package app 提供桌面、CLI、MCP 与模型工具共用的统一分发器。
package app

import (
	"context"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/store"
)

// Handler 执行一个已注册操作；业务能力在后续任务按模块注册。
type Handler func(context.Context, contracts.Request) (contracts.Result, error)

// Dispatcher 校验操作契约后转交处理器；禁止绕过目录另开执行通路。
type Dispatcher struct {
	registry *contracts.ManifestRegistry
	store    *store.Store
	handlers map[string]Handler
}

// New 创建分发器；store 可为 nil，仅用于无数据库的诊断操作。
func New(registry *contracts.ManifestRegistry, st *store.Store) *Dispatcher {
	return &Dispatcher{
		registry: registry,
		store:    st,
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

// Store 返回共享存储，供处理器使用。
func (d *Dispatcher) Store() *store.Store {
	return d.store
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
