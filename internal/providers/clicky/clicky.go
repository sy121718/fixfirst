// Package clicky 实现 Clicky 统计 API 的原生只读提供方。
package clicky

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/providers"
)

// DefaultEndpoint 是 Clicky 统计 API 的默认端点。
const DefaultEndpoint = "https://api.clicky.com/api/stats/4"

// 默认返回条目上限与请求超时。
const (
	// DefaultLimit 是每次请求的条目上限。
	DefaultLimit = 1000
	// DefaultTimeout 是单次请求超时。
	DefaultTimeout = 30 * time.Second
)

var (
	siteIDPattern    = regexp.MustCompile(`^\d{1,30}$`)
	sitekeyPattern   = regexp.MustCompile(`^[A-Za-z0-9]{12,64}$`)
	authErrorPattern = regexp.MustCompile(`(?i)sitekey|site id|authenticat|permission`)
)

// Config 配置 Clicky 提供方。零值表示未配置凭据。
type Config struct {
	// Endpoint 覆盖上游端点，测试使用替身。
	Endpoint string
	// SiteID 是 Clicky 的数值站点 ID；与 Sitekey 同时缺失表示缺凭据。
	SiteID string
	// Sitekey 是 Clicky 的站点密钥。
	Sitekey string
	// HTTP 是可注入的 HTTP 客户端。
	HTTP *http.Client
	// Now 是可注入的时钟。
	Now func() time.Time
}

// Clicky 是 Clicky 提供方。
type Clicky struct {
	cfg Config
}

// New 创建 Clicky 提供方。
func New(cfg Config) *Clicky {
	return &Clicky{cfg: cfg}
}

// item 是 Clicky 返回的一个条目。
type item struct {
	Value        any    `json:"value"`
	ValuePercent any    `json:"value_percent"`
	Title        string `json:"title"`
	URL          string `json:"url"`
}

// group 是 Clicky 返回的一组报表。
type group struct {
	Type  string `json:"type"`
	Error string `json:"error"`
	Dates []struct {
		Date  string `json:"date"`
		Items []item `json:"items"`
	} `json:"dates"`
}

