package airuntime

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"mygo-seo/internal/ai"
)

type fakeClient struct {
	step func(context.Context, []ai.ChatMessage, []ai.ChatToolSpec) (ai.ChatStep, error)
}

func (f fakeClient) SupportsTools() bool { return true }

func (f fakeClient) ChatDetailed(context.Context, string, string) (ai.ChatResult, error) {
	return ai.ChatResult{}, errors.New("不应走普通聊天请求")
}

func (f fakeClient) ChatStep(ctx context.Context, messages []ai.ChatMessage, specs []ai.ChatToolSpec) (ai.ChatStep, error) {
	return f.step(ctx, messages, specs)
}

func TestQuotaKeepsToolFreeFinalRequest(t *testing.T) {
	requests, executions := 0, 0
	client := fakeClient{step: func(ctx context.Context, messages []ai.ChatMessage, specs []ai.ChatToolSpec) (ai.ChatStep, error) {
		requests++
		d, ok := ctx.Deadline()
		if !ok || time.Until(d) <= 0 {
			t.Fatal("请求缺少有效截止时间")
		}
		if requests == 1 {
			if len(specs) != 1 || time.Until(d) > time.Second {
				t.Fatal("首轮工具或请求超时配置不正确")
			}
			return ai.ChatStep{ToolCalls: []ai.ChatToolCall{{ID: "1", Name: "read"}, {ID: "2", Name: "read"}}}, nil
		}
		if len(specs) != 0 || len(messages) != 5 || messages[3].Content != "规则" || !strings.Contains(messages[4].Content, "配额") || time.Until(d) > 2*time.Second {
			t.Fatal("收尾请求未正确保留结果、回应超额调用或限制截止时间")
		}
		return ai.ChatStep{Text: "完成"}, nil
	}}
	tools := []Tool{{Name: "read", Protected: true, Run: func(context.Context, json.RawMessage) (string, error) { executions++; return "规则", nil }}}
	result, logs, err := Run(t.Context(), client, "系统", "用户", tools, Budget{TaskTimeout: 3 * time.Second, RequestTimeout: time.Second, FinalTimeout: 2 * time.Second, ToolCalls: 1})
	if err != nil || result.Text != "完成" || requests != 2 || executions != 1 || len(logs) != 1 {
		t.Fatalf("收尾=%q 请求=%d 执行=%d 日志=%d 错误=%v", result.Text, requests, executions, len(logs), err)
	}
}

func TestProtectedOverflowStopsBeforeNextRequest(t *testing.T) {
	calls := 0
	client := fakeClient{step: func(context.Context, []ai.ChatMessage, []ai.ChatToolSpec) (ai.ChatStep, error) {
		calls++
		return ai.ChatStep{ToolCalls: []ai.ChatToolCall{{ID: "1", Name: "rules"}}}, nil
	}}
	tools := []Tool{{Name: "rules", Protected: true, Run: func(context.Context, json.RawMessage) (string, error) {
		return strings.Repeat("必读规则", 100), nil
	}}}
	_, _, err := Run(t.Context(), client, "系统", "用户", tools, Budget{ContextTokens: 120, ToolCalls: 2})
	if !errors.Is(err, ErrContextBudget) || calls != 1 {
		t.Fatalf("超预算错误=%v 请求数=%d", err, calls)
	}
}
