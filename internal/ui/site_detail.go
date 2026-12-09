package ui

import (
	"fmt"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"
	"mygo-seo/internal/sitefile"
)

const detailDrawerAction = "site-detail-row"

var detailTabs = [...]struct{ kind, label string }{
	{"overview", "总览"}, {"queries", "关键词"}, {"ranks", "排名"}, {"pages", "页面"}, {"audits", "体检"},
	{"research", "研究"}, {"contribution", "波动拆解"}, {"changes", "改动回看"}, {"activity", "操作记录"},
}

// detailQueriesTab 与 detailPagesTab 是概览"查看全部"跳转的关键词与页面标签。
const (
	detailQueriesTab = 1
	detailPagesTab   = 3
)

// detailResearchTab 是站点动作台所在标签，不读取 GSC 明细。
const detailResearchTab = 5

// detailContributionTab 是波动贡献拆解标签，读取两期 GSC 明细。
const detailContributionTab = 6

type detailPane struct {
	detailRow
	list, history detailList
	search        detailSearch
	ready         bool
	err           string
	runPages      []sitefile.Page
	onlyIssues    bool
	// 页面证据在后台合并：token 防止切站后迟到回包写回当前列表。
	pagesToken   uint64
	pagesLoading bool
	pagesCh      chan detailPagesResult
	pagesWaited  bool
}

// detailLocalResult 是后台首屏读取的结果；token 在切站/换范围后判为过期。
type detailLocalResult struct {
	token uint64
	local *detailLocal
}

// detailPagesResult 是后台页面证据合并的结果。
type detailPagesResult struct {
	token uint64
	pages map[string]*sitefile.Page
	err   string
}

// detailLoadSeq 产生全局唯一的加载令牌，避免状态重建后新旧令牌相撞。
var detailLoadSeq atomic.Uint64

func nextDetailToken() uint64 { return detailLoadSeq.Add(1) }

// 整个档案只在 UI 线程上更新。各标签和逐层下钻拥有独立列表，返回不重置查询和页码。
type siteDetailState struct {
	site         Site
	days, tab    int
	roots        [len(detailTabs)]*detailPane
	drawers      []*detailPane
	local        *detailLocal
	contribution contributionState
	changeReview changeReviewState
	portfolio    detailList
	// 首屏在后台读取：localToken 作废旧回包，localWaited 保证每轮只做一次有界等待。
	localToken   uint64
	localLoading bool
	localCh      chan detailLocalResult
	localWaited  bool
}

func (d *siteDetailState) root() *detailPane {
	if d.roots[d.tab] == nil {
		d.roots[d.tab] = &detailPane{detailRow: detailRow{kind: detailTabs[d.tab].kind}}
	}
	return d.roots[d.tab]
}

func (s *Shell) dropDetailDrawers() {
	for _, p := range s.siteDetail.drawers {
		p.search.stop()
	}
	s.siteDetail.drawers = nil
	if s.action.id == detailDrawerAction {
		s.closeAction()
	}
}

func (s *Shell) leaveSiteDetail() {
	s.dropDetailDrawers()
	d := &s.siteDetail
	for _, p := range d.roots {
		if p != nil {
			p.search.stop()
			p.ready = false
			p.pagesCh, p.pagesLoading = nil, false
		}
	}
	d.dropDetailLocal()
	s.resetChangeReview()
}

// dropDetailLocal 丢弃首屏快照并作废在途读取；下一次绘制重新发起。
func (d *siteDetailState) dropDetailLocal() {
	d.local = nil
	d.localCh, d.localLoading, d.localWaited = nil, false, false
	d.localToken = 0
}

func (s *Shell) clearSiteDetail() {
	s.leaveSiteDetail()
	portfolio := s.siteDetail.portfolio
	portfolio.setRows(nil) // 只保留组合列表的显示偏好，不保留已失去权限的属性行。
	s.siteDetail = siteDetailState{portfolio: portfolio}
	if s.panel == PanelSiteDetail {
		s.NavTo(PanelSites)
	}
}

