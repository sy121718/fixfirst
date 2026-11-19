package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/dashboard"
)

// urlInspector 提供 GSC URL Inspection 只读结果。
type urlInspector interface {
	InspectURL(ctx context.Context, site dashboard.Site, target string) (dashboard.URLInspection, error)
}

// SitemapDiscovery 是一次 sitemap 页面发现结果。
type SitemapDiscovery struct {
	URLs       []string
	Sitemaps   int
	Excluded   int
	Errors     []string
	Truncated  bool
	Discovered time.Time
}

// SitemapSource 提供 sitemap 页面清单。
type SitemapSource interface {
	Discover(ctx context.Context, startURL, sitemapURL string, limit int) (SitemapDiscovery, error)
}

// auditViewState 是分析中心体检卡片的只读状态。
type auditViewState struct {
	Busy        bool
	BusyNote    string
	URLs        []string
	SitemapNote string
}

// renderSiteAuditTools 绘制分析中心的站点体检与 URL 检索入口。
func renderSiteAuditTools(c *ui.Context, s *Shell, t *ui.Theme) {
	if s.currentSite == nil {
		return
	}
	s.prepareAuditDefaults()
	uiCard(c, t, func() {
		sectionHeading(c, t, "全站体检", "从 sitemap 发现全部页面，逐页检查标题、描述、canonical、H1、noindex 等")
		ui.Text(c, "URL 清单只从 sitemap 读取；页面体检是抓取证据，不等于 Google 索引状态。").
			FontSize(11).TextColor(t.TextMuted)
		ui.Row(c).AlignItems(ui.Center).Gap(8).Wrap().Children(func() {
			ui.TextInput(c, &s.auditSitemapURL).Placeholder("https://example.com/sitemap_index.xml").
				Label("Sitemap URL").Grow(1)
			ui.TextInput(c, &s.auditMaxPages).Placeholder("2000").Label("最多页面（上限 10000）").Width(160)
		})
		state := s.auditView()
		ui.Row(c).AlignItems(ui.Center).Gap(8).Wrap().Children(func() {
			if ui.Button(c, "发现页面").Disabled(state.Busy).Clicked() {
				s.startSitemapDiscovery(c)
			}
			if ui.PrimaryButton(c, "全站体检").Disabled(state.Busy).Clicked() {
				s.startFullSiteAudit(c)
			}
			if state.Busy {
				ui.Text(c, state.BusyNote).FontSize(11).TextColor(t.TextMuted)
			}
		})
		if state.SitemapNote != "" {
			ui.Text(c, state.SitemapNote).FontSize(11).TextColor(t.TextMuted)
		}
		if len(state.URLs) > 0 {
			metaRow(c, t, "已发现", fmt.Sprintf("%d 个页面 URL", len(state.URLs)), ui.Color{})
			metaRow(c, t, "示例", strings.Join(sampleStrings(state.URLs, 3), " · "), t.TextMuted)
		}
	})
	uiCard(c, t, func() {
		sectionHeading(c, t, "URL 检索体检", "单页抓取体检与 Search Console 索引状态")
		ui.Row(c).AlignItems(ui.Center).Gap(8).Wrap().Children(func() {
			ui.TextInput(c, &s.inspectURL).Placeholder("https://example.com/page").
				Label("页面 URL").Grow(1)
			if ui.Button(c, "页面体检").Clicked() {
				target := strings.TrimSpace(s.inspectURL)
				if !validHTTPURL(target) {
					s.setInspectError("请输入 http(s) 开头的页面 URL")
				} else {
					params, _ := json.Marshal(map[string]any{"url": target})
					if !s.startReportWithParams(c, "audit-page", "单页体检", params, 2*time.Minute) {
						s.setInspectError("已有报告正在执行，请先返回报告列表")
					}
				}
			}
			if ui.PrimaryButton(c, "Google 索引状态").Clicked() {
				s.startURLInspection(c)
			}
		})
		s.renderInspection(c, t)
	})
}

// prepareAuditDefaults 在切换站点时重置体检输入。
func (s *Shell) prepareAuditDefaults() {
	if s.currentSite == nil {
		return
	}
	if s.auditSiteKey == s.currentSite.Key {
		return
	}
	s.auditSiteKey = s.currentSite.Key
	s.auditSitemapURL = siteBaseURL(s.currentSite) + "/sitemap_index.xml"
	s.auditMaxPages = "2000"
	s.auditMu.Lock()
	s.auditSitemapURLs = nil
	s.auditSitemapNote = ""
	s.auditToken++
	s.inspectLoading = false
	s.inspectResult = nil
	s.inspectErr = ""
	s.auditMu.Unlock()
	s.inspectURL = siteBaseURL(s.currentSite) + "/"
}

