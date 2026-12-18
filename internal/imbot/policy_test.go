package imbot

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPolicyWhitelistGroupAtAndRateLimit(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Enabled = true
	cfg.AggregateMs = 0
	cfg.GroupRequireAt = true
	cfg.Bindings = []BoundChat{
		{Platform: PlatformTelegram, ChatID: "group-1", ChatType: ChatGroup, ReceiveReports: true},
		{Platform: PlatformTelegram, ChatID: "priv-1", ChatType: ChatPrivate, UserID: "u-1"},
	}

	var mu sync.Mutex
	var sent []OutgoingMessage
	var dispatched []IncomingMessage

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	p := NewPolicyEngine(
		func() Config { return cfg },
		func(_ context.Context, _ Platform, msg OutgoingMessage) error {
			mu.Lock()
			sent = append(sent, msg)
			mu.Unlock()
			return nil
		},
		func(_ context.Context, msg IncomingMessage) {
			mu.Lock()
			dispatched = append(dispatched, msg)
			mu.Unlock()
		},
	)

	// 1. /bind 绕过白名单检查。
	if !p.Handle(ctx, IncomingMessage{Platform: PlatformTelegram, ChatID: "new-user", ChatType: ChatPrivate, Text: "/bind FX-123456"}) {
		t.Fatal("/bind 应被允许进入路由")
	}

	// 2. 未绑定私聊提示绑定；未绑定群聊静默忽略。
	if p.Handle(ctx, IncomingMessage{Platform: PlatformTelegram, ChatID: "stranger", ChatType: ChatPrivate, Text: "你好"}) {
		t.Fatal("未绑定私聊不应进入路由")
	}
	if p.Handle(ctx, IncomingMessage{Platform: PlatformTelegram, ChatID: "stranger-grp", ChatType: ChatGroup, Text: "你好", MentionedBot: true}) {
		t.Fatal("未绑定群聊不应进入路由")
	}
	mu.Lock()
	if len(sent) != 1 || !strings.Contains(sent[0].Text, "/bind") {
		t.Fatalf("未绑定私聊应收到绑定提示，实际 %+v", sent)
	}
	mu.Unlock()

	// 3. 已绑定群聊：未 @ 且非斜杠指令应忽略；斜杠指令与 @ 均可触发。
	if p.Handle(ctx, IncomingMessage{Platform: PlatformTelegram, ChatID: "group-1", ChatType: ChatGroup, Text: "随便聊聊", MentionedBot: false}) {
		t.Fatal("群聊未 @ 机器人应忽略")
	}
	if !p.Handle(ctx, IncomingMessage{Platform: PlatformTelegram, ChatID: "group-1", ChatType: ChatGroup, Text: "/daily", MentionedBot: false}) {
		t.Fatal("群聊斜杠指令应允许直接触发")
	}

	// 4. 滑窗限流（12 条/分钟）。
	for i := 0; i < 12; i++ {
		if !p.Handle(ctx, IncomingMessage{Platform: PlatformTelegram, ChatID: "priv-1", ChatType: ChatPrivate, SenderID: "u-1", Text: "/help"}) {
			t.Fatalf("第 %d 条消息不应被限流", i+1)
		}
	}
	if p.Handle(ctx, IncomingMessage{Platform: PlatformTelegram, ChatID: "priv-1", ChatType: ChatPrivate, SenderID: "u-1", Text: "/help"}) {
		t.Fatal("第 13 条消息应触发限流")
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(dispatched)
		mu.Unlock()
		if n >= 14 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	mu.Lock()
	if len(dispatched) != 14 {
		t.Fatalf("实际分发消息数 = %d，期望 14", len(dispatched))
	}
	mu.Unlock()
}

func TestPolicyMessageAggregationAndSplitText(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Enabled = true
	cfg.AggregateMs = 40
	cfg.Bindings = []BoundChat{{Platform: PlatformQQ, ChatID: "u-qq", ChatType: ChatPrivate, UserID: "u-qq"}}

	got := make(chan IncomingMessage, 4)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	p := NewPolicyEngine(
		func() Config { return cfg },
		nil,
		func(_ context.Context, msg IncomingMessage) { got <- msg },
	)

	p.Handle(ctx, IncomingMessage{Platform: PlatformQQ, ChatID: "u-qq", ChatType: ChatPrivate, SenderID: "u-qq", Text: "帮我看下"})
	p.Handle(ctx, IncomingMessage{Platform: PlatformQQ, ChatID: "u-qq", ChatType: ChatPrivate, SenderID: "u-qq", Text: "example.com"})
	p.Handle(ctx, IncomingMessage{Platform: PlatformQQ, ChatID: "u-qq", ChatType: ChatPrivate, SenderID: "u-qq", Text: "最近流量"})

	select {
	case merged := <-got:
		if merged.Text != "帮我看下\nexample.com\n最近流量" {
			t.Fatalf("聚合结果不符: %q", merged.Text)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("等待聚合消息超时")
	}

	long := strings.Repeat("第一段内容。\n\n", 10)
	chunks := SplitText(long, 35)
	if len(chunks) < 2 {
		t.Fatalf("长文本应切分为多段，实际 %d 段", len(chunks))
	}
}
