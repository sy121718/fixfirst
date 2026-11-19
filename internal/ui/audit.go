package ui

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/dashboard"
	"mygo-seo/internal/sitefile"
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
	Outside    int
	knownURLs  []string // 含未入送检候选的参数/Feed 页，发现后即归档。
	Errors     []string
	Truncated  bool
	Discovered time.Time
}

// SitemapSource 提供 sitemap 页面清单。
type SitemapSource interface {
	Discover(ctx context.Context, startURL, sitemapURL string, limit int) (SitemapDiscovery, error)
}

const (
	fullAuditAction = "report-site-audit"
	urlAuditAction  = "report-check-url"
)

// auditForms 只在 UI 线程更换表单与读取任务；报告快照由 reportMu 保护。
type auditForms struct {
	auditDraft      *auditDraft
	sitemapRead     *auditRead
	indexRead       *auditRead
	lastReport      auditReportRequest
	reportInList    bool
	archiveWarnings map[sitefile.Scope]string // reportMu 保护，切站后仍可回原站看到写入失败。
}

// auditDraft 绑定打开时的站点；重新打开，即使是同站同种操作，也是新草稿。
type auditDraft struct {
	id                      string
	site                    Site
	target, limit           string
	cleanTarget, cleanLimit string
	err                     string
	showDiscoveryErrors     bool
}

// auditRead 的结果仅对发起读取的草稿及 URL 可见；关闭 done 后才可读结果。
type auditRead struct {
	owner      *auditDraft
	target     string
	done       chan struct{}
	discovery  SitemapDiscovery
	inspection dashboard.URLInspection
	err        error
}

func (r *auditRead) busy() bool {
	if r == nil {
		return false
	}
	select {
	case <-r.done:
		return false
	default:
		return true
	}
}

func sameAuditSite(site Site, current *Site) bool {
	return current != nil && site.Key == current.Key && site.Domain == current.Domain &&
		site.ID == current.ID && site.WorkspaceID == current.WorkspaceID
}

// resetAuditForms 解除界面绑定；离页再回来仍能看见同站请求在忙，但不会收取旧草稿的回包。
func (s *Shell) resetAuditForms() {
	if f := s.auditDraft; f != nil && s.actionOpen(f.id) {
		s.closeAction()
	}
	s.auditDraft = nil
	if !s.sitemapRead.busy() || !sameAuditSite(s.sitemapRead.owner.site, s.currentSite) {
		s.sitemapRead = nil
	}
	if !s.indexRead.busy() || !sameAuditSite(s.indexRead.owner.site, s.currentSite) {
		s.indexRead = nil
	}
	s.reportMu.Lock()
	s.reportInList = s.reportID != ""
	s.reportMu.Unlock()
}

func (s *Shell) openAudit(id string) {
	if s.currentSite == nil {
		return
	}
	site := *s.currentSite
	f := &auditDraft{id: id, site: site, target: siteBaseURL(&site) + "/"}
	if id == fullAuditAction {
		f.target += "sitemap_index.xml"
		f.limit = "2000"
	}
	f.cleanTarget, f.cleanLimit = f.target, f.limit
	s.auditDraft = f
	s.openAction(id)
}

// siteBaseURL 把 GSC 属性转换为可请求的站点根 URL。
func siteBaseURL(site *Site) string {
	value := strings.TrimSpace(auditProperty(*site))
	if strings.HasPrefix(value, "sc-domain:") {
		return "https://" + strings.TrimPrefix(value, "sc-domain:")
	}
	value = strings.TrimSuffix(value, "/")
	if !strings.HasPrefix(value, "http://") && !strings.HasPrefix(value, "https://") {
		value = "https://" + value
	}
	return value
}

// validHTTPURL 校验用户输入是无凭据的 http(s) URL。
func validHTTPURL(value string) bool {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || parsed.Hostname() == "" || parsed.User != nil {
		return false
	}
	return parsed.Scheme == "http" || parsed.Scheme == "https"
}

func (f *auditDraft) effectiveURL() string {
	target := strings.TrimSpace(f.target)
	if f.id == fullAuditAction && target == "" {
		return siteBaseURL(&f.site) + "/sitemap_index.xml"
	}
	return target
}

func (f *auditDraft) validateURL() bool {
	f.err = ""
	if !validHTTPURL(f.effectiveURL()) {
		f.err = "请输入不含凭据的 http(s) URL"
	} else if _, ok := auditTarget(f.site, f.effectiveURL()); !ok {
		f.err = "URL 必须属于当前站点属性且不能携带凭据"
	}
	return f.err == ""
}

