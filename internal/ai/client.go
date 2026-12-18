// Package ai 提供可配置的 AI 提供方客户端，覆盖知识库 embedding、
// rerank 与文档问答，支持 OpenAI 兼容接口和本地 Ollama。
package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

// Backend 是 AI 后端类型。
type Backend string

const (
	// BackendOpenAI 表示 OpenAI 兼容接口。
	BackendOpenAI Backend = "openai"
	// BackendAnthropic 表示 Anthropic 兼容接口（含 https://api.deepseek.com/anthropic 等）。
	BackendAnthropic Backend = "anthropic"
	// BackendOllama 表示本地 Ollama 接口。
	BackendOllama Backend = "ollama"
)

const (
	// DefaultOpenAIBaseURL 是 OpenAI 兼容接口的默认基址。
	DefaultOpenAIBaseURL = "https://api.openai.com"
	// DefaultAnthropicBaseURL 是 Anthropic 兼容接口的默认基址。
	DefaultAnthropicBaseURL = "https://api.anthropic.com"
	// DefaultOllamaBaseURL 是 Ollama 的默认基址。
	DefaultOllamaBaseURL = "http://127.0.0.1:11434"
	// DefaultTimeout 是单次 AI 请求的默认超时。
	DefaultTimeout = 30 * time.Second

	// maxResponseBytes 限制读取的响应体大小，避免异常上游耗尽内存。
	maxResponseBytes = 8 << 20
	// maxErrorBodyBytes 限制错误信息中附带的响应体长度。
	maxErrorBodyBytes = 512
)

// ErrNotConfigured 表示当前配置不足以执行该操作，调用方可回退本地实现。
var ErrNotConfigured = errors.New("ai: 未配置")

// Config 配置 AI 客户端。Backend 为空时按 OpenAI 兼容接口处理；
// HTTP 与 BaseURL 可注入，测试时指向 httptest 服务。
type Config struct {
	// Backend 选择后端：openai（默认）或 ollama。
	Backend Backend
	// BaseURL 是后端基址；为空时使用各后端默认值。
	BaseURL string
	// APIKey 是 OpenAI 兼容接口的密钥，不写入任何错误信息。
	APIKey string
	// EmbeddingModel 是 embedding 模型名。
	EmbeddingModel string
	// ChatModel 是对话模型名。
	ChatModel string
	// RerankURL 是通用 rerank 接口地址；为空时 Rerank 返回 ErrNotConfigured。
	RerankURL string
	// RerankModel 是 rerank 模型名，可空。
	RerankModel string
	// ReasoningEffort 是可选思考强度（low/medium/high）；仅 OpenAI 兼容请求透传。
	ReasoningEffort string
	// MaxOutputTokens 是可选最大输出 token；0 表示不设置。
	MaxOutputTokens int
	// Timeout 是单次请求超时，默认 30s。
	Timeout time.Duration
	// HTTP 是可注入的 HTTP 客户端。
	HTTP *http.Client
}

// Client 是 AI 提供方客户端。
type Client struct {
	cfg     Config
	backend Backend
	http    *http.Client
}

// New 校验并规范化配置，创建客户端。未知后端返回错误。
func New(cfg Config) (*Client, error) {
	cfg.Backend = Backend(strings.ToLower(strings.TrimSpace(string(cfg.Backend))))
	switch cfg.Backend {
	case "":
		cfg.Backend = BackendOpenAI
	case BackendOpenAI, BackendAnthropic, BackendOllama:
	default:
		return nil, fmt.Errorf("ai: 不支持的后端 %q", cfg.Backend)
	}

	cfg.BaseURL = strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if cfg.BaseURL == "" {
		switch cfg.Backend {
		case BackendOllama:
			cfg.BaseURL = DefaultOllamaBaseURL
		case BackendAnthropic:
			cfg.BaseURL = DefaultAnthropicBaseURL
		default:
			cfg.BaseURL = DefaultOpenAIBaseURL
		}
	}
	cfg.RerankURL = strings.TrimSpace(cfg.RerankURL)
	cfg.EmbeddingModel = strings.TrimSpace(cfg.EmbeddingModel)
	cfg.ChatModel = strings.TrimSpace(cfg.ChatModel)
	cfg.RerankModel = strings.TrimSpace(cfg.RerankModel)
	cfg.ReasoningEffort = strings.ToLower(strings.TrimSpace(cfg.ReasoningEffort))
	if cfg.MaxOutputTokens < 0 {
		cfg.MaxOutputTokens = 0
	}

	if cfg.Timeout <= 0 {
		cfg.Timeout = DefaultTimeout
	}
	httpClient := cfg.HTTP
	if httpClient == nil {
		httpClient = &http.Client{Timeout: cfg.Timeout}
	}

	return &Client{cfg: cfg, backend: cfg.Backend, http: httpClient}, nil
}