// syncSiteDetail 在权限列表替换后检查完整身份；显示名相同或列表 ID 重排都不能继承旧上下文。
func (s *Shell) syncSiteDetail() {
	d := &s.siteDetail
	if d.site.Key == "" {
		return
	}
	site, ok := s.aiSite(aiScope(d.site))
	if !ok {
		s.clearSiteDetail()
		return
	}
	// 授权集合可能新增同键的另一个工作区，完整身份变了才重读本地档案。
	// 站点列表定期刷新但身份不变时保留已读数据，避免档案首屏重复同步读盘。
	if aiScope(d.site) != aiScope(site) {
		d.site = site
		s.reloadDetailLocal()
		return
	}
	d.site = site
}

// detailFirstWait 是档案首屏与页面合并在 UI 线程上的最长等待。
// 本机历史库查询通常在毫秒级完成，短等待让第一帧就有内容；
// 超过上限即转后台，由完成后的重绘补齐，窗口线程不再等磁盘。
const detailFirstWait = 200 * time.Millisecond

// ensureDetailLocal 返回可用的档案首屏快照；未就绪时在后台读取。
// 每轮加载只做一次有界等待，之后的帧只做非阻塞收取，迟到回包按令牌丢弃。
func (s *Shell) ensureDetailLocal(c *ui.Context, site Site, days int) *detailLocal {
	d := &s.siteDetail
	if d.local != nil {
		return d.local
	}
	if d.localCh == nil {
		token := nextDetailToken()
		ch := make(chan detailLocalResult, 1)
		d.localToken, d.localCh, d.localLoading, d.localWaited = token, ch, true, false
		// 依赖在 UI 线程快照，后台只做磁盘与缓存查询。
		job := s.detailJobSnapshot(site, days)
		invalidate := c.Invalidate
		go func() {
			ch <- detailLocalResult{token: token, local: readDetailLocal(job)}
			invalidate()
		}()
	}
	if !d.localWaited {
		d.localWaited = true
		timer := time.NewTimer(detailFirstWait)
		select {
		case res := <-d.localCh:
			d.localCh, d.localLoading = nil, false
			if res.token == d.localToken {
				d.local = res.local
			}
		case <-timer.C:
		}
		timer.Stop()
	}
	// 超时后的帧只做非阻塞收取，避免每帧重复等待。
	if d.localCh != nil {
		select {
		case res := <-d.localCh:
			d.localCh, d.localLoading = nil, false
			if res.token == d.localToken {
				d.local = res.local
			}
		default:
		}
	}
	return d.local
}

// ensureDetailPages 在后台合并本站页面证据，返回是否可以渲染依赖它的列表。
// 与首屏同样：一次有界等待，之后按令牌非阻塞收取。
func (s *Shell) ensureDetailPages(c *ui.Context, p *detailPane) bool {
	d := s.siteDetail.local
	if d == nil || d.store == nil || d.pages != nil || d.pageErr != "" {
		return true
	}
	if p.pagesCh == nil {
		token := nextDetailToken()
		ch := make(chan detailPagesResult, 1)
		p.pagesToken, p.pagesCh, p.pagesLoading, p.pagesWaited = token, ch, true, false
		store, scope := d.store, d.scope
		invalidate := c.Invalidate
		go func() {
			pages, errText := readDetailPages(store, scope)
			ch <- detailPagesResult{token: token, pages: pages, err: errText}
			invalidate()
		}()
	}
	if !p.pagesWaited {
		p.pagesWaited = true
		timer := time.NewTimer(detailFirstWait)
		select {
		case res := <-p.pagesCh:
			p.pagesCh, p.pagesLoading = nil, false
			if res.token == p.pagesToken {
				d.pages, d.pageErr = res.pages, res.err
			}
		case <-timer.C:
		}
		timer.Stop()
	}
	if p.pagesCh != nil {
		select {
		case res := <-p.pagesCh:
			p.pagesCh, p.pagesLoading = nil, false
			if res.token == p.pagesToken {
				d.pages, d.pageErr = res.pages, res.err
			}
		default:
		}
	}
	return d.pages != nil || d.pageErr != ""
}

