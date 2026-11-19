package contract_test

import (
	"testing"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/mcp"
)

// TestMCPToolList 冻结当前 MCP 服务器的 15 个标准工具。
func TestMCPToolList(t *testing.T) {
	server := mcp.New(contracts.NewRegistry(), nil)
	tools := server.ListTools()
	if len(tools) != 15 {
		t.Fatalf("MCP 工具 = %d，期望 15", len(tools))
	}
	expected := stringSet(expectedMCPTools)
	seen := make(map[string]bool, len(tools))
	for _, tool := range tools {
		if seen[tool.Name] {
			t.Fatalf("重复 MCP 工具: %s", tool.Name)
		}
		seen[tool.Name] = true
		if !expected[tool.Name] {
			t.Fatalf("出现未冻结的 MCP 工具: %s", tool.Name)
		}
		if tool.Description == "" {
			t.Errorf("%s 缺少描述", tool.Name)
		}
		if tool.RequiredScope == contracts.ScopeDevice {
			t.Errorf("%s 不得使用 device 作用域", tool.Name)
		}
		if !contains(tool.Permissions, "remote_client") {
			t.Errorf("%s 缺少 remote_client 权限标记", tool.Name)
		}
	}
	for _, name := range expectedMCPTools {
		if !seen[name] {
			t.Fatalf("缺少 MCP 工具: %s", name)
		}
	}
	for _, removed := range []string{"seo_list_reports", "seo_describe_report", "seo_run_report"} {
		if seen[removed] {
			t.Fatalf("旧报告发现工具不应注册: %s", removed)
		}
	}
}
