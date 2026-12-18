package reports

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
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
	"mygo-seo/internal/sitemap"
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

// productionConnectionID 是本机单连接场景下 GSC/GA4 共用的连接标识。
// OAuthTokenStore 按该 ID 隔离状态，未来多账号通过不同 ID 扩展。
const productionConnectionID int64 = 1

// productionGoogleConfig 构造 GSC/GA4 的生产配置，统一注入连接级 OAuthTokenStore。
// 静态访问令牌环境变量优先；缺少本地客户端配置时保持 TokenStore 为 nil，显式降级。
func productionGoogleConfig(storeCfg *localcfg.Store) struct {
	GSC google.GSCConfig
	GA4 google.GA4Config
} {
	var result struct {
		GSC google.GSCConfig
		GA4 google.GA4Config
	}
	result.GSC.Property = os.Getenv("SEO_GSC_PROPERTY")
	result.GA4.Property = os.Getenv("SEO_GA4_PROPERTY")
	if token := os.Getenv("SEO_GSC_ACCESS_TOKEN"); token != "" {
		result.GSC.TokenStore = staticTokenStore{token: token}
	}
	if token := os.Getenv("SEO_GA4_ACCESS_TOKEN"); token != "" {
		result.GA4.TokenStore = staticTokenStore{token: token}
	}
	if result.GSC.TokenStore != nil && result.GA4.TokenStore != nil {
		return result
	}
	tokenStore := newProductionTokenStore(storeCfg, productionOAuthConfig(storeCfg), nil)
	if tokenStore == nil {
		return result
	}
	if result.GSC.TokenStore == nil {
		result.GSC.TokenStore = tokenStore
		result.GSC.ConnectionID = productionConnectionID
	}
	if result.GA4.TokenStore == nil {
		result.GA4.TokenStore = tokenStore
		result.GA4.ConnectionID = productionConnectionID
	}
	return result
}

// productionOAuthConfig 从本地设置构造 OAuth 客户端配置；缺凭据时返回零值。
func productionOAuthConfig(storeCfg *localcfg.Store) oauth.Config {
	settings, err := storeCfg.Settings()
	if err != nil {
		return oauth.Config{}
	}
	tokens, err := storeCfg.LoadTokens()
	if err != nil {
		return oauth.Config{}
	}
	clientID := settings.Auth.ClientID
	if clientID == "" {
		clientID = tokens.ClientID
	}
	if clientID == "" {
		return oauth.Config{}
	}
	secret, err := oauth.ResolveSecret(settings.Auth.CredentialRef)
	if err != nil {
		return oauth.Config{}
	}
	cfg := oauth.DefaultConfig(clientID, secret)
	if tokens.TokenURL != "" {
		cfg.TokenURL = tokens.TokenURL
	}
	if value := os.Getenv("SEO_OAUTH_TOKEN_URL"); value != "" {
		cfg.TokenURL = value
	}
	return cfg
}

// newProductionTokenStore 用 OAuthTokenStore 包装本地令牌文件，提供 connectionID 隔离、
// 单飞刷新与提前刷新。Refresh 仍在 oauth.Config 内完成并写回 tokens.json。
// 缺刷新令牌或缺 OAuth 客户端配置时返回 nil，调用方显式降级。
func newProductionTokenStore(storeCfg *localcfg.Store, cfg oauth.Config, httpClient *http.Client, now ...func() time.Time) providers.TokenStore {
	if storeCfg == nil || cfg.ClientID == "" || cfg.ClientSecret == "" {
		return nil
	}
	tokens, err := storeCfg.LoadTokens()
	if err != nil || (tokens.AccessToken == "" && tokens.RefreshToken == "") {
		return nil
	}
	client := httpClient
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	clock := func() time.Time { return time.Now() }
	if len(now) > 0 && now[0] != nil {
		clock = now[0]
	}
	return providers.NewOAuthTokenStore(providers.OAuthTokenConfig{
		HTTP: client,
		Now:  clock,
		Seed: func(connectionID int64) (string, time.Time, bool) {
			// 本机只有 productionConnectionID 一个受支持连接；未知 ID 不得共享令牌。
			if connectionID != productionConnectionID {
				return "", time.Time{}, false
			}
			tokens, err := storeCfg.LoadTokens()
			if err != nil {
				return "", time.Time{}, false
			}
			var expiry time.Time
			if tokens.Expiry != "" {
				expiry, _ = time.Parse(time.RFC3339, tokens.Expiry)
			}
			return tokens.AccessToken, expiry, true
		},
		Refresh: func(ctx context.Context, _ int64) (string, time.Time, error) {
			tokens, err := storeCfg.LoadTokens()
			if err != nil {
				return "", time.Time{}, err
			}
			if tokens.RefreshToken == "" {
				return "", time.Time{}, fmt.Errorf("缺少 refresh token，请重新 auth login")
			}
			refreshed, err := cfg.Refresh(ctx, client, tokens.RefreshToken)
			if err != nil {
				return "", time.Time{}, err
			}
			if refreshed.RefreshToken == "" {
				refreshed.RefreshToken = tokens.RefreshToken
			}
			tokens.AccessToken = refreshed.AccessToken
			tokens.RefreshToken = refreshed.RefreshToken
			tokens.TokenType = refreshed.TokenType
			tokens.Scope = refreshed.Scope
			if !refreshed.Expiry.IsZero() {
				tokens.Expiry = refreshed.Expiry.UTC().Format(time.RFC3339)
			}
			if err := storeCfg.SaveTokens(tokens); err != nil {
				return "", time.Time{}, err
			}
			return refreshed.AccessToken, refreshed.Expiry, nil
		},
	})
}

