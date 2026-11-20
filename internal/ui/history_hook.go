package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/dashboard"
	"mygo-seo/internal/sitefile"
)

// historyRun 只属于一次提交。切站、丢弃界面令牌或重试不会重新解释其归属。
type historyRun struct {
	shell   *Shell
	store   *sitefile.Store
	scope   sitefile.Scope
	run     sitefile.Run
	partial bool
}

// archiveFailure 只给原属性留一条本次会话的写入提醒，后台失败不能污染新站 UI。
func (s *Shell) archiveFailure(scope sitefile.Scope, kind string, err error) error {
	s.reportMu.Lock()
	defer s.reportMu.Unlock()
	if s.archiveWarnings == nil {
		s.archiveWarnings = make(map[sitefile.Scope]string)
	}
	s.archiveWarnings[scope] = "本站有未完整归档的运行（" + kind + "）：" + err.Error() + "。不会自动重试外部操作。"
	return err
}

func (s *Shell) beginHistory(ctx context.Context, site Site, kind, target string) (*historyRun, error) {
	scope := sitefile.Scope{WorkspaceID: site.WorkspaceID, SiteKey: site.Key}
	store, err := s.siteRecords()
	if err != nil {
		return nil, s.archiveFailure(scope, kind, fmt.Errorf("历史归档未能打开：%w", err))
	}
	if store == nil {
		return nil, nil
	}
	local, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	r, err := store.Begin(local, scope, kind, target)
	if err != nil {
		return nil, s.archiveFailure(scope, kind, fmt.Errorf("未能建立本站历史运行：%w", err))
	}
	return &historyRun{shell: s, store: store, scope: scope, run: r}, nil
}

func (h *historyRun) save(ctx context.Context, run sitefile.Run, pages []sitefile.Page) error {
	// 网络超时也要记录终态；单独给本地 SQLite 有界的写入机会。
	local, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if err := h.store.Record(local, h.scope, run, pages); err != nil {
		return h.shell.archiveFailure(h.scope, run.Kind, fmt.Errorf("本站历史归档失败：%w", err))
	}
	h.run = run
	return nil
}

func (h *historyRun) finish(ctx context.Context, status, note string, pages []sitefile.Page) error {
	if h == nil {
		return nil
	}
	if status == "succeeded" && h.partial {
		status = "partial"
	}
	r := h.run
	r.Status = status
	if r.Note != "" && note != "" {
		r.Note += "；"
	}
	r.Note += note
	return h.save(ctx, r, pages)
}

// failedHistoryNote 只归档可公开的失败类别；HTTP 错误正文、命令输出或认证细节不入库。
func failedHistoryNote(err error) string {
	switch {
	case errors.Is(err, context.Canceled):
		return "已取消"
	case errors.Is(err, context.DeadlineExceeded):
		return "请求超时"
	}
	var cause *contracts.Error
	if errors.As(err, &cause) {
		switch cause.Code {
		case contracts.CodeInvalidParams:
			return "报告参数无效"
		case contracts.CodeScopeMismatch, contracts.CodeScopeRequired:
			return "站点范围校验失败"
		case contracts.CodeUnknownOperation, contracts.CodeNotImplemented:
			return "报告执行通道不可用"
		case "crawl_unavailable":
			return "抓取服务不可用"
		}
	}
	return "执行失败，未获得完整结果"
}

// 宿主的站点键是原始属性；仅旧的内存数据源可能另外提供显示用的属性。
func auditProperty(site Site) string {
	if strings.HasPrefix(site.Key, "sc-domain:") || strings.HasPrefix(site.Key, "https://") || strings.HasPrefix(site.Key, "http://") {
		return site.Key
	}
	return site.Domain
}

func auditTarget(site Site, raw string) (string, bool) {
	return (sitefile.Scope{WorkspaceID: site.WorkspaceID, SiteKey: auditProperty(site)}).PageURL(raw)
}

