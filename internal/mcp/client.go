package mcp

import (
	"context"
	"encoding/json"

	"mygo-seo/internal/contracts"
)

// OutboundClient 是出站 MCP 客户端；只暴露显式注册的动作。
//
// 注册是白名单：未注册的动作在发出请求前即被拒绝，不把远端返回的任意工具
// 直接暴露给模型。动作到统一请求的映射由调用方在执行前填入 Operation。
type OutboundClient struct {
	// registry 是允许出站的动作白名单。
	registry *contracts.ManifestRegistry
	// transport 发送请求；为空时仅做白名单校验。
	transport contracts.Dispatcher
}

// NewOutboundClient 创建出站客户端；transport 可为 nil。
func NewOutboundClient(registry *contracts.ManifestRegistry, transport contracts.Dispatcher) *OutboundClient {
	return &OutboundClient{registry: registry, transport: transport}
}

// registered 判断动作是否在冻结目录中注册且可执行。
func (c *OutboundClient) registered(operation string) error {
	if c.registry == nil {
		return &contracts.Error{Code: contracts.CodeUnknownOperation, Message: "出站动作目录为空"}
	}
	spec, ok := c.registry.Lookup(operation)
	if !ok {
		return &contracts.Error{
			Code:    contracts.CodeUnknownOperation,
			Message: "未注册的出站动作: " + operation,
			Details: mustJSON(map[string]string{"operation": operation}),
		}
	}
	if spec.Group || spec.Removed {
		return &contracts.Error{
			Code:    contracts.CodeUnknownOperation,
			Message: "出站动作不可执行: " + operation,
			Details: mustJSON(map[string]string{"operation": operation}),
		}
	}
	return nil
}

// Call 校验白名单后转发到 transport。
func (c *OutboundClient) Call(ctx context.Context, request contracts.Request) (contracts.Result, error) {
	if err := c.registered(request.Operation); err != nil {
		return contracts.Result{Status: contracts.StatusFailed}, err
	}
	if c.transport == nil {
		return contracts.Result{Status: contracts.StatusDependencyMissing}, &contracts.Error{
			Code:    contracts.CodeNotImplemented,
			Message: "出站 MCP 传输尚未接入",
		}
	}
	return c.transport.Execute(ctx, request)
}

func mustJSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return b
}