// ProductionDepsFromEnv 从受控环境构造最小可用依赖：
// SEO_GSC_ACCESS_TOKEN/SEO_GSC_PROPERTY、SEO_GA4_ACCESS_TOKEN/SEO_GA4_PROPERTY、SEO_BING_API_KEY。
// 未配置的提供方保持 nil，不伪造数据。
func ProductionDepsFromEnv() DataDeps {
	cfg := ProductionConfig{
		SitemapURLs: productionSitemapURLs(),
	}
	if storeCfg, err := localcfg.Open(); err == nil {
		googleCfg := productionGoogleConfig(storeCfg)
		if googleCfg.GSC.TokenStore != nil {
			cfg.GSC = google.NewGSC(googleCfg.GSC)
		}
		if googleCfg.GA4.TokenStore != nil {
			cfg.GA4 = google.NewGA4(googleCfg.GA4)
		}
		cfg.SetupStatus = productionSetupStatus(storeCfg)
		cfg.IndexSnapshot = productionIndexSnapshot(storeCfg)
	}
	if key := os.Getenv("SEO_BING_API_KEY"); key != "" {
		cfg.Bing = bing.New(bing.Config{APIKey: key})
	}
	return ProductionDeps(cfg)
}

func productionSetupStatus(storeCfg *localcfg.Store) func(context.Context, contracts.Scope, string) (SetupStatus, error) {
	return func(context.Context, contracts.Scope, string) (SetupStatus, error) {
		var status SetupStatus
		var missing []string

		settings, settingsErr := storeCfg.Settings()
		tokens, tokensErr := storeCfg.LoadTokens()
		if tokensErr == nil && (strings.TrimSpace(tokens.AccessToken) != "" || strings.TrimSpace(tokens.RefreshToken) != "") {
			status.LoggedIn = true
		} else {
			missing = append(missing, "Google OAuth 登录令牌")
		}
		if tokensErr == nil && strings.TrimSpace(tokens.Scope) != "" {
			status.Scopes = strings.Fields(tokens.Scope)
		}

		clientID := ""
		if settingsErr == nil {
			clientID = strings.TrimSpace(settings.Auth.ClientID)
		}
		if clientID == "" && tokensErr == nil {
			clientID = strings.TrimSpace(tokens.ClientID)
		}
		if clientID == "" {
			missing = append(missing, "Google OAuth ClientID")
		}

		secretOK := false
		if settingsErr == nil && strings.TrimSpace(settings.Auth.CredentialRef) != "" {
			if secret, err := oauth.ResolveSecret(settings.Auth.CredentialRef); err == nil && strings.TrimSpace(secret) != "" {
				secretOK = true
			}
		}
		if !secretOK {
			missing = append(missing, "Google OAuth ClientSecret")
		}
		status.ConfigOK = clientID != "" && secretOK

		bindings := map[string]string{}
		_ = storeCfg.Load("ga4-bindings.json", &bindings)
		if len(bindings) > 0 ||
			(settingsErr == nil && strings.TrimSpace(settings.DefaultAccount) != "") ||
			strings.TrimSpace(os.Getenv("SEO_GSC_PROPERTY")) != "" ||
			strings.TrimSpace(os.Getenv("SEO_GA4_PROPERTY")) != "" {
			status.DefaultsOK = true
		}
		status.Missing = missing
		return status, nil
	}
}

func productionSitemapURLs() func(context.Context, contracts.Scope, string) ([]string, error) {
	client := &http.Client{Timeout: 20 * time.Second}
	return func(ctx context.Context, _ contracts.Scope, target string) ([]string, error) {
		raw := strings.TrimSpace(target)
		if raw == "" {
			return nil, fmt.Errorf("sitemap 目标站点为空")
		}
		var startURL, explicitSitemap string
		if strings.HasPrefix(strings.ToLower(raw), "sc-domain:") {
			host := strings.Trim(strings.TrimSpace(raw[len("sc-domain:"):]), "/")
			startURL = "https://" + host + "/"
		} else {
			u, err := url.Parse(raw)
			if err != nil || u.Scheme == "" || u.Host == "" {
				return nil, fmt.Errorf("无效的站点或 sitemap 地址: %s", target)
			}
			if u.Path != "" && u.Path != "/" {
				startURL = u.Scheme + "://" + u.Host + "/"
				explicitSitemap = raw
			} else {
				startURL = raw
			}
		}
		res, err := sitemap.Discover(ctx, client, startURL, explicitSitemap, 20000)
		if err != nil {
			return nil, err
		}
		if len(res.URLs) == 0 && len(res.Errors) > 0 {
			return nil, fmt.Errorf("%s", res.Errors[0])
		}
		return res.URLs, nil
	}
}

func productionIndexSnapshot(storeCfg *localcfg.Store) func(context.Context, contracts.Scope, string) (IndexSnapshot, error) {
	return func(_ context.Context, _ contracts.Scope, site string) (IndexSnapshot, error) {
		return LoadIndexSnapshot(storeCfg, site)
	}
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
			if converted.LandingPage == "" {
				if position, ok := index["landingPagePlusQueryString"]; ok && position < len(row.Keys) {
					converted.LandingPage = row.Keys[position]
				}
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
