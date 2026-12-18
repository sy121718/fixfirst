package ai

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAnthropicChatStepToolsVisionAndModels(t *testing.T) {
	var gotPath, gotAPIKey, gotVersion string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAPIKey = r.Header.Get("x-api-key")
		gotVersion = r.Header.Get("anthropic-version")
		if r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/v1/models") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]string{{"id": "deepseek-flash"}, {"id": "deepseek-v4-pro"}},
			})
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model": "deepseek-v4-pro",
			"content": []map[string]any{
				{"type": "text", "text": "已识别图片并准备调用工具"},
				{"type": "tool_use", "id": "toolu_1", "name": "browser_status", "input": map[string]any{}},
			},
			"usage": map[string]int{"input_tokens": 12, "output_tokens": 8},
		})
	}))
	defer srv.Close()

	client, err := New(Config{
		Backend:   BackendAnthropic,
		BaseURL:   srv.URL + "/anthropic",
		APIKey:    "sk-ant-test",
		ChatModel: "deepseek-v4-pro",
	})
	if err != nil {
		t.Fatal(err)
	}

	models, err := client.Models(t.Context())
	if err != nil || len(models) != 2 || models[0] != "deepseek-flash" {
		t.Fatalf("Models=%v err=%v", models, err)
	}
	if gotPath != "/anthropic/v1/models" || gotAPIKey != "sk-ant-test" || gotVersion != anthropicAPIVersion {
		t.Fatalf("path=%s key=%s ver=%s", gotPath, gotAPIKey, gotVersion)
	}

	step, err := client.ChatStep(t.Context(), []ChatMessage{
		{Role: "system", Content: "系统规则"},
		{Role: "user", Content: "看图", Images: []ChatImage{{MIMEType: "image/png", Base64Data: "AAAA"}}},
	}, []ChatToolSpec{{Name: "browser_status", Description: "status", Parameters: json.RawMessage(`{"type":"object"}`)}})
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/anthropic/v1/messages" || step.Text != "已识别图片并准备调用工具" || len(step.ToolCalls) != 1 || step.ToolCalls[0].Name != "browser_status" {
		t.Fatalf("step=%+v path=%s", step, gotPath)
	}
	if step.TotalTokens == nil || *step.TotalTokens != 20 {
		t.Fatalf("usage=%v", step.TotalTokens)
	}
}
