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

// TestMCPStdioProtocol 验证真正的 stdio JSON-RPC initialize/tools.list/tools.call。
func TestMCPStdioProtocol(t *testing.T) {
	reportsService := reports.NewService(reports.DataDeps{
		GSC: func(context.Context, contracts.Scope, reports.GSCQuery) (reports.GSCData, error) {
			return reports.GSCData{
				Status: contracts.StatusComplete,
				Rows: []reports.GSCRow{{
					Query: "example", Page: "https://example.com/a",
					Clicks: 2, Impressions: 1000, CTR: 0.002, Position: 5,
					HasClicks: true, HasImpr: true, HasCTR: true, HasPosition: true,
				}},
			}, nil
		},
	})
	registry := contracts.NewRegistry()
	dispatcher := app.New(registry, nil)
	mcp.RegisterReportHandlers(dispatcher, reportsService)
	server := mcp.New(registry, dispatcher)

	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"seo_report","arguments":{"workspaceId":1,"siteId":2,"site":"example.com","section":"quick-wins"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"seo_report","arguments":{"site":"example.com"}}}`,
	}, "\n") + "\n"
	var output bytes.Buffer
	if err := mcp.Serve(context.Background(), strings.NewReader(input), &output, server); err != nil {
		t.Fatalf("MCP Serve 失败: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	if len(lines) != 4 {
		t.Fatalf("响应数 = %d，期望 4: %s", len(lines), output.String())
	}
	var initResponse struct {
		Result struct {
			ServerInfo struct {
				Name string `json:"name"`
			} `json:"serverInfo"`
			Capabilities map[string]any `json:"capabilities"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(lines[0]), &initResponse); err != nil {
		t.Fatalf("initialize 响应非法: %v", err)
	}
	if initResponse.Result.ServerInfo.Name != "mygo-seo" || initResponse.Result.Capabilities["tools"] == nil {
		t.Fatalf("initialize 结果不符: %+v", initResponse.Result)
	}

	var listResponse struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(lines[1]), &listResponse); err != nil {
		t.Fatalf("tools/list 响应非法: %v", err)
	}
	if len(listResponse.Result.Tools) != 15 {
		t.Fatalf("tools/list = %d，期望 15", len(listResponse.Result.Tools))
	}

	var callResponse struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			IsError bool `json:"isError"`
		} `json:"result"`
		Error *struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(lines[2]), &callResponse); err != nil {
		t.Fatalf("tools/call 响应非法: %v", err)
	}
	if callResponse.Error != nil || len(callResponse.Result.Content) == 0 || callResponse.Result.Content[0].Text == "" {
		t.Fatalf("seo_report 调用未返回内容: %s", lines[2])
	}

	var missingScope struct {
		Error *struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(lines[3]), &missingScope); err != nil {
		t.Fatalf("缺作用域响应非法: %v", err)
	}
	if missingScope.Error == nil || missingScope.Error.Code != -32602 {
		t.Fatalf("缺作用域应返回 -32602: %s", lines[3])
	}
}
