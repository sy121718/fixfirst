// Package agent 实现模型适配、规划、执行与独立验收的 ARTEX 式可观察工作流。
//
// 角色是独立执行上下文与权限，不只是聊天中的称呼：
// Coordinator 接受目标，Planner 生成可校验 DAG，Worker 只执行已授权节点，
// Reviewer 独立验收证据。writer 不能写入自己的审核结论。
package agent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"mygo-seo/internal/contracts"
)

// 模型错误码。ProviderUnavailable 用于显式区分“提供方不可用”，
// 不得与参数错误或取消混为一谈。
const (
	// CodeProviderUnavailable 表示上游提供方不可用（网络、5xx、配置耗尽）。
	CodeProviderUnavailable = "provider_unavailable"
	// CodeRateLimited 表示上游限流。
	CodeRateLimited = "rate_limited"
	// CodeInvalidRequest 表示请求本身非法（400 类），换配置也不会成功。
	CodeInvalidRequest = "invalid_request"
	// CodeToolSchemaInvalid 表示工具参数 schema 非法。
	CodeToolSchemaInvalid = "tool_schema_invalid"
	// CodeCanceled 表示调用被调用方取消。
	CodeCanceled = "canceled"
)

// ErrorClass 是模型错误的稳定分类，供路由、健康状态与界面使用。
type ErrorClass string

const (
	// ClassProviderUnavailable 表示可故障转移的提供方故障。
	ClassProviderUnavailable ErrorClass = "provider_unavailable"
	// ClassRateLimited 表示可故障转移的限流。
	ClassRateLimited ErrorClass = "rate_limited"
	// ClassInvalidRequest 表示不可故障转移的请求错误。
	ClassInvalidRequest ErrorClass = "invalid_request"
	// ClassCanceled 表示不是提供方故障的主动取消。
	ClassCanceled ErrorClass = "canceled"
	// ClassAuth 表示凭据失效，属于确定性故障。
	ClassAuth ErrorClass = "auth"
	// ClassUnknown 表示未归类的错误。
	ClassUnknown ErrorClass = "unknown"
)

// ClassOf 归类错误。取消优先于其他分类，避免把用户取消当成提供方故障。
func ClassOf(err error) ErrorClass {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return ClassCanceled
	}
	var apiErr *contracts.Error
	if errors.As(err, &apiErr) {
		switch apiErr.Code {
		case CodeCanceled:
			return ClassCanceled
		case CodeRateLimited:
			return ClassRateLimited
		case CodeInvalidRequest, CodeToolSchemaInvalid:
			return ClassInvalidRequest
		case CodeProviderUnavailable:
			return ClassProviderUnavailable
		case "unauthorized", "forbidden":
			return ClassAuth
		}
	}
	return ClassUnknown
}

// Failover 判断错误是否应尝试下一个配置；取消与请求错误不故障转移。
func Failover(err error) bool {
	switch ClassOf(err) {
	case ClassProviderUnavailable, ClassRateLimited, ClassAuth:
		return true
	default:
		return false
	}
}

// Usage 记录一次模型调用的 token 用量与费用；未知字段保持零值并由 Has* 判断。
type Usage struct {
	PromptTokens     int
	CompletionTokens int
	TotalTokens      int
	CostUSD          string
	HasPrompt        bool
	HasCompletion    bool
	HasTotal         bool
}

// ModelMessageRole 是模型消息角色。
type ModelMessageRole string

const (
	// RoleSystem 系统提示。
	RoleSystem ModelMessageRole = "system"
	// RoleUser 用户输入。
	RoleUser ModelMessageRole = "user"
	// RoleAssistant 模型输出。
	RoleAssistant ModelMessageRole = "assistant"
	// RoleTool 工具结果。
	RoleTool ModelMessageRole = "tool"
)

// Message 是一条模型消息。
type Message struct {
	Role    ModelMessageRole `json:"role"`
	Content string           `json:"content"`
	Name    string           `json:"name,omitempty"`
}

// ToolSchema 描述模型可调用的工具；Parameters 必须是 JSON Schema 对象。
type ToolSchema struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

// ToolCall 是一次工具调用请求；参数保持原始 JSON 以便做 schema 校验与审计。
type ToolCall struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

// ModelRequest 是一次模型调用请求。
type ModelRequest struct {
	Model    string
	Messages []Message
	Tools    []ToolSchema
	// Stream 为 true 时走 SSE 流式；否则一次性返回。
	Stream bool
	// MaxTokens 是输出上限；0 表示不设上限。
	MaxTokens int
}

