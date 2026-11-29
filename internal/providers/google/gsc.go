// Package google 实现 Google Search Console 与 Google Analytics 4 的原生只读提供方。
package google

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/providers"
)

// 默认上游端点。
const (
	// DefaultGSCBaseURL 是 Search Console Search Analytics 的默认基址。
	DefaultGSCBaseURL = "https://www.googleapis.com/webmasters/v3"
	// DefaultInspectionURL 是 URL Inspection 的只读端点。
	DefaultInspectionURL = "https://searchconsole.googleapis.com/v1/urlInspection/index:inspect"
	// DefaultGA4BaseURL 是 Google Analytics Data API 的默认基址。
	DefaultGA4BaseURL = "https://analyticsdata.googleapis.com"
	// DefaultGSCPageSize 是 Search Analytics 单页行数上限。
	DefaultGSCPageSize = 25000
	// DefaultGA4PageSize 是 GA4 单次 runReport 的行数上限。
	DefaultGA4PageSize = 1000
	// DefaultGA4Limit 是固定 landing-pages 行为的上游行数上限。
	DefaultGA4Limit = 1000
)

// GSCConfig 配置 Search Console 提供方。零值表示未配置凭据。
type GSCConfig struct {
	// BaseURL 覆盖 Search Analytics 基址，测试使用替身。
	BaseURL string
	// InspectionURL 覆盖 URL Inspection 端点。
	InspectionURL string
	// Property 是连接的固定 Search Console 属性，例如 sc-domain:example.com。
	Property string
	// TokenStore 提供连接级访问令牌；为空表示缺凭据。
	TokenStore providers.TokenStore
	// ConnectionID 是 provider_connections 主键。
	ConnectionID int64
	// HTTP 是可注入的 HTTP 客户端。
	HTTP *http.Client
	// Now 是可注入的时钟。
	Now func() time.Time
	// Location 是报表日期时区，默认 America/Los_Angeles。
	Location *time.Location
	// PageSize 是单页行数，默认 25000。
	PageSize int
	// SitesURL 覆盖属性列表端点，测试使用替身。
	SitesURL string
}

// GSC 是 Search Console 提供方。
type GSC struct {
	cfg GSCConfig
}

// NewGSC 创建 Search Console 提供方。
func NewGSC(cfg GSCConfig) *GSC {
	return &GSC{cfg: cfg}
}

// SearchAnalyticsRow 是 Search Analytics 的上游行。
type SearchAnalyticsRow struct {
	Keys        []string `json:"keys"`
	Clicks      *float64 `json:"clicks"`
	Impressions *float64 `json:"impressions"`
	CTR         *float64 `json:"ctr"`
	Position    *float64 `json:"position"`
}

// Fetch 按 kind 读取 Search Analytics 或 URL Inspection。
// kind 缺省为 search；inspection 为只读状态查询。
func (g *GSC) Fetch(ctx context.Context, scope contracts.Scope, input json.RawMessage) (providers.Dataset, error) {
	if err := providers.ValidateSiteScope(scope); err != nil {
		return providers.Dataset{}, err
	}
	if g.cfg.TokenStore == nil {
		return providers.DependencyMissing(providers.GSCSource,
			"缺少 Search Console 连接，请先完成 Google 授权"), nil
	}
	params, err := providers.DecodeInput(input)
	if err != nil {
		return providers.Dataset{}, err
	}
	now := g.now()
	var kind string
	if raw, ok := params["kind"]; ok {
		if err := json.Unmarshal(raw, &kind); err != nil {
			return providers.Dataset{}, providers.Error(providers.CodeInvalidInput, "kind 必须是字符串", false, nil)
		}
	}
	switch kind {
	case "", "search":
		return g.fetchSearch(ctx, params, now)
	case "inspection":
		return g.fetchInspection(ctx, params, now)
	default:
		return providers.Dataset{}, providers.Error(providers.CodeInvalidInput,
			"不支持的 GSC 读取类型: "+kind, false, map[string]any{"kind": kind})
	}
}

func (g *GSC) now() time.Time {
	if g.cfg.Now != nil {
		return g.cfg.Now()
	}
	return time.Now().UTC()
}

