package imbot

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestQQOneBotParsingAndForwardWS(t *testing.T) {
	// 1. 段数组与 CQ 码解析。
	arrEvt := onebotEvent{
		PostType:    "message",
		MessageType: "group",
		MessageID:   json.RawMessage("101"),
		UserID:      json.RawMessage("8888"),
		GroupID:     json.RawMessage("7777"),
		Message:     json.RawMessage(`[{"type":"at","data":{"qq":"99999"}},{"type":"text","data":{"text":" /daily"}}]`),
	}
	msg, ok := ParseOneBotEvent(arrEvt, "99999")
	if !ok || !msg.MentionedBot || msg.ChatType != ChatGroup || msg.ChatID != "7777" || msg.Text != "/daily" {
		t.Fatalf("OneBot 段数组解析不符: ok=%v msg=%+v", ok, msg)
	}

	cqEvt := onebotEvent{
		PostType:    "message",
		MessageType: "group",
		UserID:      json.RawMessage("8888"),
		GroupID:     json.RawMessage("7777"),
		RawMessage:  "[CQ:at,qq=99999] 查排名",
	}
	cqMsg, ok := ParseOneBotEvent(cqEvt, "99999")
	if !ok || !cqMsg.MentionedBot || cqMsg.Text != "查排名" {
		t.Fatalf("CQ 码解析不符: ok=%v msg=%+v", ok, cqMsg)
	}

	// 2. 离线正向 WebSocket 测试：get_login_info + 入站消息 + send_group_msg。
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	sentAck := make(chan string, 1)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer qq-secret" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()

		pushInbound := false
		for {
			var req onebotReq
			if err := conn.ReadJSON(&req); err != nil {
				return
			}
			switch req.Action {
			case "get_login_info":
				_ = conn.WriteJSON(map[string]any{
					"status": "ok", "retcode": 0, "echo": req.Echo,
					"data": map[string]any{"user_id": 99999, "nickname": "FixFirstQQ"},
				})
				if !pushInbound {
					pushInbound = true
					_ = conn.WriteJSON(map[string]any{
						"post_type":    "message",
						"message_type": "group",
						"message_id":   555,
						"user_id":      8888,
						"group_id":     7777,
						"self_id":      99999,
						"raw_message":  "[CQ:at,qq=99999] 今日汇总",
					})
				}
			case "send_group_msg":
				text, _ := req.Params["message"].(string)
				sentAck <- text
				_ = conn.WriteJSON(map[string]any{"status": "ok", "retcode": 0, "echo": req.Echo})
			}
		}
	}))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	ad := NewQQAdapter(QQConfig{
		Enabled: true, Mode: "forward_ws", WSURL: wsURL, AccessToken: "qq-secret",
	})

	name, err := ad.Test(context.Background())
	if err != nil || !strings.Contains(name, "FixFirstQQ") {
		t.Fatalf("QQ Test 失败: name=%q err=%v", name, err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	got := make(chan IncomingMessage, 1)
	go func() {
		_ = ad.Start(ctx, func(m IncomingMessage) { got <- m })
	}()

	select {
	case m := <-got:
		if m.Text != "今日汇总" || !m.MentionedBot {
			t.Fatalf("QQ 入站消息不符: %+v", m)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("等待 QQ 正向 WS 入站消息超时")
	}

	if err := ad.Send(context.Background(), OutgoingMessage{ChatID: "7777", ChatType: ChatGroup, Text: "一切正常"}); err != nil {
		t.Fatalf("QQ Send 失败: %v", err)
	}
	select {
	case s := <-sentAck:
		if s != "一切正常" {
			t.Fatalf("QQ 发送正文不符: %q", s)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("等待 QQ 出站确认超时")
	}
}

func TestQQReverseWS(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()

	ad := NewQQAdapter(QQConfig{
		Enabled: true, Mode: "reverse_ws", ListenAddr: addr, AccessToken: "rev-tok",
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	got := make(chan IncomingMessage, 1)
	go func() {
		_ = ad.Start(ctx, func(m IncomingMessage) { got <- m })
	}()

	// 等待反向 WS 服务器就绪后拨号接入。
	var conn *websocket.Conn
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		c, _, dialErr := websocket.DefaultDialer.Dial("ws://"+addr+"/", http.Header{"Authorization": []string{"Bearer rev-tok"}})
		if dialErr == nil {
			conn = c
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if conn == nil {
		t.Fatal("无法连接到 QQ 反向 WS 监听端口")
	}
	defer conn.Close()

	_ = conn.WriteJSON(map[string]any{
		"post_type": "message", "message_type": "private",
		"user_id": 12345, "raw_message": "/help",
	})
	select {
	case m := <-got:
		if m.ChatID != "12345" || m.Text != "/help" {
			t.Fatalf("反向 WS 入站不符: %+v", m)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("等待反向 WS 消息超时")
	}
}
