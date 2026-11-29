package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"mygo-seo/internal/contracts"
)

const protocolVersion = "2024-11-05"

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type initializeParams struct {
	ProtocolVersion string `json:"protocolVersion,omitempty"`
}

type toolCallParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

// promptGetParams 是 prompts/get 的请求参数；参数值为字符串，符合 MCP 规范。
type promptGetParams struct {
	Name      string            `json:"name"`
	Arguments map[string]string `json:"arguments,omitempty"`
}

// ToolDefinition 是 tools/list 返回的工具定义。
type ToolDefinition struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

type toolsListResult struct {
	Tools []ToolDefinition `json:"tools"`
}

type callToolResult struct {
	Content           []contentItem `json:"content"`
	StructuredContent any           `json:"structuredContent,omitempty"`
	IsError           bool          `json:"isError,omitempty"`
}

type contentItem struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
}

// Serve 在 reader/writer 上运行 MCP stdio JSON-RPC 服务，直到输入关闭。
// 作用域优先从 arguments.workspaceId/siteId 读取，其次读取环境变量。
func Serve(ctx context.Context, reader io.Reader, writer io.Writer, server *Server) error {
	if server == nil {
		return fmt.Errorf("MCP Server 未初始化")
	}
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 64*1024), 8*1024*1024)
	encoder := json.NewEncoder(writer)
	encoder.SetEscapeHTML(false)

	for scanner.Scan() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var request rpcRequest
		if err := json.Unmarshal([]byte(line), &request); err != nil {
			_ = encoder.Encode(rpcResponse{JSONRPC: "2.0", Error: &rpcError{Code: -32700, Message: "解析 JSON-RPC 失败"}})
			continue
		}
		if strings.HasPrefix(request.Method, "notifications/") {
			continue
		}
		response := handleRequest(ctx, server, request)
		if len(request.ID) == 0 {
			continue // 通知不需要响应
		}
		response.ID = request.ID
		if err := encoder.Encode(response); err != nil {
			return err
		}
	}
	return scanner.Err()
}

func handleRequest(ctx context.Context, server *Server, request rpcRequest) rpcResponse {
	ok := rpcResponse{JSONRPC: "2.0"}
	switch request.Method {
	case "initialize":
		var params initializeParams
		_ = json.Unmarshal(request.Params, &params)
		version := params.ProtocolVersion
		if version == "" {
			version = protocolVersion
		}
		ok.Result = map[string]any{
			"protocolVersion": version,
			"capabilities": map[string]any{
				"tools":   map[string]any{"listChanged": false},
				"prompts": map[string]any{"listChanged": false},
			},
			"serverInfo": map[string]any{"name": "mygo-seo", "version": "0.1.0-dev"},
		}
		return ok
	case "ping":
		ok.Result = map[string]any{}
		return ok
	case "tools/list":
		tools := server.ListTools()
		definitions := make([]ToolDefinition, 0, len(tools))
		for _, tool := range tools {
			definitions = append(definitions, ToolDefinition{
				Name:        tool.Name,
				Description: tool.Description,
				InputSchema: tool.InputSchema,
			})
		}
		ok.Result = toolsListResult{Tools: definitions}
		return ok
	case "tools/call":
		return handleToolCall(ctx, server, request)
	case "prompts/list":
		ok.Result = map[string]any{"prompts": ListPrompts()}
		return ok
	case "prompts/get":
		return handlePromptGet(request)
	default:
		return rpcResponse{JSONRPC: "2.0", Error: &rpcError{Code: -32601, Message: "未知方法: " + request.Method}}
	}
}