func (s *Shell) reloadDetailLocal() {
	d := &s.siteDetail
	d.dropDetailLocal()
	s.resetChangeReview()
	for _, p := range d.roots {
		if p != nil {
			p.ready = false
			p.pagesCh, p.pagesLoading = nil, false
		}
	}
	for _, p := range d.drawers {
		p.ready = false
		p.pagesCh, p.pagesLoading = nil, false
	}
}

func (s *Shell) openSiteDetail(site Site) {
	site, ok := s.aiSite(aiScope(site))
	if !ok {
		s.clearSiteDetail()
		return
	}
	d := &s.siteDetail
	if aiScope(d.site) != aiScope(site) {
		s.clearSiteDetail()
		d.days = 28
	}
	d.site = site
	s.NavTo(PanelSiteDetail)
}

func (s *Shell) selectDetailTab(i int) {
	d := &s.siteDetail
	d.root().search.stop()
	s.dropDetailDrawers()
	d.tab = i
}

func (s *Shell) setDetailDays(days int) {
	d := &s.siteDetail
	if d.days == days {
		return
	}
	s.leaveSiteDetail()
	d.days = days
	// 不将旧范围的行、指标或在途请求解释为新范围；各站主面板的选择独立不变。
	d.roots = [len(detailTabs)]*detailPane{}
}

func (s *Shell) openDetailRow(row detailRow) {
	d := &s.siteDetail
	d.root().search.stop()
	if len(d.drawers) > 0 {
		d.drawers[len(d.drawers)-1].search.stop()
	}
	// 关键词和页面可以相互跳转；返回同一对象时复用之前的视图，不堆积循环。
	for i, p := range d.drawers {
		if row.kind != "run-page" && p.kind == row.kind && p.key == row.key {
			d.drawers = d.drawers[:i+1]
			s.openAction(detailDrawerAction)
			return
		}
	}
	d.drawers = append(d.drawers, &detailPane{detailRow: row})
	s.openAction(detailDrawerAction)
}

// showSiteEvidence 是从 AI 回看原始事实的只读入口，不切主站，不触发模型或 SERP 检查。
func (s *Shell) showSiteEvidence(site Site, kind, target string) {
	s.openSiteDetail(site)
	d := &s.siteDetail
	if s.panel != PanelSiteDetail || aiScope(site) != aiScope(d.site) {
		return
	}
	var tab int
	switch kind {
	case "site", "":
		s.selectDetailTab(0)
		return
	case "query":
		tab = 1
	case "page":
		tab = 3
		if _, ok := (sitefile.Scope{WorkspaceID: site.WorkspaceID, SiteKey: site.Key}).PageURL(target); !ok {
			s.selectDetailTab(tab)
			return
		}
	case "audit":
		tab, kind = 4, "run"
	default:
		return
	}
	if d.tab != tab {
		s.selectDetailTab(tab)
	}
	if target != "" {
		s.openDetailRow(detailRow{kind: kind, key: target, title: target})
	}
}