// Fetch 读取指定 type 的 Clicky 统计。type 缺省为 pages；
// date 支持具体日期或 last-30-days 等相对范围。
func (c *Clicky) Fetch(ctx context.Context, scope contracts.Scope, input json.RawMessage) (providers.Dataset, error) {
	if err := providers.ValidateSiteScope(scope); err != nil {
		return providers.Dataset{}, err
	}
	siteID := strings.TrimSpace(c.cfg.SiteID)
	sitekey := strings.TrimSpace(c.cfg.Sitekey)
	if siteID == "" || sitekey == "" {
		return providers.DependencyMissing(providers.ClickySource,
			"缺少 Clicky 站点 ID 或 sitekey，请先在连接中心完成 Clicky 连接"), nil
	}
	if !siteIDPattern.MatchString(siteID) {
		return providers.Dataset{}, providers.Error(providers.CodeDependencyMissing,
			"Clicky 站点 ID 必须是数字", false, nil)
	}
	if !sitekeyPattern.MatchString(sitekey) {
		return providers.Dataset{}, providers.Error(providers.CodeDependencyMissing,
			"Clicky sitekey 格式非法", false, nil)
	}
	params, err := providers.DecodeInput(input)
	if err != nil {
		return providers.Dataset{}, err
	}
	var kinds []string
	if raw, ok := params["type"]; ok {
		var single string
		var many []string
		if err := json.Unmarshal(raw, &single); err == nil && single != "" {
			kinds = []string{single}
		} else if err := json.Unmarshal(raw, &many); err == nil && len(many) > 0 {
			kinds = many
		} else {
			return providers.Dataset{}, providers.Error(providers.CodeInvalidInput, "type 必须是字符串或字符串数组", false, nil)
		}
	} else {
		kinds = []string{"pages"}
	}
	date := ""
	if raw, ok := params["date"]; ok {
		if err := json.Unmarshal(raw, &date); err != nil {
			return providers.Dataset{}, providers.Error(providers.CodeInvalidInput, "date 必须是字符串", false, nil)
		}
	}
	limit := DefaultLimit
	if raw, ok := params["limit"]; ok {
		if err := json.Unmarshal(raw, &limit); err != nil || limit <= 0 {
			return providers.Dataset{}, providers.Error(providers.CodeInvalidInput, "limit 必须是正整数", false, nil)
		}
	}

	query := url.Values{}
	query.Set("site_id", siteID)
	query.Set("sitekey", sitekey)
	query.Set("type", strings.Join(kinds, ","))
	query.Set("output", "json")
	query.Set("limit", strconv.Itoa(limit))
	query.Set("app", "seo")
	if date != "" {
		query.Set("date", date)
	}
	endpoint := c.cfg.Endpoint
	if endpoint == "" {
		endpoint = DefaultEndpoint
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?"+query.Encode(), nil)
	if err != nil {
		return providers.Dataset{}, providers.Error(providers.CodeInvalidInput, "构造请求失败", false, nil)
	}
	client := c.cfg.HTTP
	if client == nil {
		client = &http.Client{Timeout: DefaultTimeout}
	}
	resp, err := client.Do(request)
	if err != nil {
		return providers.Dataset{}, providers.ClassifyNetworkError(err, "Clicky")
	}
	defer resp.Body.Close()
	raw, err := providers.ReadLimited(resp.Body, 5<<20)
	if err != nil {
		return providers.Dataset{}, err
	}
	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return providers.Dataset{}, providers.Error(providers.CodeAuthExpired,
				"Clicky 拒绝了站点 ID 或 sitekey", false, nil)
		}
		return providers.Dataset{}, providers.ClassifyHTTPError(resp.StatusCode,
			resp.Header.Get("retry-after"), "Clicky", c.now())
	}
	var groups []group
	if err := json.Unmarshal(raw, &groups); err != nil {
		return providers.Dataset{}, providers.Error(providers.CodeUnavailable, "Clicky 返回了非法数据", false, nil)
	}
	for _, g := range groups {
		if g.Error == "" {
			continue
		}
		if authErrorPattern.MatchString(g.Error) {
			return providers.Dataset{}, providers.Error(providers.CodeAuthExpired,
				"Clicky 拒绝了站点 ID 或 sitekey", false, nil)
		}
		return providers.Dataset{}, providers.Error(providers.CodeUnavailable,
			"Clicky 返回错误: "+truncate(g.Error, 200), false, nil)
	}

	ds := providers.Dataset{
		Source:     providers.ClickySource,
		Dimensions: []string{"value"},
		Status:     contracts.StatusComplete,
		ObservedAt: c.now(),
	}
	for _, g := range groups {
		if g.Type == "" {
			continue
		}
		for _, dateGroup := range g.Dates {
			for _, entry := range dateGroup.Items {
				metrics, ok := clickyMetrics(entry)
				if !ok {
					continue
				}
				if g.Type == "pages" || g.Type == "landing-pages" {
					// 落地页条目以 URL 为键；缺失时保持为空键而不是伪造。
					ds.Rows = append(ds.Rows, providers.Row{
						Keys:    []string{entry.URL},
						Metrics: metrics,
					})
				} else {
					key := entry.Title
					if key == "" {
						key = stringify(entry.Value)
					}
					ds.Rows = append(ds.Rows, providers.Row{Keys: []string{key}, Metrics: metrics})
				}
			}
		}
	}
	if len(ds.Rows) == 0 {
		ds.Status = contracts.StatusEmpty
	}
	return ds, nil
}

func (c *Clicky) now() time.Time {
	if c.cfg.Now != nil {
		return c.cfg.Now()
	}
	return time.Now().UTC()
}

func clickyMetrics(entry item) (map[string]float64, bool) {
	metrics := map[string]float64{}
	if value, ok := toNumber(entry.Value); ok {
		metrics["value"] = value
	}
	if entry.ValuePercent != nil {
		if percent, ok := toNumber(entry.ValuePercent); ok {
			metrics["value_percent"] = percent
		}
	}
	return metrics, len(metrics) > 0
}

func toNumber(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		return parsed, err == nil
	case json.Number:
		parsed, err := typed.Float64()
		return parsed, err == nil
	}
	return 0, false
}

func stringify(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	}
	return ""
}

func truncate(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	return value[:limit]
}