func (g *GSC) location() *time.Location {
	if g.cfg.Location != nil {
		return g.cfg.Location
	}
	return providers.GoogleLocation()
}

func (g *GSC) client() *http.Client {
	if g.cfg.HTTP != nil {
		return g.cfg.HTTP
	}
	return &http.Client{Timeout: 60 * time.Second}
}

func (g *GSC) baseURL() string {
	if g.cfg.BaseURL != "" {
		return strings.TrimSuffix(g.cfg.BaseURL, "/")
	}
	return DefaultGSCBaseURL
}

// searchRequest 是 Search Analytics 请求体。
type searchRequest struct {
	StartDate       string              `json:"startDate"`
	EndDate         string              `json:"endDate"`
	Dimensions      []string            `json:"dimensions,omitempty"`
	Type            string              `json:"type,omitempty"`
	DataState       string              `json:"dataState,omitempty"`
	AggregationType string              `json:"aggregationType,omitempty"`
	RowLimit        int                 `json:"rowLimit"`
	StartRow        int                 `json:"startRow"`
	FilterGroups    []searchFilterGroup `json:"dimensionFilterGroups,omitempty"`
}

type searchFilterGroup struct {
	GroupType string         `json:"groupType"`
	Filters   []searchFilter `json:"filters"`
}

type searchFilter struct {
	Dimension  string `json:"dimension"`
	Operator   string `json:"operator"`
	Expression string `json:"expression"`
}

// SearchDetailLimit 是本站单次明细采集的原始行数上限，不是 Google 可报告的总行数。
const SearchDetailLimit = 25000

// SearchDetailRequest 固定一次明细采集的属性、实际日期和可选交叉维度过滤。
// 精确过滤值按原文发送，不改大小写、URL 或空格。
type SearchDetailRequest struct {
	Property                           string
	Range                              providers.DateRange
	Dimension, FilterDimension, Filter string
}

// Validate 只接受已确定的日期和 query/page 两种维度，禁止无值过滤或同维度下钻。
func (q SearchDetailRequest) Validate() error {
	if strings.TrimSpace(q.Property) == "" || q.Range.StartDate == "" || q.Range.EndDate == "" {
		return providers.Error(providers.CodeInvalidInput, "搜索明细需要完整属性和明确的起止日期", false, nil)
	}
	if _, err := providers.ResolveRange(q.Range.StartDate, q.Range.EndDate, 0, time.Time{}, nil); err != nil {
		return err
	}
	validDimension := func(d string) bool { return d == "query" || d == "page" }
	if !validDimension(q.Dimension) || (q.FilterDimension == "") != (q.Filter == "") ||
		(q.FilterDimension != "" && (!validDimension(q.FilterDimension) || q.FilterDimension == q.Dimension)) {
		return providers.Error(providers.CodeInvalidInput, "搜索明细仅支持 query/page 及其反向精确过滤", false, nil)
	}
	return nil
}