// EventKind 是模型流事件类型。
type EventKind string

const (
	// EventTextDelta 表示一段流式文本增量。
	EventTextDelta EventKind = "text_delta"
	// EventToolCall 表示一次完整的工具调用。
	EventToolCall EventKind = "tool_call"
	// EventUsage 表示一次用量统计。
	EventUsage EventKind = "usage"
	// EventDone 表示正常结束。
	EventDone EventKind = "done"
)

// ModelEvent 是模型流中的一个事件。
type ModelEvent struct {
	Kind     EventKind
	Text     string
	ToolCall *ToolCall
	Usage    *Usage
}

// Model 是统一模型适配接口。实现必须支持流式文本、工具调用、取消与用量记录，
// 并把错误分类为稳定的 ErrorClass。
type Model interface {
	// Name 返回配置名，用于日志与健康状态。
	Name() string
	// Stream 执行一次调用；emit 返回错误时立即中止。
	Stream(ctx context.Context, req ModelRequest, emit func(ModelEvent) error) error
}

// Profile 是一个模型 profile 配置。密钥只从受控引用读取，本结构不保存明文。
type Profile struct {
	// ID 是 profile 稳定标识，用于健康状态键。
	ID int64
	// Name 是展示名。
	Name string
	// Model 是默认模型名。
	Model string
	// Provider 是已构造的模型实现。
	Provider Model
	// Priority 是调度优先级，数值越大越靠前；同优先级轮流领跑。
	Priority int
}

// OpenAIConfig 是 OpenAI-compatible 端点的连接配置。
// APIKey 由调用方从系统密钥环或受控密文引用取得，本包不读取真实密钥文件。
type OpenAIConfig struct {
	// Name 是 profile 名。
	Name string
	// BaseURL 是端点根地址，例如 https://api.example.com/v1。
	BaseURL string
	// DefaultModel 是请求未指定模型时使用的模型名。
	DefaultModel string
	// APIKey 是访问令牌；为空表示无鉴权（测试替身）。
	APIKey string
	// Client 是出站 HTTP 客户端；为空使用带超时的默认客户端。
	Client *http.Client
}

// openAIModel 是 OpenAI-compatible 的 Model 实现。
type openAIModel struct {
	cfg OpenAIConfig
}

// NewOpenAIModel 创建 OpenAI-compatible 模型适配。
func NewOpenAIModel(cfg OpenAIConfig) Model {
	if cfg.Client == nil {
		cfg.Client = &http.Client{Timeout: 60 * time.Second}
	}
	return &openAIModel{cfg: cfg}
}

// Name 返回配置名。
func (m *openAIModel) Name() string { return m.cfg.Name }

// openAIRequestBody 是发往 OpenAI-compatible /chat/completions 的请求体。
type openAIRequestBody struct {
	Model     string          `json:"model"`
	Messages  []openAIMessage `json:"messages"`
	Tools     []openAITool    `json:"tools,omitempty"`
	Stream    bool            `json:"stream"`
	MaxTokens int             `json:"max_tokens,omitempty"`
}

type openAIMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
	Name    string `json:"name,omitempty"`
}

type openAITool struct {
	Type     string             `json:"type"`
	Function openAIToolFunction `json:"function"`
}

type openAIToolFunction struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters"`
}

// openAIStreamChunk 是 SSE 数据帧的解析结构。
type openAIStreamChunk struct {
	Choices []struct {
		Delta struct {
			Content   string `json:"content"`
			ToolCalls []struct {
				Index    int    `json:"index"`
				ID       string `json:"id"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"delta"`
		FinishReason *string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error"`
}

// Stream 实现 Model。先做本地校验，再发请求；取消后立即返回并保留 context 错误。
func (m *openAIModel) Stream(ctx context.Context, req ModelRequest, emit func(ModelEvent) error) error {
	if emit == nil {
		return &contracts.Error{Code: CodeInvalidRequest, Message: "emit 回调不能为空"}
	}
	if err := validateTools(req.Tools); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return canceledError(err)
	}
	model := req.Model
	if model == "" {
		model = m.cfg.DefaultModel
	}
	body := openAIRequestBody{
		Model:     model,
		Messages:  make([]openAIMessage, 0, len(req.Messages)),
		Stream:    true,
		MaxTokens: req.MaxTokens,
	}
	for _, msg := range req.Messages {
		body.Messages = append(body.Messages, openAIMessage{
			Role:    string(msg.Role),
			Content: msg.Content,
			Name:    msg.Name,
		})
	}
	for _, tool := range req.Tools {
		body.Tools = append(body.Tools, openAITool{
			Type: "function",
			Function: openAIToolFunction{
				Name:        tool.Name,
				Description: tool.Description,
				Parameters:  tool.Parameters,
			},
		})
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return &contracts.Error{Code: CodeInvalidRequest, Message: "模型请求序列化失败: " + err.Error()}
	}

	endpoint := strings.TrimRight(m.cfg.BaseURL, "/") + "/chat/completions"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(encoded))
	if err != nil {
		return &contracts.Error{Code: CodeInvalidRequest, Message: "构造模型请求失败: " + err.Error()}
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")
	if m.cfg.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+m.cfg.APIKey)
	}
	resp, err := m.cfg.Client.Do(httpReq)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return canceledError(ctxErr)
		}
		return classifyTransportError(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return classifyStatusError(resp.StatusCode, resp.Body)
	}
	return parseSSE(ctx, resp.Body, emit)
}

