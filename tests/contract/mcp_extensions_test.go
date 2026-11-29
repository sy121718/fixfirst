package contract_test

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"mygo-seo/internal/app"
	"mygo-seo/internal/contracts"
	"mygo-seo/internal/mcp"
	"mygo-seo/internal/reports"
)

// TestMCPExtended契约 验证阶段 3 新增工具在冻结目录外只增不删，且都有 inputSchema。
func TestMCPExtended契约(t *testing.T) {
	registry := contracts.NewRegistryWithExtensions()
	tools := mcp.New(registry, nil).ListTools()
	if len(tools) != 25 {
		t.Fatalf("扩展后工具 = %d，期望 25", len(tools))
	}
	seen := map[string]bool{}
	for _, tool := range tools {
		if seen[tool.Name] {
			t.Fatalf("重复工具: %s", tool.Name)
		}
		seen[tool.Name] = true
		if tool.Description == "" {
			t.Errorf("%s 缺少描述", tool.Name)
		}
		var schema struct {
			Type       string                     `json:"type"`
			Properties map[string]json.RawMessage `json:"properties"`
		}
		if err := json.Unmarshal(tool.InputSchema, &schema); err != nil || schema.Type != "object" || len(schema.Properties) == 0 {
			t.Errorf("%s 缺少逐工具 inputSchema: %s", tool.Name, tool.InputSchema)
		}
	}
	for _, name := range expectedMCPTools {
		if !seen[name] {
			t.Errorf("冻结工具 %s 丢失", name)
		}
	}
	for _, name := range []string{
		"seo_portfolio_summary", "seo_portfolio_rank_tracking", "seo_portfolio_notes",
		"seo_portfolio_decay_overview", "seo_site_sparkline", "seo_query_changes",
		"seo_striking_distance", "seo_cannibalization", "seo_core_update_impact", "seo_query_detail",
	} {
		if !seen[name] {
			t.Errorf("新增工具 %s 未注册", name)
		}
	}
}

// TestMCPExtendedStdio 验证 stdio tools/list 返回 25 个工具且 schema 非通用对象。
func TestMCPExtendedStdio(t *testing.T) {
	registry := contracts.NewRegistryWithExtensions()
	dispatcher := app.New(registry)
	deps := reports.DataDeps{}
	service := reports.NewService(deps)
	mcp.RegisterReportHandlers(dispatcher, service)
	mcp.RegisterExtendedHandlers(dispatcher, service, deps)
	server := mcp.New(registry, dispatcher)

	input := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}` + "\n"
	var output bytes.Buffer
	if err := mcp.Serve(context.Background(), strings.NewReader(input), &output, server); err != nil {
		t.Fatal(err)
	}
	var response struct {
		Result struct {
			Tools []struct {
				Name        string          `json:"name"`
				InputSchema json.RawMessage `json:"inputSchema"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(output.Bytes()), &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Result.Tools) != 25 {
		t.Fatalf("stdio tools/list = %d，期望 25", len(response.Result.Tools))
	}
	for _, tool := range response.Result.Tools {
		if string(tool.InputSchema) == `{"type":"object","additionalProperties":true}` {
			t.Errorf("%s 仍使用通用 schema", tool.Name)
		}
	}
}
