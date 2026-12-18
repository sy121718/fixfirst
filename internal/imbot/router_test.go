package imbot

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"mygo-seo/internal/ai"
	"mygo-seo/internal/airuntime"
	"mygo-seo/internal/automation"
	"mygo-seo/internal/contracts"
	"mygo-seo/internal/mcp"
)

type fakeMCPDispatcher struct {
	mu    sync.Mutex
	calls []contracts.Request
}

func (f *fakeMCPDispatcher) RunReport(ctx context.Context, req contracts.Request) (contracts.Result, error) {
	return f.Execute(ctx, req)
}

func (f *fakeMCPDispatcher) Execute(_ context.Context, req contracts.Request) (contracts.Result, error) {
	f.mu.Lock()
	f.calls = append(f.calls, req)
	f.mu.Unlock()
	switch req.Operation {
	case "mcp.seo_sites":
		return contracts.Result{Status: contracts.StatusComplete, Data: json.RawMessage(`{"sites":[{"siteUrl":"sc-domain:example.com"}]}`)}, nil
	case "mcp.seo_portfolio_summary":
		return contracts.Result{Status: contracts.StatusComplete, Data: json.RawMessage(`{"portfolio":{"clicks":320,"impressions":9800,"sites":1},"sites":[{"site":"sc-domain:example.com","clicks":320,"impressions":9800,"status":"complete"}]}`)}, nil
	case "mcp.seo_portfolio_decay_overview":
		return contracts.Result{Status: contracts.StatusComplete, Data: json.RawMessage(`{"items":[{"page":"/blog/a","delta":-42}]}`)}, nil
	case "mcp.seo_report", "report.quick-wins":
		return contracts.Result{Status: contracts.StatusComplete, Data: json.RawMessage(`{"summary":"发现 3 个高潜力关键词"}`)}, nil
	case "mcp.seo_submit":
		return contracts.Result{Status: contracts.StatusComplete, Data: json.RawMessage(`{"submitted":true}`)}, nil
	default:
		return contracts.Result{Status: contracts.StatusComplete, Data: json.RawMessage(`{"ok":true}`)}, nil
	}
}

type scriptAIClient struct {
	mu    sync.Mutex
	steps []ai.ChatStep
}

func (s *scriptAIClient) SupportsTools() bool { return true }
func (s *scriptAIClient) ChatDetailed(context.Context, string, string) (ai.ChatResult, error) {
	return ai.ChatResult{Text: "简报总结：点击 320，注意 /blog/a 下滑。"}, nil
}
func (s *scriptAIClient) ChatStep(context.Context, []ai.ChatMessage, []ai.ChatToolSpec) (ai.ChatStep, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.steps) == 0 {
		return ai.ChatStep{Text: "已完成"}, nil
	}
	step := s.steps[0]
	s.steps = s.steps[1:]
	return step, nil
}

