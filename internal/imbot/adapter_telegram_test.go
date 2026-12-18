package imbot

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestTelegramAdapterPollAndMarkdownFallback(t *testing.T) {
	var mu sync.Mutex
	var pollCount int
	var sentBodies []map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/getMe"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok": true,
				"result": map[string]any{
					"id": 1001, "is_bot": true, "first_name": "FixFirst", "username": "fixfirst_seo_bot",
				},
			})
		case strings.HasSuffix(r.URL.Path, "/getUpdates"):
			mu.Lock()
			pollCount++
			n := pollCount
			mu.Unlock()
			if n == 1 {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"ok": true,
					"result": []map[string]any{
						{
							"update_id": 50,
							"message": map[string]any{
								"message_id": 11,
								"from":       map[string]any{"id": 2001, "is_bot": false, "first_name": "Sky"},
								"chat":       map[string]any{"id": -10099, "type": "supergroup", "title": "SEO"},
								"date":       time.Now().Unix(),
								"text":       "@fixfirst_seo_bot 今天流量如何",
							},
						},
					},
				})
				return
			}
			<-r.Context().Done()
		case strings.HasSuffix(r.URL.Path, "/sendMessage"):
			var payload map[string]any
			_ = json.NewDecoder(r.Body).Decode(&payload)
			mu.Lock()
			sentBodies = append(sentBodies, payload)
			mu.Unlock()
			if payload["parse_mode"] == "Markdown" {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error_code": 400, "description": "can't parse entities"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": map[string]any{"message_id": 12}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	ad := NewTelegramAdapter(TelegramConfig{
		Enabled:  true,
		BotToken: "secret-tg-token-999",
		APIBase:  srv.URL,
	})

	name, err := ad.Test(context.Background())
	if err != nil || name != "@fixfirst_seo_bot" {
		t.Fatalf("Test 失败: name=%q err=%v", name, err)
	}

	// 错误信息绝不可泄露 BotToken。
	badAd := NewTelegramAdapter(TelegramConfig{Enabled: true, BotToken: "secret-tg-token-999", APIBase: "http://127.0.0.1:1"})
	_, badErr := badAd.Test(context.Background())
	if badErr == nil || strings.Contains(badErr.Error(), "secret-tg-token-999") {
		t.Fatalf("错误不得包含 token: %v", badErr)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	got := make(chan IncomingMessage, 2)
	go func() {
		_ = ad.Start(ctx, func(msg IncomingMessage) { got <- msg })
	}()

	select {
	case msg := <-got:
		if !msg.MentionedBot || msg.ChatType != ChatGroup || msg.Text != "今天流量如何" || msg.ChatID != "-10099" {
			t.Fatalf("解析消息不符: %+v", msg)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("等待 Telegram 轮询消息超时")
	}
	cancel()

	if err := ad.Send(context.Background(), OutgoingMessage{
		ChatID: "-10099", ChatType: ChatGroup, ReplyToID: "11", Title: "日报", Markdown: "*broken_md",
	}); err != nil {
		t.Fatalf("Send 降级纯文本应成功: %v", err)
	}
	mu.Lock()
	if len(sentBodies) != 2 || sentBodies[0]["parse_mode"] != "Markdown" || sentBodies[1]["parse_mode"] != nil {
		t.Fatalf("应先尝试 Markdown 再降级纯文本，实际 %+v", sentBodies)
	}
	mu.Unlock()
}
