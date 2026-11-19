// Package simpleanalytics 实现 Simple Analytics Stats API 的原生只读提供方。
package simpleanalytics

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

// 默认端点、返回上限与超时。
const (
	// DefaultOrigin 是 Simple Analytics 的默认源站。
	DefaultOrigin = "https://simpleanalytics.com"
	// DefaultLimit 是上游单次列表返回上限；不提供分页。
	DefaultLimit = 1000
	// DefaultTimeout 是单次请求超时。
	DefaultTimeout = 20 * time.Second
)

var keyPattern = regexp.MustCompile(`^sa_api_key_[A-Za-z0-9_-]{8,120}$`)

// Config 配置 Simple Analytics 提供方。零值表示未配置凭据。
type Config struct {
	// Origin 覆盖上游源站，测试使用替身。
	Origin string
	// APIKey 是 sa_api_key_ 前缀的接口密钥；为空表示缺凭据。
	APIKey string
	// HTTP 是可注入的 HTTP 客户端。
	HTTP *http.Client
	// Now 是可注入的时钟。
	Now func() time.Time
}

// SimpleAnalytics 是 Simple Analytics 提供方。
type SimpleAnalytics struct {
	cfg Config
}

// New 创建 Simple Analytics 提供方。
func New(cfg Config) *SimpleAnalytics {
	return &SimpleAnalytics{cfg: cfg}
}

// row 是上游列表项。
type row struct {
	Value     string  `json:"value"`
	Pageviews float64 `json:"pageviews"`
	Visitors  float64 `json:"visitors"`
}

// response 是上游 JSON 响应。
type response struct {
	OK         bool            `json:"ok"`
	Error      string          `json:"error"`
	Hostname   string          `json:"hostname"`
	Timezone   string          `json:"timezone"`
	Pageviews  *float64        `json:"pageviews"`
	Visitors   *float64        `json:"visitors"`
	Pages      []row           `json:"pages"`
	Referrers  []row           `json:"referrers"`
	UtmSources []row           `json:"utm_sources"`
	Visits     json.RawMessage `json:"visits"`
}

