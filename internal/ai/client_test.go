package ai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// newTestServer 启动一个按 path 分发的 httptest 服务，并记录请求头。
func newTestServer(t *testing.T, handlers map[string]http.HandlerFunc) (*httptest.Server, *http.Header) {
	t.Helper()
	lastHeader := &http.Header{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*lastHeader = r.Header.Clone()
		handler, ok := handlers[r.URL.Path]
		if !ok {
			http.Error(w, "unexpected path "+r.URL.Path, http.StatusNotFound)
			return
		}
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv, lastHeader
}

func decodeBody(t *testing.T, r *http.Request, out any) {
	t.Helper()
	if err := json.NewDecoder(r.Body).Decode(out); err != nil {
		t.Fatalf("解码请求体失败: %v", err)
	}
}

func TestOpenAIEmbed(t *testing.T) {
	srv, header := newTestServer(t, map[string]http.HandlerFunc{
		"/v1/embeddings": func(w http.ResponseWriter, r *http.Request) {
			var payload struct {
				Model string   `json:"model"`
				Input []string `json:"input"`
			}
			decodeBody(t, r, &payload)
			if payload.Model != "text-embedding-3-small" {
				t.Errorf("模型名 = %q", payload.Model)
			}
			if len(payload.Input) != 2 {
				t.Errorf("输入数量 = %d，期望 2", len(payload.Input))
			}
			// 故意倒序返回，验证按 index 还原顺序。
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"index": 1, "embedding": []float32{0.3, 0.4}},
					{"index": 0, "embedding": []float32{0.1, 0.2}},
				},
			})
		},
	})

	client, err := New(Config{
		Backend:        BackendOpenAI,
		BaseURL:        srv.URL,
		APIKey:         "sk-test",
		EmbeddingModel: "text-embedding-3-small",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	vectors, space, err := client.Embed(context.Background(), []string{"a", "b"})
	if err != nil {
		t.Fatalf("Embed: %v", err)
	}
	if got := header.Get("Authorization"); got != "Bearer sk-test" {
		t.Errorf("Authorization = %q", got)
	}
	if space != "openai:text-embedding-3-small" {
		t.Errorf("space = %q", space)
	}
	if len(vectors) != 2 || vectors[0][0] != 0.1 || vectors[1][0] != 0.3 {
		t.Errorf("vectors = %v", vectors)
	}
}

func TestOpenAIChat(t *testing.T) {
	srv, header := newTestServer(t, map[string]http.HandlerFunc{
		"/v1/chat/completions": func(w http.ResponseWriter, r *http.Request) {
			var payload struct {
				Model    string        `json:"model"`
				Messages []chatMessage `json:"messages"`
			}
			decodeBody(t, r, &payload)
			if payload.Model != "gpt-4o-mini" {
				t.Errorf("模型名 = %q", payload.Model)
			}
			if len(payload.Messages) != 2 || payload.Messages[0].Role != "system" {
				t.Errorf("messages = %+v", payload.Messages)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{
					{"message": map[string]string{"role": "assistant", "content": "答案"}},
				},
			})
		},
	})

	client, err := New(Config{
		Backend:   BackendOpenAI,
		BaseURL:   srv.URL,
		APIKey:    "sk-test",
		ChatModel: "gpt-4o-mini",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	answer, err := client.Chat(context.Background(), "你是助手", "问题")
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if answer != "答案" {
		t.Errorf("answer = %q", answer)
	}
	if got := header.Get("Authorization"); got != "Bearer sk-test" {
		t.Errorf("Authorization = %q", got)
	}
}

func TestOpenAINormalizesV1BaseURL(t *testing.T) {
	srv, _ := newTestServer(t, map[string]http.HandlerFunc{
		"/v1/embeddings": func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"index": 0, "embedding": []float32{1}}},
			})
		},
	})
	client, err := New(Config{
		Backend:        BackendOpenAI,
		BaseURL:        srv.URL + "/v1/",
		APIKey:         "sk-test",
		EmbeddingModel: "m",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, _, err := client.Embed(context.Background(), []string{"a"}); err != nil {
		t.Fatalf("Embed: %v", err)
	}
}

func TestOllamaEmbed(t *testing.T) {
	var prompts []string
	srv, header := newTestServer(t, map[string]http.HandlerFunc{
		"/api/embeddings": func(w http.ResponseWriter, r *http.Request) {
			var payload struct {
				Model  string `json:"model"`
				Prompt string `json:"prompt"`
			}
			decodeBody(t, r, &payload)
			if payload.Model != "nomic-embed-text" {
				t.Errorf("模型名 = %q", payload.Model)
			}
			prompts = append(prompts, payload.Prompt)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"embedding": []float32{float32(len(payload.Prompt))},
			})
		},
	})

	client, err := New(Config{
		Backend:        BackendOllama,
		BaseURL:        srv.URL,
		EmbeddingModel: "nomic-embed-text",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	vectors, space, err := client.Embed(context.Background(), []string{"aa", "bbb"})
	if err != nil {
		t.Fatalf("Embed: %v", err)
	}
	if space != "ollama:nomic-embed-text" {
		t.Errorf("space = %q", space)
	}
	if len(prompts) != 2 || prompts[0] != "aa" || prompts[1] != "bbb" {
		t.Errorf("prompts = %v", prompts)
	}
	if len(vectors) != 2 || vectors[0][0] != 2 || vectors[1][0] != 3 {
		t.Errorf("vectors = %v", vectors)
	}
	if got := header.Get("Authorization"); got != "" {
		t.Errorf("Ollama 不应发送 Authorization，得到 %q", got)
	}
}

func TestOllamaChat(t *testing.T) {
	srv, _ := newTestServer(t, map[string]http.HandlerFunc{
		"/api/chat": func(w http.ResponseWriter, r *http.Request) {
			var payload struct {
				Model    string        `json:"model"`
				Messages []chatMessage `json:"messages"`
				Stream   bool          `json:"stream"`
			}
			decodeBody(t, r, &payload)
			if payload.Model != "qwen2.5:7b" || payload.Stream {
				t.Errorf("payload = %+v", payload)
			}
			if len(payload.Messages) != 1 || payload.Messages[0].Role != "user" {
				t.Errorf("messages = %+v", payload.Messages)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"message": map[string]string{"role": "assistant", "content": "本地答案"},
			})
		},
	})

	client, err := New(Config{
		Backend:   BackendOllama,
		BaseURL:   srv.URL,
		ChatModel: "qwen2.5:7b",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	answer, err := client.Chat(context.Background(), "", "问题")
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if answer != "本地答案" {
		t.Errorf("answer = %q", answer)
	}
}

func TestRerankResultsFormat(t *testing.T) {
	srv, _ := newTestServer(t, map[string]http.HandlerFunc{
		"/rerank": func(w http.ResponseWriter, r *http.Request) {
			var payload struct {
				Model     string   `json:"model"`
				Query     string   `json:"query"`
				Documents []string `json:"documents"`
			}
			decodeBody(t, r, &payload)
			if payload.Query != "q" || len(payload.Documents) != 3 || payload.Model != "rerank-v1" {
				t.Errorf("payload = %+v", payload)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": []map[string]any{
					{"index": 2, "relevance_score": 0.9},
					{"index": 0, "relevance_score": 0.5},
					{"index": 1, "relevance_score": 0.1},
				},
			})
		},
	})

	client, err := New(Config{
		Backend:     BackendOpenAI,
		BaseURL:     srv.URL,
		RerankURL:   srv.URL + "/rerank",
		RerankModel: "rerank-v1",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	order, err := client.Rerank(context.Background(), "q", []string{"a", "b", "c"})
	if err != nil {
		t.Fatalf("Rerank: %v", err)
	}
	if len(order) != 3 || order[0] != 2 || order[1] != 0 || order[2] != 1 {
		t.Errorf("order = %v", order)
	}
}

func TestRerankDataFormatAndMissingIndexes(t *testing.T) {
	srv, _ := newTestServer(t, map[string]http.HandlerFunc{
		"/rerank": func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"index": 1, "score": 0.7},
				},
			})
		},
	})

	client, err := New(Config{Backend: BackendOpenAI, BaseURL: srv.URL, RerankURL: srv.URL + "/rerank"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	order, err := client.Rerank(context.Background(), "q", []string{"a", "b", "c"})
	if err != nil {
		t.Fatalf("Rerank: %v", err)
	}
	// 1 得分最高，其余按原顺序补齐。
	if len(order) != 3 || order[0] != 1 || order[1] != 0 || order[2] != 2 {
		t.Errorf("order = %v", order)
	}
}

func TestRerankNotConfigured(t *testing.T) {
	client, err := New(Config{Backend: BackendOllama})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	order, err := client.Rerank(context.Background(), "q", []string{"a"})
	if !errors.Is(err, ErrNotConfigured) {
		t.Errorf("err = %v，期望 ErrNotConfigured", err)
	}
	if order != nil {
		t.Errorf("order = %v，期望 nil", order)
	}
}

func TestErrorDoesNotLeakAPIKey(t *testing.T) {
	const key = "sk-super-secret"
	srv, _ := newTestServer(t, map[string]http.HandlerFunc{
		"/v1/embeddings": func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "invalid key "+key, http.StatusUnauthorized)
		},
	})

	client, err := New(Config{
		Backend:        BackendOpenAI,
		BaseURL:        srv.URL,
		APIKey:         key,
		EmbeddingModel: "m",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	_, _, err = client.Embed(context.Background(), []string{"a"})
	if err == nil {
		t.Fatal("期望错误")
	}
	if strings.Contains(err.Error(), key) {
		t.Errorf("错误信息泄露 API key: %v", err)
	}
	if !strings.Contains(err.Error(), "HTTP 401") {
		t.Errorf("错误信息缺少状态码: %v", err)
	}
}

func TestEmbedTimeout(t *testing.T) {
	srv, _ := newTestServer(t, map[string]http.HandlerFunc{
		"/v1/embeddings": func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(200 * time.Millisecond)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"index": 0, "embedding": []float32{1}}},
			})
		},
	})
	client, err := New(Config{
		Backend:        BackendOpenAI,
		BaseURL:        srv.URL,
		APIKey:         "sk",
		EmbeddingModel: "m",
		Timeout:        20 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, _, err := client.Embed(context.Background(), []string{"a"}); err == nil {
		t.Fatal("期望超时错误")
	}
}

func TestChatStepToolCall(t *testing.T) {
	calls := 0
	srv, header := newTestServer(t, map[string]http.HandlerFunc{
		"/v1/chat/completions": func(w http.ResponseWriter, r *http.Request) {
			calls++
			var payload struct {
				Messages   []map[string]any `json:"messages"`
				Tools      []map[string]any `json:"tools"`
				ToolChoice string           `json:"tool_choice"`
				Stream     bool             `json:"stream"`
			}
			decodeBody(t, r, &payload)
			if len(payload.Tools) != 1 || payload.ToolChoice != "auto" || payload.Stream {
				t.Errorf("工具请求 = %+v", payload)
			}
			if calls == 1 {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"model": "m",
					"choices": []map[string]any{{"message": map[string]any{
						"content": "",
						"tool_calls": []map[string]any{{"id": "c1", "type": "function",
							"function": map[string]string{"name": "use_skill", "arguments": `{"name":"geo"}`}}},
					}}},
				})
				return
			}
			if len(payload.Messages) != 4 || payload.Messages[2]["role"] != "assistant" || payload.Messages[3]["role"] != "tool" {
				t.Errorf("第二轮消息 = %+v", payload.Messages)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{"message": map[string]string{"role": "assistant", "content": `{"findings":[]}`}}},
				"usage":   map[string]int{"prompt_tokens": 10, "completion_tokens": 2, "total_tokens": 12},
			})
		},
	})
	client, err := New(Config{Backend: BackendOpenAI, BaseURL: srv.URL, APIKey: "sk-tool", ChatModel: "m"})
	if err != nil {
		t.Fatal(err)
	}
	tools := []ChatToolSpec{{Name: "use_skill", Description: "d", Parameters: json.RawMessage(`{"type":"object"}`)}}
	messages := []ChatMessage{{Role: "system", Content: "s"}, {Role: "user", Content: "u"}}
	step, err := client.ChatStep(context.Background(), messages, tools)
	if err != nil || len(step.ToolCalls) != 1 || step.ToolCalls[0].Name != "use_skill" || string(step.ToolCalls[0].Arguments) != `{"name":"geo"}` {
		t.Fatalf("step = %+v, %v", step, err)
	}
	if got := header.Get("Authorization"); got != "Bearer sk-tool" {
		t.Fatalf("Authorization = %q", got)
	}
	messages = append(messages, ChatMessage{Role: "assistant", ToolCalls: step.ToolCalls}, ChatMessage{Role: "tool", ToolCallID: "c1", Content: "说明"})
	step, err = client.ChatStep(context.Background(), messages, tools)
	if err != nil || step.Text != `{"findings":[]}` || step.InputTokens == nil || *step.InputTokens != 10 {
		t.Fatalf("final = %+v, %v", step, err)
	}
}

