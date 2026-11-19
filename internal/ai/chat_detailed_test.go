package ai

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestChatDetailedReportsProviderFacts(t *testing.T) {
	for _, tc := range []struct {
		name    string
		backend Backend
		body    string
		model   string
		counts  [3]int // 负数表示服务未提供该项。
	}{
		{"openai", BackendOpenAI, `{"model":"served","choices":[{"message":{"content":"正文"}}],"usage":{"prompt_tokens":4,"completion_tokens":0,"total_tokens":4}}`, "served", [3]int{4, 0, 4}},
		{"ollama", BackendOllama, `{"model":"local:actual","message":{"content":"正文"},"prompt_eval_count":0,"eval_count":9}`, "local:actual", [3]int{0, 9, -1}},
		{"missing", BackendOpenAI, `{"choices":[{"message":{"content":"正文"}}]}`, "", [3]int{-1, -1, -1}},
		{"partial", BackendOllama, `{"message":{"content":"正文"},"prompt_eval_count":7}`, "", [3]int{7, -1, -1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			client, err := New(Config{Backend: tc.backend, BaseURL: srv.URL, APIKey: "sample-key", ChatModel: "requested"})
			if err != nil {
				t.Fatal("无法构造测试客户端")
			}
			got, err := client.ChatDetailed(context.Background(), "规则", "问题")
			if err != nil || got.Text != "正文" || got.Model != tc.model {
				t.Fatal("应原样保留正文和服务报告的模型，不使用请求模型补缺")
			}
			for i, v := range []*int{got.InputTokens, got.OutputTokens, got.TotalTokens} {
				if (v == nil) != (tc.counts[i] < 0) || v != nil && *v != tc.counts[i] {
					t.Fatalf("第 %d 项 token 未区分缺报与零", i)
				}
			}
		})
	}
}

func TestChatDetailedDoesNotForwardOrReturnSecrets(t *testing.T) {
	const key = "sample-credential"
	var followed atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { followed.Store(true) }))
	defer other.Close()
	for _, mode := range []string{"redirect", "reject", "echo", "empty"} {
		t.Run(mode, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch mode {
				case "redirect":
					http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
				case "reject":
					http.Error(w, key+" 私密原文", http.StatusUnauthorized)
				case "echo":
					_, _ = io.WriteString(w, `{"model":"`+key+`","choices":[{"message":{"content":"`+key+`"}}]}`)
				case "empty":
					_, _ = io.WriteString(w, `{"model":"filtered","choices":[{"message":{"content":" "}}],"usage":{"prompt_tokens":3}}`)
				}
			}))
			defer srv.Close()
			client, err := New(Config{BaseURL: srv.URL, APIKey: key, ChatModel: "requested"})
			if err != nil {
				t.Fatal("无法构造测试客户端")
			}
			got, err := client.ChatDetailed(context.Background(), "", "私密原文")
			if followed.Load() || strings.Contains(got.Text+got.Model, key) || err != nil && strings.Contains(err.Error(), key) {
				t.Fatal("未能隔离目标地址或屏蔽凭据")
			}
			if mode == "empty" && (got.Model != "filtered" || got.InputTokens == nil || *got.InputTokens != 3 || got.OutputTokens != nil) {
				t.Fatal("输出不可用时仍须保留服务明确报告的消耗")
			}
			if mode == "echo" && got.Model != "" {
				t.Fatal("凭据回显不能被记录成实际模型名称")
			}
			if mode != "echo" && err == nil {
				t.Fatal("失败或无文本的响应不能用于分析")
			}
			if err != nil && (strings.Contains(err.Error(), "私密原文") || strings.Contains(err.Error(), srv.URL)) {
				t.Fatal("错误信息包含端点或服务回显的请求内容")
			}
		})
	}
}