// EmbeddingReady 表示当前配置可以执行向量计算。
func (c *Client) EmbeddingReady() bool {
	if c.cfg.EmbeddingModel == "" {
		return false
	}
	return c.backend == BackendOllama || c.cfg.APIKey != ""
}

// ChatReady 表示当前配置可以执行对话补全。
func (c *Client) ChatReady() bool {
	if c.cfg.ChatModel == "" {
		return false
	}
	return c.backend == BackendOllama || c.cfg.APIKey != ""
}

// RerankReady 表示配置了 rerank 接口。
func (c *Client) RerankReady() bool {
	return c.cfg.RerankURL != ""
}

// Embed 批量计算文本向量，并返回用于隔离向量空间的空间标识，如
// "openai:text-embedding-3-small" 或 "ollama:nomic-embed-text"。
func (c *Client) Embed(ctx context.Context, texts []string) ([][]float32, string, error) {
	if c.backend == BackendOllama {
		vectors, err := c.embedOllama(ctx, texts)
		if err != nil {
			return nil, "", err
		}
		return vectors, c.space(), nil
	}
	vectors, err := c.embedOpenAI(ctx, texts)
	if err != nil {
		return nil, "", err
	}
	return vectors, c.space(), nil
}

// ChatResult 仅记录服务实际返回的纯文本、模型名与用量；未报告的计数为 nil。
// 请求模型名、估算金额和估算 token 均不用于补缺。
type ChatResult struct {
	Text, Model                            string
	InputTokens, OutputTokens, TotalTokens *int
}

// Chat 使用 system 与 user 提示完成一次问答，保留原知识库调用约定。
func (c *Client) Chat(ctx context.Context, system, user string) (string, error) {
	r, err := c.chat(ctx, system, user)
	return r.Text, err
}

func (c *Client) chat(ctx context.Context, system, user string) (ChatResult, error) {
	switch c.backend {
	case BackendOllama:
		return c.chatOllama(ctx, system, user)
	case BackendAnthropic:
		return c.chatAnthropic(ctx, system, user)
	default:
		return c.chatOpenAI(ctx, system, user)
	}
}

// ChatDetailed 仅向显式选择的端点发送 system 和 user 文本，不跟随重定向或尝试其他模型。
// 服务可能回显凭据、URL 或提示词，因此错误信息不带响应正文，结果也会移除本次凭据。
func (c *Client) ChatDetailed(ctx context.Context, system, user string) (ChatResult, error) {
	if !c.ChatReady() {
		return ChatResult{}, ErrNotConfigured
	}
	one := *c
	one.http = &http.Client{Transport: c.http.Transport, Timeout: c.http.Timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	r, err := one.chat(ctx, system, user)
	// 凭据回显不是可记账的模型名，也不能当作正常答复交给后续角色。
	if key := strings.TrimSpace(c.cfg.APIKey); key != "" {
		if strings.Contains(r.Model, key) {
			r.Model = ""
		}
		if strings.Contains(r.Text, key) {
			r.Text = ""
			return r, errors.New("ai: 对话结果包含连接凭据，未采用")
		}
	}
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return ChatResult{}, context.Canceled
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return ChatResult{}, context.DeadlineExceeded
		}
		return r, errors.New("ai: 对话失败，请检查所选连接和模型")
	}
	if strings.TrimSpace(r.Text) == "" {
		r.Text = ""
		return r, errors.New("ai: 对话服务未返回文本")
	}
	return r, nil
}