func (h *historyRun) discovery(ctx context.Context, d SitemapDiscovery, readErr error) error {
	if h == nil {
		return nil
	}
	urls := d.knownURLs
	if urls == nil {
		urls = d.URLs
	}
	r := h.run
	if len(urls) > 0 || d.Sitemaps > 0 || (readErr == nil && len(d.Errors) == 0) {
		r.Discovered = new(len(urls))
	}
	h.partial = d.Truncated || len(d.Errors) > 0 || d.Excluded > 0 || d.Outside > 0
	r.Note = fmt.Sprintf("已读取 %d 个 Sitemap；排除 %d 个参数/Feed URL，跳过 %d 个属性外或不安全的 URL", d.Sitemaps, d.Excluded, d.Outside)
	if d.Truncated {
		r.Note += "；达到发现上限，清单不完整"
	}
	if len(d.Errors) > 0 {
		r.Note += fmt.Sprintf("；发现过程有 %d 条错误", len(d.Errors))
	}
	pages := make([]sitefile.Page, 0, len(urls))
	for _, u := range urls {
		pages = append(pages, sitefile.Page{URL: u, Discovered: true})
	}
	return h.save(ctx, r, pages)
}

func (h *historyRun) requested(ctx context.Context, urls []string) error {
	if h == nil || len(urls) == 0 {
		return nil
	}
	r := h.run
	r.Requested = new(len(urls))
	pages := make([]sitefile.Page, 0, len(urls))
	for _, u := range urls {
		pages = append(pages, sitefile.Page{URL: u, Requested: true})
	}
	return h.save(ctx, r, pages)
}

func (h *historyRun) inspection(ctx context.Context, url string, r dashboard.URLInspection, err error) error {
	if h == nil {
		return nil
	}
	p := sitefile.Page{URL: url, Requested: true, Inspected: true, Verdict: r.Verdict, CoverageState: r.CoverageState, RobotsTxtState: r.RobotsTxtState, IndexingState: r.IndexingState, PageFetchState: r.PageFetchState, LastCrawlTime: r.LastCrawlTime, GoogleCanonical: r.GoogleCanonical, UserCanonical: r.UserCanonical}
	switch {
	case err != nil:
		p.Status = "failed"
		h.run.Failed = new(1)
		return h.finish(ctx, p.Status, failedHistoryNote(err), []sitefile.Page{p})
	case p.Verdict == "" && p.CoverageState == "" && p.RobotsTxtState == "" && p.IndexingState == "" && p.PageFetchState == "" && p.LastCrawlTime == "" && p.GoogleCanonical == "" && p.UserCanonical == "":
		p.Status = "partial"
		return h.finish(ctx, p.Status, "Google 未返回可用的索引证据", []sitefile.Page{p})
	default:
		p.Checked, p.Status = true, "succeeded"
		h.run.Checked, h.run.Failed = new(1), new(0)
		if len(r.Warnings) > 0 {
			h.partial = true
		}
		return h.finish(ctx, p.Status, "来源：Google URL Inspection", []sitefile.Page{p})
	}
}

// reportURLs 对单页或清单的每一项绑定属性，既不借用最终跳转地址，也不扩大送检范围。
func reportURLs(site Site, id string, values map[string]json.RawMessage) ([]string, error) {
	var input []string
	switch id {
	case "audit-page":
		if raw := values["url"]; raw != nil {
			var u string
			if err := json.Unmarshal(raw, &u); err != nil {
				return nil, err
			}
			input = []string{u}
		}
	case "audit-urls":
		if raw := values["urls"]; raw != nil {
			if err := json.Unmarshal(raw, &input); err != nil {
				return nil, err
			}
		}
		if len(input) > 10000 {
			return nil, errors.New("全站体检最多送检 10000 页")
		}
	default:
		return nil, nil
	}
	urls := make([]string, 0, len(input))
	seen := make(map[string]bool, len(input))
	for _, raw := range input {
		u, ok := auditTarget(site, raw)
		if !ok {
			return nil, errors.New("送检 URL 不属于当前属性或含凭据")
		}
		if !seen[u] {
			seen[u] = true
			urls = append(urls, u)
		}
	}
	if len(urls) > 0 {
		if id == "audit-page" {
			values["url"] = mustJSON(urls[0])
		} else {
			values["urls"] = mustJSON(urls)
		}
	}
	return urls, nil
}

