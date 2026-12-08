package ui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"mygo-seo/internal/sitefile"
)

// prepareDetailPane 装配一个列表快照。页面证据在后台合并，未就绪时返回 false，
// 由调用方渲染加载态并在下一帧重试。
func (s *Shell) prepareDetailPane(c *ui.Context, p *detailPane) bool {
	d := s.siteDetail.local
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	var rows []detailRow
	p.err = ""
	switch p.kind {
	case "queries", "page":
		rows = detailGSCList(d.scope, p.search.snapshot, "query", nil)
		if p.kind == "page" {
			if !s.ensureDetailPages(c, p) {
				p.list.setRows(nil)
				return false
			}
			var history []detailRow
			p.err = d.pageErr
			if d.store != nil {
				runs, err := d.store.PageHistory(ctx, d.scope, p.key)
				if err != nil {
					p.err = "读取页面历史失败：" + err.Error()
				}
				for _, r := range runs {
					history = append(history, detailRunRow(r))
				}
			}
			p.history.setRows(history)
		}
	case "pages":
		if !s.ensureDetailPages(c, p) {
			p.list.setRows(nil)
			return false
		}
		rows, p.err = detailGSCList(d.scope, p.search.snapshot, "page", d.pages), d.pageErr
	case "query":
		rows = detailGSCList(d.scope, p.search.snapshot, "page", nil)
	case "ranks":
		if s.dep.Rankings == nil {
			p.err = "未接入本地排名记录。"
		}
		rows = d.rankRows(s.dep.Rankings)
	case "audits", "activity":
		rows, p.err = d.activities(p.kind == "audits"), d.runErr
	case "rank":
		if _, ok := d.words[p.key]; !ok {
			p.err = "此关键词已不在本站跟踪列表。"
			break
		}
		source, ok := s.dep.Rankings.(RankHistorySource)
		if !ok {
			p.err = "当前数据源未接入按站点隔离的全部排名历史。"
			break
		}
		history, err := source.History(d.scope.SiteKey, p.key)
		if err != nil {
			p.err = "读取排名历史失败：" + err.Error()
			break
		}
		for i, check := range history {
			if check.KeywordID != p.key {
				continue
			}
			row := detailRow{key: strconv.Itoa(i), title: detailTime(check.At), at: check.At,
				summary: fmt.Sprintf("SERP 位次 %s · URL %s · 批次费用（USD）%s", detailRankPosition(check, true), orUnknown(check.URL), orUnknown(check.Cost))}
			if check.Found && check.Position > 0 {
				row.metrics.Position = new(float64(check.Position))
			}
			rows = append(rows, row)
		}
	case "run":
		p.runPages = nil
		if _, ok := d.run(p.key); !ok || d.store == nil {
			p.err = "未找到此属性的运行记录。"
			break
		}
		pages, err := d.store.Pages(ctx, d.scope, p.key)
		if err != nil {
			p.err = "读取本次运行页面失败：" + err.Error()
			break
		}
		p.runPages = pages
		p.setRunRows()
		return true
	case "task":
		task, ok := d.tasks[p.key]
		if !ok {
			p.err = "未找到本站的自动化记录。"
			break
		}
		for i, step := range task.Steps {
			rows = append(rows, detailRow{key: fmt.Sprintf("step-%d", i), title: step.Title, at: step.UpdatedAt,
				summary: automationStatusLabel(step.Status) + " · " + detailTime(step.UpdatedAt) + " · " + step.Detail})
		}
		for i, ev := range task.Evidence {
			rows = append(rows, detailRow{key: fmt.Sprintf("evidence-%d", i), title: ev.Label, at: ev.At, summary: detailTime(ev.At) + " · " + ev.Detail})
		}
	}
	p.list.setRows(rows)
	return true
}

func (p *detailPane) setRunRows() {
	rows := make([]detailRow, 0, len(p.runPages))
	for i := range p.runPages {
		page := &p.runPages[i]
		if p.onlyIssues && len(page.Issues) == 0 && len(page.Evidence) == 0 {
			continue
		}
		summary := pageSources(page) + " · " + detailPageStage(page) + " · " + strings.Join(page.Issues, "、")
		for _, e := range page.Evidence {
			summary += " " + strings.Join([]string{e.RuleID, e.Title, e.Severity, e.Category}, " ")
		}
		rows = append(rows, detailRow{kind: "run-page", key: page.URL, title: page.URL, summary: summary, page: page})
	}
	p.list.setRows(rows)
}

func detailPageStage(p *sitefile.Page) string {
	switch {
	case p.Checked:
		return "已检查"
	case p.Requested:
		return "已送检，未取得完整结果"
	case p.Discovered:
		return "仅发现，未送检"
	default:
		return "未采集"
	}
}