// WalkSearchDetail 在同一授权和窗口分批读取明细，返回是否确因本机上限截断。
// 短页即停止；恰好满额时仅多探测一行，不把探测行交给调用方。
func (g *GSC) WalkSearchDetail(ctx context.Context, scope contracts.Scope, q SearchDetailRequest, visit func([]SearchAnalyticsRow)) (bool, error) {
	if err := providers.ValidateSiteScope(scope); err != nil {
		return false, err
	}
	if err := q.Validate(); err != nil {
		return false, err
	}
	if g.cfg.Property != "" && g.cfg.Property != q.Property {
		return false, providers.Error(providers.CodeWrongProperty, "明细属性与连接属性不一致", false, nil)
	}
	if g.cfg.TokenStore == nil {
		return false, providers.Error(providers.CodeDependencyMissing, "明细读取需要 Google 授权", false, nil)
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	token, err := g.cfg.TokenStore.AccessToken(ctx, g.cfg.ConnectionID)
	if err != nil {
		return false, err
	}
	endpoint := fmt.Sprintf("%s/sites/%s/searchAnalytics/query", g.baseURL(), url.PathEscape(q.Property))
	body := searchRequest{StartDate: q.Range.StartDate, EndDate: q.Range.EndDate, Dimensions: []string{q.Dimension}, Type: "web", DataState: "final", AggregationType: "auto"}
	if q.FilterDimension != "" {
		body.FilterGroups = []searchFilterGroup{{GroupType: "and", Filters: []searchFilter{{Dimension: q.FilterDimension, Operator: "equals", Expression: q.Filter}}}}
	}
	pageSize := 1000
	if g.cfg.PageSize > 0 {
		pageSize = min(pageSize, g.cfg.PageSize)
	}
	for {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		body.RowLimit = min(pageSize, SearchDetailLimit-body.StartRow)
		probe := body.RowLimit == 0
		if probe {
			body.RowLimit = 1
		}
		var page *struct {
			Rows []SearchAnalyticsRow `json:"rows"`
		}
		if err := g.postJSON(ctx, endpoint, token, body, &page); err != nil {
			return false, err
		}
		if page == nil || len(page.Rows) > body.RowLimit {
			return false, providers.Error(providers.CodeUnavailable, "Search Console 明细分页响应异常", false, nil)
		}
		if probe {
			return len(page.Rows) != 0, nil
		}
		for _, row := range page.Rows {
			if len(row.Keys) != 1 || row.Keys[0] == "" {
				return false, providers.Error(providers.CodeUnavailable, "Search Console 明细行缺少所请求的维度值", false, nil)
			}
		}
		visit(page.Rows)
		if len(page.Rows) < body.RowLimit {
			return false, nil
		}
		body.StartRow += len(page.Rows)
	}
}

func (g *GSC) fetchSearch(ctx context.Context, params map[string]json.RawMessage, now time.Time) (providers.Dataset, error) {
	property, err := g.resolveProperty(params)
	if err != nil {
		return providers.Dataset{}, err
	}
	rng, err := g.resolveRange(params, now)
	if err != nil {
		return providers.Dataset{}, err
	}
	var dimensions []string
	if raw, ok := params["dimensions"]; ok {
		if err := json.Unmarshal(raw, &dimensions); err != nil || len(dimensions) == 0 {
			return providers.Dataset{}, providers.Error(providers.CodeInvalidInput, "dimensions 必须是非空字符串数组", false, nil)
		}
	} else {
		dimensions = []string{"query", "page"}
	}
	// searchType 直接透传（无枚举白名单），当前仅使用 web/image 等标准报告类型。
	// 生成式 AI 报告（AI Overviews / AI Mode）尚未接入：Google 自 2026-08-31 全球全量提供，
	// 只有 impressions、无 clicks，且数据已计入总体报告，接入时需单独命名并提示重复计数，
	// 在此之前不伪造 AI 展示数据，也不把启发式查询形态伪装成官方 AI 类型。
	var searchType string
	if raw, ok := params["type"]; ok {
		if err := json.Unmarshal(raw, &searchType); err != nil || searchType == "" {
			return providers.Dataset{}, providers.Error(providers.CodeInvalidInput, "type 必须是非空字符串", false, nil)
		}
	} else {
		searchType = "web"
	}
	rowLimit := 0
	if raw, ok := params["rowLimit"]; ok {
		if err := json.Unmarshal(raw, &rowLimit); err != nil || rowLimit <= 0 {
			return providers.Dataset{}, providers.Error(providers.CodeInvalidInput, "rowLimit 必须是正整数", false, nil)
		}
	}
	pageSize := g.cfg.PageSize
	if pageSize <= 0 {
		pageSize = DefaultGSCPageSize
	}

	token, err := g.cfg.TokenStore.AccessToken(ctx, g.cfg.ConnectionID)
	if err != nil {
		return providers.Dataset{}, err
	}
	endpoint := fmt.Sprintf("%s/sites/%s/searchAnalytics/query",
		g.baseURL(), url.PathEscape(property))

	var rows []SearchAnalyticsRow
	startRow := 0
	for {
		limit := pageSize
		if rowLimit > 0 && rowLimit-len(rows) < limit {
			limit = rowLimit - len(rows)
		}
		if limit <= 0 {
			break
		}
		body := searchRequest{
			StartDate:       rng.StartDate,
			EndDate:         rng.EndDate,
			Dimensions:      dimensions,
			Type:            searchType,
			DataState:       "final",
			AggregationType: "auto",
			RowLimit:        limit,
			StartRow:        startRow,
		}
		var page struct {
			Rows []SearchAnalyticsRow `json:"rows"`
		}
		if err := g.postJSON(ctx, endpoint, token, body, &page); err != nil {
			return providers.Dataset{}, err
		}
		rows = append(rows, page.Rows...)
		if len(page.Rows) < limit {
			break
		}
		startRow += limit
		if rowLimit > 0 && len(rows) >= rowLimit {
			break
		}
	}

	ds := providers.Dataset{
		Source:     providers.GSCSource,
		Range:      rng,
		Dimensions: dimensions,
		Status:     contracts.StatusComplete,
		ObservedAt: now,
	}
	missing := 0
	for _, row := range rows {
		metrics := map[string]float64{}
		if row.Clicks != nil {
			metrics["clicks"] = *row.Clicks
		}
		if row.Impressions != nil {
			metrics["impressions"] = *row.Impressions
		}
		if row.CTR != nil {
			metrics["ctr"] = *row.CTR
		}
		if row.Position != nil {
			metrics["position"] = *row.Position
		}
		if len(metrics) < 4 {
			missing++
		}
		ds.Rows = append(ds.Rows, providers.Row{Keys: row.Keys, Metrics: metrics})
	}
	switch {
	case len(ds.Rows) == 0:
		ds.Status = contracts.StatusEmpty
	case missing > 0:
		ds.Status = contracts.StatusPartial
		ds.Warnings = append(ds.Warnings,
			fmt.Sprintf("%d 行缺少上游返回的指标字段，缺失值不等于 0", missing))
	}
	return ds, nil
}

func (g *GSC) resolveRange(params map[string]json.RawMessage, now time.Time) (providers.DateRange, error) {
	var startDate, endDate string
	if raw, ok := params["startDate"]; ok {
		if err := json.Unmarshal(raw, &startDate); err != nil {
			return providers.DateRange{}, providers.Error(providers.CodeInvalidInput, "startDate 必须是字符串", false, nil)
		}
	}
	if raw, ok := params["endDate"]; ok {
		if err := json.Unmarshal(raw, &endDate); err != nil {
			return providers.DateRange{}, providers.Error(providers.CodeInvalidInput, "endDate 必须是字符串", false, nil)
		}
	}
	return providers.ResolveRange(startDate, endDate, 28, now, g.location())
}

// resolveProperty 返回本次请求使用的 Search Console 属性。
// 连接固定了属性时必须与请求一致；未固定属性时按请求选择，
// 让桌面可以切换 GSC 属性而无需重启进程或改写全局环境变量。
func (g *GSC) resolveProperty(params map[string]json.RawMessage) (string, error) {
	requested := ""
	if raw, ok := params["property"]; ok {
		if err := json.Unmarshal(raw, &requested); err != nil || requested == "" {
			return "", providers.Error(providers.CodeInvalidInput, "property 必须是非空字符串", false, nil)
		}
	}
	if g.cfg.Property != "" {
		if requested != "" && requested != g.cfg.Property {
			return "", providers.Error(providers.CodeWrongProperty,
				"请求属性与连接的 Search Console 属性不一致", false,
				map[string]any{"configured": g.cfg.Property, "requested": requested})
		}
		return g.cfg.Property, nil
	}
	if requested == "" {
		return "", providers.Error(providers.CodeDependencyMissing,
			"缺少 Search Console 属性", false, nil)
	}
	return requested, nil
}

func (g *GSC) postJSON(ctx context.Context, endpoint, token string, body any, out any) error {
	payload, err := json.Marshal(body)
	if err != nil {
		return providers.Error(providers.CodeInvalidInput, "序列化请求失败: "+err.Error(), false, nil)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return providers.Error(providers.CodeInvalidInput, "构造请求失败: "+err.Error(), false, nil)
	}
	req.Header.Set("authorization", "Bearer "+token)
	req.Header.Set("content-type", "application/json")
	resp, err := g.client().Do(req)
	if err != nil {
		return providers.ClassifyNetworkError(err, "Search Console")
	}
	defer resp.Body.Close()
	raw, err := providers.ReadLimited(resp.Body, 16<<20)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return providers.ClassifyHTTPError(resp.StatusCode, resp.Header.Get("retry-after"),
			"Search Console", g.now())
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return providers.Error(providers.CodeUnavailable, "Search Console 返回了非法 JSON", false, nil)
	}
	return nil
}