// dispatchRecordedReport 服务于同步与异步两条路径，先完成原站归档，再由界面判断令牌。
func (s *Shell) dispatchRecordedReport(ctx context.Context, site Site, id string, extra json.RawMessage, prepared ...*historyRun) (contracts.Result, error) {
	var result contracts.Result
	values := map[string]json.RawMessage{}
	var err error
	if len(extra) > 0 {
		err = json.Unmarshal(extra, &values)
		if err == nil && values == nil {
			err = errors.New("报告参数必须是对象")
		}
	}
	if err == nil {
		if paramErr := fillReportParams(site, id, values); paramErr != nil {
			return result, paramErr
		}
	}
	var urls []string
	if err == nil {
		urls, err = reportURLs(site, id, values)
	}
	var h *historyRun
	if len(prepared) > 0 {
		h = prepared[0]
	} else {
		target := ""
		if id == "audit-page" && len(urls) > 0 {
			target = urls[0]
		}
		var openErr error
		h, openErr = s.beginHistory(ctx, site, id, target)
		if openErr != nil {
			return result, openErr
		}
	}
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		err = h.requested(ctx, urls)
	}
	if err != nil {
		return result, errors.Join(err, h.finish(ctx, "failed", failedHistoryNote(err), nil))
	}
	values["site"] = mustJSON(auditProperty(site))
	result, err = s.dep.Reports.RunReport(ctx, contracts.Request{Scope: site.Scope(), Operation: "report." + id, Params: mustJSON(values)})
	if h == nil {
		return result, err
	}
	status, note := "partial", "报告未提供数据完整性"
	switch result.Status {
	case contracts.StatusComplete:
		status, note = "succeeded", "报告已完成"
	case contracts.StatusPartial:
		note = "报告只返回部分数据"
	case contracts.StatusEmpty:
		note = "报告未返回数据"
	case contracts.StatusFailed:
		status, note = "failed", "报告执行失败"
	case contracts.StatusDependencyMissing:
		status, note = "failed", "报告依赖未接入"
	}
	if err != nil {
		status, note = "failed", failedHistoryNote(err)
	}
	var pages []sitefile.Page
	if (id == "audit-page" || id == "audit-urls") && len(urls) > 0 {
		pages = auditHistoryPages(h.scope, id, urls, result.Data)
		checked, failed := 0, 0
		for _, p := range pages {
			if p.Checked {
				checked++
			}
			if p.Status == "failed" {
				failed++
			}
		}
		// 只有全部送检页都明确给出成功/失败时，零这个计数才是事实。
		known := checked+failed == len(urls)
		if checked > 0 || known {
			h.run.Checked = new(checked)
		}
		if failed > 0 || known {
			h.run.Failed = new(failed)
		}
		if !known || failed > 0 {
			h.partial = true
		}
		if len(pages) < len(urls) {
			h.partial = true
			note += fmt.Sprintf("；%d 个送检 URL 未返回逐页证据", len(urls)-len(pages))
		}
	}
	if saveErr := h.finish(ctx, status, note, pages); saveErr != nil {
		return result, errors.Join(err, saveErr)
	}
	return result, err
}

// crawlHistoryPage 是报告白名单投影：无 HTTP 正文、响应头、原始参数或 GSC 行。
type crawlHistoryPage struct {
	URL, FinalURL string
	HTTPStatus    int
	Title         struct {
		Present *bool
		Value   string
	}
	Canonical    struct{ Status, URL string }
	Indexability struct{ Noindex, Nofollow *bool }
	Rules        []struct{ ID, Title, Detail, Category, Severity string }
	Error        *struct{ Code string }
}

