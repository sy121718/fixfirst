package ui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"mygo-seo/internal/automation"
	"mygo-seo/internal/dashboard"
	"mygo-seo/internal/rank"
	"mygo-seo/internal/sitefile"
)

// detailRunLimit 是档案首屏读取的运行记录上限；窗口内更早的记录由逐页下钻获取。
const detailRunLimit = 500

// detailLocal 只缓存本次档案的只读数据，不引用 Shell 的当前站点、首页或全局选中任务。
type detailLocal struct {
	scope                                   sitefile.Scope
	store                                   *sitefile.Store
	runs                                    []sitefile.Run
	pages                                   map[string]*sitefile.Page
	words                                   map[string]rank.Keyword
	tasks                                   map[string]automation.Task
	overview                                *dashboard.Overview
	cacheAt                                 time.Time
	runErr, pageErr, overviewErr, legacyErr string
}

// detailJob 是一次档案首屏读取所需的只读依赖快照。
// 内存型来源（排名关键词、自动化任务、站点列表）只在 UI 线程读取，
// 后台 goroutine 只做磁盘与缓存查询，避免跨线程触碰 Shell 的可变状态。
type detailJob struct {
	site     Site
	days     int
	store    *sitefile.Store
	storeErr error
	cache    DataCache
	words    map[string]rank.Keyword
	tasks    map[string]automation.Task
	// legacyErr 命中时整份档案只保留运行记录，不混入同键其它工作区的数据。
	legacyErr string
}

// detailJobSnapshot 在 UI 线程收集只读依赖，供后台读取使用。
func (s *Shell) detailJobSnapshot(site Site, days int) detailJob {
	job := detailJob{site: site, days: days, cache: s.dep.Cache}
	job.store, job.storeErr = s.siteRecords()
	// 旧概览缓存、独立排名和自动化任务只记录完整属性键，不可猜测同键的工作区归属。
	for _, other := range s.sites {
		if other.Key == site.Key && other.WorkspaceID != site.WorkspaceID {
			job.legacyErr = "旧来源不含工作区，同键属性的概览、排名及自动化记录未混入。"
			return job
		}
	}
	if s.dep.Rankings != nil {
		job.words = make(map[string]rank.Keyword)
		for _, word := range s.dep.Rankings.ListKeywords(site.Key) {
			if word.SiteKey == site.Key && word.ID != "" {
				job.words[word.ID] = word
			}
		}
	}
	if s.dep.Automation != nil {
		job.tasks = make(map[string]automation.Task)
		for _, task := range s.dep.Automation.ListForSite(site.Key) {
			if task.SiteKey == site.Key && task.ID != "" {
				job.tasks[task.ID] = task
			}
		}
	}
	return job
}

// readDetailLocal 执行档案首屏读取，只在后台 goroutine 中运行：不读取 Shell 状态。
func readDetailLocal(job detailJob) *detailLocal {
	d := &detailLocal{
		scope:     sitefile.Scope{WorkspaceID: job.site.WorkspaceID, SiteKey: job.site.Key},
		words:     job.words,
		tasks:     job.tasks,
		legacyErr: job.legacyErr,
	}
	switch {
	case job.storeErr != nil:
		d.runErr, d.pageErr = job.storeErr.Error(), job.storeErr.Error()
	case job.store == nil:
		d.runErr, d.pageErr = "本站历史库未接入。", "本站历史库未接入。"
	default:
		d.store = job.store
		// 档案只展示所选日期窗口内的记录；更早的历史按需下钻，不进入首屏。
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		runs, err := job.store.RunsSince(ctx, d.scope, time.Now().AddDate(0, 0, -job.days), detailRunLimit)
		if err != nil {
			d.runErr = "读取本站运行失败：" + err.Error()
		} else {
			d.runs = runs
		}
	}
	if job.legacyErr != "" {
		return d
	}
	if job.cache != nil {
		o, at, found, err := job.cache.LoadOverview(job.site.Key, job.days)
		switch {
		case err != nil:
			d.overviewErr = "读取本站概览缓存失败：" + err.Error()
		case found && o.Site.Key == job.site.Key && o.Days == job.days:
			d.overview, d.cacheAt = &o, at
		}
	}
	return d
}

// readDetailPages 合并本站历史页面证据；只在后台 goroutine 中运行。
func readDetailPages(store *sitefile.Store, scope sitefile.Scope) (map[string]*sitefile.Page, string) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	pages, err := store.Pages(ctx, scope, "")
	if err != nil {
		return nil, "读取本站历史页面失败：" + err.Error()
	}
	out := make(map[string]*sitefile.Page, len(pages))
	for i := range pages {
		out[pages[i].URL] = &pages[i]
	}
	return out, ""
}