func TestOllamaChatStepToolCalls(t *testing.T) {
	calls := 0
	srv, _ := newTestServer(t, map[string]http.HandlerFunc{
		"/api/chat": func(w http.ResponseWriter, r *http.Request) {
			calls++
			var payload struct {
				Tools    []map[string]any `json:"tools"`
				Messages []map[string]any `json:"messages"`
			}
			decodeBody(t, r, &payload)
			if len(payload.Tools) != 1 {
				t.Errorf("Ollama tools = %+v", payload.Tools)
			}
			if calls == 1 {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"model": "m",
					"message": map[string]any{
						"content": "",
						"tool_calls": []map[string]any{{"function": map[string]any{
							"name": "use_skill", "arguments": map[string]string{"name": "geo"},
						}}},
					},
				})
				return
			}
			if len(payload.Messages) != 4 || payload.Messages[2]["role"] != "assistant" || payload.Messages[3]["role"] != "tool" {
				t.Errorf("Ollama 第二轮消息 = %+v", payload.Messages)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"message":           map[string]string{"content": `{"findings":[]}`},
				"prompt_eval_count": 8, "eval_count": 2,
			})
		},
	})
	client, err := New(Config{Backend: BackendOllama, BaseURL: srv.URL, ChatModel: "m"})
	if err != nil {
		t.Fatal(err)
	}
	tools := []ChatToolSpec{{Name: "use_skill", Description: "d", Parameters: json.RawMessage(`{"type":"object"}`)}}
	messages := []ChatMessage{{Role: "system", Content: "s"}, {Role: "user", Content: "u"}}
	step, err := client.ChatStep(context.Background(), messages, tools)
	if err != nil || len(step.ToolCalls) != 1 || step.ToolCalls[0].Name != "use_skill" || string(step.ToolCalls[0].Arguments) != `{"name":"geo"}` {
		t.Fatalf("Ollama step = %+v, %v", step, err)
	}
	messages = append(messages, ChatMessage{Role: "assistant", ToolCalls: step.ToolCalls}, ChatMessage{Role: "tool", ToolCallID: "call_1", Content: "说明"})
	step, err = client.ChatStep(context.Background(), messages, tools)
	if err != nil || step.Text != `{"findings":[]}` || step.InputTokens == nil || *step.InputTokens != 8 {
		t.Fatalf("Ollama final = %+v, %v", step, err)
	}
}

