package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/localcfg"
	"mygo-seo/internal/providers"
	"mygo-seo/internal/providers/ahrefs"
	"mygo-seo/internal/providers/bing"
	"mygo-seo/internal/providers/clicky"
	"mygo-seo/internal/providers/dataforseo"
	"mygo-seo/internal/providers/google"
	"mygo-seo/internal/providers/simpleanalytics"
	"mygo-seo/internal/reports"
	"mygo-seo/internal/research"
	"mygo-seo/internal/store"
)

// ProductionToolDeps 从本机配置与受控环境变量构造 MCP 工具的真实依赖。
// 没有凭据的提供方保持 nil 或不注册，handler 显式 dependency_missing。
func ProductionToolDeps() ToolDeps {
	deps := ToolDeps{
		Connections: localConnector(),
		Datasets:    map[string]DatasetFetch{},
	}
	if storeCfg, err := localcfg.Open(); err == nil {
		googleCfg := productionGoogleConfig(storeCfg)
		if googleCfg.GSC.TokenStore != nil {
			gsc := google.NewGSC(googleCfg.GSC)
			// 懒加载：只在 seo_sites 真正调用时访问 GSC 属性列表，启动不发网络请求。
			deps.Sites = func(ctx context.Context) ([]GSCSite, error) {
				entries, err := gsc.ListSites(ctx)
				if err != nil {
					return nil, err
				}
				out := make([]GSCSite, 0, len(entries))
				for _, entry := range entries {
					out = append(out, GSCSite{SiteURL: entry.SiteURL, PermissionLevel: entry.PermissionLevel})
				}
				return out, nil
			}
			deps.Datasets["google"] = gsc.Fetch
		}
		if googleCfg.GA4.TokenStore != nil {
			ga4Fetch := google.NewGA4(googleCfg.GA4).Fetch
			if existing, ok := deps.Datasets["google"]; ok {
				deps.Datasets["google"] = func(ctx context.Context, scope contracts.Scope, input json.RawMessage) (providers.Dataset, error) {
					obj, _ := providers.DecodeInput(input)
					var kind string
					_ = json.Unmarshal(obj["kind"], &kind)
					if kind == "report" {
						return ga4Fetch(ctx, scope, input)
					}
					return existing(ctx, scope, input)
				}
			} else {
				deps.Datasets["google"] = ga4Fetch
			}
		}
	}
	if key := os.Getenv("SEO_BING_API_KEY"); key != "" {
		deps.Datasets["bing"] = bing.New(bing.Config{APIKey: key}).Fetch
	}
	if storeCfg, err := localcfg.Open(); err == nil {
		connections, _ := storeCfg.Connections()
		if conn, ok := connections["analytics:clicky"]; ok && conn.Connected && conn.CredentialRef != "" {
			if secret, err := resolveCredential(conn.CredentialRef); err == nil {
				siteID := conn.Property
				deps.Datasets["clicky"] = func(ctx context.Context, scope contracts.Scope, input json.RawMessage) (providers.Dataset, error) {
					obj, _ := providers.DecodeInput(input)
					var value string
					_ = json.Unmarshal(obj["property"], &value)
					if value != "" {
						siteID = value
					}
					return clicky.New(clicky.Config{SiteID: siteID, Sitekey: secret}).Fetch(ctx, scope, input)
				}
			}
		}
		if conn, ok := connections["analytics:simple-analytics"]; ok && conn.Connected && conn.CredentialRef != "" {
			if secret, err := resolveCredential(conn.CredentialRef); err == nil {
				hostname := conn.Property
				deps.Datasets["simple-analytics"] = func(ctx context.Context, scope contracts.Scope, input json.RawMessage) (providers.Dataset, error) {
					obj, _ := providers.DecodeInput(input)
					var value string
					_ = json.Unmarshal(obj["hostname"], &value)
					if value != "" {
						hostname = value
					}
					payload, _ := json.Marshal(map[string]any{"hostname": hostname, "apiKey": secret})
					return simpleanalytics.New(simpleanalytics.Config{APIKey: secret}).Fetch(ctx, scope, payload)
				}
			}
		}
	}
	return deps
}

