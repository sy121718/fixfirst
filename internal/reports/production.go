package reports

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/crawl"
	"mygo-seo/internal/localcfg"
	"mygo-seo/internal/oauth"
	"mygo-seo/internal/performance"
	"mygo-seo/internal/providers"
	"mygo-seo/internal/providers/bing"
	"mygo-seo/internal/providers/google"
)

// DatasetProvider 是 T03 提供方的最小接口，便于测试注入。
type DatasetProvider interface {
	Fetch(ctx context.Context, scope contracts.Scope, input json.RawMessage) (providers.Dataset, error)
}

// ProductionConfig 是生产数据依赖；nil 项显式降级。
type ProductionConfig struct {
	GSC           DatasetProvider
	GA4           DatasetProvider
	Bing          DatasetProvider
	IndexSnapshot func(context.Context, contracts.Scope, string) (IndexSnapshot, error)
	SitemapURLs   func(context.Context, contracts.Scope, string) ([]string, error)
	SetupStatus   func(context.Context, contracts.Scope, string) (SetupStatus, error)
}

// ProductionDeps 把提供方与抓取/性能模块接到报告层。
func ProductionDeps(cfg ProductionConfig) DataDeps {
	deps := DataDeps{
		Crawl:         crawl.Crawl,
		FetchPage:     crawl.FetchPage,
		Performance:   performance.Performance,
		IndexSnapshot: cfg.IndexSnapshot,
		SitemapURLs:   cfg.SitemapURLs,
		SetupStatus:   cfg.SetupStatus,
	}
	if cfg.GSC != nil {
		deps.GSC = gscAdapter(cfg.GSC)
	}
	if cfg.GA4 != nil {
		deps.GA4 = ga4Adapter(cfg.GA4)
	}
	if cfg.Bing != nil {
		deps.Bing = bingAdapter(cfg.Bing)
	}
	return deps
}

// ProductionDepsFromEnv 从受控环境构造最小可用依赖：
// SEO_GSC_ACCESS_TOKEN/SEO_GSC_PROPERTY、SEO_GA4_ACCESS_TOKEN/SEO_GA4_PROPERTY、SEO_BING_API_KEY。
// 未配置的提供方保持 nil，不伪造数据。
func ProductionDepsFromEnv() DataDeps {
	cfg := ProductionConfig{}
	localTokens := localOAuthTokenStore()
	if token := os.Getenv("SEO_GSC_ACCESS_TOKEN"); token != "" {
		cfg.GSC = google.NewGSC(google.GSCConfig{
			Property:   os.Getenv("SEO_GSC_PROPERTY"),
			TokenStore: staticTokenStore{token: token},
		})
	} else if localTokens != nil {
		cfg.GSC = google.NewGSC(google.GSCConfig{
			Property:   os.Getenv("SEO_GSC_PROPERTY"),
			TokenStore: localTokens,
		})
	}
	if token := os.Getenv("SEO_GA4_ACCESS_TOKEN"); token != "" {
		cfg.GA4 = google.NewGA4(google.GA4Config{
			Property:   os.Getenv("SEO_GA4_PROPERTY"),
			TokenStore: staticTokenStore{token: token},
		})
	} else if localTokens != nil {
		cfg.GA4 = google.NewGA4(google.GA4Config{
			Property:   os.Getenv("SEO_GA4_PROPERTY"),
			TokenStore: localTokens,
		})
	}
	if key := os.Getenv("SEO_BING_API_KEY"); key != "" {
		cfg.Bing = bing.New(bing.Config{APIKey: key})
	}
	return ProductionDeps(cfg)
}

type staticTokenStore struct {
	token string
}

func (s staticTokenStore) AccessToken(context.Context, int64) (string, error) {
	if s.token == "" {
		return "", fmt.Errorf("静态访问令牌为空")
	}
	return s.token, nil
}

func (s staticTokenStore) Refresh(context.Context, int64) error {
	if s.token == "" {
		return fmt.Errorf("静态访问令牌为空，无法刷新")
	}
	return nil
}

