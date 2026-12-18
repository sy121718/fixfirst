package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// ChatStep 执行一次可能带工具调用的 OpenAI 兼容请求；只读工具由调用方执行。
func (c *Client) ChatStep(ctx context.Context, messages []ChatMessage, tools []ChatToolSpec) (ChatStep, error) {
	if c.cfg.ChatModel == "" {
		return ChatStep{}, fmt.Errorf("%w: 缺少对话模型", ErrNotConfigured)
	}
	if err := validateChatTools(tools); err != nil {
		return ChatStep{}, err
	}
	if c.backend == BackendOllama {
		return c.chatStepOllama(ctx, messages, tools)
	}
	if c.backend == BackendAnthropic {
		return c.chatStepAnthropic(ctx, messages, tools)
	}
	if c.cfg.APIKey == "" {
		return ChatStep{}, fmt.Errorf("%w: OpenAI 兼容后端缺少 API key", ErrNotConfigured)
	}
	total := 0
	wireMessages := make([]map[string]any, 0, len(messages))
	for _, message := range messages {
		switch message.Role {
		case "system", "user", "assistant", "tool":
		default:
			return ChatStep{}, errors.New("ai: 工具循环消息角色无效")
		}
		total += len(message.Content)
		if total > 256<<10 {
			return ChatStep{}, errors.New("ai: 工具循环上下文过大")
		}
		wire := map[string]any{"role": message.Role, "content": message.Content}
		if message.Role == "user" && len(message.Images) > 0 {
			parts := make([]map[string]any, 0, len(message.Images)+1)
			parts = append(parts, map[string]any{"type": "text", "text": message.Content})
			for _, img := range message.Images {
				mime := strings.TrimSpace(img.MIMEType)
				if mime == "" {
					mime = "image/png"
				}
				parts = append(parts, map[string]any{
					"type": "image_url",
					"image_url": map[string]string{
						"url": "data:" + mime + ";base64," + img.Base64Data,
					},
				})
			}
			wire["content"] = parts
		}
		if message.ToolCallID != "" {
			wire["tool_call_id"] = message.ToolCallID
		}
		if len(message.ToolCalls) > 0 {
			calls := make([]map[string]any, 0, len(message.ToolCalls))
			for _, call := range message.ToolCalls {
				calls = append(calls, map[string]any{
					"id": call.ID, "type": "function",
					"function": map[string]string{"name": call.Name, "arguments": string(call.Arguments)},
				})
			}
			wire["tool_calls"] = calls
		}
		wireMessages = append(wireMessages, wire)
	}

	payload := map[string]any{
		"model":    c.cfg.ChatModel,
		"messages": wireMessages,
		"stream":   false,
	}
	if c.cfg.ReasoningEffort != "" {
		payload["reasoning_effort"] = c.cfg.ReasoningEffort
	}
	if c.cfg.MaxOutputTokens > 0 {
		payload["max_tokens"] = c.cfg.MaxOutputTokens
	}
	if len(tools) > 0 {
		defs := make([]map[string]any, 0, len(tools))
		for _, tool := range tools {
			defs = append(defs, map[string]any{
				"type": "function",
				"function": map[string]any{
					"name": tool.Name, "description": tool.Description, "parameters": tool.Parameters,
				},
			})
		}
		payload["tools"] = defs
		payload["tool_choice"] = "auto"
	}
	var resp struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content   string `json:"content"`
				ToolCalls []struct {
					ID       string `json:"id"`
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			Prompt     *int `json:"prompt_tokens"`
			Completion *int `json:"completion_tokens"`
			Total      *int `json:"total_tokens"`
		} `json:"usage"`
	}
	if err := c.postJSON(ctx, c.openAIURL("/v1/chat/completions"), payload, &resp, true); err != nil {
		return ChatStep{}, err
	}
	if len(resp.Choices) == 0 {
		return ChatStep{}, errors.New("ai: chat 返回空 choices")
	}
	step := ChatStep{
		Text: resp.Choices[0].Message.Content, Model: resp.Model,
		InputTokens: resp.Usage.Prompt, OutputTokens: resp.Usage.Completion, TotalTokens: resp.Usage.Total,
	}
	for i, call := range resp.Choices[0].Message.ToolCalls {
		name := strings.TrimSpace(call.Function.Name)
		if name == "" {
			return ChatStep{}, errors.New("ai: 工具调用缺少名称")
		}
		args := strings.TrimSpace(call.Function.Arguments)
		if args == "" {
			args = "{}"
		}
		if !json.Valid([]byte(args)) {
			return ChatStep{}, errors.New("ai: 工具调用参数不是有效 JSON")
		}
		id := call.ID
		if id == "" {
			id = fmt.Sprintf("call_%d", i+1)
		}
		step.ToolCalls = append(step.ToolCalls, ChatToolCall{ID: id, Name: name, Arguments: json.RawMessage(args)})
	}
	return step, nil
}

