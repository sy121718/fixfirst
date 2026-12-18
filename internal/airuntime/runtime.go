// Package airuntime 提供不依赖界面的模型工具循环和上下文预算。
package airuntime

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"mygo-seo/internal/ai"
)

// Client 是运行时所需的模型能力。
type Client interface {
	SupportsTools() bool
	ChatDetailed(context.Context, string, string) (ai.ChatResult, error)
	ChatStep(context.Context, []ai.ChatMessage, []ai.ChatToolSpec) (ai.ChatStep, error)
}

// Tool 是调用方显式授权的能力；受保护结果不会被上下文预算裁剪。
type Tool struct {
	Name, Description string
	Parameters        json.RawMessage
	Run               func(context.Context, json.RawMessage) (string, error)
	Protected         bool
}

// Budget 分别限制任务、普通请求、工具调用和最终请求。
type Budget struct {
	TaskTimeout, RequestTimeout, FinalTimeout time.Duration
	ToolCalls, ContextTokens                  int
}

// ToolLog 是单次工具调度的诊断摘要。
type ToolLog struct{ Name, Args, Result, Error string }

// ErrContextBudget 表示不可压缩的上下文已超过预算。
var ErrContextBudget = errors.New("角色上下文超出预算，已停止请求；技能和证据未被裁剪")

// Run 执行工具循环，配额用尽后只允许一次无工具的收尾请求。
func Run(ctx context.Context, client Client, system, user string, tools []Tool, b Budget) (ai.ChatResult, []ToolLog, error) {
	return RunWithImages(ctx, client, system, user, nil, tools, b)
}

// RunWithImages 执行支持多模态图片输入的工具循环。
func RunWithImages(ctx context.Context, client Client, system, user string, images []ai.ChatImage, tools []Tool, b Budget) (ai.ChatResult, []ToolLog, error) {
	ctx, cancel := deadline(ctx, b.TaskTimeout)
	defer cancel()
	messages := []ai.ChatMessage{{Role: "system", Content: system}, {Role: "user", Content: user, Images: images}}
	if (!client.SupportsTools() || len(tools) == 0 || b.ToolCalls <= 0) && len(images) == 0 {
		if _, ok := Compress(messages, nil, nil, b.ContextTokens); !ok {
			return ai.ChatResult{}, nil, ErrContextBudget
		}
		stepCtx, cancel := deadline(ctx, b.finalTimeout())
		defer cancel()
		result, err := client.ChatDetailed(stepCtx, system, user)
		return result, nil, err
	}
	registry := make(map[string]Tool, len(tools))
	specs := make([]ai.ChatToolSpec, 0, len(tools))
	for _, tool := range tools {
		if _, exists := registry[tool.Name]; exists {
			return ai.ChatResult{}, nil, errors.New("工具名称重复")
		}
		registry[tool.Name] = tool
		specs = append(specs, ai.ChatToolSpec{Name: tool.Name, Description: tool.Description, Parameters: tool.Parameters})
	}
	protected := map[int]bool{}
	var logs []ToolLog
	var result ai.ChatResult
	remaining := b.ToolCalls
	for {
		offered, timeout := specs, b.RequestTimeout
		if remaining == 0 {
			offered, timeout = nil, b.finalTimeout()
		}
		compressed, ok := Compress(messages, offered, protected, b.ContextTokens)
		if !ok {
			return ai.ChatResult{}, logs, ErrContextBudget
		}
		messages = compressed
		reqCtx, cancel := deadline(ctx, timeout)
		step, err := client.ChatStep(reqCtx, messages, offered)
		cancel()
		if err != nil {
			return ai.ChatResult{}, logs, err
		}
		if step.Model != "" {
			result.Model = step.Model
		}
		usageAdd(&result.InputTokens, step.InputTokens)
		usageAdd(&result.OutputTokens, step.OutputTokens)
		if len(step.ToolCalls) == 0 {
			result.Text = step.Text
			return result, logs, nil
		}
		if remaining == 0 {
			return ai.ChatResult{}, logs, errors.New("收尾请求未返回最终回答")
		}
		messages = append(messages, ai.ChatMessage{Role: "assistant", Content: step.Text, ToolCalls: step.ToolCalls})
		for _, call := range step.ToolCalls {
			if err := ctx.Err(); err != nil {
				return ai.ChatResult{}, logs, err
			}
			tool, found := registry[call.Name]
			var text string
			var toolErr error
			if remaining == 0 {
				text = "工具配额已用尽，请根据已有资料收尾。"
			} else {
				remaining--
				if !found || tool.Run == nil {
					toolErr = errors.New("工具不在本次授权范围")
				} else {
					text, toolErr = invoke(ctx, tool, call.Arguments)
				}
				log := ToolLog{Name: call.Name, Args: ClipText(strings.TrimSpace(string(call.Arguments)), 300)}
				if toolErr != nil {
					log.Error = toolErr.Error()
					text = "工具执行失败：" + log.Error
				} else if tool.Protected {
					protected[len(messages)] = true
				}
				log.Result = ClipText(text, 2000)
				logs = append(logs, log)
			}
			messages = append(messages, ai.ChatMessage{Role: "tool", ToolCallID: call.ID, Content: text})
		}
	}
}