func gscAdapter(provider DatasetProvider) func(context.Context, contracts.Scope, GSCQuery) (GSCData, error) {
	return func(ctx context.Context, scope contracts.Scope, query GSCQuery) (GSCData, error) {
		dimensions := query.Dimensions
		if len(dimensions) == 0 {
			dimensions = []string{"query", "page"}
		}
		start, end := query.StartDate, query.EndDate
		if start == "" || end == "" {
			days := query.Days
			if days <= 0 {
				days = 28
			}
			rng, err := providers.FinalDateRange(days, time.Now(), providers.GoogleLocation())
			if err != nil {
				return GSCData{}, err
			}
			start, end = rng.StartDate, rng.EndDate
		}
		searchType := query.SearchType
		if searchType == "" {
			searchType = "web"
		}
		input := map[string]any{
			"property":   query.Site,
			"type":       searchType,
			"dimensions": dimensions,
			"startDate":  start,
			"endDate":    end,
		}
		if query.RowLimit > 0 {
			input["rowLimit"] = query.RowLimit
		}
		if query.Aggregation != "" {
			input["aggregationType"] = query.Aggregation
		}
		raw, _ := json.Marshal(input)
		dataset, err := provider.Fetch(ctx, scope, raw)
		if err != nil {
			return GSCData{}, err
		}
		return convertGSCDataset(dataset, dimensions, query.RowLimit), nil
	}
}

func convertGSCDataset(dataset providers.Dataset, dimensions []string, rowLimit int) GSCData {
	data := GSCData{
		Status:    dataset.Status,
		StartDate: dataset.Range.StartDate,
		EndDate:   dataset.Range.EndDate,
		Source:    dataset.Source,
		Warnings:  append([]string{}, dataset.Warnings...),
	}
	if data.Status == "" {
		data.Status = contracts.StatusComplete
	}
	index := make(map[string]int, len(dimensions))
	for position, dimension := range dimensions {
		index[dimension] = position
	}
	for _, row := range dataset.Rows {
		converted := GSCRow{SearchType: "web"}
		if position, ok := index["query"]; ok && position < len(row.Keys) {
			converted.Query = row.Keys[position]
		}
		if position, ok := index["page"]; ok && position < len(row.Keys) {
			converted.Page = row.Keys[position]
		}
		if position, ok := index["country"]; ok && position < len(row.Keys) {
			converted.Country = row.Keys[position]
		}
		if position, ok := index["device"]; ok && position < len(row.Keys) {
			converted.Device = row.Keys[position]
		}
		if position, ok := index["date"]; ok && position < len(row.Keys) {
			converted.Date = row.Keys[position]
		}
		if value, ok := row.Metrics["clicks"]; ok {
			converted.Clicks, converted.HasClicks = value, true
		}
		if value, ok := row.Metrics["impressions"]; ok {
			converted.Impressions, converted.HasImpr = value, true
		}
		if value, ok := row.Metrics["ctr"]; ok {
			converted.CTR, converted.HasCTR = value, true
		}
		if value, ok := row.Metrics["position"]; ok {
			converted.Position, converted.HasPosition = value, true
		}
		data.Rows = append(data.Rows, converted)
	}
	if rowLimit > 0 && len(data.Rows) >= rowLimit {
		data.PossiblyTruncated = true
	}
	return data
}