// siteBaseURL 把 GSC 属性转换为可请求的站点根 URL。
func siteBaseURL(site *Site) string {
	value := strings.TrimSpace(site.Domain)
	if strings.HasPrefix(value, "sc-domain:") {
		return "https://" + strings.TrimPrefix(value, "sc-domain:")
	}
	value = strings.TrimRight(value, "/")
	if !strings.HasPrefix(value, "http://") && !strings.HasPrefix(value, "https://") {
		value = "https://" + value
	}
	return value
}

// validHTTPURL 校验用户输入是无凭据的 http(s) URL。
func validHTTPURL(value string) bool {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || parsed.Host == "" || parsed.User != nil {
		return false
	}
	return parsed.Scheme == "http" || parsed.Scheme == "https"
}

// auditSnapshot 返回体检任务状态。
func (s *Shell) auditSnapshot() (bool, string) {
	s.auditMu.Lock()
	defer s.auditMu.Unlock()
	return s.auditBusy, s.auditBusyNote
}

// auditView 返回体检卡片使用的只读副本。
func (s *Shell) auditView() auditViewState {
	s.auditMu.Lock()
	defer s.auditMu.Unlock()
	return auditViewState{
		Busy: s.auditBusy, BusyNote: s.auditBusyNote,
		URLs: append([]string(nil), s.auditSitemapURLs...), SitemapNote: s.auditSitemapNote,
	}
}

// setAuditBusy 设置体检任务状态。
func (s *Shell) setAuditBusy(busy bool, note string) {
	s.auditMu.Lock()
	s.auditBusy = busy
	s.auditBusyNote = note
	s.auditMu.Unlock()
}

// startSitemapDiscovery 在后台读取 sitemap 页面清单。
func (s *Shell) startSitemapDiscovery(c *ui.Context) {
	if s.currentSite == nil || s.dep.Sitemap == nil {
		s.setAuditBusy(false, "sitemap 数据源未接入")
		return
	}
	site := *s.currentSite
	sitemapURL := strings.TrimSpace(s.auditSitemapURL)
	if sitemapURL == "" {
		sitemapURL = siteBaseURL(&site) + "/sitemap_index.xml"
	}
	s.auditMu.Lock()
	if s.auditBusy {
		s.auditMu.Unlock()
		return
	}
	s.auditToken++
	token := s.auditToken
	s.auditBusy = true
	s.auditBusyNote = "正在读取 sitemap…"
	s.auditSitemapNote = ""
	s.auditMu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		result, err := s.discoverSitemap(ctx, site, sitemapURL)
		s.auditMu.Lock()
		if token == s.auditToken {
			s.auditBusy = false
			if err != nil {
				s.auditBusyNote = "Sitemap 读取失败：" + err.Error()
			} else {
				s.auditBusyNote = ""
				s.auditSitemapURLs = result.URLs
				s.auditSitemapNote = sitemapNote(result)
			}
		}
		s.auditMu.Unlock()
		c.Invalidate()
	}()
}

