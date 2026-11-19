package ui

import (
	"context"
	"net/http"

	"mygo-seo/internal/sitemap"
)

// LiveSitemapSource 用本机 HTTP 读取 sitemap；不依赖浏览器或旧脚本。
type LiveSitemapSource struct{}

// Discover 递归读取 sitemap 并返回同站页面 URL。
func (LiveSitemapSource) Discover(ctx context.Context, startURL, sitemapURL string, limit int) (SitemapDiscovery, error) {
	result, err := sitemap.Discover(ctx, &http.Client{}, startURL, sitemapURL, limit)
	if err != nil {
		return SitemapDiscovery{}, err
	}
	return SitemapDiscovery{
		URLs:       result.URLs,
		Sitemaps:   len(result.Sitemaps),
		Errors:     result.Errors,
		Truncated:  result.Truncated,
		Discovered: result.DiscoveredAt,
	}, nil
}