// chatStepOllama 使用 Ollama /api/chat 的 tools 字段；工具结果不带调用 ID。
func (c *Client) chatStepOllama(ctx context.Context, messages []ChatMessage, tools []ChatToolSpec) (ChatStep, error) {
	total := 0
	wireMessages := make([]map[string]any, 0, len(messages))
	for _, message := range messages {
		switch message.Role {
		case "system", "user", "assistant", "tool":
		default:
			return ChatStep{}, errors.New("ai: 工具循环消息角色无效")
		}
		total += len(message.Content)
		if total > 256<<10 {
			return ChatStep{}, errors.New("ai: 工具循环上下文过大")
		}
		wire := map[string]any{"role": message.Role, "content": message.Content}
		if message.Role == "user" && len(message.Images) > 0 {
			imgs := make([]string, 0, len(message.Images))
			for _, img := range message.Images {
				if img.Base64Data != "" {
					imgs = append(imgs, img.Base64Data)
				}
			}
			if len(imgs) > 0 {
				wire["images"] = imgs
			}
		}
		if len(message.ToolCalls) > 0 {
			calls := make([]map[string]any, 0, len(message.ToolCalls))
			for _, call := range message.ToolCalls {
				var args any = map[string]any{}
				if len(call.Arguments) > 0 {
					if json.Unmarshal(call.Arguments, &args) != nil {
						return ChatStep{}, errors.New("ai: 工具调用参数不是有效 JSON")
					}
				}
				calls = append(calls, map[string]any{"function": map[string]any{"name": call.Name, "arguments": args}})
			}
			wire["tool_calls"] = calls
		}
		wireMessages = append(wireMessages, wire)
	}
	payload := map[string]any{"model": c.cfg.ChatModel, "messages": wireMessages, "stream": false}
	if c.cfg.MaxOutputTokens > 0 {
		payload["options"] = map[string]any{"num_predict": c.cfg.MaxOutputTokens}
	}
	if len(tools) > 0 {
		defs := make([]map[string]any, 0, len(tools))
		for _, tool := range tools {
			defs = append(defs, map[string]any{
				"type": "function",
				"function": map[string]any{
					"name": tool.Name, "description": tool.Description, "parameters": tool.Parameters,
				},
			})
		}
		payload["tools"] = defs
	}
	var resp struct {
		Model   string `json:"model"`
		Message struct {
			Content   string `json:"content"`
			ToolCalls []struct {
				Function struct {
					Name      string          `json:"name"`
					Arguments json.RawMessage `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"message"`
		Prompt *int `json:"prompt_eval_count"`
		Eval   *int `json:"eval_count"`
	}
	if err := c.postJSON(ctx, c.ollamaURL("/api/chat"), payload, &resp, false); err != nil {
		return ChatStep{}, err
	}
	step := ChatStep{Text: resp.Message.Content, Model: resp.Model, InputTokens: resp.Prompt, OutputTokens: resp.Eval}
	for i, call := range resp.Message.ToolCalls {
		name := strings.TrimSpace(call.Function.Name)
		if name == "" {
			return ChatStep{}, errors.New("ai: 工具调用缺少名称")
		}
		args := strings.TrimSpace(string(call.Function.Arguments))
		if args == "" || args == "null" {
			args = "{}"
		}
		if !json.Valid([]byte(args)) {
			return ChatStep{}, errors.New("ai: 工具调用参数不是有效 JSON")
		}
		step.ToolCalls = append(step.ToolCalls, ChatToolCall{ID: fmt.Sprintf("call_%d", i+1), Name: name, Arguments: json.RawMessage(args)})
	}
	return step, nil
}

// validateChatTools 在发请求前拒绝重复、空名或非法 schema 的工具。
func validateChatTools(tools []ChatToolSpec) error {
	if len(tools) > 32 {
		return errors.New("ai: 单次最多 32 个工具")
	}
	seen := make(map[string]bool, len(tools))
	for _, tool := range tools {
		if strings.TrimSpace(tool.Name) == "" || seen[tool.Name] {
			return errors.New("ai: 工具名不能为空或重复")
		}
		seen[tool.Name] = true
		var schema any
		if len(tool.Parameters) == 0 || json.Unmarshal(tool.Parameters, &schema) != nil {
			return errors.New("ai: 工具参数 schema 无效")
		}
	}
	return nil
}

// Models 只读取服务声明的模型名，供设置界面辅助选择；不发送对话、文档或站点内容。
// OpenAI 兼容接口使用 /v1/models，Ollama 使用 /api/tags。
func (c *Client) Models(ctx context.Context) ([]string, error) {
	if c.backend == BackendAnthropic {
		return c.modelsAnthropic(ctx)
	}
	var names []string
	if c.backend == BackendOllama {
		var resp struct {
			Models []struct {
				Name string `json:"name"`
			} `json:"models"`
		}
		if err := c.getJSON(ctx, c.ollamaURL("/api/tags"), &resp, false); err != nil {
			return nil, err
		}
		for _, m := range resp.Models {
			names = append(names, m.Name)
		}
	} else {
		var resp struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		if err := c.getJSON(ctx, c.openAIURL("/v1/models"), &resp, true); err != nil {
			return nil, err
		}
		for _, m := range resp.Data {
			names = append(names, m.ID)
		}
	}
	names = sortedModelNames(names)
	if len(names) == 0 {
		return nil, errors.New("ai: 服务未返回模型名")
	}
	return names, nil
}

// sortedModelNames 丢弃空项与重复项，并按不区分大小写的名称排序。
func sortedModelNames(names []string) []string {
	seen := make(map[string]bool, len(names))
	out := make([]string, 0, len(names))
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i]) < strings.ToLower(out[j]) })
	return out
}

