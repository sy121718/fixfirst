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
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
			"serverInfo":      map[string]any{"name": "mygo-seo", "version": "0.1.0-dev"},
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
				InputSchema: json.RawMessage(`{"type":"object","additionalProperties":true}`),
			})
		}
		ok.Result = toolsListResult{Tools: definitions}
		return ok
	case "tools/call":
		return handleToolCall(ctx, server, request)
	default:
		return rpcResponse{JSONRPC: "2.0", Error: &rpcError{Code: -32601, Message: "未知方法: " + request.Method}}
	}
}

func handleToolCall(ctx context.Context, server *Server, request rpcRequest) rpcResponse {
	var params toolCallParams
	if err := json.Unmarshal(request.Params, &params); err != nil || params.Name == "" {
		return rpcResponse{JSONRPC: "2.0", Error: &rpcError{Code: -32602, Message: "tools/call 缺少工具名"}}
	}
	arguments := map[string]json.RawMessage{}
	if len(params.Arguments) > 0 {
		if err := json.Unmarshal(params.Arguments, &arguments); err != nil {
			return rpcResponse{JSONRPC: "2.0", Error: &rpcError{Code: -32602, Message: "arguments 必须是 JSON 对象"}}
		}
	}
	scopeLevel, ok := server.requiredScope(params.Name)
	if !ok {
		return rpcResponse{JSONRPC: "2.0", Error: &rpcError{Code: -32602, Message: "未知工具: " + params.Name}}
	}
	scope, err := resolveScope(scopeLevel, arguments)
	if err != nil {
		return rpcResponse{JSONRPC: "2.0", Error: &rpcError{Code: -32602, Message: err.Error()}}
	}
	delete(arguments, "workspaceId")
	delete(arguments, "siteId")
	delete(arguments, "workspace_id")
	delete(arguments, "site_id")
	rawArguments, _ := json.Marshal(arguments)
	result, callErr := server.Call(ctx, contracts.Request{
		Scope: scope, Operation: "mcp." + params.Name, Params: rawArguments,
	})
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
	payload := callToolResult{Content: []contentItem{{Type: "text", Text: text}}}
	if len(result.Data) > 0 {
		var structured any
		if err := json.Unmarshal(result.Data, &structured); err == nil {
			payload.StructuredContent = structured
		}
	}
	return rpcResponse{JSONRPC: "2.0", Result: payload}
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
