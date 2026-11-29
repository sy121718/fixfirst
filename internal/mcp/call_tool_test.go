package mcp

import (
	"context"
	"encoding/json"
	"testing"

	"mygo-seo/internal/contracts"
)

// recordingDispatcher 记录收到的请求，用于验证 tools/call 入口复用统一分发器。
type recordingDispatcher struct {
	request contracts.Request
}

func (r *recordingDispatcher) Execute(_ context.Context, request contracts.Request) (contracts.Result, error) {
	r.request = request
	return contracts.Result{Status: contracts.StatusComplete, Text: "ok"}, nil
}

// TestCallToolUsesDispatcher 确保非 UI 层 tools/call 入口把参数映射到既有 operation，
// 且删除作用域字段后经同一 Dispatcher 执行，不另开通路。
func TestCallToolUsesDispatcher(t *testing.T) {
	recorder := &recordingDispatcher{}
	server := New(contracts.NewRegistry(), recorder)
	arguments := json.RawMessage(`{"workspaceId":1,"siteId":2,"site":"example.com","section":"quick-wins"}`)
	result, err := server.CallTool(context.Background(), "seo_report", arguments)
	if err != nil || result.Status != contracts.StatusComplete {
		t.Fatalf("CallTool 失败: status=%s err=%v", result.Status, err)
	}
	if recorder.request.Operation != "mcp.seo_report" {
		t.Errorf("operation = %s，期望 mcp.seo_report", recorder.request.Operation)
	}
	if recorder.request.Scope != (contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 2}) {
		t.Errorf("作用域不符: %+v", recorder.request.Scope)
	}
	var params map[string]json.RawMessage
	if err := json.Unmarshal(recorder.request.Params, &params); err != nil {
		t.Fatalf("params 非法: %v", err)
	}
	for _, key := range []string{"workspaceId", "siteId", "workspace_id", "site_id"} {
		if _, exists := params[key]; exists {
			t.Errorf("params 不应包含作用域字段 %s: %s", key, recorder.request.Params)
		}
	}
	if _, ok := params["site"]; !ok {
		t.Errorf("params 应保留业务参数 site: %s", recorder.request.Params)
	}
}

// TestCallToolRejectsInvalidInput 验证未知工具、缺作用域与非法参数显式失败。
func TestCallToolRejectsInvalidInput(t *testing.T) {
	server := New(contracts.NewRegistry(), &recordingDispatcher{})
	cases := []struct {
		name      string
		tool      string
		arguments json.RawMessage
	}{
		{"未知工具", "seo_unknown", json.RawMessage(`{}`)},
		{"缺作用域", "seo_report", json.RawMessage(`{"site":"example.com"}`)},
		{"参数非对象", "seo_report", json.RawMessage(`[]`)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := server.CallTool(context.Background(), tc.tool, tc.arguments); err == nil {
				t.Fatal("应返回错误")
			}
		})
	}
}