func TestChatRequestParams(t *testing.T) {
	srv, _ := newTestServer(t, map[string]http.HandlerFunc{
		"/v1/chat/completions": func(w http.ResponseWriter, r *http.Request) {
			var payload struct {
				ReasoningEffort string `json:"reasoning_effort"`
				MaxTokens       int    `json:"max_tokens"`
			}
			decodeBody(t, r, &payload)
			if payload.ReasoningEffort != "high" || payload.MaxTokens != 2048 {
				t.Errorf("参数 = %+v", payload)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{"message": map[string]string{"role": "assistant", "content": "ok"}}},
			})
		},
	})
	client, err := New(Config{Backend: BackendOpenAI, BaseURL: srv.URL, APIKey: "sk", ChatModel: "m", ReasoningEffort: "high", MaxOutputTokens: 2048})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Chat(context.Background(), "", "问题"); err != nil {
		t.Fatal(err)
	}
}

func TestOllamaChatMaxTokens(t *testing.T) {
	srv, _ := newTestServer(t, map[string]http.HandlerFunc{
		"/api/chat": func(w http.ResponseWriter, r *http.Request) {
			var payload struct {
				Options struct {
					NumPredict int `json:"num_predict"`
				} `json:"options"`
			}
			decodeBody(t, r, &payload)
			if payload.Options.NumPredict != 512 {
				t.Errorf("num_predict = %d", payload.Options.NumPredict)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"message": map[string]string{"content": "ok"}})
		},
	})
	client, err := New(Config{Backend: BackendOllama, BaseURL: srv.URL, ChatModel: "m", MaxOutputTokens: 512})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Chat(context.Background(), "", "问题"); err != nil {
		t.Fatal(err)
	}
}

