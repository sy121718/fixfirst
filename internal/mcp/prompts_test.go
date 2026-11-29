package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// TestListPrompts 验证 prompts/list 暴露七个原文模板，且定义带说明与参数。
func TestListPrompts(t *testing.T) {
	want := []string{
		"site_performance_summary",
		"compare_two_date_ranges",
		"before_and_after_a_note",
		"segment_trends",
		"page_data_snapshot",
		"multi_engine_summary",
		"portfolio_briefing",
	}
	prompts := ListPrompts()
	if len(prompts) != len(want) {
		t.Fatalf("模板数 = %d，期望 %d", len(prompts), len(want))
	}
	got := make(map[string]bool, len(prompts))
	for _, prompt := range prompts {
		got[prompt.Name] = true
		if prompt.Description == "" {
			t.Errorf("模板 %s 缺少说明", prompt.Name)
		}
		if len(prompt.Arguments) == 0 {
			t.Errorf("模板 %s 缺少参数定义", prompt.Name)
		}
	}
	for _, name := range want {
		if !got[name] {
			t.Errorf("缺少模板 %s", name)
		}
	}
}

// TestGetPromptDisciplineAndTools 验证每个模板正文含工具名、
// 工具调用顺序、输出格式，以及"只报数字、日期、口径，不给建议、不猜原因"纪律。
func TestGetPromptDisciplineAndTools(t *testing.T) {
	const discipline = "只报数字、日期、口径，不给建议、不猜原因"
	for _, prompt := range ListPrompts() {
		t.Run(prompt.Name, func(t *testing.T) {
			args := map[string]string{}
			for _, arg := range prompt.Arguments {
				args[arg.Name] = "示例值"
			}
			result, err := GetPrompt(prompt.Name, args)
			if err != nil {
				t.Fatalf("GetPrompt 失败: %v", err)
			}
			if len(result.Messages) == 0 || result.Messages[0].Content.Type != "text" {
				t.Fatalf("模板 %s 未返回文本消息", prompt.Name)
			}
			text := result.Messages[0].Content.Text
			if !strings.Contains(text, discipline) {
				t.Errorf("模板 %s 缺少纪律约束: %s", prompt.Name, discipline)
			}
			if !strings.Contains(text, "工具调用顺序") || !strings.Contains(text, "输出格式") {
				t.Errorf("模板 %s 缺少调用顺序或输出格式", prompt.Name)
			}
			tools := 0
			for _, tool := range []string{"seo_sites", "seo_data", "seo_report", "seo_compare", "seo_page", "seo_list_providers", "seo_describe_provider", "seo_run_provider", "seo_index"} {
				if strings.Contains(text, tool) {
					tools++
				}
			}
			if tools < 2 {
				t.Errorf("模板 %s 正文含工具名不足: %s", prompt.Name, text)
			}
			if strings.Contains(text, "{{") {
				t.Errorf("模板 %s 存在未替换的占位符: %s", prompt.Name, text)
			}
		})
	}
}

// TestGetPromptArguments 验证必填参数校验与未知模板显式失败。
func TestGetPromptArguments(t *testing.T) {
	if _, err := GetPrompt("site_performance_summary", nil); err == nil {
		t.Fatal("缺少必填参数 site 应返回错误")
	}
	if _, err := GetPrompt("not_a_prompt", nil); err == nil {
		t.Fatal("未知模板应返回错误")
	}
	result, err := GetPrompt("site_performance_summary", map[string]string{
		"site":       "example.com",
		"start_date": "2026-10-01",
		"end_date":   "2026-10-28",
	})
	if err != nil {
		t.Fatalf("GetPrompt 失败: %v", err)
	}
	text := result.Messages[0].Content.Text
	if !strings.Contains(text, "example.com") || !strings.Contains(text, "2026-10-01") {
		t.Errorf("参数未写入正文: %s", text)
	}
}

// TestServePrompts 验证 stdio 协议支持 initialize 声明、prompts/list 与 prompts/get。
func TestServePrompts(t *testing.T) {
	requests := []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","id":2,"method":"prompts/list","params":{}}`,
		`{"jsonrpc":"2.0","id":3,"method":"prompts/get","params":{"name":"page_data_snapshot","arguments":{"site":"example.com","page_url":"https://example.com/a"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"prompts/get","params":{"name":"missing","arguments":{}}}`,
	}
	input := strings.NewReader(strings.Join(requests, "\n") + "\n")
	var output strings.Builder
	if err := Serve(context.Background(), input, &output, New(nil, nil)); err != nil {
		t.Fatalf("Serve 失败: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	if len(lines) != len(requests) {
		t.Fatalf("响应数 = %d，期望 %d: %s", len(lines), len(requests), output.String())
	}
	var init rpcResponse
	if err := json.Unmarshal([]byte(lines[0]), &init); err != nil {
		t.Fatalf("initialize 响应非法: %v", err)
	}
	capabilities, ok := init.Result.(map[string]any)["capabilities"].(map[string]any)
	if !ok || capabilities["prompts"] == nil {
		t.Errorf("initialize 未声明 prompts 能力: %s", lines[0])
	}
	var listed rpcResponse
	if err := json.Unmarshal([]byte(lines[1]), &listed); err != nil {
		t.Fatalf("prompts/list 响应非法: %v", err)
	}
	list, ok := listed.Result.(map[string]any)["prompts"].([]any)
	if !ok || len(list) != 7 {
		t.Errorf("prompts/list 应返回七个模板: %s", lines[1])
	}
	var got rpcResponse
	if err := json.Unmarshal([]byte(lines[2]), &got); err != nil {
		t.Fatalf("prompts/get 响应非法: %v", err)
	}
	messages, ok := got.Result.(map[string]any)["messages"].([]any)
	if !ok || len(messages) == 0 {
		t.Fatalf("prompts/get 未返回消息: %s", lines[2])
	}
	var unknown rpcResponse
	if err := json.Unmarshal([]byte(lines[3]), &unknown); err != nil {
		t.Fatalf("未知模板响应非法: %v", err)
	}
	if unknown.Error == nil {
		t.Errorf("未知模板应返回 JSON-RPC 错误: %s", lines[3])
	}
}