// embedOpenAI 调用 OpenAI 兼容的 /v1/embeddings 接口。
func (c *Client) embedOpenAI(ctx context.Context, texts []string) ([][]float32, error) {
	if c.cfg.APIKey == "" {
		return nil, fmt.Errorf("%w: OpenAI 兼容后端缺少 API key", ErrNotConfigured)
	}
	if c.cfg.EmbeddingModel == "" {
		return nil, fmt.Errorf("%w: 缺少 embedding 模型", ErrNotConfigured)
	}
	if len(texts) == 0 {
		return nil, nil
	}

	payload := map[string]any{
		"model": c.cfg.EmbeddingModel,
		"input": texts,
	}
	var resp struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	if err := c.postJSON(ctx, c.openAIURL("/v1/embeddings"), payload, &resp, true); err != nil {
		return nil, err
	}
	if len(resp.Data) != len(texts) {
		return nil, fmt.Errorf("ai: embeddings 返回 %d 条，期望 %d 条", len(resp.Data), len(texts))
	}

	vectors := make([][]float32, len(texts))
	for _, item := range resp.Data {
		if item.Index < 0 || item.Index >= len(vectors) {
			return nil, fmt.Errorf("ai: embeddings 返回越界索引 %d", item.Index)
		}
		if len(item.Embedding) == 0 {
			return nil, fmt.Errorf("ai: embeddings 索引 %d 返回空向量", item.Index)
		}
		vectors[item.Index] = item.Embedding
	}

	// 顺序可能与请求不一致，但也要检查缺失项。
	dim := len(vectors[0])
	for i, vec := range vectors {
		if len(vec) == 0 {
			return nil, fmt.Errorf("ai: embeddings 缺少索引 %d 的向量", i)
		}
		if len(vec) != dim {
			return nil, fmt.Errorf("ai: embeddings 向量维数不一致：索引 %d 为 %d，期望 %d", i, len(vec), dim)
		}
	}
	return vectors, nil
}