func TestRouterCommandsAIToolsAndConfirmGate(t *testing.T) {
	now := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	pair, err := GeneratePairingCode(now)
	if err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig()
	cfg.Enabled = true
	cfg.AIDigest = false
	cfg.AllowWriteConfirm = true
	cfg.PendingBind = &pair

	disp := &fakeMCPDispatcher{}
	mcpSrv := mcp.New(contracts.NewRegistryWithExtensions(), disp)
	autoStore, err := automation.OpenStore(t.TempDir() + "/tasks.json")
	if err != nil {
		t.Fatal(err)
	}
	autoSvc := automation.NewService(autoStore, disp)
	hist, err := OpenHistoryStore(nil)
	if err != nil {
		t.Fatal(err)
	}

	aiCli := &scriptAIClient{
		steps: []ai.ChatStep{
			{ToolCalls: []ai.ChatToolCall{{ID: "c1", Name: "seo_report", Arguments: json.RawMessage(`{"section":"quick-wins"}`)}}},
			{Text: "已查到 3 个高潜力关键词。"},
			// 第二轮：模型请求写工具 seo_submit -> 应生成确认码而不是直接执行。
			{ToolCalls: []ai.ChatToolCall{{ID: "c2", Name: "seo_submit", Arguments: json.RawMessage(`{"action":"indexnow","url":"https://example.com/a"}`)}}},
			{Text: "请确认提交动作。"},
		},
	}

	var sent []OutgoingMessage
	router := NewRouter(RouterDeps{
		MCP:        mcpSrv,
		Automation: autoSvc,
		AIClient:   func(string) (airuntime.Client, error) { return aiCli, nil },
		History:    hist,
		Config:     func() Config { return cfg },
		OnBind: func(code string, chat BoundChat) (bool, error) {
			if !cfg.ConsumePairingCode(code, now) {
				return false, nil
			}
			cfg.UpsertBinding(chat)
			return true, nil
		},
		OnUnbind: func(p Platform, cid string) error {
			cfg.RemoveBinding(p, cid)
			return nil
		},
		Send: func(_ context.Context, _ Platform, out OutgoingMessage) error {
			sent = append(sent, out)
			return nil
		},
		Now: func() time.Time { return now },
	})

	send := func(sender, text string) OutgoingMessage {
		sent = nil
		router.HandleMessage(context.Background(), IncomingMessage{
			Platform: PlatformFeishu, ChatID: "oc_1", ChatType: ChatGroup,
			SenderID: sender, SenderName: "Sky", Text: text, MentionedBot: true,
		})
		if len(sent) == 0 {
			t.Fatalf("指令 %q 未产生回复", text)
		}
		return sent[len(sent)-1]
	}

	if out := send("u1", "/bind "+pair.Code); !strings.Contains(out.Markdown, "成功绑定") || len(cfg.Bindings) != 1 {
		t.Fatalf("/bind 失败: %+v", out)
	}
	if out := send("u1", "/sites"); !strings.Contains(out.Markdown, "sc-domain:example.com") {
		t.Fatalf("/sites 失败: %+v", out)
	}
	if out := send("u1", "/daily"); !strings.Contains(out.Markdown, "320") {
		t.Fatalf("全盘 /daily 应包含汇总点击: %+v", out)
	}
	if out := send("u1", "/site example.com"); !strings.Contains(out.Text, "sc-domain:example.com") {
		t.Fatalf("/site 失败: %+v", out)
	}
	if out := send("u1", "/daily"); !strings.Contains(out.Markdown, "高潜力") {
		t.Fatalf("单站 /daily 应包含站点主报告摘要: %+v", out)
	}
	if out := send("u1", "/report quick-wins"); !strings.Contains(out.Markdown, "高潜力") {
		t.Fatalf("/report 失败: %+v", out)
	}
	if out := send("u1", "/run daily-opportunities"); !strings.Contains(out.Markdown, "已触发") {
		t.Fatalf("/run 失败: %+v", out)
	}
	if out := send("u1", "/tasks"); !strings.Contains(out.Markdown, "每日搜索机会检查") {
		t.Fatalf("/tasks 失败: %+v", out)
	}

	// 自然语言只读工具。
	if out := send("u1", "查一下机会词"); !strings.Contains(out.Markdown, "3 个高潜力关键词") {
		t.Fatalf("AI 只读问答失败: %+v", out)
	}

	// 自然语言写工具必须被拦截并要求 /confirm。
	_ = send("u1", "帮我提交 IndexNow")
	disp.mu.Lock()
	for _, c := range disp.calls {
		if c.Operation == "mcp.seo_submit" {
			disp.mu.Unlock()
			t.Fatalf("未确认前绝不允许执行写工具 seo_submit: %+v", c)
		}
	}
	disp.mu.Unlock()

	// 提取待确认码并验证：其他用户不能确认，本人 /confirm 后才会真正执行。
	router.pendingMu.Lock()
	var code string
	for k := range router.pending {
		code = k
	}
	router.pendingMu.Unlock()
	if code == "" {
		t.Fatal("应登记待确认码")
	}
	if out := send("u2", "/confirm "+code); !strings.Contains(out.Text, "无权确认") {
		t.Fatalf("他人不应能确认: %+v", out)
	}
	if out := send("u1", "/confirm "+code); !strings.Contains(out.Markdown, "已批准并执行") {
		t.Fatalf("本人确认应执行成功: %+v", out)
	}
	disp.mu.Lock()
	last := disp.calls[len(disp.calls)-1]
	disp.mu.Unlock()
	if last.Operation != "mcp.seo_submit" || !strings.Contains(string(last.Params), `"confirm":true`) {
		t.Fatalf("确认后应携带 confirm:true 执行 seo_submit，实际 %+v", last)
	}

	if out := send("u1", "/clear"); !strings.Contains(out.Text, "清空") {
		t.Fatalf("/clear 失败: %+v", out)
	}
	if out := send("u1", "/unbind"); !strings.Contains(out.Text, "解除") || len(cfg.Bindings) != 0 {
		t.Fatalf("/unbind 失败: %+v", out)
	}
}