// validateTools 校验工具名与参数 schema；非法工具在发请求前即拒绝。
func validateTools(tools []ToolSchema) error {
	seen := make(map[string]bool, len(tools))
	for _, tool := range tools {
		if strings.TrimSpace(tool.Name) == "" {
			return &contracts.Error{Code: CodeToolSchemaInvalid, Message: "工具名不能为空"}
		}
		if seen[tool.Name] {
			return &contracts.Error{
				Code:    CodeToolSchemaInvalid,
				Message: "工具名重复: " + tool.Name,
				Details: mustRaw(map[string]string{"tool": tool.Name}),
			}
		}
		seen[tool.Name] = true
		if len(tool.Parameters) == 0 {
			return toolSchemaError(tool.Name, "缺少 parameters")
		}
		var schema map[string]any
		if err := json.Unmarshal(tool.Parameters, &schema); err != nil {
			return toolSchemaError(tool.Name, "parameters 不是合法 JSON: "+err.Error())
		}
		if schema == nil {
			return toolSchemaError(tool.Name, "parameters 不能为 null")
		}
		if kind, _ := schema["type"].(string); kind != "object" {
			return toolSchemaError(tool.Name, "parameters 顶层 type 必须是 object")
		}
	}
	return nil
}

func toolSchemaError(name, reason string) *contracts.Error {
	return &contracts.Error{
		Code:    CodeToolSchemaInvalid,
		Message: "工具 " + name + " 的参数 schema 非法: " + reason,
		Details: mustRaw(map[string]string{"tool": name}),
	}
}

// parseSSE 读取 SSE 数据帧，聚合工具调用并转发事件。
func parseSSE(ctx context.Context, body io.Reader, emit func(ModelEvent) error) error {
	reader := bufio.NewReader(body)
	partials := make(map[int]*partialCall)
	var usage *Usage
	for {
		if err := ctx.Err(); err != nil {
			return canceledError(err)
		}
		line, err := reader.ReadString('\n')
		trimmed := strings.TrimRight(line, "\r\n")
		if strings.HasPrefix(trimmed, "data:") {
			payload := strings.TrimSpace(strings.TrimPrefix(trimmed, "data:"))
			if payload == "[DONE]" {
				if err := flushToolCalls(partials, emit); err != nil {
					return err
				}
				if usage != nil {
					if err := emit(ModelEvent{Kind: EventUsage, Usage: usage}); err != nil {
						return err
					}
				}
				return emit(ModelEvent{Kind: EventDone})
			}
			if payload != "" {
				var chunk openAIStreamChunk
				if jsonErr := json.Unmarshal([]byte(payload), &chunk); jsonErr != nil {
					return &contracts.Error{
						Code:    CodeProviderUnavailable,
						Message: "解析模型流式响应失败: " + jsonErr.Error(),
					}
				}
				if chunk.Error != nil {
					return &contracts.Error{
						Code:    CodeProviderUnavailable,
						Message: "模型返回错误: " + chunk.Error.Message,
					}
				}
				if chunk.Usage != nil {
					usage = &Usage{
						PromptTokens:     chunk.Usage.PromptTokens,
						CompletionTokens: chunk.Usage.CompletionTokens,
						TotalTokens:      chunk.Usage.TotalTokens,
						HasPrompt:        true,
						HasCompletion:    true,
						HasTotal:         true,
					}
				}
				for _, choice := range chunk.Choices {
					if choice.Delta.Content != "" {
						if err := emit(ModelEvent{Kind: EventTextDelta, Text: choice.Delta.Content}); err != nil {
							return err
						}
					}
					for _, call := range choice.Delta.ToolCalls {
						partial := partials[call.Index]
						if partial == nil {
							partial = &partialCall{}
							partials[call.Index] = partial
						}
						if call.ID != "" {
							partial.id = call.ID
						}
						if call.Function.Name != "" {
							partial.name = call.Function.Name
						}
						partial.args.WriteString(call.Function.Arguments)
					}
				}
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				if err := flushToolCalls(partials, emit); err != nil {
					return err
				}
				if usage != nil {
					if err := emit(ModelEvent{Kind: EventUsage, Usage: usage}); err != nil {
						return err
					}
				}
				return emit(ModelEvent{Kind: EventDone})
			}
			if ctxErr := ctx.Err(); ctxErr != nil {
				return canceledError(ctxErr)
			}
			return &contracts.Error{Code: CodeProviderUnavailable, Message: "读取模型流失败: " + err.Error()}
		}
	}
}