// auditHistoryPages 直接读取未被预览裁切的结构化结果，仅关联实际送检的请求 URL。
func auditHistoryPages(scope sitefile.Scope, id string, requested []string, raw json.RawMessage) []sitefile.Page {
	var report struct {
		URL              string
		FetchDiagnostics struct {
			RequestedURL, FinalURL, ErrorCode string
			HTTPStatus                        int
		}
		Page   *crawlHistoryPage
		Pages  []crawlHistoryPage
		Issues []struct {
			sitefile.Issue
			URL string
		}
	}
	if len(raw) == 0 || json.Unmarshal(raw, &report) != nil {
		return nil
	}
	if id == "audit-page" && report.Page != nil {
		p, d := report.Page, report.FetchDiagnostics
		if p.URL == "" {
			p.URL = d.RequestedURL
		}
		if p.URL == "" {
			p.URL = report.URL
		}
		if p.FinalURL == "" {
			p.FinalURL = d.FinalURL
		}
		if p.HTTPStatus == 0 {
			p.HTTPStatus = d.HTTPStatus
		}
		if p.Error == nil && d.ErrorCode != "" {
			p.Error = &struct{ Code string }{d.ErrorCode}
		}
		report.Pages = []crawlHistoryPage{*p}
	}
	allowed := make(map[string]string, len(requested))
	for _, u := range requested {
		// 抓取器会用 url.URL.String() 转义中文路径。仍以提交时的原 URL 作为档案键。
		if wire, err := url.Parse(u); err == nil && allowed[wire.String()] == "" {
			allowed[wire.String()] = u
		}
		allowed[u] = u
	}
	var out []sitefile.Page
	byURL := make(map[string]int, len(report.Pages))
	for _, obs := range report.Pages {
		u, ok := scope.PageURL(obs.URL)
		u = allowed[u]
		if !ok || u == "" {
			continue
		}
		if _, dup := byURL[u]; dup {
			continue
		}
		p := sitefile.Page{URL: u, FinalURL: obs.FinalURL, HTTPStatus: obs.HTTPStatus, Canonical: obs.Canonical.URL, CanonicalStatus: obs.Canonical.Status, Title: obs.Title.Value, TitlePresent: obs.Title.Present, Requested: true, Crawled: true}
		var directives []string
		if noindex := obs.Indexability.Noindex; noindex != nil {
			if *noindex {
				directives = append(directives, "noindex")
			} else {
				directives = append(directives, "未见 noindex")
			}
		}
		if nofollow := obs.Indexability.Nofollow; nofollow != nil {
			if *nofollow {
				directives = append(directives, "nofollow")
			} else {
				directives = append(directives, "未见 nofollow")
			}
		}
		p.Robots = strings.Join(directives, "；")
		p.Checked = obs.HTTPStatus != 0 && (obs.Error == nil || obs.Error.Code == "")
		if p.Checked {
			p.Status = "succeeded"
		} else if obs.Error != nil && obs.Error.Code != "" {
			p.Status = "failed"
			code := "fetch_failed"
			switch obs.Error.Code {
			case "redirect_invalid", "redirect_loop", "too_many_redirects", "timeout", "connection_error":
				code = obs.Error.Code
			}
			addPageIssue(&p, sitefile.Issue{RuleID: code, Title: "页面抓取失败", Category: "response"})
		} else {
			p.Status = "partial"
		}
		for _, f := range obs.Rules {
			addPageIssue(&p, sitefile.Issue{RuleID: f.ID, Title: f.Title, Detail: f.Detail, Severity: f.Severity, Category: f.Category})
		}
		byURL[u] = len(out)
		out = append(out, p)
	}
	for _, f := range report.Issues {
		// 单页报告的顶层 issue.url 取 finalUrl；只有该契约明确对应唯一请求。
		u, ok := scope.PageURL(f.URL)
		u = allowed[u]
		if id == "audit-page" && len(out) == 1 {
			u, ok = out[0].URL, true
		}
		if i, found := byURL[u]; ok && found {
			addPageIssue(&out[i], f.Issue)
		}
	}
	return out
}

func addPageIssue(p *sitefile.Page, f sitefile.Issue) {
	if f.RuleID == "" || slices.Contains(p.Issues, f.RuleID) {
		return
	}
	p.Issues = append(p.Issues, f.RuleID)
	p.Evidence = append(p.Evidence, f)
}