// startFullSiteAudit 发现 sitemap 全部页面并执行逐页体检。
func (s *Shell) startFullSiteAudit(c *ui.Context) {
	if s.currentSite == nil || s.dep.Reports == nil || s.dep.Sitemap == nil {
		s.setAuditBusy(false, "全站体检依赖未接入")
		return
	}
	site := *s.currentSite
	sitemapURL := strings.TrimSpace(s.auditSitemapURL)
	if sitemapURL == "" {
		sitemapURL = siteBaseURL(&site) + "/sitemap_index.xml"
	}
	limit := auditPageLimit(s.auditMaxPages)
	s.auditMu.Lock()
	if s.auditBusy {
		s.auditMu.Unlock()
		return
	}
	urls := append([]string(nil), s.auditSitemapURLs...)
	s.auditToken++
	token := s.auditToken
	s.auditBusy = true
	s.auditBusyNote = "正在准备全站体检…"
	s.auditMu.Unlock()

	s.reportMu.Lock()
	if s.reportRunning {
		s.reportMu.Unlock()
		s.setAuditBusy(false, "已有报告正在执行")
		return
	}
	s.reportToken++
	reportToken := s.reportToken
	s.reportRunning = true
	s.reportView = nil
	s.reportErr = ""
	s.reportID = "audit-urls"
	s.reportTitle = "全站体检"
	s.reportMu.Unlock()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		if len(urls) == 0 {
			s.setAuditBusy(true, "正在读取 sitemap…")
			result, err := s.discoverSitemap(ctx, site, sitemapURL)
			if err != nil {
				s.failReport(reportToken, "Sitemap 读取失败："+err.Error())
				s.setAuditBusy(false, "")
				c.Invalidate()
				return
			}
			urls = result.URLs
			s.auditMu.Lock()
			if token == s.auditToken {
				s.auditSitemapURLs = append([]string(nil), urls...)
				s.auditSitemapNote = sitemapNote(result)
			}
			s.auditMu.Unlock()
		}
		if len(urls) == 0 {
			s.failReport(reportToken, "Sitemap 未发现可体检的页面 URL")
			s.setAuditBusy(false, "")
			c.Invalidate()
			return
		}
		omitted := 0
		if len(urls) > limit {
			omitted = len(urls) - limit
			urls = urls[:limit]
		}
		s.setAuditBusy(true, fmt.Sprintf("正在体检 %d 个页面…", len(urls)))
		params, err := json.Marshal(map[string]any{
			"urls": urls, "maxPages": len(urls), "concurrency": 4,
			"includePages": true, "includeIssues": true,
		})
		if err != nil {
			s.failReport(reportToken, err.Error())
		} else {
			_ = s.runReportForSiteWithParams(ctx, site, "audit-urls", params, reportToken)
			if omitted > 0 {
				s.auditMu.Lock()
				if token == s.auditToken {
					s.auditSitemapNote += fmt.Sprintf("；本次按上限只体检前 %d 页，另有 %d 页未检查", limit, omitted)
				}
				s.auditMu.Unlock()
			}
		}
		s.setAuditBusy(false, "")
		c.Invalidate()
	}()
}

// discoverSitemap 调用 sitemap 数据源并限制页面数量。
func (s *Shell) discoverSitemap(ctx context.Context, site Site, sitemapURL string) (SitemapDiscovery, error) {
	if s.dep.Sitemap == nil {
		return SitemapDiscovery{}, fmt.Errorf("sitemap 数据源未接入")
	}
	result, err := s.dep.Sitemap.Discover(ctx, siteBaseURL(&site), sitemapURL, 20000)
	if err != nil {
		return result, err
	}
	filtered, excluded := filterAuditURLs(result.URLs)
	result.URLs = filtered
	result.Excluded += excluded
	return result, nil
}

// auditExcludePatterns 是旧工作区固化的参数/Feed 排除规则。
var auditExcludePatterns = []string{
	"add-to-cart=", "orderby=", "filter_", "min_price=", "max_price=",
	"per_page=", "per_row=", "shop_view=", "stock_status=", "utm_",
	"gclid=", "fbclid=", "?s=", "/feed/",
}

// filterAuditURLs 排除购物车、排序、筛选、追踪参数与 Feed。
func filterAuditURLs(urls []string) ([]string, int) {
	out := make([]string, 0, len(urls))
	excluded := 0
	for _, value := range urls {
		lower := strings.ToLower(value)
		drop := false
		for _, pattern := range auditExcludePatterns {
			if strings.Contains(lower, pattern) {
				drop = true
				break
			}
		}
		if drop {
			excluded++
			continue
		}
		out = append(out, value)
	}
	return out, excluded
}

// sitemapNote 生成 sitemap 发现摘要。
func sitemapNote(result SitemapDiscovery) string {
	note := fmt.Sprintf("Sitemap 发现 %d 个页面 URL", len(result.URLs))
	if result.Sitemaps > 0 {
		note += fmt.Sprintf("（%d 个子图）", result.Sitemaps)
	}
	if result.Excluded > 0 {
		note += fmt.Sprintf("；已排除 %d 个参数/Feed URL", result.Excluded)
	}
	if result.Truncated {
		note += "；已达到发现上限，清单不完整"
	}
	if len(result.Errors) > 0 {
		note += "；" + result.Errors[0]
		if len(result.Errors) > 1 {
			note += fmt.Sprintf("（另有 %d 条错误）", len(result.Errors)-1)
		}
	}
	return note
}

// failReport 写入报告失败状态；迟到的响应不会覆盖新报告。
func (s *Shell) failReport(token int, message string) {
	s.reportMu.Lock()
	if token == s.reportToken {
		s.reportRunning = false
		s.reportErr = message
	}
	s.reportMu.Unlock()
}