// Fetch 读取某网站某个日期范围的统计；fields 缺省为 pages。
func (s *SimpleAnalytics) Fetch(ctx context.Context, scope contracts.Scope, input json.RawMessage) (providers.Dataset, error) {
	if err := providers.ValidateSiteScope(scope); err != nil {
		return providers.Dataset{}, err
	}
	key := strings.TrimSpace(s.cfg.APIKey)
	if key == "" {
		return providers.DependencyMissing(providers.SimpleAnalyticsSource,
			"缺少 Simple Analytics API key，请先在连接中心完成连接"), nil
	}
	if !keyPattern.MatchString(key) {
		return providers.Dataset{}, providers.Error(providers.CodeDependencyMissing,
			"Simple Analytics API key 必须以 sa_api_key_ 开头", false, nil)
	}
	params, err := providers.DecodeInput(input)
	if err != nil {
		return providers.Dataset{}, err
	}
	var hostname string
	if raw, ok := params["hostname"]; ok {
		if err := json.Unmarshal(raw, &hostname); err != nil || strings.TrimSpace(hostname) == "" {
			return providers.Dataset{}, providers.Error(providers.CodeInvalidInput, "hostname 必须是非空字符串", false, nil)
		}
	} else {
		return providers.Dataset{}, providers.Error(providers.CodeInvalidInput,
			"Simple Analytics 需要 hostname", false, nil)
	}
	hostname = strings.TrimSpace(hostname)
	var startDate, endDate string
	if raw, ok := params["startDate"]; ok {
		if err := json.Unmarshal(raw, &startDate); err != nil {
			return providers.Dataset{}, providers.Error(providers.CodeInvalidInput, "startDate 必须是字符串", false, nil)
		}
	}
	if raw, ok := params["endDate"]; ok {
		if err := json.Unmarshal(raw, &endDate); err != nil {
			return providers.Dataset{}, providers.Error(providers.CodeInvalidInput, "endDate 必须是字符串", false, nil)
		}
	}
	// 上游按网站自身时区解释日期；默认窗口只做日期运算，不依赖本地时区。
	rng, err := providers.ResolveRange(startDate, endDate, 28, s.now(), time.UTC)
	if err != nil {
		return providers.Dataset{}, err
	}
	fields := []string{"pages", "referrers", "utm_sources"}
	if raw, ok := params["fields"]; ok {
		var requested []string
		if err := json.Unmarshal(raw, &requested); err != nil || len(requested) == 0 {
			return providers.Dataset{}, providers.Error(providers.CodeInvalidInput, "fields 必须是非空字符串数组", false, nil)
		}
		fields = requested
	}

	query := url.Values{}
	query.Set("version", "6")
	query.Set("info", "false")
	query.Set("start", rng.StartDate)
	query.Set("end", rng.EndDate)
	query.Set("fields", strings.Join(fields, ","))
	query.Set("limit", strconv.Itoa(DefaultLimit))
	origin := s.cfg.Origin
	if origin == "" {
		origin = DefaultOrigin
	}
	endpoint := strings.TrimSuffix(origin, "/") + "/" + url.PathEscape(hostname) + ".json?" + query.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return providers.Dataset{}, providers.Error(providers.CodeInvalidInput, "构造请求失败", false, nil)
	}
	request.Header.Set("Api-Key", key)
	request.Header.Set("accept", "application/json")
	client := s.cfg.HTTP
	if client == nil {
		client = &http.Client{Timeout: DefaultTimeout}
	}
	resp, err := client.Do(request)
	if err != nil {
		return providers.Dataset{}, providers.ClassifyNetworkError(err, "Simple Analytics")
	}
	defer resp.Body.Close()
	raw, err := providers.ReadLimited(resp.Body, 5<<20)
	if err != nil {
		return providers.Dataset{}, err
	}
	if resp.StatusCode != http.StatusOK {
		switch resp.StatusCode {
		case http.StatusNotFound:
			return providers.Dataset{}, providers.Error(providers.CodeNotFound,
				"Simple Analytics 找不到该网站", false, nil)
		case http.StatusUnauthorized, http.StatusForbidden, http.StatusLocked:
			return providers.Dataset{}, providers.Error(providers.CodeAuthExpired,
				"Simple Analytics 拒绝了 API key 或该网站的接口权限", false, nil)
		case http.StatusBadRequest:
			var body response
			_ = json.Unmarshal(raw, &body)
			if strings.Contains(strings.ToLower(body.Error), "api-key") ||
				strings.Contains(strings.ToLower(body.Error), "authori") {
				return providers.Dataset{}, providers.Error(providers.CodeAuthExpired,
					"Simple Analytics 拒绝了 API key", false, nil)
			}
		}
		return providers.Dataset{}, providers.ClassifyHTTPError(resp.StatusCode,
			resp.Header.Get("retry-after"), "Simple Analytics", s.now())
	}
	var body response
	if err := json.Unmarshal(raw, &body); err != nil {
		return providers.Dataset{}, providers.Error(providers.CodeUnavailable, "Simple Analytics 返回了非法 JSON", false, nil)
	}
	if !body.OK {
		return providers.Dataset{}, providers.Error(providers.CodeUnavailable,
			"Simple Analytics 返回错误: "+body.Error, false, nil)
	}

	ds := providers.Dataset{
		Source:     providers.SimpleAnalyticsSource,
		Range:      rng,
		Dimensions: []string{"value"},
		Status:     contracts.StatusComplete,
		ObservedAt: s.now(),
	}
	// 总量存在时才写入；上游缺失时保持 nil，而不是补 0。
	var totals map[string]float64
	if body.Pageviews != nil {
		if totals == nil {
			totals = map[string]float64{}
		}
		totals["pageviews"] = *body.Pageviews
	}
	if body.Visitors != nil {
		if totals == nil {
			totals = map[string]float64{}
		}
		totals["visitors"] = *body.Visitors
	}
	if totals != nil {
		ds.Rows = append(ds.Rows, providers.Row{Keys: []string{"total"}, Metrics: totals})
	}
	lists := map[string][]row{
		"pages":       body.Pages,
		"referrers":   body.Referrers,
		"utm_sources": body.UtmSources,
	}
	truncated := false
	for _, field := range fields {
		entries, ok := lists[field]
		if !ok {
			continue
		}
		if len(entries) >= DefaultLimit {
			truncated = true
		}
		for _, entry := range entries {
			if entry.Value == "" {
				continue
			}
			ds.Rows = append(ds.Rows, providers.Row{
				Keys: []string{entry.Value},
				Metrics: map[string]float64{
					"pageviews": entry.Pageviews,
					"visitors":  entry.Visitors,
				},
			})
		}
	}
	if truncated {
		ds.Status = contracts.StatusPartial
		ds.Warnings = append(ds.Warnings,
			"Simple Analytics 不提供分页，列表达到上限时可能缺少后续行")
	}
	if len(ds.Rows) == 0 {
		ds.Status = contracts.StatusEmpty
	}
	return ds, nil
}

func (s *SimpleAnalytics) now() time.Time {
	if s.cfg.Now != nil {
		return s.cfg.Now()
	}
	return time.Now().UTC()
}
