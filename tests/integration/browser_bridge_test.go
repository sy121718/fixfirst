package integration_test

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"testing"
	"time"

	"mygo-seo/internal/app"
	"mygo-seo/internal/browser"
	"mygo-seo/internal/contracts"
)

// TestBrowserBridgeEndToEnd 模拟扩展 + host 帧通道 + Go 客户端 + Dispatcher 的完整只读链路。
func TestBrowserBridgeEndToEnd(t *testing.T) {
	registry := contracts.NewRegistryWithExtensions()
	browser.RegisterSpecs(registry)
	dispatcher := app.New(registry)

	manager := browser.NewManager(func(ctx context.Context) (io.ReadWriteCloser, error) {
		clientSide, serverSide := net.Pipe()
		go func() {
			var hello browser.Hello
			hello.Type = "hello"
			hello.Protocol = browser.ProtocolVersion
			hello.Capabilities = []string{"cdp.session"}
			hello.Browser = "Chrome"
			_ = browser.WriteFrame(serverSide, hello)
			for {
				raw, err := browser.ReadFrame(serverSide)
				if err != nil {
					return
				}
				var req browser.Request
				if err := json.Unmarshal(raw, &req); err != nil {
					return
				}
				var result any
				switch req.Method {
				case "tabs.list":
					result = []map[string]any{{"tabId": 9, "url": "https://example.com/article", "title": "文章"}}
				case "cdp":
					result = map[string]any{"result": map[string]any{
						"type": "string", "value": "<html><head><title>文章</title></head><body><h1>正文</h1></body></html>",
					}}
				default:
					result = map[string]any{}
				}
				_ = browser.WriteFrame(serverSide, map[string]any{"id": req.ID, "result": result})
			}
		}()
		return clientSide, nil
	})
	manager.SetEnabled(true)
	tools := &browser.Tools{
		Manager: manager,
		Policy:  browser.NewPolicy(map[int64]bool{9: true}),
	}
	browser.RegisterBrowserOperations(dispatcher, tools)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := manager.Connect(ctx)
	if err != nil {
		t.Fatalf("连接扩展失败: %v", err)
	}
	defer conn.Close()

	result, err := dispatcher.Execute(ctx, contracts.Request{
		Scope:     contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 2},
		Operation: "browser.dom.read",
		Params:    json.RawMessage(`{"tabId":9,"domain":"example.com","mode":"html","maxChars":1024}`),
	})
	if err != nil {
		t.Fatalf("执行 dom.read 失败: %v", err)
	}
	if result.Status != contracts.StatusComplete {
		t.Fatalf("状态 = %s", result.Status)
	}
	var data struct {
		HTML   string `json:"html"`
		SHA256 string `json:"sha256"`
	}
	if err := json.Unmarshal(result.Data, &data); err != nil {
		t.Fatal(err)
	}
	if data.HTML == "" || data.SHA256 == "" {
		t.Fatalf("DOM 内容或指纹缺失: %+v", data)
	}
}