func ga4Adapter(provider DatasetProvider) func(context.Context, contracts.Scope, GA4Query) (GA4Data, error) {
	return func(ctx context.Context, scope contracts.Scope, query GA4Query) (GA4Data, error) {
		dimensions := query.Dimensions
		if len(dimensions) == 0 {
			dimensions = []string{"landingPage"}
		}
		input := map[string]any{
			"property":   query.Property,
			"kind":       "report",
			"startDate":  query.StartDate,
			"endDate":    query.EndDate,
			"dimensions": dimensions,
			"metrics":    []string{"sessions", "totalUsers", "engagedSessions", "keyEvents"},
		}
		if query.Limit > 0 {
			input["limit"] = query.Limit
		}
		raw, _ := json.Marshal(input)
		dataset, err := provider.Fetch(ctx, scope, raw)
		if err != nil {
			return GA4Data{}, err
		}
		data := GA4Data{
			Status:    dataset.Status,
			StartDate: dataset.Range.StartDate,
			EndDate:   dataset.Range.EndDate,
			Warnings:  append([]string{}, dataset.Warnings...),
		}
		if data.Status == "" {
			data.Status = contracts.StatusComplete
		}
		index := make(map[string]int, len(dimensions))
		for position, dimension := range dimensions {
			index[dimension] = position
		}
		for _, row := range dataset.Rows {
			converted := GA4Row{}
			if position, ok := index["landingPage"]; ok && position < len(row.Keys) {
				converted.LandingPage = row.Keys[position]
			}
			if position, ok := index["date"]; ok && position < len(row.Keys) {
				converted.Date = row.Keys[position]
			}
			if position, ok := index["sessionSource"]; ok && position < len(row.Keys) {
				converted.SessionSource = row.Keys[position]
			}
			if position, ok := index["sessionMedium"]; ok && position < len(row.Keys) {
				converted.SessionMedium = row.Keys[position]
			}
			converted.Sessions = row.Metrics["sessions"]
			converted.TotalUsers = row.Metrics["totalUsers"]
			converted.EngagedSessions = row.Metrics["engagedSessions"]
			converted.KeyEvents = row.Metrics["keyEvents"]
			data.Rows = append(data.Rows, converted)
		}
		if query.Limit > 0 && len(data.Rows) >= query.Limit {
			data.PossiblyTruncated = true
		}
		return data, nil
	}
}

func bingAdapter(provider DatasetProvider) func(context.Context, contracts.Scope, GSCQuery) (GSCData, error) {
	return func(ctx context.Context, scope contracts.Scope, query GSCQuery) (GSCData, error) {
		input := map[string]any{"siteUrl": query.Site, "kind": "queries"}
		raw, _ := json.Marshal(input)
		dataset, err := provider.Fetch(ctx, scope, raw)
		if err != nil {
			return GSCData{}, err
		}
		data := GSCData{
			Status:    dataset.Status,
			StartDate: dataset.Range.StartDate,
			EndDate:   dataset.Range.EndDate,
			Source:    dataset.Source,
			Warnings:  append([]string{}, dataset.Warnings...),
		}
		if data.Status == "" {
			data.Status = contracts.StatusComplete
		}
		for _, row := range dataset.Rows {
			converted := GSCRow{}
			if len(row.Keys) > 0 {
				if strings.Contains(strings.Join(dataset.Dimensions, ","), "page") {
					converted.Page = row.Keys[0]
				} else {
					converted.Query = row.Keys[0]
				}
			}
			if value, ok := row.Metrics["clicks"]; ok {
				converted.Clicks, converted.HasClicks = value, true
			}
			if value, ok := row.Metrics["impressions"]; ok {
				converted.Impressions, converted.HasImpr = value, true
			}
			if value, ok := row.Metrics["position"]; ok {
				converted.Position, converted.HasPosition = value, true
			}
			data.Rows = append(data.Rows, converted)
		}
		return data, nil
	}
}

// localOAuthTokenStore 复用 auth login 保存的本地令牌；没有令牌或客户端配置时返回 nil。
func localOAuthTokenStore() *oauth.LocalTokenStore {
	storeCfg, err := localcfg.Open()
	if err != nil {
		return nil
	}
	tokens, _ := storeCfg.LoadTokens()
	if tokens.AccessToken == "" && tokens.RefreshToken == "" {
		return nil
	}
	settings, _ := storeCfg.Settings()
	clientID := settings.Auth.ClientID
	if clientID == "" {
		clientID = tokens.ClientID
	}
	if clientID == "" {
		return nil
	}
	secret, err := oauth.ResolveSecret(settings.Auth.CredentialRef)
	if err != nil {
		return nil
	}
	config := oauth.DefaultConfig(clientID, secret)
	if tokens.TokenURL != "" {
		config.TokenURL = tokens.TokenURL
	}
	if value := os.Getenv("SEO_OAUTH_TOKEN_URL"); value != "" {
		config.TokenURL = value
	}
	return &oauth.LocalTokenStore{Store: storeCfg, Config: config}
}
