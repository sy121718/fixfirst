package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/dashboard"
	"mygo-seo/internal/sitefile"
)

// renderArchiveWarning 在报告目录或结果顶部保留原属性的本地写入失败，不重放外部操作。
func (s *Shell) renderArchiveWarning(c *ui.Context, t *ui.Theme) {
	site := s.currentSite
	if site == nil {
		return
	}
	scope := sitefile.Scope{WorkspaceID: site.WorkspaceID, SiteKey: site.Key}
	s.reportMu.Lock()
	warning := s.archiveWarnings[scope]
	s.reportMu.Unlock()
	if warning == "" {
		return
	}
	renderStatus(c, t, StatusError, warning)
	if ui.Button(c, "知道了，关闭归档提醒").Clicked() {
		s.reportMu.Lock()
		if s.archiveWarnings[scope] == warning {
			delete(s.archiveWarnings, scope)
		}
		s.reportMu.Unlock()
	}
}

// renderAuditForm 只挂载当前操作，普通报告目录不创建输入框，也不读取网络。
func (s *Shell) renderAuditForm(c *ui.Context, t *ui.Theme, reportBusy bool) {
	f := s.auditDraft
	if f == nil || !s.actionOpen(f.id) || !sameAuditSite(f.site, s.currentSite) {
		return
	}
	full := f.id == fullAuditAction
	title, job := "查 URL", s.indexRead
	if full {
		title, job = "全站体检", s.sitemapRead
	}
	busy := job.busy()
	own := job != nil && job.owner == f && job.target == f.effectiveURL()
	var discovery *SitemapDiscovery
	if full && own && !busy && job.err == nil {
		discovery = &job.discovery
	}
	closeLabel := ""
	if busy || own {
		closeLabel = "关闭"
	}
	s.renderAction(c, actionSpec{ID: f.id, Title: title + " · " + f.site.Label, Drawer: full,
		Dirty: !busy && (f.target != f.cleanTarget || f.limit != f.cleanLimit), CloseLabel: closeLabel}, func() {
		ui.Text(c, "目标属性："+f.site.Domain).FontSize(13).TextColor(t.TextMuted)
		label, placeholder := "页面 URL", "https://example.com/page"
		if full {
			sectionHeading(c, t, "体检范围", "仅检查 Sitemap 中的页面")
			label, placeholder = "Sitemap URL", "https://example.com/sitemap_index.xml"
		}
		targetBefore := f.target
		formField(c, t, label, func() {
			ui.TextInput(c, &f.target).Label(label).Placeholder(placeholder).FillWidth().ReadOnly(busy && own)
		})
		if f.target != targetBefore {
			f.err, f.showDiscoveryErrors = "", false
			if job == nil || job.target != f.effectiveURL() {
				own, discovery = false, nil
			}
		}
		if full {
			limitBefore := f.limit
			formField(c, t, "最多体检页数", func() {
				ui.TextInput(c, &f.limit).Label("最多体检页数").Placeholder("2000").FillWidth().ReadOnly(busy && own)
			})
			if f.limit != limitBefore {
				f.err = ""
			}
			ui.Text(c, "留空使用当前站点的 /sitemap_index.xml、2000 页。每次最多发现 20000 个 URL，体检上限 10000 页；会排除参数和 Feed。").FontSize(13).TextColor(t.TextMuted)
			sectionHeading(c, t, "发现情况", "")
			if discovery != nil {
				ui.Text(c, sitemapNote(*discovery)).FontSize(14)
				if len(discovery.Errors) > 1 {
					ui.Collapsible(c, fmt.Sprintf("查看全部 %d 条发现错误", len(discovery.Errors)), &f.showDiscoveryErrors, func() {
						for _, item := range discovery.Errors {
							ui.Text(c, item).FontSize(13).TextColor(t.TextMuted)
						}
					})
				}
				if len(discovery.URLs) > 0 {
					ui.Text(c, "示例："+strings.Join(discovery.URLs[:min(3, len(discovery.URLs))], " · ")).FontSize(13).TextColor(t.TextMuted)
				} else {
					ui.Text(c, "未发现可体检的页面 URL，请核对地址后重新发现。").FontSize(14)
				}
			} else if busy {
				renderStatus(c, t, StatusLoading, "正在读取 Sitemap；关闭界面不会取消已发出的请求。")
			} else if own && job.err != nil {
				renderStatus(c, t, StatusError, "Sitemap 读取失败："+job.err.Error())
			} else {
				ui.Text(c, "还没有此地址的页面清单。先发现可预览范围，也可以直接开始体检。").FontSize(14)
			}
			sectionHeading(c, t, "准备操作", "")
			if limit, ok := f.checkedLimit(); ok {
				note := fmt.Sprintf("将从此 Sitemap 发现并抓取最多 %d 页。", limit)
				if discovery != nil {
					note = fmt.Sprintf("从已发现的 %d 页中送检 %d 页。", len(discovery.URLs), min(limit, len(discovery.URLs)))
				}
				ui.Text(c, note+"抓取检查标题、描述、canonical、H1 和 noindex，不代表 Google 索引状态或全站覆盖。").FontSize(14)
			}
			if s.dep.Sitemap == nil {
				renderStatus(c, t, StatusDependencyMissing, "Sitemap 数据源未接入，不能发现或体检页面。")
			}
		} else {
			ui.Text(c, "页面抓取体检检查该 URL 的网页证据，不查询 Google。").FontSize(14)
			ui.Text(c, "Google 索引检查只读，使用当前属性的 URL Inspection 配额，不会请求收录，也不是全站收录率。").FontSize(14)
			if _, ok := s.dep.Overview.(urlInspector); !ok {
				renderStatus(c, t, StatusDependencyMissing, "Google URL Inspection 未接入。")
			}
		}
		if s.dep.Reports == nil {
			renderStatus(c, t, StatusDependencyMissing, "报告执行通道未接入，不能启动页面抓取体检。")
		} else if reportBusy {
			renderStatus(c, t, StatusLoading, "已有报告正在执行，暂不能再开始体检。")
		}
		if !full {
			switch {
			case busy:
				renderStatus(c, t, StatusLoading, "正在查询 Google 索引状态；关闭界面不会取消已发出的请求。")
			case own && job.err != nil:
				renderStatus(c, t, StatusError, "Google 索引检查失败："+job.err.Error())
			case own:
				renderInspection(c, t, &job.inspection)
			}
		}
		if f.err != "" {
			renderStatus(c, t, StatusError, f.err)
		}
	}, func() {
		if full {
			label := "发现页面"
			if own && !busy && (job.err != nil || len(job.discovery.URLs) == 0) {
				label = "重新发现"
			}
			if ui.Button(c, label).Disabled(busy || s.dep.Sitemap == nil).Clicked() {
				s.startAuditRead(c, f)
			}
			emptyList := discovery != nil && len(discovery.URLs) == 0
			if ui.PrimaryButton(c, "开始体检").Disabled(busy || reportBusy || emptyList || s.dep.Reports == nil || s.dep.Sitemap == nil).Clicked() {
				s.submitAuditReport(c, f, discovery)
			}
			return
		}
		if ui.Button(c, "页面抓取体检").Disabled(reportBusy || s.dep.Reports == nil).Clicked() {
			s.submitAuditReport(c, f, nil)
		}
		_, canInspect := s.dep.Overview.(urlInspector)
		label := "Google 索引检查"
		if own && !busy && job.err != nil {
			label = "重试索引检查"
		}
		if ui.PrimaryButton(c, label).Disabled(busy || !canInspect).Clicked() {
			s.startAuditRead(c, f)
		}
	})
}