// partialCall 聚合跨数据帧的工具调用增量。
type partialCall struct {
	id   string
	name string
	args strings.Builder
}

// flushToolCalls 按索引顺序发出完整工具调用事件。
func flushToolCalls(partials map[int]*partialCall, emit func(ModelEvent) error) error {
	if len(partials) == 0 {
		return nil
	}
	maxIndex := -1
	for index := range partials {
		if index > maxIndex {
			maxIndex = index
		}
	}
	for i := 0; i <= maxIndex; i++ {
		partial := partials[i]
		if partial == nil {
			continue
		}
		args := partial.args.String()
		if strings.TrimSpace(args) == "" {
			args = "{}"
		}
		var decoded map[string]any
		if err := json.Unmarshal([]byte(args), &decoded); err != nil || decoded == nil {
			return toolSchemaError(partial.name, "模型返回的参数不是 JSON 对象")
		}
		call := &ToolCall{ID: partial.id, Name: partial.name, Arguments: json.RawMessage(args)}
		if err := emit(ModelEvent{Kind: EventToolCall, ToolCall: call}); err != nil {
			return err
		}
	}
	return nil
}

// classifyStatusError 把 HTTP 状态映射为稳定错误码。
func classifyStatusError(status int, body io.Reader) error {
	limited, _ := io.ReadAll(io.LimitReader(body, 4096))
	message := strings.TrimSpace(string(limited))
	if message == "" {
		message = http.StatusText(status)
	}
	switch {
	case status == http.StatusBadRequest || status == http.StatusUnprocessableEntity:
		return &contracts.Error{Code: CodeInvalidRequest, Message: fmt.Sprintf("上游拒绝请求(%d): %s", status, message)}
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return &contracts.Error{Code: "unauthorized", Message: fmt.Sprintf("上游鉴权失败(%d): %s", status, message)}
	case status == http.StatusTooManyRequests:
		return &contracts.Error{Code: CodeRateLimited, Message: fmt.Sprintf("上游限流(%d): %s", status, message), Retryable: true}
	default:
		return &contracts.Error{Code: CodeProviderUnavailable, Message: fmt.Sprintf("上游不可用(%d): %s", status, message), Retryable: true}
	}
}

// classifyTransportError 把网络错误归类为提供方不可用。
func classifyTransportError(err error) error {
	return &contracts.Error{Code: CodeProviderUnavailable, Message: "模型调用失败: " + err.Error(), Retryable: true}
}

// canceledError 保留 context 的错误链，便于 errors.Is 判断。
func canceledError(err error) error {
	return &canceledWrap{err: err}
}

// canceledWrap 同时满足 contracts.Error 语义与 errors.Is(context.Canceled)。
type canceledWrap struct {
	err error
}

func (c *canceledWrap) Error() string { return "模型调用已取消: " + c.err.Error() }
func (c *canceledWrap) Unwrap() error { return c.err }

// As 让 errors.As 能把它当作 *contracts.Error 解析出 CodeCanceled。
func (c *canceledWrap) As(target any) bool {
	if apiErr, ok := target.(**contracts.Error); ok {
		*apiErr = &contracts.Error{Code: CodeCanceled, Message: "模型调用已取消"}
		return true
	}
	return false
}

// mustRaw 序列化附加细节；失败时返回空对象，不阻断主流程。
func mustRaw(value any) json.RawMessage {
	encoded, err := json.Marshal(value)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return encoded
}
