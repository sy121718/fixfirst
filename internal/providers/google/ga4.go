package google

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/providers"
)

// GA4Config 配置 Google Analytics 4 提供方。零值表示未配置凭据。
type GA4Config struct {
	// BaseURL 覆盖 Data API 基址，测试使用替身。
	BaseURL string
	// Property 是连接的数值属性 ID，也接受 properties/123 形式。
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
	// PageSize 是单次 runReport 的行数上限，默认 1000。
	PageSize int
	// AdminURL 覆盖 GA4 Admin accountSummaries 端点，测试使用替身。
	AdminURL string
}

// GA4 是 Google Analytics 4 提供方。
type GA4 struct {
	cfg GA4Config
}

// NewGA4 创建 Google Analytics 4 提供方。
func NewGA4(cfg GA4Config) *GA4 {
	return &GA4{cfg: cfg}
}

// FinalDateRange 以 GSC 时区计算报告日期窗口，供报表层复用。
func FinalDateRange(days int, now time.Time, loc *time.Location) (providers.DateRange, error) {
	return providers.FinalDateRange(days, now, loc)
}

// GA4 landing-pages 固定契约：维度、指标与渠道过滤与上游保持一致。
var (
	ga4LandingDimensions = []string{"landingPage"}
	ga4LandingMetrics    = []string{"sessions", "totalUsers", "engagedSessions", "keyEvents"}
)

// ga4Filter 是 GA4 dimensionFilter。
type ga4Filter struct {
	Filter struct {
		FieldName    string `json:"fieldName"`
		StringFilter struct {
			Value string `json:"value"`
		} `json:"stringFilter"`
	} `json:"filter"`
}

// ga4OrderBy 是 GA4 orderBys 项。
type ga4OrderBy struct {
	Metric struct {
		MetricName string `json:"metricName"`
	} `json:"metric"`
	Desc bool `json:"desc"`
}

// ga4Request 是 runReport 请求体。
type ga4Request struct {
	DateRanges      []providers.DateRange `json:"dateRanges"`
	Dimensions      []map[string]string   `json:"dimensions,omitempty"`
	Metrics         []map[string]string   `json:"metrics"`
	DimensionFilter *ga4Filter            `json:"dimensionFilter,omitempty"`
	OrderBys        []ga4OrderBy          `json:"orderBys,omitempty"`
	Limit           int                   `json:"limit"`
	Offset          int                   `json:"offset,omitempty"`
}

// ga4Response 是 runReport 响应。
type ga4Response struct {
	DimensionHeaders []struct {
		Name string `json:"name"`
	} `json:"dimensionHeaders"`
	MetricHeaders []struct {
		Name string `json:"name"`
	} `json:"metricHeaders"`
	Rows []struct {
		DimensionValues []struct {
			Value string `json:"value"`
		} `json:"dimensionValues"`
		MetricValues []struct {
			Value string `json:"value"`
		} `json:"metricValues"`
	} `json:"rows"`
	RowCount int `json:"rowCount"`
	Metadata *struct {
		DataLossFromOtherRow  bool `json:"dataLossFromOtherRow"`
		SubjectToThresholding bool `json:"subjectToThresholding"`
	} `json:"metadata"`
}