func (s *Shell) renderSiteDetail(c *ui.Context) {
	d, t := &s.siteDetail, c.Theme()
	site, ok := s.aiSite(aiScope(d.site))
	if !ok {
		s.clearSiteDetail()
		settingsNote(c, "该站点已不在当前工作区的授权列表中。", t.Warning)
		return
	}
	d.site = site
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Wrap().Children(func() {
		if ui.Button(c, "返回站点组合").Clicked() {
			s.leaveSiteDetail()
			s.NavTo(PanelSites)
			return
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, site.Label).FontWeight(600).FontSize(18)
			ui.Textf(c, "%s · 工作区 %d", site.Key, site.WorkspaceID).FontSize(12).TextColor(t.TextMuted)
		})
		choice := 1
		for i, days := range overviewDayOptions {
			if d.days == days {
				choice = i
			}
		}
		if segmented(c, &choice, "7 天", "28 天", "90 天").Label("档案日期范围").Changed() {
			s.setDetailDays(overviewDayOptions[choice])
		}
		if ui.Button(c, "重读本地记录").Clicked() {
			s.reloadDetailLocal()
		}
		if ui.Button(c, "用 AI 分析").Label("用 AI 分析本站").Clicked() {
			s.openSiteAIForDays(site, "site", "", d.days)
		}
	})
	if s.panel != PanelSiteDetail {
		return
	}
	ui.Row(c).FillWidth().Gap(6).Wrap().Children(func() {
		for i, tab := range detailTabs {
			b := ui.Button(c, tab.label).Label("档案" + tab.label)
			if i == d.tab {
				b.TextColor(t.Accent).Background(t.Accent.Alpha(0.10))
			}
			if b.Clicked() && i != d.tab {
				s.selectDetailTab(i)
			}
		}
	})
	if d.tab == detailResearchTab {
		s.renderResearchHub(c, t, site)
		return
	}
	if d.tab == detailContributionTab {
		s.renderContribution(c, t, site)
		return
	}
	if detailTabs[d.tab].kind == "changes" {
		s.renderChangeReview(c, t, site)
		return
	}
	if len(d.drawers) > 0 && !s.actionOpen(detailDrawerAction) {
		s.dropDetailDrawers()
	}
	// 首屏在后台读取；未就绪时只显示加载态，绝不冻结窗口线程。
	local := s.ensureDetailLocal(c, site, d.days)
	if local == nil {
		emptyState(c, t, StatusLoading, "正在读取本站档案",
			"后台读取本机历史库与缓存，完成后自动显示。", nil)
		return
	}
	if local.legacyErr != "" {
		settingsNote(c, local.legacyErr, t.Warning)
	}
	root := d.root()
	s.renderDetailPane(c.Key(root.kind), root, len(d.drawers) == 0)
	if len(d.drawers) == 0 {
		return
	}
	p := d.drawers[len(d.drawers)-1]
	title := detailPaneLabel(p.kind)
	s.renderAction(c, actionSpec{ID: detailDrawerAction, Title: title, Drawer: true, CloseLabel: "返回列表"}, func() {
		ui.Text(c, p.title).FillWidth().FontSize(15).FontWeight(600)
		if p.summary != "" {
			settingsNote(c, p.summary, t.TextMuted)
		}
		s.renderDetailPane(c.Key(p.kind+"\x00"+p.key), p, true)
	}, func() {
		if len(d.drawers) > 1 && ui.Button(c, "返回上一级").Clicked() {
			p.search.stop()
			d.drawers = d.drawers[:len(d.drawers)-1]
		}
		kind, target := p.kind, p.key
		switch kind {
		case "run":
			r, ok := d.local.run(target)
			if !ok || !isDetailAudit(r.Kind) {
				return
			}
			kind = "audit"
		case "rank":
			word, ok := d.local.words[target]
			if !ok {
				return
			}
			kind, target = "query", word.Phrase
		case "run-page":
			kind = "page"
		case "page", "query":
		default:
			return
		}
		if ui.Button(c, "用 AI 分析").Label("用 AI 分析所选行").Clicked() {
			s.openSiteAIForDays(site, kind, target, d.days)
		}
	})
	if !s.actionOpen(detailDrawerAction) {
		s.dropDetailDrawers()
	}
}

func detailPaneLabel(kind string) string {
	switch kind {
	case "query":
		return "关键词详情"
	case "page":
		return "页面详情"
	case "rank":
		return "独立排名历史"
	case "run":
		return "运行详情"
	case "run-page":
		return "本次页面证据"
	case "task":
		return "自动化记录详情"
	}
	return "档案详情"
}

func detailSpec(p *detailPane) (detailSearchSpec, bool) {
	switch p.kind {
	case "queries":
		return detailSearchSpec{dimension: "query"}, true
	case "pages":
		return detailSearchSpec{dimension: "page"}, true
	case "query":
		return detailSearchSpec{dimension: "page", filterDimension: "query", filter: p.key}, true
	case "page":
		return detailSearchSpec{dimension: "query", filterDimension: "page", filter: p.key}, true
	}
	return detailSearchSpec{}, false
}

