package google

import (
	"context"
	"encoding/json"
	"net/http"

	"mygo-seo/internal/providers"
)

// SiteEntry 是 Search Console 属性列表项。
type SiteEntry struct {
	SiteURL         string `json:"siteUrl"`
	PermissionLevel string `json:"permissionLevel"`
}

// ListSites 读取当前账号可用的 Search Console 属性；只读。
func (g *GSC) ListSites(ctx context.Context) ([]SiteEntry, error) {
	if g.cfg.TokenStore == nil {
		return nil, providers.Error(providers.CodeDependencyMissing, "缺少 Search Console 访问令牌", false, nil)
	}
	token, err := g.cfg.TokenStore.AccessToken(ctx, g.cfg.ConnectionID)
	if err != nil {
		return nil, providers.ClassifyNetworkError(err, "GSC sites")
	}
	endpoint := g.cfg.SitesURL
	if endpoint == "" {
		endpoint = defaultGCSSitesURL
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Authorization", "Bearer "+token)
	response, err := g.client().Do(request)
	if err != nil {
		return nil, providers.ClassifyNetworkError(err, "GSC sites")
	}
	body, err := providers.ReadLimited(response.Body, 4<<20)
	response.Body.Close()
	if err != nil {
		return nil, err
	}
	if response.StatusCode >= 400 {
		return nil, providers.ClassifyHTTPError(response.StatusCode, response.Header.Get("Retry-After"), "GSC sites", g.now())
	}
	var payload struct {
		SiteEntry []SiteEntry `json:"siteEntry"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, providers.Error(providers.CodeUnavailable, "解析 GSC 属性列表失败", false, nil)
	}
	return payload.SiteEntry, nil
}

// SitesURL 作为默认端点变量，便于测试覆盖。
var defaultGCSSitesURL = "https://www.googleapis.com/webmasters/v3/sites"