func TestOpenAIModelsSortedAndAuthenticated(t *testing.T) {
	srv, header := newTestServer(t, map[string]http.HandlerFunc{
		"/v1/models": func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				t.Errorf("方法 = %s，期望 GET", r.Method)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]string{
					{"id": "zeta"}, {"id": "alpha"}, {"id": ""}, {"id": "zeta"},
				},
			})
		},
	})
	client, err := New(Config{Backend: BackendOpenAI, BaseURL: srv.URL + "/v1", APIKey: "sk-list"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	models, err := client.Models(context.Background())
	if err != nil {
		t.Fatalf("Models: %v", err)
	}
	if len(models) != 2 || models[0] != "alpha" || models[1] != "zeta" {
		t.Errorf("models = %v，期望去重排序后的 [alpha zeta]", models)
	}
	if got := header.Get("Authorization"); got != "Bearer sk-list" {
		t.Errorf("Authorization = %q", got)
	}
}

func TestOllamaModels(t *testing.T) {
	srv, header := newTestServer(t, map[string]http.HandlerFunc{
		"/api/tags": func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				t.Errorf("方法 = %s，期望 GET", r.Method)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"models": []map[string]string{{"name": "llama3:8b"}, {"name": "qwen3"}},
			})
		},
	})
	client, err := New(Config{Backend: BackendOllama, BaseURL: srv.URL})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	models, err := client.Models(context.Background())
	if err != nil {
		t.Fatalf("Models: %v", err)
	}
	if len(models) != 2 || models[0] != "llama3:8b" || models[1] != "qwen3" {
		t.Errorf("models = %v", models)
	}
	if got := header.Get("Authorization"); got != "" {
		t.Errorf("Ollama 不应携带 Authorization，实际 %q", got)
	}
}

