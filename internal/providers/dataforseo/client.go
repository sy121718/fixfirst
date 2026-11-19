// Package dataforseo 实现 DataForSEO 研究客户端与动作映射。
// 凭据只在内存中构造 Basic 认证头，禁止写入日志、错误详情或测试夹具。
package dataforseo

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"mygo-seo/internal/research"
)

// 默认端点与超时。
const (
	// DefaultBaseURL 是 DataForSEO 官方 API 根地址。
	DefaultBaseURL = "https://api.dataforseo.com/"
	// DefaultTimeout 是单次请求超时。
	DefaultTimeout = 30 * time.Second
)

// DataForSEO 任务状态码。
const (
	statusOK          = 20000
	statusNoResults   = 40102
	statusPartial     = 40106
	statusTaskCreated = 20100
	statusTaskInQueue = 40601
	statusTaskHanded  = 40602
)

// Options 配置客户端；BaseURL 可指向本地替身。
type Options struct {
	BaseURL    string
	Login      string
	Password   string
	HTTPClient *http.Client
	Timeout    time.Duration
}

// Client 是 DataForSEO 的最小 HTTP 客户端。
type Client struct {
	baseURL  string
	login    string
	password string
	http     *http.Client
}

// NewClient 创建客户端；缺少凭据时调用会被服务端拒绝，但构造本身不报错。
func NewClient(opts Options) *Client {
	base := opts.BaseURL
	if base == "" {
		base = DefaultBaseURL
	}
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}
	httpClient := opts.HTTPClient
	if httpClient == nil {
		timeout := opts.Timeout
		if timeout <= 0 {
			timeout = DefaultTimeout
		}
		httpClient = &http.Client{Timeout: timeout}
	}
	return &Client{
		baseURL:  base,
		login:    opts.Login,
		password: opts.Password,
		http:     httpClient,
	}
}

// apiTask 是 DataForSEO 响应中的单个任务。
type apiTask struct {
	ID            string           `json:"id"`
	StatusCode    int              `json:"status_code"`
	StatusMessage string           `json:"status_message"`
	Cost          float64          `json:"cost"`
	Result        []map[string]any `json:"result"`
	Data          map[string]any   `json:"data"`
}

// apiResponse 是 DataForSEO 的顶层响应。
type apiResponse struct {
	StatusCode    int       `json:"status_code"`
	StatusMessage string    `json:"status_message"`
	Cost          float64   `json:"cost"`
	Tasks         []apiTask `json:"tasks"`
	TasksError    int       `json:"tasks_error"`
	Version       string    `json:"version"`
}

// do 发送一次请求；传输错误在 POST 时视为结果未知（可能已计费）。
func (c *Client) do(ctx context.Context, method, path string, body any) (*apiResponse, error) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, research.ProviderError(research.CodeProviderError, "dataforseo", "请求编码失败", false)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return nil, research.ProviderError(research.CodeProviderError, "dataforseo", "请求构造失败", false)
	}
	req.Header.Set("authorization", research.BasicAuth(c.login, c.password))
	if body != nil {
		req.Header.Set("content-type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		// 请求可能已被服务端受理并计费，结果未知，交由上层进入 unknown。
		return nil, &research.TransportError{Provider: "dataforseo", Err: err}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		// 读取中断同样意味着结果未知，不重发付费请求。
		return nil, &research.TransportError{Provider: "dataforseo", Err: err}
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, research.ProviderError(research.CodeProviderAuth, "dataforseo", "凭据被拒绝", false)
	case resp.StatusCode == http.StatusTooManyRequests:
		return nil, research.ProviderError(research.CodeProviderRateLimited, "dataforseo", "请求被限流", true)
	case resp.StatusCode >= 500:
		return nil, research.ProviderError(research.CodeProviderError, "dataforseo", "服务端错误", true)
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		return nil, research.ProviderError(research.CodeProviderError, "dataforseo",
			fmt.Sprintf("响应状态 %d", resp.StatusCode), false)
	}
	var parsed apiResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, research.ProviderError(research.CodeProviderError, "dataforseo", "响应不是合法 JSON", false)
	}
	return &parsed, nil
}

// postTask 提交一个付费任务（live 或 queue）。
func (c *Client) postTask(ctx context.Context, path string, task map[string]any) (*apiTask, error) {
	resp, err := c.do(ctx, http.MethodPost, path, []map[string]any{task})
	if err != nil {
		return nil, err
	}
	if len(resp.Tasks) == 0 {
		return nil, research.ProviderError(research.CodeProviderError, "dataforseo", "响应缺少任务", false)
	}
	task1 := &resp.Tasks[0]
	if err := taskError(task1); err != nil {
		return task1, err
	}
	return task1, nil
}

// getTask 免费读取一个已提交任务。
func (c *Client) getTask(ctx context.Context, path string) (*apiTask, error) {
	resp, err := c.do(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	if len(resp.Tasks) == 0 {
		return nil, research.ProviderError(research.CodeProviderError, "dataforseo", "响应缺少任务", false)
	}
	return &resp.Tasks[0], nil
}

// taskError 把任务状态码映射为错误；无结果与部分结果不算错误。
func taskError(task *apiTask) error {
	if task == nil {
		return research.ProviderError(research.CodeProviderError, "dataforseo", "任务为空", false)
	}
	switch {
	case task.StatusCode == statusOK, task.StatusCode == statusNoResults, task.StatusCode == statusPartial:
		return nil
	case task.StatusCode == statusTaskCreated, task.StatusCode == statusTaskInQueue, task.StatusCode == statusTaskHanded:
		return nil
	case task.StatusCode >= 40000:
		retryable := task.StatusCode == 50000 || task.StatusCode == 40101
		return research.ProviderError(research.CodeProviderError, "dataforseo", task.StatusMessage, retryable)
	}
	return nil
}

// costString 把浮点费用格式化为最多 6 位小数的字符串。
func costString(cost float64) string {
	if cost <= 0 {
		// 0 在 DataForSEO 中通常表示没有可用费用信息。
		return ""
	}
	text := fmt.Sprintf("%.6f", cost)
	text = strings.TrimRight(text, "0")
	text = strings.TrimRight(text, ".")
	if text == "" {
		return ""
	}
	return text
}

// firstResult 返回任务的第一条结果，没有则为空 map。
func firstResult(task *apiTask) map[string]any {
	if task == nil || len(task.Result) == 0 || task.Result[0] == nil {
		return map[string]any{}
	}
	return task.Result[0]
}

// items 读取结果中的 items 数组。
func items(result map[string]any) []map[string]any {
	raw, ok := result["items"].([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		if obj, ok := item.(map[string]any); ok {
			out = append(out, obj)
		}
	}
	return out
}

// get 按点路径读取嵌套字段。
func get(value any, path string) any {
	current := value
	for _, key := range strings.Split(path, ".") {
		obj, ok := current.(map[string]any)
		if !ok {
			return nil
		}
		current = obj[key]
	}
	return current
}

// pick 按字段到路径的映射提取一行。
func pick(item any, fields map[string]string) map[string]any {
	row := make(map[string]any, len(fields))
	for name, path := range fields {
		row[name] = get(item, path)
	}
	return row
}