// resolveCredential 解析本机凭据引用；只支持 env:NAME 与 file:/path，不保存明文。
func resolveCredential(ref string) (string, error) {
	switch {
	case strings.HasPrefix(ref, "env:"):
		value := strings.TrimSpace(os.Getenv(strings.TrimPrefix(ref, "env:")))
		if value == "" {
			return "", fmt.Errorf("凭据引用 %s 对应的环境变量为空", ref)
		}
		return value, nil
	case strings.HasPrefix(ref, "file:"):
		data, err := os.ReadFile(strings.TrimPrefix(ref, "file:"))
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(string(data)), nil
	default:
		return "", fmt.Errorf("凭据引用必须是 env:NAME 或 file:/path")
	}
}

// productionGoogleConfig 从本地令牌配置构造 GSC/GA4 客户端配置。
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
	settings, err := storeCfg.Settings()
	if err != nil {
		return result
	}
	clientID := settings.Auth.ClientID
	if clientID == "" {
		return result
	}
	// 令牌刷新遵循本机 oauth 配置；这里只使用已有访问令牌，缺刷新凭据时保持未配置。
	tokens, err := storeCfg.LoadTokens()
	if err != nil {
		return result
	}
	if result.GSC.TokenStore == nil && tokens.AccessToken != "" {
		result.GSC.TokenStore = staticTokenStore{token: tokens.AccessToken}
	}
	if result.GA4.TokenStore == nil && tokens.AccessToken != "" {
		result.GA4.TokenStore = staticTokenStore{token: tokens.AccessToken}
	}
	return result
}

type staticTokenStore struct{ token string }

func (s staticTokenStore) AccessToken(context.Context, int64) (string, error) {
	if s.token == "" {
		return "", fmt.Errorf("静态访问令牌为空")
	}
	return s.token, nil
}

func (s staticTokenStore) Refresh(context.Context, int64) error { return nil }

// researchSession 持有研究服务与打开的数据库连接。
type researchSession struct {
	svc *research.Service
	st  *store.Store
}

func (s *researchSession) close() {
	if s != nil && s.st != nil {
		s.st.Close()
	}
}

// openResearchService 按 CLI research 的同一路径构造研究服务与凭据。
func openResearchService() (*researchSession, error) {
	dsn := os.Getenv("MYGO_SEO_DSN")
	if dsn == "" {
		return nil, fmt.Errorf("MYGO_SEO_DSN 未设置")
	}
	st, err := store.Open(context.Background(), dsn)
	if err != nil {
		return nil, err
	}
	var adapters []research.Adapter
	configPath := os.Getenv("MYGO_SEO_CONFIG")
	if configPath == "" {
		configPath = "config.local.json"
	}
	if opts, err := dataforseo.LoadLocalConfig(configPath); err == nil {
		adapters = append(adapters, dataforseo.NewAdapter(dataforseo.NewClient(opts)))
	}
	if key := os.Getenv("SEO_AHREFS_API_KEY"); key != "" {
		adapters = append(adapters, ahrefs.NewAdapter(ahrefs.NewClient(ahrefs.Options{APIKey: key})))
	}
	return &researchSession{svc: research.NewService(st, adapters...), st: st}, nil
}

// researchRequest 把 MCP 参数映射到 research.Request，遵循 CLI research 的字段口径。
func researchRequest(scope contracts.Scope, params reports.Params, action string) research.Request {
	req := research.Request{Scope: scope, Action: action}
	req.Provider, _ = params.String("provider")
	req.Target, _ = params.String("target")
	if req.Target == "" {
		req.Target, _ = params.String("site")
	}
	req.ScopeMode, _ = params.String("scope")
	req.Country, _ = params.String("country")
	req.Language, _ = params.String("language")
	req.Device, _ = params.String("device")
	req.Currency, _ = params.String("currency")
	req.Refresh, _ = params.Bool("refresh", false)
	req.Depth, _ = params.Int("depth", 0)
	req.Limit, _ = params.Int("limit", 0)
	req.Keywords, _ = params.Strings("keywords")
	req.Competitors, _ = params.Strings("competitors")
	return req
}
