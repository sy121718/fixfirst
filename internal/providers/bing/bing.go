// Package bing 实现 Bing Webmaster Tools 的原生只读提供方。
package bing

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/providers"
)

// DefaultBaseURL 是 Bing Webmaster JSON API 的默认基址。
const DefaultBaseURL = "https://ssl.bing.com/webmaster/api.svc/json"

// Config 配置 Bing Webmaster 提供方。零值表示未配置凭据。
type Config struct {
	// BaseURL 覆盖上游基址，测试使用替身。
	BaseURL string
	// APIKey 是 Bing Webmaster 的 API key；为空表示缺凭据。
	APIKey string
	// HTTP 是可注入的 HTTP 客户端。
	HTTP *http.Client
	// Now 是可注入的时钟。
	Now func() time.Time
}

// Bing 是 Bing Webmaster 提供方。
type Bing struct {
	cfg Config
}

// New 创建 Bing 提供方。
func New(cfg Config) *Bing {
	return &Bing{cfg: cfg}
}

// Fetch 按 kind 读取 Bing：traffic、queries、pages、page-queries、sites。
// 返回的 Date 是 Bing 的周分组日期，position 缺失时保持 nil 语义（不写 0）。
func (b *Bing) Fetch(ctx context.Context, scope contracts.Scope, input json.RawMessage) (providers.Dataset, error) {
	if err := providers.ValidateSiteScope(scope); err != nil {
		return providers.Dataset{}, err
	}
	if b.cfg.APIKey == "" {
		return providers.DependencyMissing(providers.BingSource,
			"缺少 Bing Webmaster API key，请先在连接中心完成 Bing 连接"), nil
	}
	params, err := providers.DecodeInput(input)
	if err != nil {
		return providers.Dataset{}, err
	}
	now := b.now()
	var kind string
	if raw, ok := params["kind"]; ok {
		if err := json.Unmarshal(raw, &kind); err != nil || kind == "" {
			return providers.Dataset{}, providers.Error(providers.CodeInvalidInput, "kind 必须是非空字符串", false, nil)
		}
	} else {
		kind = "traffic"
	}
	siteURL, err := b.siteURL(params)
	if err != nil {
		return providers.Dataset{}, err
	}

	switch kind {
	case "traffic":
		return b.fetchTraffic(ctx, siteURL, now)
	case "queries", "pages", "page-queries":
		return b.fetchRows(ctx, kind, params, siteURL, now)
	case "sites":
		return b.fetchSites(ctx, now)
	default:
		return providers.Dataset{}, providers.Error(providers.CodeInvalidInput,
			"不支持的 Bing 读取类型: "+kind, false, map[string]any{"kind": kind})
	}
}

func (b *Bing) now() time.Time {
	if b.cfg.Now != nil {
		return b.cfg.Now()
	}
	return time.Now().UTC()
}

