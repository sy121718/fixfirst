package contract_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"mygo-seo/internal/app"
	"mygo-seo/internal/browser"
	"mygo-seo/internal/contracts"
)

// TestBrowserOperationsRegistered 验证 P0 只读操作追加到目录后无 ID 冲突、
// 全部为 browser surface、全部只读、且不出现在 MCP tools/list。
func TestBrowserOperationsRegistered(t *testing.T) {
	base := contracts.NewRegistryWithExtensions()
	before := len(base.Catalog())
	browser.RegisterSpecs(base)
	specs := base.Catalog()
	if len(specs) != before+len(browser.Specs()) {
		t.Fatalf("追加后目录数 = %d，期望 %d", len(specs), before+len(browser.Specs()))
	}

	seen := make(map[string]bool, len(specs))
	for _, spec := range specs {
		if seen[spec.ID] {
			t.Fatalf("操作 ID 冲突: %s", spec.ID)
		}
		seen[spec.ID] = true
	}

	want := []string{
		"browser.status", "browser.install", "browser.tabs.list",
		"browser.dom.read", "browser.dom.snapshot", "browser.render",
	}
	for _, id := range want {
		spec, ok := base.Lookup(id)
		if !ok {
			t.Fatalf("浏览器操作未注册: %s", id)
		}
		if spec.Surface != contracts.SurfaceBrowser {
			t.Errorf("%s 的 surface = %s", id, spec.Surface)
		}
		if spec.SourceCommit != contracts.FrozenBaseline().Commit {
			t.Errorf("%s 的来源提交不是冻结基线", id)
		}
		var schema struct {
			Type       string                     `json:"type"`
			Properties map[string]json.RawMessage `json:"properties"`
		}
		if err := json.Unmarshal(spec.InputSchema, &schema); err != nil || schema.Type != "object" {
			t.Errorf("%s 的 inputSchema 非法: %s", id, spec.InputSchema)
		}
	}
	// 冻结 267 项不因浏览器桥发生变化。
	if got := len(contracts.NewRegistry().Catalog()); got != 267 {
		t.Fatalf("冻结目录被修改: %d", got)
	}
}

// TestBrowserOperationsNoWrite 验证 P0 注册表不存在任何写操作。
func TestBrowserOperationsNoWrite(t *testing.T) {
	registry := contracts.NewRegistryWithExtensions()
	browser.RegisterSpecs(registry)
	for _, forbidden := range []string{
		"browser.click", "browser.type", "browser.press", "browser.scroll",
		"browser.navigate", "browser.tabs.open", "browser.tabs.close", "browser.tabs.activate",
		"browser.eval", "browser.cdp", "browser.screenshot",
	} {
		if _, ok := registry.Lookup(forbidden); ok {
			t.Errorf("P0 不应注册写操作: %s", forbidden)
		}
	}
}

// TestBrowserOperationDispatcher 验证未启用桥时所有工具返回 dependency_missing 且不 panic。
func TestBrowserOperationDispatcher(t *testing.T) {
	registry := contracts.NewRegistryWithExtensions()
	browser.RegisterSpecs(registry)
	dispatcher := app.New(registry)
	browser.RegisterBrowserOperations(dispatcher, &browser.Tools{
		Manager: browser.NewManager(nil),
		Policy:  browser.NewPolicy(nil),
	})

	cases := []contracts.Request{
		{Scope: contracts.Scope{Level: contracts.ScopeDevice}, Operation: "browser.status"},
		{Scope: contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 2}, Operation: "browser.tabs.list"},
		{Scope: contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 2}, Operation: "browser.dom.read",
			Params: json.RawMessage(`{"tabId":1,"domain":"example.com"}`)},
	}
	for _, request := range cases {
		result, err := dispatcher.Execute(context.Background(), request)
		if err != nil {
			t.Errorf("%s 不应返回 error: %v", request.Operation, err)
			continue
		}
		if result.Status != contracts.StatusDependencyMissing {
			t.Errorf("%s 状态 = %s，期望 dependency_missing", request.Operation, result.Status)
		}
	}
}

// TestBrowserOperationsScope 验证 site 级操作不接受 device 作用域。
func TestBrowserOperationsScope(t *testing.T) {
	registry := contracts.NewRegistryWithExtensions()
	browser.RegisterSpecs(registry)
	dispatcher := app.New(registry)
	browser.RegisterBrowserOperations(dispatcher, &browser.Tools{Manager: browser.NewManager(nil)})
	_, err := dispatcher.Execute(context.Background(), contracts.Request{
		Scope: contracts.Scope{Level: contracts.ScopeDevice}, Operation: "browser.tabs.list",
	})
	if err == nil || !strings.Contains(err.Error(), "scope") {
		t.Fatalf("错误的作用域应被拒绝，得到 %v", err)
	}
}