func (s *Shell) submitAuditReport(c *ui.Context, f *auditDraft, discovery *SitemapDiscovery) {
	if !s.actionOpen(f.id) || !sameAuditSite(f.site, s.currentSite) || !f.validateURL() {
		return
	}
	req := auditReportRequest{site: f.site, target: f.effectiveURL(), id: "audit-page", title: "单页体检", timeout: 2 * time.Minute}
	if f.id == fullAuditAction {
		limit, ok := f.checkedLimit()
		if !ok {
			f.err = "最多体检页数须为 1 至 10000 的整数；留空使用 2000。"
			return
		}
		req.id, req.title, req.timeout, req.limit = "audit-urls", "全站体检", 30*time.Minute, limit
		if discovery != nil {
			if err := req.prepareURLs(*discovery); err != nil {
				f.err = err.Error()
				return
			}
		}
	} else {
		req.params = mustJSON(map[string]string{"url": req.target})
	}
	if !s.startBoundReport(c, req) {
		f.err = "无法开始体检，请检查执行通道或等待正在运行的报告。"
		return
	}
	// 已提交才离开表单；后续成功、失败及重试都在原请求的报告页。
	s.closeAction()
}

// renderInspection 绘制 URL Inspection 的只读证据，不替 Google 推断缺失字段。
func renderInspection(c *ui.Context, t *ui.Theme, result *dashboard.URLInspection) {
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
		ui.Text(c, "说明："+warning).FontSize(13).TextColor(t.TextMuted)
	}
}