func (c *Client) space() string {
	return string(c.backend) + ":" + c.cfg.EmbeddingModel
}

// openAIURL 拼接 OpenAI 路径；BaseURL 已带 /v1 时不重复添加。
func (c *Client) openAIURL(path string) string {
	base := c.cfg.BaseURL
	if strings.HasSuffix(base, "/v1") {
		return base + strings.TrimPrefix(path, "/v1")
	}
	return base + path
}

// ollamaURL 拼接 Ollama 路径。
func (c *Client) ollamaURL(path string) string {
	return c.cfg.BaseURL + path
}

// postJSON 发送 JSON 请求并解码响应。
func (c *Client) postJSON(ctx context.Context, endpoint string, payload any, out any, bearer bool) error {
	return c.doJSON(ctx, http.MethodPost, endpoint, payload, out, bearer)
}

// getJSON 发送只读 JSON 请求并解码响应。
func (c *Client) getJSON(ctx context.Context, endpoint string, out any, bearer bool) error {
	return c.doJSON(ctx, http.MethodGet, endpoint, nil, out, bearer)
}

// doJSON 发送 JSON 请求并解码响应。bearer 为 true 且配置了密钥时
// 附加 Authorization 头；错误信息中的响应体会移除密钥。
func (c *Client) doJSON(ctx context.Context, method, endpoint string, payload any, out any, bearer bool) error {
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("ai: 编码请求失败: %w", err)
		}
		body = bytes.NewReader(data)
	}

	reqCtx, cancel := context.WithTimeout(ctx, c.cfg.Timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, method, endpoint, body)
	if err != nil {
		return fmt.Errorf("ai: 构造请求 %s 失败: %w", endpoint, err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if bearer && c.cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("ai: 请求 %s 失败: %w", endpoint, err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return fmt.Errorf("ai: 读取 %s 响应失败: %w", endpoint, err)
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("ai: %s 返回 HTTP %d: %s",
			endpoint, resp.StatusCode, c.redact(truncate(string(data), maxErrorBodyBytes)))
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("ai: 解析 %s 响应失败: %w", endpoint, err)
	}
	return nil
}

// redact 从字符串中移除 API key，避免错误信息泄露凭据。
func (c *Client) redact(text string) string {
	key := strings.TrimSpace(c.cfg.APIKey)
	if key == "" {
		return text
	}
	return strings.ReplaceAll(text, key, "[redacted]")
}

func truncate(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut] + "…"
}

// ChatToolSpec 是模型可调用的只读工具定义。
type ChatToolSpec struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

// ChatToolCall 是模型请求的一次工具调用；参数保留原始 JSON 以便审计。
type ChatToolCall struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

// ChatImage 是附带给多模态/视觉模型的 base64 图片。
type ChatImage struct {
	MIMEType   string
	Base64Data string
}

// ChatMessage 是工具循环中的一条消息；tool 消息用 ToolCallID 关联调用。
type ChatMessage struct {
	Role       string
	Content    string
	Images     []ChatImage
	ToolCallID string
	ToolCalls  []ChatToolCall
}

// ChatStep 是一次可能带工具调用的模型响应。
type ChatStep struct {
	Text, Model                            string
	ToolCalls                              []ChatToolCall
	InputTokens, OutputTokens, TotalTokens *int
}

// SupportsTools 报告当前后端是否支持工具调用；具体模型仍需支持 tools 字段。
func (c *Client) SupportsTools() bool {
	return true
}

// chatMessage 是 OpenAI 与 Ollama 共用的消息结构。
type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// buildMessages 按需拼接 system 消息与 user 消息。
func buildMessages(system, user string) []chatMessage {
	messages := make([]chatMessage, 0, 2)
	if strings.TrimSpace(system) != "" {
		messages = append(messages, chatMessage{Role: "system", Content: system})
	}
	return append(messages, chatMessage{Role: "user", Content: user})
}
