// Package ahrefs 实现 Ahrefs API v3 研究客户端与动作映射。
// 凭据只保存在内存；错误与日志中不出现密钥。
package ahrefs

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"mygo-seo/internal/research"
)

// 默认端点与超时。
const (
	// DefaultBaseURL 是 Ahrefs API v3 根地址。
	DefaultBaseURL = "https://api.ahrefs.com/v3/"
	// DefaultTimeout 是单次请求超时。
	DefaultTimeout = 30 * time.Second
)

// Options 配置客户端。
type Options struct {
	BaseURL    string
	APIKey     string
	HTTPClient *http.Client
	Timeout    time.Duration
}

// Client 是 Ahrefs 的最小 HTTP 客户端。
type Client struct {
	baseURL string
	apiKey  string
	http    *http.Client
}

// NewClient 创建客户端。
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
	return &Client{baseURL: base, apiKey: opts.APIKey, http: httpClient}
}

// get 发送一次读取请求并解析 JSON。
func (c *Client) get(ctx context.Context, path string, params url.Values) (map[string]any, error) {
	endpoint := c.baseURL + path + "?" + params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, research.ProviderError(research.CodeProviderError, "ahrefs", "请求构造失败", false)
	}
	req.Header.Set("authorization", "Bearer "+c.apiKey)
	req.Header.Set("accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, research.ProviderError(research.CodeProviderError, "ahrefs", "请求失败", true)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, research.ProviderError(research.CodeProviderError, "ahrefs", "响应读取失败", true)
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, research.ProviderError(research.CodeProviderAuth, "ahrefs", "凭据被拒绝", false)
	case resp.StatusCode == http.StatusTooManyRequests:
		return nil, research.ProviderError(research.CodeProviderRateLimited, "ahrefs", "请求被限流", true)
	case resp.StatusCode >= 500:
		return nil, research.ProviderError(research.CodeProviderError, "ahrefs", "服务端错误", true)
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		return nil, research.ProviderError(research.CodeProviderError, "ahrefs",
			fmt.Sprintf("响应状态 %d", resp.StatusCode), false)
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, research.ProviderError(research.CodeProviderError, "ahrefs", "响应不是合法 JSON", false)
	}
	return parsed, nil
}

// rows 读取响应中的数组字段。
func rows(payload map[string]any, key string) []map[string]any {
	raw, ok := payload[key].([]any)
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

// pick 按字段名直接提取一行。
func pick(item map[string]any, fields ...string) map[string]any {
	row := make(map[string]any, len(fields))
	for _, name := range fields {
		row[name] = item[name]
	}
	return row
}

// today 返回 UTC 日期，Ahrefs 的 site-explorer 需要。
func today() string {
	return time.Now().UTC().Format("2006-01-02")
}

// modeParams 把目标与范围转换为 Ahrefs 的 target 与 mode。
func modeParams(req research.Request) (target, mode string) {
	parts := research.ParseTarget(req.Target, req.ScopeMode)
	switch parts.Scope {
	case research.ScopePrefix:
		return parts.Host + parts.Path, "prefix"
	case research.ScopeExact:
		return parts.Host + parts.Path, "exact"
	default:
		return parts.Host, "subdomains"
	}
}

// flattenIntents 把 intents 对象转为空格分隔字符串。
func flattenIntents(row map[string]any) map[string]any {
	obj, ok := row["intents"].(map[string]any)
	if !ok {
		return row
	}
	var names []string
	for name, value := range obj {
		if flag, ok := value.(bool); ok && flag {
			names = append(names, strings.TrimPrefix(name, "is_"))
		}
	}
	row["intents"] = strings.Join(names, " ")
	return row
}