// chatOpenAI 调用 OpenAI 兼容的 /v1/chat/completions 接口。
func (c *Client) chatOpenAI(ctx context.Context, system, user string) (ChatResult, error) {
	if c.cfg.APIKey == "" {
		return ChatResult{}, fmt.Errorf("%w: OpenAI 兼容后端缺少 API key", ErrNotConfigured)
	}
	if c.cfg.ChatModel == "" {
		return ChatResult{}, fmt.Errorf("%w: 缺少对话模型", ErrNotConfigured)
	}

	payload := map[string]any{
		"model":    c.cfg.ChatModel,
		"messages": buildMessages(system, user),
	}
	if c.cfg.ReasoningEffort != "" {
		payload["reasoning_effort"] = c.cfg.ReasoningEffort
	}
	if c.cfg.MaxOutputTokens > 0 {
		payload["max_tokens"] = c.cfg.MaxOutputTokens
	}
	var resp struct {
		Model   string `json:"model"`
		Choices []struct {
			Message chatMessage `json:"message"`
		} `json:"choices"`
		Usage struct {
			Prompt     *int `json:"prompt_tokens"`
			Completion *int `json:"completion_tokens"`
			Total      *int `json:"total_tokens"`
		} `json:"usage"`
	}
	if err := c.postJSON(ctx, c.openAIURL("/v1/chat/completions"), payload, &resp, true); err != nil {
		return ChatResult{}, err
	}
	result := ChatResult{Model: resp.Model, InputTokens: resp.Usage.Prompt, OutputTokens: resp.Usage.Completion, TotalTokens: resp.Usage.Total}
	if len(resp.Choices) == 0 {
		return result, fmt.Errorf("ai: chat 返回空 choices")
	}
	result.Text = resp.Choices[0].Message.Content
	return result, nil
}

// embedOllama 逐个调用 Ollama 的 /api/embeddings 接口，
// 以便兼容仅提供单文本接口的版本。
func (c *Client) embedOllama(ctx context.Context, texts []string) ([][]float32, error) {
	if c.cfg.EmbeddingModel == "" {
		return nil, fmt.Errorf("%w: 缺少 embedding 模型", ErrNotConfigured)
	}
	if len(texts) == 0 {
		return nil, nil
	}

	endpoint := c.ollamaURL("/api/embeddings")
	vectors := make([][]float32, 0, len(texts))
	var dim int
	for i, text := range texts {
		payload := map[string]any{
			"model":  c.cfg.EmbeddingModel,
			"prompt": text,
		}
		var resp struct {
			Embedding []float32 `json:"embedding"`
		}
		if err := c.postJSON(ctx, endpoint, payload, &resp, false); err != nil {
			return nil, fmt.Errorf("ai: Ollama embedding 第 %d 条失败: %w", i, err)
		}
		if len(resp.Embedding) == 0 {
			return nil, fmt.Errorf("ai: Ollama embedding 第 %d 条返回空向量", i)
		}
		if i == 0 {
			dim = len(resp.Embedding)
		} else if len(resp.Embedding) != dim {
			return nil, fmt.Errorf("ai: Ollama embedding 维数不一致：第 %d 条为 %d，期望 %d",
				i, len(resp.Embedding), dim)
		}
		vectors = append(vectors, resp.Embedding)
	}
	return vectors, nil
}

