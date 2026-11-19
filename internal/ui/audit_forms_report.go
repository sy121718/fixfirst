package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"
)

// auditReportRequest 保存一次提交，不从后续草稿、选中的站点或目录默认值拼凑重试。
type auditReportRequest struct {
	site          Site
	id, title     string
	params        json.RawMessage
	timeout       time.Duration
	target        string // 单页 URL 或全站体检的 Sitemap URL
	limit         int    // 大于零表示有 Sitemap 准备阶段
	discoveryNote string
	discovery     *SitemapDiscovery // 原始范围也随请求保存；重试不重新发现或丢掉未送检页。
	partialScope  bool
}

// prepareURLs 固定实际送检的清单；运行报告失败后重试不得重新发现或扩展范围。
func (r *auditReportRequest) prepareURLs(d SitemapDiscovery) error {
	r.discovery = &d
	r.discoveryNote = sitemapNote(d)
	if len(d.URLs) == 0 {
		return fmt.Errorf("Sitemap 未发现可体检的页面 URL，请核对地址后重新发现。%s", r.discoveryNote)
	}
	n := min(len(d.URLs), r.limit)
	r.partialScope = n < len(d.URLs) || d.Truncated || len(d.Errors) > 0 || d.Excluded > 0 || d.Outside > 0
	r.discoveryNote += fmt.Sprintf("；本次送检 %d 页", n)
	if n < len(d.URLs) {
		r.discoveryNote += fmt.Sprintf("，另有 %d 页因体检上限未送检", len(d.URLs)-n)
	}
	r.params = mustJSON(map[string]any{"urls": d.URLs[:n], "maxPages": n, "concurrency": 4, "includePages": true, "includeIssues": true})
	return nil
}

// rememberReportLocked 给同步报告也留存同一份可重试请求。调用方持有 reportMu。
func (s *Shell) rememberReportLocked(site Site, params json.RawMessage, timeout time.Duration) {
	s.lastReport = auditReportRequest{site: site, id: s.reportID, title: s.reportTitle, params: append(json.RawMessage(nil), params...), timeout: timeout}
	s.reportInList = false
}

// startBoundReport 使用提交时的站点和参数，通过既有报告通道执行。
func (s *Shell) startBoundReport(c *ui.Context, req auditReportRequest) bool {
	if !sameAuditSite(req.site, s.currentSite) || s.dep.Reports == nil || (req.limit > 0 && s.dep.Sitemap == nil) {
		return false
	}
	if req.title == "" {
		req.title = reportTitle(req.id)
	}
	if req.timeout <= 0 {
		req.timeout = 2 * time.Minute
	}
	req.params = append(json.RawMessage(nil), req.params...)
	s.reportMu.Lock()
	if s.reportRunning {
		s.reportMu.Unlock()
		return false
	}
	s.reportToken++
	token := s.reportToken
	s.reportID, s.reportTitle, s.reportView, s.reportErr = req.id, req.title, nil, ""
	s.reportRunning, s.reportInList, s.lastReport = true, false, req
	s.reportMu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), req.timeout)
		defer cancel()
		defer c.Invalidate()
		if req.limit == 0 {
			_ = s.runReportForSiteWithParams(ctx, req.site, req.id, req.params, token)
			return
		}
		h, err := s.beginHistory(ctx, req.site, req.id, req.target)
		if err == nil {
			d := req.discovery
			if len(req.params) == 0 {
				var found SitemapDiscovery
				found, err = s.discoverSitemap(ctx, req.site, req.target)
				d = &found
				if err == nil {
					err = req.prepareURLs(found)
				}
			}
			// 无论是预览清单、直接开始还是重试，都在发出抓取请求前持久化完整发现。
			if d != nil {
				err = errors.Join(err, h.discovery(ctx, *d, err))
			}
			if h != nil && req.partialScope {
				h.partial = true
			}
		}
		if err != nil {
			err = errors.Join(err, h.finish(ctx, "failed", failedHistoryNote(err), nil))
		}
		s.reportMu.Lock()
		if s.reportToken == token {
			s.lastReport = req
			if err != nil {
				s.reportRunning, s.reportErr = false, "Sitemap 准备失败："+err.Error()
			}
		}
		s.reportMu.Unlock()
		if err != nil {
			return
		}
		c.Invalidate()
		_ = s.runReportForSiteWithParams(ctx, req.site, req.id, req.params, token, h)
	}()
	return true
}