func (s *Shell) renderDetailPane(c *ui.Context, p *detailPane, active bool) {
	d, local, t := &s.siteDetail, s.siteDetail.local, c.Theme()
	if p.kind == "overview" {
		s.renderDetailOverview(c)
		return
	}
	if spec, ok := detailSpec(p); ok && active {
		if p.search.update(s.dep.DetailSearch, d.site, d.days, spec, time.Now(), c.Invalidate) {
			p.ready = false
		}
		p.search.render(c)
	}
	if !p.ready {
		if !s.prepareDetailPane(c, p) {
			settingsNote(c, "正在读取本站页面证据…", t.TextMuted)
			return
		}
		p.ready = true
	}
	if p.err != "" {
		settingsNote(c, p.err, t.Warning)
	}
	var name string
	orders := detailNameOrders
	open := s.openDetailRow
	switch p.kind {
	case "queries":
		name, orders = "GSC 关键词", detailSearchOrders
	case "pages":
		name, orders = "已知页面", append([]string{"名称"}, detailSearchOrders[:4]...)
	case "query":
		name, orders = "该词的落地页", detailSearchOrders
	case "page":
		url, _ := local.scope.PageURL(p.key)
		renderDetailPage(c, local.pages[url])
		name, orders = "该页的查询词", detailSearchOrders
	case "ranks":
		settingsNote(c, "来源：本地 SERP 跟踪。这里仅浏览历史，不发起付费检查；位次不是 GSC 平均位置。", t.TextMuted)
		name, orders = "独立跟踪关键词", []string{"名称", "SERP 位次", "时间"}
	case "audits":
		name, orders = "体检批次", detailTimeOrders
	case "activity":
		if s.dep.Automation == nil {
			settingsNote(c, "自动化记录来源未接入。", t.TextMuted)
		}
		name, orders = "本站操作记录", detailTimeOrders
	case "rank":
		name, orders, open = "全部位置历史", []string{"时间", "SERP 位次"}, nil
	case "run":
		r, ok := local.run(p.key)
		if !ok {
			return
		}
		renderDetailRun(c, r)
		if ui.Checkbox(c, &p.onlyIssues, "只看有问题的页面").Changed() {
			p.list.page = 0
			p.setRunRows()
		}
		name = "本次运行页面"
	case "run-page":
		renderDetailPage(c, p.detailRow.page)
		if ui.Button(c, "查看该页完整档案").Clicked() {
			s.openDetailRow(detailRow{kind: "page", key: p.key, title: p.key})
		}
		return
	case "task":
		task, ok := local.tasks[p.key]
		if !ok {
			return
		}
		metaRow(c, t, "任务 ID", task.ID, ui.Color{})
		metaRow(c, t, "状态", automationStatusLabel(task.Status), ui.Color{})
		metaRow(c, t, "工作流", orUnknown(task.WorkflowTitle), ui.Color{})
		metaRow(c, t, "最近更新", detailTime(task.UpdatedAt), ui.Color{})
		if task.Error != "" {
			settingsNote(c, task.Error, t.Warning)
		}
		name, orders, open = "步骤与证据", detailTimeOrders, nil
	default:
		return
	}
	renderDetailList(c.Key(name), name, &p.list, orders, open)
	if p.kind == "page" {
		renderDetailList(c.Key("page-history"), "该页历史运行", &p.history, detailTimeOrders, s.openDetailRow)
	}
}

func renderDetailRun(c *ui.Context, r sitefile.Run) {
	t := c.Theme()
	metaRow(c, t, "类型 / 结果", detailRunKind(r.Kind)+" · "+detailStatus(r.Status), ui.Color{})
	metaRow(c, t, "运行 ID", r.ID, ui.Color{})
	metaRow(c, t, "目标", r.Target, ui.Color{})
	metaRow(c, t, "开始 / 完成", detailTime(r.StartedAt)+" / "+detailTime(r.FinishedAt), ui.Color{})
	settingsNote(c, fmt.Sprintf("发现 %s · 送检 %s · 已检查 %s · 失败 %s", detailInt(r.Discovered), detailInt(r.Requested), detailInt(r.Checked), detailInt(r.Failed)), t.TextMuted)
	if r.Note != "" {
		settingsNote(c, r.Note, t.TextMuted)
	}
}