// auditPageLimit 解析全站体检页数上限。
func auditPageLimit(value string) int {
	value = strings.TrimSpace(value)
	if value == "" {
		return 2000
	}
	limit := 0
	for _, ch := range value {
		if ch < '0' || ch > '9' {
			return 2000
		}
		limit = limit*10 + int(ch-'0')
		if limit > 10000 {
			return 10000
		}
	}
	if limit <= 0 {
		return 2000
	}
	return limit
}

// startURLInspection 在后台读取 GSC URL Inspection。
func (s *Shell) startURLInspection(c *ui.Context) {
	if s.currentSite == nil {
		return
	}
	target := strings.TrimSpace(s.inspectURL)
	if !validHTTPURL(target) {
		s.setInspectError("请输入 http(s) 开头的页面 URL")
		return
	}
	inspector, ok := s.dep.Overview.(urlInspector)
	if !ok {
		s.setInspectError("GSC URL Inspection 未接入")
		return
	}
	s.auditMu.Lock()
	if s.inspectLoading {
		s.auditMu.Unlock()
		return
	}
	s.auditToken++
	token := s.auditToken
	s.inspectLoading = true
	s.inspectErr = ""
	s.inspectResult = nil
	s.auditMu.Unlock()
	site := dashboard.Site{Key: s.currentSite.Key, Domain: s.currentSite.Domain, Label: s.currentSite.Label}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		result, err := inspector.InspectURL(ctx, site, target)
		s.auditMu.Lock()
		if token == s.auditToken {
			s.inspectLoading = false
			if err != nil {
				s.inspectErr = err.Error()
			} else {
				s.inspectResult = &result
			}
		}
		s.auditMu.Unlock()
		c.Invalidate()
	}()
}

// setInspectError 线程安全地写入 URL Inspection 错误。
func (s *Shell) setInspectError(message string) {
	s.auditMu.Lock()
	s.inspectLoading = false
	s.inspectErr = message
	s.inspectResult = nil
	s.auditMu.Unlock()
}

// renderInspection 绘制 URL Inspection 结果。
func (s *Shell) renderInspection(c *ui.Context, t *ui.Theme) {
	s.auditMu.Lock()
	loading, errText, result := s.inspectLoading, s.inspectErr, s.inspectResult
	s.auditMu.Unlock()
	if loading {
		renderStatus(c, t, StatusLoading, "正在读取 Google 索引状态…")
		return
	}
	if errText != "" {
		renderStatus(c, t, StatusError, "URL 检索失败："+errText)
	}
	if result == nil {
		ui.Text(c, "URL Inspection 是只读状态，不代表请求 Google 收录，也不能替代全站收录率。").
			FontSize(11).TextColor(t.TextMuted)
		return
	}
	ui.Divider(c)
	verdictColor := t.Warning
	if strings.EqualFold(result.Verdict, "PASS") {
		verdictColor = t.Success
	} else if strings.EqualFold(result.Verdict, "FAIL") {
		verdictColor = t.Danger
	}
	ui.Row(c).AlignItems(ui.Center).Gap(8).Wrap().Children(func() {
		tintedBadge(c, "Verdict "+orUnknown(result.Verdict), verdictColor)
		tintedBadge(c, orUnknown(result.CoverageState), t.TextMuted)
	})
	ui.Grid(c).Columns(gridColumns(c, 2)).GapX(24).GapY(8).Children(func() {
		metaRow(c, t, "robots.txt", orUnknown(result.RobotsTxtState), ui.Color{})
		metaRow(c, t, "索引许可", orUnknown(result.IndexingState), ui.Color{})
		metaRow(c, t, "抓取状态", orUnknown(result.PageFetchState), ui.Color{})
		metaRow(c, t, "最近抓取", orUnknown(result.LastCrawlTime), ui.Color{})
		metaRow(c, t, "Google canonical", orUnknown(result.GoogleCanonical), ui.Color{})
		metaRow(c, t, "用户 canonical", orUnknown(result.UserCanonical), ui.Color{})
	})
	for _, warning := range result.Warnings {
		ui.Text(c, "说明："+warning).FontSize(11).TextColor(t.TextMuted)
	}
}

// sampleStrings 返回最多 n 个示例值。
func sampleStrings(values []string, n int) []string {
	if len(values) < n {
		n = len(values)
	}
	return values[:n]
}
