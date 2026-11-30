package browser

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakePeer 模拟扩展侧：发 hello、按请求回响应、推送事件。
type fakePeer struct {
	t       *testing.T
	conn    net.Conn
	mu      sync.Mutex
	methods []string
}

func newFakePeer(t *testing.T) (*Connection, *fakePeer) {
	t.Helper()
	clientSide, serverSide := net.Pipe()
	conn := NewConnection(clientSide)
	peer := &fakePeer{t: t, conn: serverSide}
	return conn, peer
}

// start 异步发送 hello 并建立响应循环；net.Pipe 写入会阻塞直到对端读取。
func (p *fakePeer) start() {
	go func() {
		var hello Hello
		hello.Type = "hello"
		hello.Protocol = ProtocolVersion
		hello.Capabilities = []string{"cdp.session", "tabs.list"}
		hello.Browser = "Chrome"
		hello.Engine = "Chromium 138"
		hello.Version = "0.1.0"
		if err := WriteFrame(p.conn, hello); err != nil {
			return
		}
		p.serve()
	}()
}

func (p *fakePeer) serve() {
	for {
		raw, err := ReadFrame(p.conn)
		if err != nil {
			return
		}
		var req Request
		if err := json.Unmarshal(raw, &req); err != nil {
			return
		}
		p.mu.Lock()
		p.methods = append(p.methods, req.Method)
		p.mu.Unlock()
		switch req.Method {
		case "slow":
			time.Sleep(500 * time.Millisecond)
			_ = WriteFrame(p.conn, map[string]any{"id": req.ID, "result": map[string]any{"ok": true}})
		case "error":
			_ = WriteFrame(p.conn, map[string]any{"id": req.ID, "error": "boom"})
		default:
			_ = WriteFrame(p.conn, map[string]any{"id": req.ID, "result": map[string]any{"ok": true, "method": req.Method}})
		}
	}
}

func (p *fakePeer) pushEvent(event string, fields map[string]any) {
	msg := map[string]any{"type": "event", "event": event}
	for k, v := range fields {
		msg[k] = v
	}
	_ = WriteFrame(p.conn, msg)
}

func (p *fakePeer) close() { p.conn.Close() }

func connectPeer(t *testing.T) (*Connection, *fakePeer) {
	t.Helper()
	conn, peer := newFakePeer(t)
	peer.start()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := conn.Connect(ctx); err != nil {
		t.Fatalf("连接握手失败: %v", err)
	}
	t.Cleanup(func() { conn.Close(); peer.close() })
	return conn, peer
}

func TestRequestCorrelation(t *testing.T) {
	conn, _ := connectPeer(t)
	var a, b struct {
		OK     bool   `json:"ok"`
		Method string `json:"method"`
	}
	// 并发请求交错发送，响应按不同顺序返回也要正确关联。
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		if err := conn.Request(context.Background(), "first", nil, &a); err != nil {
			t.Error(err)
		}
	}()
	time.Sleep(20 * time.Millisecond)
	go func() {
		defer wg.Done()
		if err := conn.Request(context.Background(), "second", nil, &b); err != nil {
			t.Error(err)
		}
	}()
	wg.Wait()
	if !a.OK || a.Method != "first" || !b.OK || b.Method != "second" {
		t.Fatalf("请求关联失败: a=%+v b=%+v", a, b)
	}
}

func TestRequestTimeout(t *testing.T) {
	conn, _ := connectPeer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	start := time.Now()
	err := conn.Request(ctx, "slow", nil, nil)
	if !strings.Contains(err.Error(), "deadline") {
		t.Fatalf("超时错误不符: %v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("未完成 30 秒上限内的快速超时")
	}
}

func TestRequestErrorResponse(t *testing.T) {
	conn, _ := connectPeer(t)
	err := conn.Request(context.Background(), "error", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("错误响应未透传: %v", err)
	}
}

func TestEventDelivery(t *testing.T) {
	conn, peer := connectPeer(t)
	peer.pushEvent("unshared", map[string]any{"tabId": 42})
	select {
	case event := <-conn.Events():
		if event.Name != "unshared" || event.TabID != 42 {
			t.Fatalf("事件内容不符: %+v", event)
		}
	case <-time.After(time.Second):
		t.Fatal("事件未送达")
	}
}

func TestReconnectAfterDisconnect(t *testing.T) {
	first, peer := connectPeer(t)
	peer.close()
	select {
	case <-first.Done():
	case <-time.After(time.Second):
		t.Fatal("断连未触发 Done")
	}
	if err := first.Request(context.Background(), "ping", nil, nil); err != ErrConnectionClosed {
		t.Fatalf("断连后请求应失败，得到 %v", err)
	}
	// 建立新连接，验证 Manager 能替换并恢复可用。
	second, peer2 := connectPeer(t)
	manager := NewManager(nil)
	manager.SetEnabled(true)
	manager.Attach(first)
	manager.Attach(second)
	conn, err := manager.Current()
	if err != nil || conn != second {
		t.Fatalf("重连后当前连接不符: %v", err)
	}
	_ = peer2
}

func TestManagerDisabledWithoutConnection(t *testing.T) {
	manager := NewManager(nil)
	if _, err := manager.Current(); err != ErrBrowserUnavailable {
		t.Fatalf("未启用应返回 ErrBrowserUnavailable，得到 %v", err)
	}
	connected, _, _ := manager.Status()
	if connected {
		t.Fatal("未启用时不应报告已连接")
	}
}

func TestManagerConnectWithDialer(t *testing.T) {
	manager := NewManager(func(ctx context.Context) (io.ReadWriteCloser, error) {
		clientSide, serverSide := net.Pipe()
		peer := &fakePeer{t: t, conn: serverSide}
		peer.start()
		return clientSide, nil
	})
	manager.SetEnabled(true)
	conn, err := manager.Connect(context.Background())
	if err != nil {
		t.Fatalf("通过 dialer 连接失败: %v", err)
	}
	var out struct {
		OK bool `json:"ok"`
	}
	if err := conn.Request(context.Background(), "ping", nil, &out); err != nil || !out.OK {
		t.Fatalf("连接后请求失败: %v %+v", err, out)
	}
}