// chatOllama 调用 Ollama 的 /api/chat 接口。
func (c *Client) chatOllama(ctx context.Context, system, user string) (ChatResult, error) {
	if c.cfg.ChatModel == "" {
		return ChatResult{}, fmt.Errorf("%w: 缺少对话模型", ErrNotConfigured)
	}

	payload := map[string]any{
		"model":    c.cfg.ChatModel,
		"messages": buildMessages(system, user),
		"stream":   false,
	}
	if c.cfg.MaxOutputTokens > 0 {
		payload["options"] = map[string]any{"num_predict": c.cfg.MaxOutputTokens}
	}
	var resp struct {
		Model      string      `json:"model"`
		Message    chatMessage `json:"message"`
		Prompt     *int        `json:"prompt_eval_count"`
		Completion *int        `json:"eval_count"`
	}
	if err := c.postJSON(ctx, c.ollamaURL("/api/chat"), payload, &resp, false); err != nil {
		return ChatResult{}, err
	}
	result := ChatResult{Text: resp.Message.Content, Model: resp.Model, InputTokens: resp.Prompt, OutputTokens: resp.Completion}
	if result.Text == "" {
		return result, fmt.Errorf("ai: Ollama chat 返回空内容")
	}
	return result, nil
}

// rerankPayload 是通用 rerank 接口的请求体。
type rerankPayload struct {
	Model     string   `json:"model,omitempty"`
	Query     string   `json:"query"`
	Documents []string `json:"documents"`
}

// rerankResult 兼容 results[] 与 data[] 两种返回结构。
type rerankResult struct {
	Index          int     `json:"index"`
	RelevanceScore float64 `json:"relevance_score"`
	Score          float64 `json:"score"`
}

// Rerank 调用配置的 rerank 接口，返回按相关度降序排列的文档下标。
// 未配置 RerankURL 时返回 ErrNotConfigured，调用方可回退本地排序。
func (c *Client) Rerank(ctx context.Context, query string, documents []string) ([]int, error) {
	if c.cfg.RerankURL == "" {
		return nil, ErrNotConfigured
	}
	if len(documents) == 0 {
		return nil, nil
	}

	payload := rerankPayload{
		Model:     c.cfg.RerankModel,
		Query:     query,
		Documents: documents,
	}
	var resp struct {
		Results []rerankResult `json:"results"`
		Data    []rerankResult `json:"data"`
	}
	if err := c.postJSON(ctx, c.cfg.RerankURL, payload, &resp, c.cfg.APIKey != ""); err != nil {
		return nil, err
	}

	results := resp.Results
	if len(results) == 0 {
		results = resp.Data
	}
	if len(results) == 0 {
		return nil, nil
	}

	type scored struct {
		index int
		score float64
	}
	items := make([]scored, 0, len(results))
	seen := make(map[int]bool, len(results))
	for _, item := range results {
		if item.Index < 0 || item.Index >= len(documents) {
			return nil, fmt.Errorf("ai: rerank 返回越界索引 %d（文档数 %d）", item.Index, len(documents))
		}
		if seen[item.Index] {
			return nil, fmt.Errorf("ai: rerank 返回重复索引 %d", item.Index)
		}
		seen[item.Index] = true
		score := item.RelevanceScore
		if score == 0 && item.Score != 0 {
			score = item.Score
		}
		items = append(items, scored{index: item.Index, score: score})
	}

	// 稳定排序：分数降序，同分保持返回顺序。
	sort.SliceStable(items, func(i, j int) bool { return items[i].score > items[j].score })
	order := make([]int, len(items))
	for i, item := range items {
		order[i] = item.index
	}

	// 返回结构可能省略其余文档；用其余下标按原顺序补齐。
	if len(order) < len(documents) {
		full := make([]int, 0, len(documents))
		full = append(full, order...)
		for i := range documents {
			if !seen[i] {
				full = append(full, i)
			}
		}
		order = full
	}
	return order, nil
}
