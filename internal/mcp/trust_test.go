package mcp

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/reports"
)

// missingDepDispatcher 固定返回 dependency_missing，用来验证 stdio 层的 isError 判定。
type missingDepDispatcher struct{}

func (missingDepDispatcher) Execute(_ context.Context, _ contracts.Request) (contracts.Result, error) {
	return contracts.Result{
		Status:   contracts.StatusDependencyMissing,
		Warnings: []string{"GSC 未连接"},
	}, nil
}

// TestDependencyMissingIsError 验证 stdio 把 dependency_missing 标为 isError，
// 且结构化内容仍保留 status；工具名与参数契约不变。
func TestDependencyMissingIsError(t *testing.T) {
	server := New(nil, missingDepDispatcher{})
	request := rpcRequest{
		JSONRPC: "2.0", ID: json.RawMessage("1"), Method: "tools/call",
		Params: json.RawMessage(`{"name":"seo_report","arguments":{"workspaceId":1,"siteId":2,"site":"example.com"}}`),
	}
	response := handleRequest(context.Background(), server, request)
	if response.Error != nil {
		t.Fatalf("不应返回 JSON-RPC 错误: %+v", response.Error)
	}
	payload, ok := response.Result.(callToolResult)
	if !ok {
		t.Fatalf("结果类型不符: %T", response.Result)
	}
	if !payload.IsError {
		t.Fatalf("dependency_missing 应 isError=true: %+v", payload)
	}
	structured, ok := payload.StructuredContent.(map[string]any)
	if !ok || structured["status"] != contracts.StatusDependencyMissing {
		t.Fatalf("structuredContent 应保留 status: %+v", payload.StructuredContent)
	}
}

// TestPromptReferencesExist 验证提示词模板引用的 section 与 provider 真实存在。
func TestPromptReferencesExist(t *testing.T) {
	validSections := map[string]bool{}
	for _, spec := range reports.Sections() {
		validSections[spec.ID] = true
	}
	validProviders := map[string]bool{
		"google.gsc": true, "google.ga4": true, "bing": true,
		"clicky": true, "simple-analytics": true,
	}
	sectionRe := regexp.MustCompile(`section=([a-z0-9-]+)`)
	providerRe := regexp.MustCompile(`provider=([a-z0-9.-]+)`)
	for _, spec := range promptSpecs {
		text := strings.Join(spec.steps, "\n")
		for _, match := range sectionRe.FindAllStringSubmatch(text, -1) {
			if !validSections[match[1]] {
				t.Errorf("模板 %s 引用不存在的 section=%s", spec.name, match[1])
			}
		}
		for _, match := range providerRe.FindAllStringSubmatch(text, -1) {
			if !validProviders[match[1]] {
				t.Errorf("模板 %s 引用不存在的 provider=%s", spec.name, match[1])
			}
		}
	}
}