func (g *GSC) fetchInspection(ctx context.Context, params map[string]json.RawMessage, now time.Time) (providers.Dataset, error) {
	property, err := g.resolveProperty(params)
	if err != nil {
		return providers.Dataset{}, err
	}
	var rawURL string
	if raw, ok := params["url"]; ok {
		if err := json.Unmarshal(raw, &rawURL); err != nil || rawURL == "" {
			return providers.Dataset{}, providers.Error(providers.CodeInvalidInput, "url 必须是非空字符串", false, nil)
		}
	} else {
		return providers.Dataset{}, providers.Error(providers.CodeInvalidInput, "URL Inspection 需要 url", false, nil)
	}
	inspectionURL, err := PropertyURL(property, rawURL)
	if err != nil {
		return providers.Dataset{}, err
	}
	token, err := g.cfg.TokenStore.AccessToken(ctx, g.cfg.ConnectionID)
	if err != nil {
		return providers.Dataset{}, err
	}
	endpoint := g.cfg.InspectionURL
	if endpoint == "" {
		endpoint = DefaultInspectionURL
	}
	body := map[string]any{
		"siteUrl":       property,
		"inspectionUrl": inspectionURL,
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return providers.Dataset{}, providers.Error(providers.CodeInvalidInput, "序列化请求失败", false, nil)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return providers.Dataset{}, providers.Error(providers.CodeInvalidInput, "构造请求失败", false, nil)
	}
	req.Header.Set("authorization", "Bearer "+token)
	req.Header.Set("content-type", "application/json")
	resp, err := g.client().Do(req)
	if err != nil {
		return providers.Dataset{}, providers.ClassifyNetworkError(err, "URL Inspection")
	}
	defer resp.Body.Close()
	raw, err := providers.ReadLimited(resp.Body, 8<<20)
	if err != nil {
		return providers.Dataset{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return providers.Dataset{}, providers.ClassifyHTTPError(resp.StatusCode,
			resp.Header.Get("retry-after"), "URL Inspection", g.now())
	}
	return providers.Dataset{
		Source:     providers.GSCSource,
		Status:     contracts.StatusComplete,
		ObservedAt: now,
		Raw:        json.RawMessage(raw),
		Warnings: []string{
			"URL Inspection 是只读状态；inspection 结果不代表提交或已收录。",
		},
	}, nil
}

// PropertyURL 校验 URL 属于连接的 Search Console 属性，返回规范化 URL。
func PropertyURL(property, value string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", providers.Error(providers.CodeInvalidInput, "URL 必须使用 http:// 或 https://", false,
			map[string]any{"url": value})
	}
	if parsed.User != nil {
		return "", providers.Error(providers.CodeInvalidInput, "URL 不得包含内嵌凭据", false, nil)
	}
	parsed.Fragment = ""
	host := strings.ToLower(parsed.Hostname())
	if strings.HasPrefix(property, "sc-domain:") {
		domain := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(property, "sc-domain:")))
		if domain == "" || strings.ContainsAny(domain, "/:") {
			return "", providers.Error(providers.CodeWrongProperty, "连接的域属性格式非法", false,
				map[string]any{"property": property})
		}
		if host != domain && !strings.HasSuffix(host, "."+domain) {
			return "", providers.Error(providers.CodeWrongProperty, "URL 不属于连接的 Search Console 属性", false,
				map[string]any{"property": property, "url": parsed.String()})
		}
		return parsed.String(), nil
	}
	prefix, err := url.Parse(strings.TrimSpace(property))
	if err != nil || prefix.Host == "" {
		return "", providers.Error(providers.CodeWrongProperty, "连接的 URL 前缀属性格式非法", false,
			map[string]any{"property": property})
	}
	prefix.Fragment = ""
	if !strings.HasPrefix(parsed.String(), prefix.String()) {
		return "", providers.Error(providers.CodeWrongProperty, "URL 不属于连接的 Search Console 属性", false,
			map[string]any{"property": property, "url": parsed.String()})
	}
	return parsed.String(), nil
}