func (b *Bing) client() *http.Client {
	if b.cfg.HTTP != nil {
		return b.cfg.HTTP
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func (b *Bing) baseURL() string {
	if b.cfg.BaseURL != "" {
		return strings.TrimSuffix(b.cfg.BaseURL, "/")
	}
	return DefaultBaseURL
}

func (b *Bing) siteURL(params map[string]json.RawMessage) (string, error) {
	raw, ok := params["siteUrl"]
	if !ok {
		return "", providers.Error(providers.CodeInvalidInput, "Bing 需要 siteUrl", false, nil)
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil || strings.TrimSpace(value) == "" {
		return "", providers.Error(providers.CodeInvalidInput, "siteUrl 必须是非空字符串", false, nil)
	}
	return strings.TrimSpace(value), nil
}

// call 读取一个 Bing Webmaster 方法并解包 "d" 字段。
func (b *Bing) call(ctx context.Context, method string, query url.Values) (json.RawMessage, error) {
	query.Set("apikey", b.cfg.APIKey)
	endpoint := fmt.Sprintf("%s/%s?%s", b.baseURL(), method, query.Encode())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, providers.Error(providers.CodeInvalidInput, "构造请求失败", false, nil)
	}
	req.Header.Set("accept", "application/json")
	resp, err := b.client().Do(req)
	if err != nil {
		return nil, providers.ClassifyNetworkError(err, "Bing Webmaster")
	}
	defer resp.Body.Close()
	raw, err := providers.ReadLimited(resp.Body, 8<<20)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		detail := strings.ToLower(string(raw))
		if resp.StatusCode == http.StatusUnauthorized || strings.Contains(detail, "invalidapikey") {
			return nil, providers.Error(providers.CodeAuthExpired,
				"Bing Webmaster 拒绝了 API key，请重新连接", false, nil)
		}
		if resp.StatusCode == http.StatusForbidden || strings.Contains(detail, "notauthorized") {
			return nil, providers.Error(providers.CodeAccessDenied,
				"Bing Webmaster 拒绝访问该站点，需在连接的 Bing 账号中验证站点", false, nil)
		}
		if strings.Contains(detail, "throttleip") {
			return nil, providers.Error(providers.CodeRateLimited,
				"Bing Webmaster 限制了当前网络（ThrottleIP）", true, nil)
		}
		if resp.StatusCode == http.StatusTooManyRequests || strings.Contains(detail, "throttle") {
			return nil, providers.Error(providers.CodeRateLimited,
				"Bing Webmaster 正在限流，请稍后再试", true, nil)
		}
		return nil, providers.ClassifyHTTPError(resp.StatusCode,
			resp.Header.Get("retry-after"), "Bing Webmaster", b.now())
	}
	var envelope struct {
		D json.RawMessage `json:"d"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, providers.Error(providers.CodeUnavailable, "Bing Webmaster 返回了非法 JSON", false, nil)
	}
	return envelope.D, nil
}

// legacyDate 匹配 .NET 的 "/Date(1700000000000)/" 形式。
var legacyDate = regexp.MustCompile(`^/Date\((-?\d+)(?:[+-]\d{4})?\)/$`)

// parseDay 解析 Bing 日期为 YYYY-MM-DD。
func parseDay(value any) (string, bool) {
	text, ok := value.(string)
	if !ok {
		return "", false
	}
	var parsed time.Time
	if match := legacyDate.FindStringSubmatch(text); match != nil {
		millis, err := strconv.ParseInt(match[1], 10, 64)
		if err != nil {
			return "", false
		}
		parsed = time.UnixMilli(millis).UTC()
	} else {
		candidate, err := time.Parse(time.RFC3339, text)
		if err != nil {
			candidate, err = time.Parse("2006-01-02", text)
		}
		if err != nil {
			return "", false
		}
		parsed = candidate
	}
	return parsed.UTC().Format("2006-01-02"), true
}

// number 只在值是有限非负数时返回。
func number(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		if typed >= 0 {
			return typed, true
		}
	case int:
		if typed >= 0 {
			return float64(typed), true
		}
	case json.Number:
		if parsed, err := typed.Float64(); err == nil && parsed >= 0 {
			return parsed, true
		}
	}
	return 0, false
}

func (b *Bing) fetchTraffic(ctx context.Context, siteURL string, now time.Time) (providers.Dataset, error) {
	query := url.Values{"siteUrl": {siteURL}}
	data, err := b.call(ctx, "GetRankAndTrafficStats", query)
	if err != nil {
		return providers.Dataset{}, err
	}
	items, err := decodeList(data, "traffic list")
	if err != nil {
		return providers.Dataset{}, err
	}
	ds := providers.Dataset{
		Source:     providers.BingSource,
		Dimensions: []string{"date"},
		Status:     contracts.StatusComplete,
		ObservedAt: now,
	}
	invalid := 0
	for _, item := range items {
		date, ok := parseDay(item["Date"])
		clicks, hasClicks := number(item["Clicks"])
		impressions, hasImpressions := number(item["Impressions"])
		if !ok || !hasClicks || !hasImpressions {
			invalid++
			continue
		}
		ds.Rows = append(ds.Rows, providers.Row{
			Keys:    []string{date},
			Metrics: map[string]float64{"clicks": clicks, "impressions": impressions},
		})
	}
	sort.Slice(ds.Rows, func(i, j int) bool { return ds.Rows[i].Keys[0] < ds.Rows[j].Keys[0] })
	finish(&ds, invalid)
	return ds, nil
}

func (b *Bing) fetchRows(ctx context.Context, kind string, params map[string]json.RawMessage,
	siteURL string, now time.Time) (providers.Dataset, error) {
	query := url.Values{"siteUrl": {siteURL}}
	method := "GetQueryStats"
	dimension := "query"
	if kind == "pages" {
		method = "GetPageStats"
		dimension = "page"
	}
	if kind == "page-queries" {
		raw, ok := params["page"]
		if !ok {
			return providers.Dataset{}, providers.Error(providers.CodeInvalidInput, "page-queries 需要 page", false, nil)
		}
		var page string
		if err := json.Unmarshal(raw, &page); err != nil || page == "" {
			return providers.Dataset{}, providers.Error(providers.CodeInvalidInput, "page 必须是非空字符串", false, nil)
		}
		method = "GetPageQueryStats"
		dimension = "query"
		query.Set("page", page)
	}
	data, err := b.call(ctx, method, query)
	if err != nil {
		return providers.Dataset{}, err
	}
	items, err := decodeList(data, "row list")
	if err != nil {
		return providers.Dataset{}, err
	}
	ds := providers.Dataset{
		Source:     providers.BingSource,
		Dimensions: []string{"date", dimension},
		Status:     contracts.StatusComplete,
		ObservedAt: now,
	}
	invalid := 0
	for _, item := range items {
		date, okDate := parseDay(item["Date"])
		key, _ := item["Query"].(string)
		key = strings.TrimSpace(key)
		clicks, okClicks := number(item["Clicks"])
		impressions, okImpressions := number(item["Impressions"])
		if !okDate || key == "" || !okClicks || !okImpressions {
			invalid++
			continue
		}
		metrics := map[string]float64{"clicks": clicks, "impressions": impressions}
		if position, ok := number(item["AvgImpressionPosition"]); ok {
			metrics["position"] = position
		}
		ds.Rows = append(ds.Rows, providers.Row{Keys: []string{date, key}, Metrics: metrics})
	}
	sort.Slice(ds.Rows, func(i, j int) bool {
		if ds.Rows[i].Keys[0] != ds.Rows[j].Keys[0] {
			return ds.Rows[i].Keys[0] < ds.Rows[j].Keys[0]
		}
		return ds.Rows[i].Keys[1] < ds.Rows[j].Keys[1]
	})
	finish(&ds, invalid)
	return ds, nil
}

func (b *Bing) fetchSites(ctx context.Context, now time.Time) (providers.Dataset, error) {
	data, err := b.call(ctx, "GetUserSites", url.Values{})
	if err != nil {
		return providers.Dataset{}, err
	}
	items, err := decodeList(data, "site list")
	if err != nil {
		return providers.Dataset{}, err
	}
	ds := providers.Dataset{
		Source:     providers.BingSource,
		Dimensions: []string{"url"},
		Status:     contracts.StatusComplete,
		ObservedAt: now,
	}
	for _, item := range items {
		value, _ := item["Url"].(string)
		if strings.TrimSpace(value) == "" {
			continue
		}
		ds.Rows = append(ds.Rows, providers.Row{Keys: []string{value}})
	}
	sort.Slice(ds.Rows, func(i, j int) bool { return ds.Rows[i].Keys[0] < ds.Rows[j].Keys[0] })
	if len(ds.Rows) == 0 {
		ds.Status = contracts.StatusEmpty
	}
	return ds, nil
}

func decodeList(data json.RawMessage, label string) ([]map[string]any, error) {
	if len(data) == 0 || string(data) == "null" {
		return nil, nil
	}
	var items []map[string]any
	if err := json.Unmarshal(data, &items); err != nil {
		return nil, providers.Error(providers.CodeUnavailable, "Bing Webmaster 返回了非法的 "+label, false, nil)
	}
	return items, nil
}

// finish 根据无效行与空结果设置状态与警告。
func finish(ds *providers.Dataset, invalid int) {
	if len(ds.Rows) == 0 {
		ds.Status = contracts.StatusEmpty
		return
	}
	if invalid > 0 {
		ds.Status = contracts.StatusPartial
		ds.Warnings = append(ds.Warnings,
			fmt.Sprintf("%d 行缺少必需字段被跳过，缺失不等于 0", invalid))
	}
}