func handleToolCall(ctx context.Context, server *Server, request rpcRequest) rpcResponse {
	var params toolCallParams
	if err := json.Unmarshal(request.Params, &params); err != nil || params.Name == "" {
		return rpcResponse{JSONRPC: "2.0", Error: &rpcError{Code: -32602, Message: "tools/call 缺少工具名"}}
	}
	// 参数错误在 stdio 层保持 -32602；执行错误才包装为 isError。
	// prepareToolCall 与 CallTool 共用同一份映射，避免两条通路语义漂移。
	callRequest, prepareErr := server.prepareToolCall(params.Name, params.Arguments)
	if prepareErr != nil {
		return rpcResponse{JSONRPC: "2.0", Error: &rpcError{Code: -32602, Message: prepareErr.Error()}}
	}
	result, callErr := server.Call(ctx, callRequest)
	if callErr != nil {
		return rpcResponse{JSONRPC: "2.0", Result: callToolResult{
			Content: []contentItem{{Type: "text", Text: callErr.Error()}},
			IsError: true,
		}}
	}
	text := result.Text
	if text == "" && len(result.Data) > 0 {
		text = string(result.Data)
	}
	if text == "" {
		text = strings.Join(result.Warnings, "\n")
	}
	// isError 必须携带数据完整性状态：dependency_missing/failed 不能伪装成功。
	payload := callToolResult{Content: []contentItem{{Type: "text", Text: text}}, IsError: resultIsError(result.Status)}
	if len(result.Data) > 0 {
		var structured any
		if err := json.Unmarshal(result.Data, &structured); err == nil {
			// dependency_missing 等状态不一定有 Data；把 status 放入结构化内容，
			// 让 Agent 能据此判定"没数据"与"工具坏了"。
			if object, ok := structured.(map[string]any); ok {
				if _, exists := object["status"]; !exists {
					object["status"] = result.Status
				}
			}
			payload.StructuredContent = structured
		}
	}
	if payload.StructuredContent == nil {
		payload.StructuredContent = map[string]any{"status": result.Status, "warnings": result.Warnings}
	}
	return rpcResponse{JSONRPC: "2.0", Result: payload}
}

// resultIsError 决定哪些数据完整性状态需要标记为工具错误。
// complete/empty/partial 是正常数据结果；dependency_missing/failed 视为可判定错误。
func resultIsError(status string) bool {
	switch status {
	case contracts.StatusDependencyMissing, contracts.StatusFailed:
		return true
	default:
		return false
	}
}

// handlePromptGet 解析 prompts/get 参数并生成模板正文；
// 参数或模板错误在 stdio 层保持 -32602。
func handlePromptGet(request rpcRequest) rpcResponse {
	var params promptGetParams
	if err := json.Unmarshal(request.Params, &params); err != nil || params.Name == "" {
		return rpcResponse{JSONRPC: "2.0", Error: &rpcError{Code: -32602, Message: "prompts/get 缺少模板名"}}
	}
	result, err := GetPrompt(params.Name, params.Arguments)
	if err != nil {
		return rpcResponse{JSONRPC: "2.0", Error: &rpcError{Code: -32602, Message: err.Error()}}
	}
	return rpcResponse{JSONRPC: "2.0", Result: result}
}

func (s *Server) requiredScope(tool string) (contracts.ScopeLevel, bool) {
	spec, ok := s.registry.Lookup("mcp." + tool)
	if !ok {
		return "", false
	}
	return spec.RequiredScope, true
}

func resolveScope(level contracts.ScopeLevel, arguments map[string]json.RawMessage) (contracts.Scope, error) {
	workspaceID := scopeInt(arguments, "workspaceId", "MYGO_SEO_WORKSPACE_ID")
	siteID := scopeInt(arguments, "siteId", "MYGO_SEO_SITE_ID")
	scope := contracts.Scope{Level: level, WorkspaceID: workspaceID, SiteID: siteID}
	if level == contracts.ScopeWorkspace {
		scope.SiteID = 0
	}
	if err := scope.Validate(); err != nil {
		return contracts.Scope{}, fmt.Errorf("缺少有效作用域：请在 arguments 提供 workspaceId/siteId 或设置 MYGO_SEO_WORKSPACE_ID/MYGO_SEO_SITE_ID")
	}
	return scope, nil
}

func scopeInt(arguments map[string]json.RawMessage, camel, env string) int64 {
	for _, key := range []string{camel, strings.ReplaceAll(camel, "Id", "_id")} {
		if raw, ok := arguments[key]; ok {
			var value int64
			if err := json.Unmarshal(raw, &value); err == nil && value > 0 {
				return value
			}
			var text string
			if err := json.Unmarshal(raw, &text); err == nil {
				if parsed, err := strconv.ParseInt(text, 10, 64); err == nil {
					return parsed
				}
			}
		}
	}
	if value := strings.TrimSpace(os.Getenv(env)); value != "" {
		if parsed, err := strconv.ParseInt(value, 10, 64); err == nil {
			return parsed
		}
	}
	return 0
}