func TestModelsErrorRedactsKey(t *testing.T) {
	srv, _ := newTestServer(t, map[string]http.HandlerFunc{
		"/v1/models": func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "denied for sk-list-secret", http.StatusUnauthorized)
		},
	})
	client, err := New(Config{Backend: BackendOpenAI, BaseURL: srv.URL, APIKey: "sk-list-secret"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	_, err = client.Models(context.Background())
	if err == nil || strings.Contains(err.Error(), "sk-list-secret") {
		t.Fatalf("错误应存在且不泄露密钥: %v", err)
	}
}

func TestNewDefaultsAndValidation(t *testing.T) {
	client, err := New(Config{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if client.backend != BackendOpenAI || client.cfg.BaseURL != DefaultOpenAIBaseURL {
		t.Errorf("默认配置错误: backend=%q base=%q", client.backend, client.cfg.BaseURL)
	}
	if client.cfg.Timeout != DefaultTimeout {
		t.Errorf("默认超时 = %v", client.cfg.Timeout)
	}

	ollama, err := New(Config{Backend: "Ollama"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if ollama.cfg.BaseURL != DefaultOllamaBaseURL {
		t.Errorf("Ollama 默认基址 = %q", ollama.cfg.BaseURL)
	}

	if _, err := New(Config{Backend: "unknown"}); err == nil {
		t.Error("未知后端应返回错误")
	}
}