// detailGSCList 在整站页面视图合并所有已知 URL；精确联查只能返回该过滤条件下的 GSC 行。
func detailGSCList(scope sitefile.Scope, snap sitefile.SearchSnapshot, kind string, known map[string]*sitefile.Page) []detailRow {
	rows := make([]detailRow, 0, max(len(snap.Rows), len(known)))
	seen := make(map[string]bool, len(snap.Rows))
	for _, gsc := range snap.Rows {
		if gsc.Value == "" {
			continue
		}
		row := detailRow{kind: kind, key: gsc.Value, title: gsc.Value, metrics: gsc, summary: "GSC · " + detailSearchSummary(gsc)}
		if kind == "page" {
			url, ok := scope.PageURL(gsc.Value)
			if !ok {
				continue
			}
			seen[url] = true
			if p := known[url]; p != nil {
				row.summary = pageSources(p) + " · " + row.summary
			}
		}
		rows = append(rows, row)
	}
	for url, p := range known {
		if !seen[url] {
			rows = append(rows, detailRow{kind: "page", key: url, title: url, summary: pageSources(p) + " · GSC 指标未采集"})
		}
	}
	return rows
}

func pageSources(p *sitefile.Page) string {
	var sources []string
	if p.Discovered {
		sources = append(sources, "Sitemap")
	}
	if p.Crawled || p.Requested && !p.Inspected {
		sources = append(sources, "页面体检")
	}
	if p.Inspected {
		sources = append(sources, "Google 索引检查")
	}
	if len(sources) == 0 {
		return "本站历史"
	}
	return strings.Join(sources, " / ")
}

func detailRunKind(kind string) string {
	switch kind {
	case "audit-page":
		return "单页体检"
	case "audit-urls":
		return "全站体检"
	case "url-inspection":
		return "Google 索引检查"
	case "sitemap":
		return "Sitemap 发现"
	}
	return kind
}

func isDetailAudit(kind string) bool { return kind == "audit-page" || kind == "audit-urls" }

func detailRunRow(r sitefile.Run) detailRow {
	return detailRow{kind: "run", key: r.ID, title: detailRunKind(r.Kind) + " · " + r.Target, at: r.StartedAt,
		summary: fmt.Sprintf("%s · %s · %s", detailTime(r.StartedAt), detailStatus(r.Status), r.Note)}
}

func detailStatus(status string) string {
	switch status {
	case "running":
		return "执行中"
	case "succeeded", "complete":
		return "已完成"
	case "partial":
		return "部分完成"
	case "failed":
		return "失败"
	}
	return orUnknown(status)
}

func (d *detailLocal) run(id string) (sitefile.Run, bool) {
	for _, r := range d.runs {
		if r.ID == id {
			return r, true
		}
	}
	return sitefile.Run{}, false
}

func (d *detailLocal) activities(auditsOnly bool) []detailRow {
	rows := make([]detailRow, 0, len(d.runs))
	for _, r := range d.runs {
		if !auditsOnly || isDetailAudit(r.Kind) {
			rows = append(rows, detailRunRow(r))
		}
	}
	if !auditsOnly {
		for _, task := range d.tasks {
			rows = append(rows, detailRow{kind: "task", key: task.ID, title: "自动化 · " + task.Title, at: task.CreatedAt,
				summary: automationStatusLabel(task.Status) + " · " + detailTime(task.CreatedAt) + " · " + task.WorkflowTitle})
		}
	}
	return rows
}

func (d *detailLocal) rankRows(src RankSource) []detailRow {
	rows := make([]detailRow, 0, len(d.words))
	for _, w := range d.words {
		row := detailRow{kind: "rank", key: w.ID, title: w.Phrase}
		latest, ok := src.Latest(w.ID)
		previous, hasPrev := src.Previous(w.ID)
		ok, hasPrev = ok && latest.KeywordID == w.ID, hasPrev && previous.KeywordID == w.ID
		if ok {
			row.at = latest.At
			if latest.Found && latest.Position > 0 {
				row.metrics.Position = new(float64(latest.Position))
			}
		}
		row.summary = fmt.Sprintf("%s / %s · 最新 %s · 上次 %s · %s", rankCountryLabel(w.Country), rankDeviceLabel(w.Device),
			detailRankPosition(latest, ok), detailRankPosition(previous, hasPrev), detailTime(row.at))
		rows = append(rows, row)
	}
	return rows
}

func detailRankPosition(check rank.Check, present bool) string {
	if !present {
		return "未采集"
	}
	return rankPositionText(check, true)
}

func detailInt(n *int) string {
	if n == nil {
		return "未采集"
	}
	return strconv.Itoa(*n)
}