// renderDetailPage 展示请求 URL 的直接证据；最终地址和 canonical 只是观测值，不作为本站页面加入并集。
func renderDetailPage(c *ui.Context, p *sitefile.Page) {
	t := c.Theme()
	if p == nil {
		settingsNote(c, "无该 URL 的本地抓取或索引检查记录。", t.TextMuted)
		return
	}
	sectionHeading(c, t, "页面证据", pageSources(p))
	metaRow(c, t, "送检状态", detailPageStage(p), ui.Color{})
	if p.Status != "" {
		metaRow(c, t, "采集结果", detailStatus(p.Status), ui.Color{})
	}
	httpStatus := "未采集"
	if p.HTTPStatus != 0 {
		httpStatus = strconv.Itoa(p.HTTPStatus)
	}
	for _, v := range [][2]string{
		{"HTTP", httpStatus}, {"最终 URL", p.FinalURL}, {"标题", p.Title}, {"Canonical", p.Canonical}, {"Canonical 状态", p.CanonicalStatus}, {"Robots", p.Robots},
		{"Google 索引结论", p.Verdict}, {"覆盖状态", p.CoverageState}, {"Google Robots", p.RobotsTxtState}, {"Google 索引许可", p.IndexingState},
		{"Google 抓取状态", p.PageFetchState}, {"上次 Google 抓取", p.LastCrawlTime}, {"Google 选定 Canonical", p.GoogleCanonical}, {"用户声明 Canonical", p.UserCanonical},
	} {
		if v[1] != "" || v[0] == "Canonical" || v[0] == "Google 索引结论" {
			metaRow(c, t, v[0], orUnknown(v[1]), ui.Color{})
		}
	}
	if p.TitlePresent != nil && !*p.TitlePresent {
		settingsNote(c, "页面已检查，未找到标题。", t.Warning)
	}
	if len(p.Issues) == 0 && len(p.Evidence) == 0 {
		return
	}
	sectionHeading(c, t, "问题证据", "")
	seen := make(map[string]bool, len(p.Evidence))
	for _, issue := range p.Evidence {
		seen[issue.RuleID] = true
		ui.Text(c, strings.Join([]string{issue.RuleID, issue.Title, issue.Severity, issue.Category}, " ")).FontWeight(600).FontSize(13)
		if issue.Detail != "" {
			settingsNote(c, issue.Detail, t.TextMuted)
		}
	}
	for _, issue := range p.Issues {
		if !seen[issue] {
			settingsNote(c, issue, t.TextMuted)
		}
	}
}

func (s *Shell) renderDetailOverview(c *ui.Context) {
	d, local, t := &s.siteDetail, s.siteDetail.local, c.Theme()
	sectionHeading(c, t, "本站总览", "仅读取所选属性的本机证据")
	metaRow(c, t, "GSC 权限", orUnknown(d.site.Connection), ui.Color{})
	metaRow(c, t, "GA4 绑定", orUnknown(d.site.GA4Property), ui.Color{})
	if local.overviewErr != "" {
		settingsNote(c, local.overviewErr, t.Warning)
	}
	o := local.overview
	if o == nil {
		settingsNote(c, "所选日期范围尚无本站概览缓存；不借用首页指标。", t.TextMuted)
	} else {
		settingsNote(c, fmt.Sprintf("%s 至 %s · 缓存于 %s", o.Range.StartDate, o.Range.EndDate, detailTime(local.cacheAt)), t.TextMuted)
		// 旧聚合中没有逐指标的缺失标记；避免把补齐日期产生的零当作观测值。
		if o.Search.Impressions > 0 || o.Search.Clicks > 0 {
			metaRow(c, t, "GSC 点击 / 展示", formatCount(o.Search.Clicks)+" / "+formatCount(o.Search.Impressions), ui.Color{})
			if o.Search.Impressions > 0 {
				metaRow(c, t, "点击率 / 平均位置", formatPercent(o.Search.CTR)+" / "+formatPosition(o.Search.Position), ui.Color{})
			}
		} else {
			settingsNote(c, "该范围没有可验证的 GSC 聚合指标。", t.TextMuted)
		}
		if o.GA4.Connected && (len(o.GA4.Daily) > 0 || o.GA4.Users > 0 || o.GA4.Sessions > 0) {
			metaRow(c, t, "GA4 会话 / 用户", formatCount(o.GA4.Sessions)+" / "+formatCount(o.GA4.Users), ui.Color{})
		} else {
			settingsNote(c, "GA4 会话与用户未采集。", t.TextMuted)
		}
		if o.Health.Known {
			metaRow(c, t, "缓存健康评估", fmt.Sprintf("%d · %s", o.Health.Score, o.Health.Grade), ui.Color{})
		}
		for _, warning := range o.Warnings {
			settingsNote(c, warning, t.Warning)
		}
	}
	sectionHeading(c, t, "本站档案记录", "")
	tracked := "未接入"
	if local.words != nil {
		tracked = strconv.Itoa(len(local.words))
	}
	metaRow(c, t, "独立跟踪关键词", tracked, ui.Color{})
	if local.tasks != nil {
		metaRow(c, t, "本站自动化运行", strconv.Itoa(len(local.tasks)), ui.Color{})
	}
	if local.runErr != "" {
		settingsNote(c, local.runErr, t.Warning)
	}
	for _, run := range local.runs {
		if isDetailAudit(run.Kind) {
			row := detailRunRow(run)
			metaRow(c, t, "最近体检", row.summary, ui.Color{})
			metaRow(c, t, "该批发现 / 送检 / 已检查", detailInt(run.Discovered)+" / "+detailInt(run.Requested)+" / "+detailInt(run.Checked), ui.Color{})
			if ui.Button(c, "查看最近体检").Clicked() {
				s.openDetailRow(row)
			}
			return
		}
	}
	settingsNote(c, "尚无本站体检记录。", t.TextMuted)
}
