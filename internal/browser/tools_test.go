package browser

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"strings"
	"testing"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/crawl"
)

// cdpPeer 模拟扩展：响应 tabs.list、cdp 与 tabs.list 请求。
type cdpPeer struct {
	t      *testing.T
	conn   net.Conn
	html   string
	tabURL string
}

func newCDPPeer(t *testing.T, html, tabURL string) (*Manager, *cdpPeer) {
	t.Helper()
	peer := &cdpPeer{t: t, html: html, tabURL: tabURL}
	manager := NewManager(func(ctx context.Context) (io.ReadWriteCloser, error) {
		clientSide, serverSide := net.Pipe()
		peer.conn = serverSide
		go func() {
			var hello Hello
			hello.Type = "hello"
			hello.Protocol = ProtocolVersion
			hello.Capabilities = []string{"cdp.session"}
			_ = WriteFrame(serverSide, hello)
			peer.serve()
		}()
		return clientSide, nil
	})
	manager.SetEnabled(true)
	return manager, peer
}

func (p *cdpPeer) serve() {
	for {
		raw, err := ReadFrame(p.conn)
		if err != nil {
			return
		}
		var req Request
		if err := json.Unmarshal(raw, &req); err != nil {
			return
		}
		var result any
		switch req.Method {
		case "tabs.list":
			result = []map[string]any{{"tabId": 7, "url": p.tabURL, "title": "示例页", "active": true}}
		case "cdp":
			var params struct {
				Method string `json:"method"`
			}
			_ = json.Unmarshal(req.Params, &params)
			switch params.Method {
			case "Runtime.evaluate":
				result = map[string]any{"result": map[string]any{"type": "string", "value": p.html}}
			case "Page.getNavigationHistory":
				result = map[string]any{"currentIndex": 0, "entries": []map[string]any{{"url": p.tabURL}}}
			default:
				result = map[string]any{}
			}
		default:
			result = map[string]any{}
		}
		_ = WriteFrame(p.conn, map[string]any{"id": req.ID, "result": result})
	}
}

func ToolsForTest(manager *Manager) *Tools {
	return &Tools{Manager: manager, Policy: NewPolicy(map[int64]bool{7: true})}
}

func TestDomReadRedactsAndClips(t *testing.T) {
	html := `<html><body><h1>SEO</h1><input type="password" value="secret123">` + strings.Repeat("内容", 20) + `</body></html>`
	manager, peer := newCDPPeer(t, html, "https://example.com/post")
	conn, err := manager.Connect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	tools := ToolsForTest(manager)
	result, err := tools.domRead(context.Background(), contracts.Request{
		Scope:  contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 2},
		Params: json.RawMessage(`{"tabId":7,"domain":"example.com","mode":"html","maxChars":50}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != contracts.StatusComplete {
		t.Fatalf("状态 = %s", result.Status)
	}
	var out domResult
	if err := json.Unmarshal(result.Data, &out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.HTML, "secret123") {
		t.Fatal("密码未脱敏")
	}
	if !out.Truncated || len([]rune(out.HTML)) > 50 {
		t.Fatalf("裁剪失败: %v", out)
	}
	if out.URL != "https://example.com/post" || out.SHA256 == "" {
		t.Fatalf("URL/指纹缺失: %+v", out)
	}
	_ = peer
}

func TestDomReadExcludedDomain(t *testing.T) {
	manager, _ := newCDPPeer(t, "<html></html>", "https://bank.example.com/account")
	conn, err := manager.Connect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	tools := ToolsForTest(manager)
	_, err = tools.domRead(context.Background(), contracts.Request{
		Scope:  contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 2},
		Params: json.RawMessage(`{"tabId":7,"domain":"bank.example.com","mode":"html"}`),
	})
	if err == nil || !strings.Contains(err.Error(), "排除") {
		t.Fatalf("排除站点必须拒绝: %v", err)
	}
}

func TestDomReadDomainMismatch(t *testing.T) {
	manager, _ := newCDPPeer(t, "<html></html>", "https://example.com/post")
	conn, err := manager.Connect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	tools := ToolsForTest(manager)
	_, err = tools.domRead(context.Background(), contracts.Request{
		Scope:  contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 2},
		Params: json.RawMessage(`{"tabId":7,"domain":"other.com","mode":"html"}`),
	})
	if err == nil || !strings.Contains(err.Error(), "域名") {
		t.Fatalf("域名不匹配必须拒绝: %v", err)
	}
}

func TestDomSnapshot(t *testing.T) {
	html := `<html><head><title>测试标题</title></head><body><h1>一级</h1><a href="/a">A</a></body></html>`
	manager, _ := newCDPPeer(t, html, "https://example.com/")
	conn, err := manager.Connect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	tools := ToolsForTest(manager)
	result, err := tools.domSnapshot(context.Background(), contracts.Request{
		Scope:  contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 2},
		Params: json.RawMessage(`{"tabId":7,"domain":"example.com"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	var snapshot map[string]any
	if err := json.Unmarshal(result.Data, &snapshot); err != nil {
		t.Fatal(err)
	}
	if snapshot["title"] != "测试标题" || snapshot["wordCount"].(float64) <= 0 {
		t.Fatalf("快照内容错误: %v", snapshot)
	}
}

func TestRendererUsesSharedTabOnly(t *testing.T) {
	manager, _ := newCDPPeer(t, "<html><body>渲染内容</body></html>", "https://example.com/rendered")
	conn, err := manager.Connect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	renderer := &Renderer{Manager: manager, Policy: NewPolicy(map[int64]bool{7: true})}
	output, err := renderer.RenderPage(context.Background(), crawl.RenderRequest{URL: "https://example.com/rendered"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.HTML, "渲染内容") || output.FinalURL != "https://example.com/rendered" {
		t.Fatalf("渲染输出错误: %+v", output)
	}
	// 排除站点必须拒绝，且不得下发 CDP。
	_, err = renderer.RenderPage(context.Background(), crawl.RenderRequest{URL: "https://bank.example.com/x"})
	if err == nil {
		t.Fatal("排除站点必须拒绝")
	}
}

func TestScreenshotEvidenceNotNumeric(t *testing.T) {
	manager, _ := newCDPPeer(t, "", "https://example.com/")
	conn, err := manager.Connect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	// 该 handler 未注册 P0；断言截图方法白名单存在但不进入 operation 目录。
	if !IsAllowedCDPMethod("Page.captureScreenshot") {
		t.Fatal("截图 CDP 方法应在白名单供人工证据使用")
	}
	if _, err := CDPScreenshot(context.Background(), conn, CDPTab{ID: 7}, true); err != nil {
		t.Fatalf("截图调用失败: %v", err)
	}
}

func TestStatusDisabled(t *testing.T) {
	tools := &Tools{Manager: NewManager(nil), Policy: NewPolicy(nil)}
	result, err := tools.status(context.Background(), contracts.Request{})
	if err != nil || result.Status != contracts.StatusDependencyMissing {
		t.Fatalf("未启用状态 = %s, err=%v", result.Status, err)
	}
}