func invoke(ctx context.Context, tool Tool, args json.RawMessage) (result string, err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("工具执行失败")
		}
	}()
	return tool.Run(ctx, args)
}

func (b Budget) finalTimeout() time.Duration {
	if b.FinalTimeout > 0 {
		return b.FinalTimeout
	}
	return b.RequestTimeout
}

func deadline(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if d <= 0 {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, d)
}

func usageAdd(dst **int, value *int) {
	if value == nil {
		return
	}
	if *dst == nil {
		n := *value
		*dst = &n
		return
	}
	**dst += *value
}

// EstimateTokens 估算本地上下文使用量，非 ASCII 字符单独计数。
func EstimateTokens(text string) int {
	ascii, other := 0, 0
	for _, r := range text {
		if r < 128 {
			ascii++
		} else {
			other++
		}
	}
	return (ascii+3)/4 + other + 1
}

func messagesTokens(messages []ai.ChatMessage, specs []ai.ChatToolSpec) int {
	total := 0
	for _, message := range messages {
		total += EstimateTokens(message.Content) + EstimateTokens(message.ToolCallID) + 8
		for _, call := range message.ToolCalls {
			total += EstimateTokens(call.Name) + EstimateTokens(string(call.Arguments)) + 8
		}
	}
	data, _ := json.Marshal(specs)
	return total + EstimateTokens(string(data))
}

// Compress 从最旧的临时工具结果开始缩减，不改动规则、事实或调用关联。
func Compress(messages []ai.ChatMessage, specs []ai.ChatToolSpec, protected map[int]bool, budget int) ([]ai.ChatMessage, bool) {
	if budget <= 0 || messagesTokens(messages, specs) <= budget {
		return messages, true
	}
	compressed := append([]ai.ChatMessage(nil), messages...)
	const suffix = "\n（已按上下文预算压缩）"
	for _, limit := range []int{1200, 300, 80} {
		for i, original := range messages {
			if original.Role != "tool" || protected[i] || len(compressed[i].Content) <= limit+len(suffix) {
				continue
			}
			compressed[i].Content = ClipText(original.Content, limit) + suffix
			if messagesTokens(compressed, specs) <= budget {
				return compressed, true
			}
		}
	}
	return compressed, false
}

// ClipText 按字节限制文本，并保留完整的 UTF-8 字符。
func ClipText(text string, max int) string {
	if len(text) <= max {
		return text
	}
	for max > 0 && !utf8.RuneStart(text[max]) {
		max--
	}
	return text[:max] + "…"
}