// Fetch 按 kind 读取 GA4。landing-pages 保留上游固定行为；
// report 必须显式给出 dimensions 与 metrics。
func (g *GA4) Fetch(ctx context.Context, scope contracts.Scope, input json.RawMessage) (providers.Dataset, error) {
	if err := providers.ValidateSiteScope(scope); err != nil {
		return providers.Dataset{}, err
	}
	if g.cfg.TokenStore == nil {
		return providers.DependencyMissing(providers.GA4Source,
			"缺少 Google Analytics 连接，请先完成 Google 授权"), nil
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
	property, err := g.resolveProperty(params)
	if err != nil {
		return providers.Dataset{}, err
	}
	request := *g
	request.cfg.Property = property
	switch kind {
	case "", "landing-pages":
		return request.fetchLandingPages(ctx, params, now)
	case "report":
		return request.fetchReport(ctx, params, now)
	default:
		return providers.Dataset{}, providers.Error(providers.CodeInvalidInput,
			"不支持的 GA4 读取类型: "+kind, false, map[string]any{"kind": kind})
	}
}

func (g *GA4) now() time.Time {
	if g.cfg.Now != nil {
		return g.cfg.Now()
	}
	return time.Now().UTC()
}

func (g *GA4) location() *time.Location {
	if g.cfg.Location != nil {
		return g.cfg.Location
	}
	return providers.GoogleLocation()
}

func (g *GA4) client() *http.Client {
	if g.cfg.HTTP != nil {
		return g.cfg.HTTP
	}
	return &http.Client{Timeout: 60 * time.Second}
}

func (g *GA4) baseURL() string {
	if g.cfg.BaseURL != "" {
		return strings.TrimSuffix(g.cfg.BaseURL, "/")
	}
	return DefaultGA4BaseURL
}

// propertyID 去掉 properties/ 前缀后的数值 ID。
func (g *GA4) propertyID() (string, error) {
	id := strings.TrimPrefix(strings.TrimSpace(g.cfg.Property), "properties/")
	if id == "" {
		return "", providers.Error(providers.CodeDependencyMissing, "GA4 属性 ID 为空", false, nil)
	}
	if _, err := strconv.ParseInt(id, 10, 64); err != nil {
		return "", providers.Error(providers.CodeInvalidInput, "GA4 属性必须是数值 ID", false,
			map[string]any{"property": g.cfg.Property})
	}
	return id, nil
}

// resolveProperty 返回本次请求使用的 GA4 属性。
// 连接固定属性时必须与请求一致；未固定时按请求选择，
// 让桌面可以切换 GA4 属性而无需重启进程。
func (g *GA4) resolveProperty(params map[string]json.RawMessage) (string, error) {
	requested := ""
	if raw, ok := params["property"]; ok {
		if err := json.Unmarshal(raw, &requested); err != nil || requested == "" {
			return "", providers.Error(providers.CodeInvalidInput, "property 必须是非空字符串", false, nil)
		}
	}
	if g.cfg.Property != "" {
		configured := strings.TrimPrefix(g.cfg.Property, "properties/")
		if requested != "" && strings.TrimPrefix(requested, "properties/") != configured {
			return "", providers.Error(providers.CodeWrongProperty,
				"请求属性与连接的 GA4 属性不一致", false,
				map[string]any{"configured": configured, "requested": requested})
		}
		return g.cfg.Property, nil
	}
	if requested == "" {
		return "", providers.Error(providers.CodeDependencyMissing, "缺少 GA4 属性", false, nil)
	}
	return requested, nil
}

func (g *GA4) resolveRange(params map[string]json.RawMessage, now time.Time) (providers.DateRange, error) {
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

func (g *GA4) fetchLandingPages(ctx context.Context, params map[string]json.RawMessage, now time.Time) (providers.Dataset, error) {
	rng, err := g.resolveRange(params, now)
	if err != nil {
		return providers.Dataset{}, err
	}
	body := ga4Request{
		DateRanges: []providers.DateRange{rng},
		Metrics:    nameList(ga4LandingMetrics),
		Limit:      DefaultGA4Limit,
	}
	for _, name := range ga4LandingDimensions {
		body.Dimensions = append(body.Dimensions, map[string]string{"name": name})
	}
	var filter ga4Filter
	filter.Filter.FieldName = "sessionDefaultChannelGroup"
	filter.Filter.StringFilter.Value = "Organic Search"
	body.DimensionFilter = &filter
	var order ga4OrderBy
	order.Metric.MetricName = "sessions"
	order.Desc = true
	body.OrderBys = []ga4OrderBy{order}
	return g.run(ctx, body, rng, ga4LandingDimensions, now)
}

func (g *GA4) fetchReport(ctx context.Context, params map[string]json.RawMessage, now time.Time) (providers.Dataset, error) {
	rng, err := g.resolveRange(params, now)
	if err != nil {
		return providers.Dataset{}, err
	}
	var dimensions, metrics []string
	if raw, ok := params["dimensions"]; ok {
		if err := json.Unmarshal(raw, &dimensions); err != nil || len(dimensions) == 0 {
			return providers.Dataset{}, providers.Error(providers.CodeInvalidInput, "dimensions 必须是非空字符串数组", false, nil)
		}
	} else {
		return providers.Dataset{}, providers.Error(providers.CodeInvalidInput,
			"report 必须显式声明 dimensions，不能隐式使用固定 landing-pages 契约", false, nil)
	}
	if raw, ok := params["metrics"]; ok {
		if err := json.Unmarshal(raw, &metrics); err != nil || len(metrics) == 0 {
			return providers.Dataset{}, providers.Error(providers.CodeInvalidInput, "metrics 必须是非空字符串数组", false, nil)
		}
	} else {
		return providers.Dataset{}, providers.Error(providers.CodeInvalidInput,
			"report 必须显式声明 metrics", false, nil)
	}
	limit := DefaultGA4Limit
	if raw, ok := params["limit"]; ok {
		if err := json.Unmarshal(raw, &limit); err != nil || limit <= 0 {
			return providers.Dataset{}, providers.Error(providers.CodeInvalidInput, "limit 必须是正整数", false, nil)
		}
	}
	pageSize := g.cfg.PageSize
	if pageSize <= 0 {
		pageSize = DefaultGA4PageSize
	}
	offset := 0
	if raw, ok := params["offset"]; ok {
		if err := json.Unmarshal(raw, &offset); err != nil || offset < 0 {
			return providers.Dataset{}, providers.Error(providers.CodeInvalidInput, "offset 必须是非负整数", false, nil)
		}
	}
	body := ga4Request{
		DateRanges: []providers.DateRange{rng},
		Dimensions: nameList(dimensions),
		Metrics:    nameList(metrics),
	}
	return g.paginate(ctx, body, rng, dimensions, limit, offset, pageSize, now)
}

// run 读取单页；landing-pages 使用上游固定 limit 的一页语义。
func (g *GA4) run(ctx context.Context, body ga4Request, rng providers.DateRange, dimensions []string, now time.Time) (providers.Dataset, error) {
	return g.paginate(ctx, body, rng, dimensions, body.Limit, 0, body.Limit, now)
}

func (g *GA4) paginate(ctx context.Context, body ga4Request, rng providers.DateRange,
	dimensions []string, limit, offset, pageSize int, now time.Time) (providers.Dataset, error) {
	token, err := g.cfg.TokenStore.AccessToken(ctx, g.cfg.ConnectionID)
	if err != nil {
		return providers.Dataset{}, err
	}
	id, err := g.propertyID()
	if err != nil {
		return providers.Dataset{}, err
	}
	endpoint := fmt.Sprintf("%s/v1beta/properties/%s:runReport", g.baseURL(), url.PathEscape(id))

	ds := providers.Dataset{
		Source:     providers.GA4Source,
		Range:      rng,
		Dimensions: dimensions,
		Status:     contracts.StatusComplete,
		ObservedAt: now,
	}
	read := 0
	cursor := offset
	for read < limit {
		size := pageSize
		if limit-read < size {
			size = limit - read
		}
		body.Offset = cursor
		body.Limit = size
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
			return providers.Dataset{}, providers.ClassifyNetworkError(err, "Google Analytics")
		}
		raw, readErr := providers.ReadLimited(resp.Body, 16<<20)
		resp.Body.Close()
		if readErr != nil {
			return providers.Dataset{}, readErr
		}
		if resp.StatusCode != http.StatusOK {
			return providers.Dataset{}, providers.ClassifyHTTPError(resp.StatusCode,
				resp.Header.Get("retry-after"), "Google Analytics", g.now())
		}
		var page ga4Response
		if err := json.Unmarshal(raw, &page); err != nil {
			return providers.Dataset{}, providers.Error(providers.CodeUnavailable, "Google Analytics 返回了非法 JSON", false, nil)
		}
		metricNames := make([]string, 0, len(page.MetricHeaders))
		for _, header := range page.MetricHeaders {
			metricNames = append(metricNames, header.Name)
		}
		dimensionNames := make([]string, 0, len(page.DimensionHeaders))
		for _, header := range page.DimensionHeaders {
			dimensionNames = append(dimensionNames, header.Name)
		}
		if len(dimensionNames) > 0 {
			ds.Dimensions = dimensionNames
		}
		for _, row := range page.Rows {
			keys := make([]string, 0, len(row.DimensionValues))
			for _, value := range row.DimensionValues {
				keys = append(keys, value.Value)
			}
			metrics := map[string]float64{}
			for i, name := range metricNames {
				if i >= len(row.MetricValues) || row.MetricValues[i].Value == "" {
					continue
				}
				number, err := strconv.ParseFloat(row.MetricValues[i].Value, 64)
				if err != nil {
					continue
				}
				metrics[name] = number
			}
			if len(metrics) < len(metricNames) {
				ds.Warnings = append(ds.Warnings,
					"部分行缺少上游指标值，缺失值不等于 0")
				ds.Status = contracts.StatusPartial
			}
			ds.Rows = append(ds.Rows, providers.Row{Keys: keys, Metrics: metrics})
		}
		read += len(page.Rows)
		cursor += len(page.Rows)
		if page.Metadata != nil {
			if page.Metadata.DataLossFromOtherRow {
				ds.Warnings = append(ds.Warnings, "Google Analytics 将高基数数据归入 (other) 行。")
			}
			if page.Metadata.SubjectToThresholding {
				ds.Warnings = append(ds.Warnings, "Google Analytics 对数据做了阈值处理，小行可能缺失。")
			}
		}
		if len(page.Rows) < size {
			break
		}
		if page.RowCount > 0 && read >= page.RowCount {
			break
		}
	}
	if len(ds.Rows) == 0 && ds.Status == contracts.StatusComplete {
		ds.Status = contracts.StatusEmpty
	}
	return ds, nil
}

func nameList(names []string) []map[string]string {
	out := make([]map[string]string, 0, len(names))
	for _, name := range names {
		out = append(out, map[string]string{"name": name})
	}
	return out
}

// PropertySummary 是 GA4 Admin 属性摘要。
type PropertySummary struct {
	Property     string `json:"property"`
	DisplayName  string `json:"displayName"`
	PropertyType string `json:"propertyType,omitempty"`
	Account      string `json:"account,omitempty"`
	AccountName  string `json:"accountName,omitempty"`
}

// ListProperties 读取账号可用的 GA4 属性；只读。
func (g *GA4) ListProperties(ctx context.Context, scope contracts.Scope) ([]PropertySummary, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if g.cfg.TokenStore == nil {
		return nil, providers.Error(providers.CodeDependencyMissing, "缺少 GA4 访问令牌", false, nil)
	}
	token, err := g.cfg.TokenStore.AccessToken(ctx, g.cfg.ConnectionID)
	if err != nil {
		return nil, providers.ClassifyNetworkError(err, "GA4 Admin")
	}
	endpoint := g.cfg.AdminURL
	if endpoint == "" {
		endpoint = "https://analyticsadmin.googleapis.com/v1beta/accountSummaries?pageSize=200"
	}
	var out []PropertySummary
	next := endpoint
	for next != "" {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, next, nil)
		if err != nil {
			return nil, err
		}
		request.Header.Set("Authorization", "Bearer "+token)
		response, err := g.client().Do(request)
		if err != nil {
			return nil, providers.ClassifyNetworkError(err, "GA4 Admin")
		}
		body, err := providers.ReadLimited(response.Body, 4<<20)
		response.Body.Close()
		if err != nil {
			return nil, err
		}
		if response.StatusCode >= 400 {
			return nil, providers.ClassifyHTTPError(response.StatusCode, response.Header.Get("Retry-After"), "GA4 Admin", g.now())
		}
		var payload struct {
			AccountSummaries []struct {
				Account           string `json:"account"`
				DisplayName       string `json:"displayName"`
				PropertySummaries []struct {
					Property     string `json:"property"`
					DisplayName  string `json:"displayName"`
					PropertyType string `json:"propertyType"`
				} `json:"propertySummaries"`
			} `json:"accountSummaries"`
			NextPageToken string `json:"nextPageToken"`
		}
		if err := json.Unmarshal(body, &payload); err != nil {
			return nil, providers.Error(providers.CodeUnavailable, "解析 GA4 Admin 响应失败", false, nil)
		}
		for _, account := range payload.AccountSummaries {
			for _, property := range account.PropertySummaries {
				out = append(out, PropertySummary{
					Property: property.Property, DisplayName: property.DisplayName,
					PropertyType: property.PropertyType, Account: account.Account, AccountName: account.DisplayName,
				})
			}
		}
		if payload.NextPageToken == "" {
			next = ""
		} else {
			base := endpoint
			if strings.Contains(base, "?") {
				base += "&"
			} else {
				base += "?"
			}
			next = base + "pageToken=" + url.QueryEscape(payload.NextPageToken)
		}
	}
	return out, nil
}
