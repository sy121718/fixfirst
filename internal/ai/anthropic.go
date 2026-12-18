package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
)

const anthropicAPIVersion = "2023-06-01"

func (c *Client) anthropicURL(path string) string {
	base := strings.TrimRight(c.cfg.BaseURL, "/")
	if strings.HasSuffix(base, "/v1") && strings.HasPrefix(path, "/v1/") {
		return base + strings.TrimPrefix(path, "/v1")
	}
	return base + path
}

func (c *Client) doAnthropicJSON(ctx context.Context, method, url string, reqBody, out any) error {
	var body io.Reader
	if reqBody != nil {
		raw, err := json.Marshal(reqBody)
		if err != nil {
			return fmt.Errorf("ai: 编码 Anthropic 请求失败: %w", err)
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return fmt.Errorf("ai: 构造 Anthropic 请求失败: %w", err)
	}
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("anthropic-version", anthropicAPIVersion)
	if c.cfg.APIKey != "" {
		req.Header.Set("x-api-key", c.cfg.APIKey)
		req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("ai: Anthropic 请求失败: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return fmt.Errorf("ai: 读取 Anthropic 响应失败: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet := string(data)
		if len(snippet) > maxErrorBodyBytes {
			snippet = snippet[:maxErrorBodyBytes]
		}
		if c.cfg.APIKey != "" {
			snippet = strings.ReplaceAll(snippet, c.cfg.APIKey, "[REDACTED]")
		}
		return fmt.Errorf("ai: Anthropic 返回 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(snippet))
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("ai: 解析 Anthropic 响应失败: %w", err)
		}
	}
	return nil
}

func (c *Client) chatAnthropic(ctx context.Context, system, user string) (ChatResult, error) {
	step, err := c.chatStepAnthropic(ctx, []ChatMessage{
		{Role: "system", Content: system},
		{Role: "user", Content: user},
	}, nil)
	if err != nil {
		return ChatResult{}, err
	}
	return ChatResult{
		Text:         step.Text,
		Model:        step.Model,
		InputTokens:  step.InputTokens,
		OutputTokens: step.OutputTokens,
		TotalTokens:  step.TotalTokens,
	}, nil
}

func (c *Client) chatStepAnthropic(ctx context.Context, messages []ChatMessage, tools []ChatToolSpec) (ChatStep, error) {
	if c.cfg.APIKey == "" {
		return ChatStep{}, fmt.Errorf("%w: Anthropic 兼容后端缺少 API key", ErrNotConfigured)
	}
	var systemParts []string
	wireMessages := make([]map[string]any, 0, len(messages))
	total := 0
	for _, msg := range messages {
		total += len(msg.Content)
		if total > 256<<10 {
			return ChatStep{}, errors.New("ai: 工具循环上下文过大")
		}
		switch msg.Role {
		case "system":
			if s := strings.TrimSpace(msg.Content); s != "" {
				systemParts = append(systemParts, s)
			}
		case "user":
			if len(msg.Images) == 0 {
				wireMessages = append(wireMessages, map[string]any{"role": "user", "content": msg.Content})
				continue
			}
			blocks := make([]map[string]any, 0, len(msg.Images)+1)
			for _, img := range msg.Images {
				mime := strings.TrimSpace(img.MIMEType)
				if mime == "" {
					mime = "image/png"
				}
				blocks = append(blocks, map[string]any{
					"type": "image",
					"source": map[string]string{
						"type":       "base64",
						"media_type": mime,
						"data":       img.Base64Data,
					},
				})
			}
			blocks = append(blocks, map[string]any{"type": "text", "text": msg.Content})
			wireMessages = append(wireMessages, map[string]any{"role": "user", "content": blocks})
		case "assistant":
			if len(msg.ToolCalls) == 0 {
				wireMessages = append(wireMessages, map[string]any{"role": "assistant", "content": msg.Content})
				continue
			}
			blocks := make([]map[string]any, 0, len(msg.ToolCalls)+1)
			if strings.TrimSpace(msg.Content) != "" {
				blocks = append(blocks, map[string]any{"type": "text", "text": msg.Content})
			}
			for _, call := range msg.ToolCalls {
				var input any = map[string]any{}
				if len(call.Arguments) > 0 {
					_ = json.Unmarshal(call.Arguments, &input)
				}
				blocks = append(blocks, map[string]any{
					"type":  "tool_use",
					"id":    call.ID,
					"name":  call.Name,
					"input": input,
				})
			}
			wireMessages = append(wireMessages, map[string]any{"role": "assistant", "content": blocks})
		case "tool":
			block := map[string]any{
				"type":        "tool_result",
				"tool_use_id": msg.ToolCallID,
				"content":     msg.Content,
			}
			// 合并连续的 tool_result 到同一个 user 消息，符合 Anthropic 协议要求。
			if n := len(wireMessages); n > 0 && wireMessages[n-1]["role"] == "user" {
				if prevBlocks, ok := wireMessages[n-1]["content"].([]map[string]any); ok && len(prevBlocks) > 0 && prevBlocks[0]["type"] == "tool_result" {
					wireMessages[n-1]["content"] = append(prevBlocks, block)
					continue
				}
			}
			wireMessages = append(wireMessages, map[string]any{"role": "user", "content": []map[string]any{block}})
		default:
			return ChatStep{}, errors.New("ai: 工具循环消息角色无效")
		}
	}

	maxTokens := c.cfg.MaxOutputTokens
	if maxTokens <= 0 {
		maxTokens = 4096
	}
	payload := map[string]any{
		"model":      c.cfg.ChatModel,
		"max_tokens": maxTokens,
		"messages":   wireMessages,
	}
	if len(systemParts) > 0 {
		payload["system"] = strings.Join(systemParts, "\n\n")
	}
	if len(tools) > 0 {
		defs := make([]map[string]any, 0, len(tools))
		for _, tool := range tools {
			var schema any
			_ = json.Unmarshal(tool.Parameters, &schema)
			defs = append(defs, map[string]any{
				"name":         tool.Name,
				"description":  tool.Description,
				"input_schema": schema,
			})
		}
		payload["tools"] = defs
	}

	var resp struct {
		Model   string `json:"model"`
		Content []struct {
			Type  string          `json:"type"`
			Text  string          `json:"text"`
			ID    string          `json:"id"`
			Name  string          `json:"name"`
			Input json.RawMessage `json:"input"`
		} `json:"content"`
		Usage struct {
			InputTokens  *int `json:"input_tokens"`
			OutputTokens *int `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := c.doAnthropicJSON(ctx, http.MethodPost, c.anthropicURL("/v1/messages"), payload, &resp); err != nil {
		return ChatStep{}, err
	}
	var textParts []string
	var calls []ChatToolCall
	for i, block := range resp.Content {
		switch block.Type {
		case "text":
			if block.Text != "" {
				textParts = append(textParts, block.Text)
			}
		case "tool_use":
			args := bytes.TrimSpace(block.Input)
			if len(args) == 0 {
				args = []byte("{}")
			}
			id := block.ID
			if id == "" {
				id = fmt.Sprintf("toolu_%d", i+1)
			}
			calls = append(calls, ChatToolCall{ID: id, Name: strings.TrimSpace(block.Name), Arguments: json.RawMessage(args)})
		}
	}
	var totalTokens *int
	if resp.Usage.InputTokens != nil && resp.Usage.OutputTokens != nil {
		sum := *resp.Usage.InputTokens + *resp.Usage.OutputTokens
		totalTokens = &sum
	}
	return ChatStep{
		Text:         strings.Join(textParts, "\n"),
		Model:        resp.Model,
		ToolCalls:    calls,
		InputTokens:  resp.Usage.InputTokens,
		OutputTokens: resp.Usage.OutputTokens,
		TotalTokens:  totalTokens,
	}, nil
}

func (c *Client) modelsAnthropic(ctx context.Context) ([]string, error) {
	var resp struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := c.doAnthropicJSON(ctx, http.MethodGet, c.anthropicURL("/v1/models"), nil, &resp); err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(resp.Data))
	names := make([]string, 0, len(resp.Data))
	for _, item := range resp.Data {
		id := strings.TrimSpace(item.ID)
		if id != "" && !seen[id] {
			seen[id] = true
			names = append(names, id)
		}
	}
	sort.Strings(names)
	return names, nil
}