// startAuditRead 在用户明确提交后才发现页面或查询 Google，不自动重试。
func (s *Shell) startAuditRead(c *ui.Context, f *auditDraft) {
	if !sameAuditSite(f.site, s.currentSite) || !s.actionOpen(f.id) || !f.validateURL() {
		return
	}
	job := &auditRead{owner: f, target: f.effectiveURL(), done: make(chan struct{})}
	boundSite := f.site
	target, _ := auditTarget(boundSite, job.target)
	var read func()
	if f.id == fullAuditAction {
		if s.dep.Sitemap == nil || s.sitemapRead.busy() {
			return
		}
		s.sitemapRead = job
		read = func() {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			defer cancel()
			h, err := s.beginHistory(ctx, boundSite, "sitemap", target)
			if err != nil {
				job.err = err
				return
			}
			job.discovery, job.err = s.discoverSitemap(ctx, boundSite, target)
			if saveErr := h.discovery(ctx, job.discovery, job.err); saveErr != nil {
				job.err = errors.Join(job.err, saveErr)
			}
			status, note := "succeeded", ""
			if job.err != nil {
				status, note = "failed", failedHistoryNote(job.err)
			}
			job.err = errors.Join(job.err, h.finish(ctx, status, note, nil))
		}
	} else {
		inspector, ok := s.dep.Overview.(urlInspector)
		if !ok || s.indexRead.busy() {
			return
		}
		s.indexRead = job
		site := dashboard.Site{Key: boundSite.Key, Domain: auditProperty(boundSite), Label: boundSite.Label}
		read = func() {
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			h, err := s.beginHistory(ctx, boundSite, "url-inspection", target)
			if err != nil {
				job.err = err
				return
			}
			if err = h.requested(ctx, []string{target}); err != nil {
				job.err = errors.Join(err, h.finish(ctx, "failed", "送检记录未保存，未发起查询", nil))
				return
			}
			job.inspection, job.err = inspector.InspectURL(ctx, site, target)
			job.err = errors.Join(job.err, h.inspection(ctx, target, job.inspection, job.err))
		}
	}
	f.cleanTarget, f.cleanLimit = f.target, f.limit
	go func() {
		read()
		close(job.done)
		c.Invalidate()
	}()
}

// discoverSitemap 调用 sitemap 数据源；发现上限与实际体检的页数上限相互独立。
func (s *Shell) discoverSitemap(ctx context.Context, site Site, sitemapURL string) (SitemapDiscovery, error) {
	target, ok := auditTarget(site, sitemapURL)
	if !ok {
		return SitemapDiscovery{}, errors.New("Sitemap URL 不属于当前属性或含凭据")
	}
	result, err := s.dep.Sitemap.Discover(ctx, siteBaseURL(&site), target, 20000)
	// 数据源只判断同站；工作区必须再检查完整前缀/端口，部分发现也要保留。
	if len(result.URLs) > 20000 {
		result.URLs, result.Truncated = result.URLs[:20000], true
	}
	seen := make(map[string]bool, len(result.URLs))
	result.knownURLs = make([]string, 0, len(result.URLs))
	for _, raw := range result.URLs {
		u, ok := auditTarget(site, raw)
		if !ok {
			result.Outside++
			continue
		}
		if !seen[u] {
			seen[u] = true
			result.knownURLs = append(result.knownURLs, u)
		}
	}
	filtered, excluded := filterAuditURLs(result.knownURLs)
	result.URLs = filtered
	result.Excluded += excluded
	return result, err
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

// sitemapNote 生成 sitemap 发现摘要，不把有错误或达到上限的清单称为完整。
func sitemapNote(result SitemapDiscovery) string {
	note := fmt.Sprintf("Sitemap 发现 %d 个页面 URL", len(result.URLs))
	if result.Sitemaps > 0 {
		note += fmt.Sprintf("（%d 个已读取的站点地图）", result.Sitemaps)
	}
	if result.Excluded > 0 {
		note += fmt.Sprintf("；已排除 %d 个参数/Feed URL", result.Excluded)
	}
	if result.Outside > 0 {
		note += fmt.Sprintf("；已跳过 %d 个不属于当前属性或不安全的 URL", result.Outside)
	}
	if result.Truncated {
		note += "；已达到发现上限，清单不完整"
	}
	if len(result.Errors) > 0 {
		note += fmt.Sprintf("；发现有 %d 条错误：%s", len(result.Errors), result.Errors[0])
	}
	return note
}

// auditPageLimit 给出默认和硬上限。表单提交还需校验输入，避免静默扩大抓取范围。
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

func (f *auditDraft) checkedLimit() (int, bool) {
	value := strings.TrimSpace(f.limit)
	limit := auditPageLimit(value)
	if value == "" {
		return limit, true
	}
	n, err := strconv.Atoi(value)
	return limit, err == nil && n == limit && n > 0 && n <= 10000
}
