package ai

import (
	"context"
	"fmt"
	"sort"
)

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
