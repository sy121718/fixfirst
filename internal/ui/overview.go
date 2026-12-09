package ui

import (
	"context"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"

	"mygo-seo/internal/dashboard"
)

// overviewDays 是首页可选的日期范围。
var overviewDayOptions = []int{7, 28, 90}

// compareOverviewState 是一个对比站点的缓存与刷新状态。
type compareOverviewState struct {
	Overview   *dashboard.Overview
	CacheAt    time.Time
	Err        string
	Loading    bool
	Refreshing bool
	NextRetry  time.Time
}

// renderOverview 绘制 GSC 风格的首页，并合并 GA4 指标。
func renderOverview(c *ui.Context, s *Shell) {
	t := c.Theme()
	if s.dep.Overview == nil {
		emptyState(c, t, StatusDependencyMissing, "首页数据源未接入",
			"需要 Search Console 与 Google Analytics 4 的读取通道。", nil)
		return
	}
	if s.currentSite == nil {
		if s.errText != "" {
			title, detail := friendlyError(s.errText)
			emptyState(c, t, StatusError, title, detail, func() {
				if primaryButton(c, "重试").Clicked() {
					s.beginSiteLoad(c)
				}
				if s.dep.AuthLogin != nil && ui.Button(c, "登录 Google").Clicked() {
					s.beginLogin(c)
				}
			})
			if s.dep.AuthLogin != nil {
				s.renderLoginStatus(c, t)
			}
			return
		}
		if s.View().SitesStatus == StatusLoading {
			emptyState(c, t, StatusLoading, "正在读取站点", "读取 Search Console 属性后加载首页。", nil)
			return
		}
		emptyState(c, t, StatusDependencyMissing, "先选择一个站点",
			"首页会展示该站点的搜索表现与 GA4 流量。", func() {
				if ui.Button(c, "去站点组合").Clicked() {
					s.NavTo(PanelSites)
				}
			})
		return
	}

	s.renderPortfolioCompare(c, t, s.sites)
	if compare := s.compareSites(); len(compare) > 1 {
		s.renderOverviewComparison(c, compare)
		return
	}

	s.ensureOverview(c)
	overview, errText, loading := s.overviewSnapshot()
	cacheAt, refreshing := s.overviewMeta()

	// 首屏一句话结论：只陈述数字与日期，不猜原因。
	if overview != nil {
		renderVerdict(c, t, buildOverviewVerdict(overview))
	} else if errText != "" {
		renderVerdict(c, t, overviewVerdict{Unknown: true, Headline: "本期数据尚未就绪", Detail: errText})
	}
	// 日期范围与刷新入口。
	choice := 1
	for i, days := range overviewDayOptions {
		if days == s.overviewDays {
			choice = i
		}
	}
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(12).Children(func() {
		if overview != nil {
			ui.Text(c, fmt.Sprintf("%s – %s · 对比上一周期", overview.Range.StartDate, overview.Range.EndDate)).
				FontSize(12).TextColor(t.TextMuted)
			ui.Text(c, cacheAgeText(cacheAt)).FontSize(11).TextColor(t.TextMuted)
			if refreshing {
				ui.Text(c, "后台更新中…").FontSize(11).TextColor(t.Warning)
			}
		} else {
			ui.Text(c, "搜索表现与站点流量").FontSize(12).TextColor(t.TextMuted)
		}
		ui.Spacer(c)
		if segmented(c, &choice, "7 天", "28 天", "90 天").Label("日期范围").Changed() {
			s.SetOverviewDays(c, overviewDayOptions[choice])
		}
		if ui.Button(c, "刷新").Clicked() {
			s.ReloadOverview(c)
		}
	})

	if loading && overview == nil {
		emptyState(c, t, StatusLoading, "正在读取站点数据",
			"同时读取 Search Console 与 Google Analytics 4。", nil)
		return
	}
	if errText != "" && overview == nil {
		title, detail := friendlyError(errText)
		emptyState(c, t, StatusError, title, detail, func() {
			if primaryButton(c, "重试").Clicked() {
				s.ReloadOverview(c)
			}
			if s.dep.AuthLogin != nil && ui.Button(c, "登录 Google").Clicked() {
				s.beginLogin(c)
			}
		})
		if s.dep.AuthLogin != nil {
			s.renderLoginStatus(c, t)
		}
		ui.Collapsible(c, "技术详情", &s.showErrorDetail, func() {
			ui.Text(c, errText).FontSize(11).TextColor(t.TextMuted)
		})
		return
	}
	if overview == nil {
		return
	}
	// 手动改绑或解绑后会强制刷新，不能把刷新中的旧快照或失败时的缓存写回站点。
	if !refreshing && errText == "" && overview.GA4.Connected && overview.GA4.PropertyID != "" &&
		s.currentSite.GA4Property != overview.GA4.PropertyID {
		s.syncSiteGA4Binding(overview.GA4.PropertyID)
	}
	if errText != "" {
		ui.Column(c).FillWidth().Gap(4).Padding(10, 14).Radius(10).
			Background(t.Warning.Alpha(0.10)).Children(func() {
			ui.Text(c, "官方数据刷新失败，当前显示本机缓存："+errText).
				FontSize(12).TextColor(t.Warning)
		})
	}

	if len(overview.Warnings) > 0 {
		ui.Column(c).FillWidth().Gap(4).Padding(10, 14).Radius(10).
			Background(t.Warning.Alpha(0.10)).Children(func() {
			for _, warning := range overview.Warnings {
				ui.Text(c, "警告："+warning).FontSize(12).TextColor(t.Warning)
			}
		})
	}

	renderSearchMetrics(c, t, *overview)
	renderHealthCard(c, t, overview.Health)
	renderSearchCharts(c, t, *overview)
	renderGA4Section(c, s, t, *overview)
	renderSearchTables(c, s, t, *overview)
}

// renderOverviewComparison 绘制多站点 GSC/GA4 对比视图。
func (s *Shell) renderOverviewComparison(c *ui.Context, sites []Site) {
	t := c.Theme()
	days := s.overviewDays
	s.ensureCompareOverviews(c, sites, days)

	choice := 1
	for index, option := range overviewDayOptions {
		if option == days {
			choice = index
		}
	}
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(12).Wrap().Children(func() {
		ui.Text(c, fmt.Sprintf("对比 %d 个站点", len(sites))).FontSize(13).FontWeight(600)
		ui.Text(c, "数据优先读取本机缓存，每 15 分钟后台刷新").FontSize(11).TextColor(t.TextMuted)
		ui.Spacer(c)
		if segmented(c, &choice, "7 天", "28 天", "90 天").Label("日期范围").Changed() {
			s.SetOverviewDays(c, overviewDayOptions[choice])
		}
		if ui.Button(c, "刷新").Clicked() {
			s.refreshPortfolio()
			s.refreshCompareOverviews()
			c.Invalidate()
		}
	})

	states := s.compareSnapshot(sites)
	hasAny := false
	for _, state := range states {
		if state.Overview != nil {
			hasAny = true
		}
	}
	if !hasAny {
		loading := false
		for _, state := range states {
			if state.Loading || state.Refreshing {
				loading = true
			}
		}
		if loading {
			emptyState(c, t, StatusLoading, "正在读取对比站点数据",
				"缓存不存在时读取 Search Console 与 GA4；已缓存站点会立即显示。", nil)
			return
		}
		emptyState(c, t, StatusError, "对比数据不可用",
			"选中站点均未返回可用数据；请检查 Google 授权或稍后重试。", nil)
		return
	}

	rows := make([][]string, 0, len(sites))
	for _, site := range sites {
		state, ok := states[site.Key]
		if !ok || state.Overview == nil {
			status := "读取中"
			if ok && state.Err != "" {
				status = "失败"
			}
			rows = append(rows, []string{site.Label, status, "—", "—", "—", "—", "—", "—", "—"})
			continue
		}
		overview := state.Overview
		ga4Sessions, ga4Users := "—", "—"
		if overview.GA4.Connected {
			ga4Sessions = formatCount(overview.GA4.Sessions)
			ga4Users = formatCount(overview.GA4.Users)
		}
		health := "—"
		if overview.Health.Known {
			health = fmt.Sprintf("%d %s", overview.Health.Score, overview.Health.Grade)
		}
		rows = append(rows, []string{
			site.Label, cacheAgeText(state.CacheAt),
			formatCount(overview.Search.Clicks), formatCount(overview.Search.Impressions),
			formatPercent(overview.Search.CTR), formatPosition(overview.Search.Position),
			ga4Sessions, ga4Users, health,
		})
	}
	overviewTableCard(c, t, "站点指标对比", "点击/展示来自 GSC，会话/用户来自 GA4",
		[]string{"站点", "数据", "点击", "展示", "CTR", "排名", "会话", "用户", "健康"},
		[]float32{2.2, 1.2, 0.9, 0.9, 0.8, 0.8, 0.9, 0.9, 0.9}, rows)

	for _, site := range sites {
		if state, ok := states[site.Key]; ok && state.Err != "" {
			renderStatus(c, t, StatusPartial, site.Label+" 刷新失败："+state.Err)
		}
	}

	metricLabels := []string{"点击", "展示", "会话", "用户", "关键事件"}
	if s.compareMetric < 0 || s.compareMetric >= len(metricLabels) {
		s.compareMetric = 0
	}
	ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
		ui.Text(c, "趋势对比").FontSize(13).FontWeight(600)
		segmented(c, &s.compareMetric, metricLabels...).Label("对比指标")
	})
	renderCompareChart(c, t, sites, states, s.compareMetric)

	for _, site := range sites {
		state, ok := states[site.Key]
		if !ok || state.Overview == nil || state.Overview.GA4.Connected {
			continue
		}
		ui.Text(c, site.Label+" 尚未绑定 GA4，未显示会话与用户数据。").
			FontSize(11).TextColor(t.Warning)
	}
}

// ensureCompareOverviews 为对比站点后台读取缓存并刷新过期数据。
func (s *Shell) ensureCompareOverviews(c *ui.Context, sites []Site, days int) {
	if s.dep.Overview == nil || len(sites) == 0 {
		return
	}
	keys := make([]string, 0, len(sites))
	for _, site := range sites {
		keys = append(keys, fmt.Sprintf("%d|%s|%s", site.WorkspaceID, site.GrantID, site.Key))
	}
	key := fmt.Sprintf("%d|%s", days, strings.Join(keys, "|"))
	now := time.Now()
	s.compareMu.Lock()
	defer s.compareMu.Unlock()
	if key != s.compareKey {
		s.compareKey = key
		s.compareStates = make(map[string]*compareOverviewState, len(sites))
	}
	for _, site := range sites {
		state := s.compareStates[site.Key]
		loadCache := state == nil
		if loadCache {
			state = &compareOverviewState{}
			s.compareStates[site.Key] = state
		}
		if state.Refreshing || now.Before(state.NextRetry) || now.Sub(state.CacheAt) < siteRefreshInterval {
			continue
		}
		state.Loading, state.Refreshing = state.Overview == nil, true
		go s.fetchCompareOverview(c, site, days, state, loadCache)
	}
}

// fetchCompareOverview 发布本地快照；界面在读取官方数据和写缓存期间仍可交互。
func (s *Shell) fetchCompareOverview(c *ui.Context, site Site, days int, state *compareOverviewState, loadCache bool) {
	s.compareSem <- struct{}{}
	defer func() { <-s.compareSem }()
	s.compareMu.Lock()
	current := s.compareStates[site.Key] == state
	s.compareMu.Unlock()
	if !current {
		return
	}
	if loadCache && s.dep.Cache != nil {
		cached, at, ok, err := s.dep.Cache.LoadOverview(site.Key, days)
		s.compareMu.Lock()
		if s.compareStates[site.Key] != state {
			s.compareMu.Unlock()
			return
		}
		if ok && err == nil {
			state.Overview, state.CacheAt = &cached, at
			state.Loading = false
			state.Refreshing = time.Since(at) >= siteRefreshInterval
		}
		fresh := !state.Refreshing
		s.compareMu.Unlock()
		if ok && err == nil {
			c.Invalidate()
		}
		if fresh {
			return
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	overview, err := s.dep.Overview.Load(ctx, dashboard.Site{
		WorkspaceID: site.WorkspaceID, Key: site.Key, Domain: site.Domain, Label: site.Label,
	}, days)
	s.compareMu.Lock()
	current = s.compareStates[site.Key] == state
	if current {
		state.Loading, state.Refreshing = false, false
		if err != nil {
			state.Err = err.Error()
			state.NextRetry = time.Now().Add(time.Minute)
		} else {
			state.Overview, state.CacheAt = &overview, time.Now()
			state.Err, state.NextRetry = "", time.Time{}
		}
	}
	s.compareMu.Unlock()
	if current {
		c.Invalidate()
		if err == nil && s.dep.Cache != nil {
			_ = s.dep.Cache.SaveOverview(site.Key, days, overview)
		}
	}
}

// compareSnapshot 返回对比状态的副本。
func (s *Shell) compareSnapshot(sites []Site) map[string]compareOverviewState {
	s.compareMu.Lock()
	defer s.compareMu.Unlock()
	out := make(map[string]compareOverviewState, len(sites))
	for _, site := range sites {
		if state := s.compareStates[site.Key]; state != nil {
			out[site.Key] = *state
		}
	}
	return out
}

// refreshCompareOverviews 让下一次渲染强制刷新所有对比站点。
func (s *Shell) refreshCompareOverviews() {
	s.compareMu.Lock()
	for _, state := range s.compareStates {
		state.CacheAt = time.Time{}
		state.NextRetry = time.Time{}
	}
	s.compareMu.Unlock()
}

// overviewDateLayout 是趋势点日期的布局。
const overviewDateLayout = "2006-01-02"

// overviewTablePageSize 是概览三张表的默认每页行数。
const overviewTablePageSize = 10

// overviewPageSizes 是概览表可选的每页行数。
var overviewPageSizes = []int{10, 20, 50, 100, 200}

// overviewParseDate 解析趋势点日期；包级变量便于测试统计每帧解析次数。
var overviewParseDate = func(value string) (time.Time, error) {
	return time.Parse(overviewDateLayout, value)
}

// compareValue 读取对比指标在单个趋势点上的值。
func compareValue(point dashboard.DayPoint, metric int) float64 {
	switch metric {
	case 1:
		return point.Impressions
	case 2:
		return point.Sessions
	case 3:
		return point.Users
	case 4:
		return point.KeyEvents
	default:
		return point.Clicks
	}
}

// comparePlotSeries 是一条对比曲线预计算后的 Y 坐标；颜色按主题逐帧取用。
type comparePlotSeries struct {
	label string
	// sourceIndex 是该站点在 sites 中的下标，用于保持原有配色分配。
	sourceIndex int
	ys          []float32
}

// comparePlot 是多站点趋势对比的预计算结果；Draw 回调只做线段绘制。
type comparePlot struct {
	xs     []float32
	xTicks []chart.Tick
	yTicks []chart.Tick
	series []comparePlotSeries
	// keys/labels/overviews/daily 是缓存匹配依据：overviews 持有快照指针
	// （对象始终可达，旧快照不会被回收后地址复用），daily 保留当时的逐日切片，
	// 匹配时与当前切片做全量值比较——任何一天的增量更新都会让缓存失效。
	keys      []string
	labels    []string
	overviews []*dashboard.Overview
	daily     [][]dashboard.DayPoint
	metric    int
}

var (
	comparePlotCacheMu sync.Mutex
	comparePlotCache   *comparePlot
)

// matches 判断缓存是否仍对应当前站点组合、指标与快照。
func (p *comparePlot) matches(sites []Site, states map[string]compareOverviewState, metric int) bool {
	if p == nil || p.metric != metric || len(p.keys) != len(sites) {
		return false
	}
	for index, site := range sites {
		if p.keys[index] != site.Key || p.labels[index] != site.Label {
			return false
		}
		state, ok := states[site.Key]
		if ok {
			// 指针快筛 + 逐日全量比较：中间某天变化也逃不掉。
			if p.overviews[index] != state.Overview || !sameDayPoints(p.daily[index], state.Overview.Daily) {
				return false
			}
			continue
		}
		if p.overviews[index] != nil {
			return false
		}
	}
	return true
}

// comparePlotFor 返回当前站点组合的预计算点列；只有快照变化时才重新解析日期。
func comparePlotFor(sites []Site, states map[string]compareOverviewState, metric int) *comparePlot {
	comparePlotCacheMu.Lock()
	defer comparePlotCacheMu.Unlock()
	if cached := comparePlotCache; cached.matches(sites, states, metric) {
		return cached
	}
	plot := buildComparePlot(sites, states, metric)
	comparePlotCache = plot
	return plot
}

// buildComparePlot 把各站点的日序列对齐到共享日期轴，换算成绘图坐标。
func buildComparePlot(sites []Site, states map[string]compareOverviewState, metric int) *comparePlot {
	var rangeOverview *dashboard.Overview
	for _, site := range sites {
		if state, ok := states[site.Key]; ok && state.Overview != nil {
			rangeOverview = state.Overview
			break
		}
	}
	if rangeOverview == nil {
		return nil
	}
	start, err := overviewParseDate(rangeOverview.Range.StartDate)
	if err != nil {
		return nil
	}
	end, err := overviewParseDate(rangeOverview.Range.EndDate)
	if err != nil || !end.After(start) {
		return nil
	}

	days := make([]time.Time, 0)
	for day := start; !day.After(end); day = day.AddDate(0, 0, 1) {
		days = append(days, day)
	}
	x := chart.NewTime(start, end)
	plot := &comparePlot{
		metric:    metric,
		keys:      make([]string, len(sites)),
		labels:    make([]string, len(sites)),
		overviews: make([]*dashboard.Overview, len(sites)),
		daily:     make([][]dashboard.DayPoint, len(sites)),
		xs:        make([]float32, len(days)),
		xTicks:    x.Ticks(4),
	}
	for index, day := range days {
		plot.xs[index] = x.At(day)
	}

	type pendingSeries struct {
		label  string
		index  int
		values []float64
	}
	pending := make([]pendingSeries, 0, len(sites))
	maxValue := float64(1)
	for index, site := range sites {
		plot.keys[index] = site.Key
		plot.labels[index] = site.Label
		state, ok := states[site.Key]
		if !ok || state.Overview == nil {
			continue
		}
		overview := state.Overview
		plot.overviews[index] = overview
		// 复制逐日切片：缓存里留的是当时的快照值，之后无论原地改写
		// 还是换新切片，全量比较都能发现差异。
		plot.daily[index] = append([]dashboard.DayPoint(nil), overview.Daily...)
		byDate := make(map[string]float64, len(overview.Daily))
		for _, point := range overview.Daily {
			byDate[point.Date] = compareValue(point, metric)
		}
		if overview.GA4.Connected || metric <= 1 {
			for _, point := range overview.Daily {
				if v := compareValue(point, metric); v > maxValue {
					maxValue = v
				}
			}
		}
		values := make([]float64, len(days))
		for i, day := range days {
			values[i] = byDate[day.Format(overviewDateLayout)]
		}
		pending = append(pending, pendingSeries{label: site.Label, index: index, values: values})
	}
	if len(pending) == 0 {
		return nil
	}

	y := chart.NewLinear(0, maxValue).Nice(4)
	plot.yTicks = y.Ticks(4)
	for _, item := range pending {
		ys := make([]float32, len(item.values))
		for i, value := range item.values {
			ys[i] = y.At(value)
		}
		plot.series = append(plot.series, comparePlotSeries{label: item.label, sourceIndex: item.index, ys: ys})
	}
	return plot
}

// renderCompareChart 绘制多站点趋势折线，缺失站点不补零冒充真实值。
func renderCompareChart(c *ui.Context, t *ui.Theme, sites []Site,
	states map[string]compareOverviewState, metric int) {
	plot := comparePlotFor(sites, states, metric)
	if plot == nil || len(plot.series) == 0 {
		return
	}
	uiCard(c, t, func() {
		ui.Row(c).AlignItems(ui.Center).Gap(12).Wrap().Children(func() {
			for _, item := range plot.series {
				color := compareSeriesColor(t, item.sourceIndex)
				ui.Row(c).AlignItems(ui.Center).Gap(5).Children(func() {
					ui.Box(c).Size(8, 8).Radius(4).Background(color)
					ui.Text(c, item.label).FontSize(11).TextColor(t.TextMuted).SingleLine()
				})
			}
		})
		label := func(_ chart.Side, tick chart.Tick) {
			ui.Text(c, tick.Label).NoWrap().FontSize(10).TextColor(t.TextMuted)
		}
		chart.Plot(c, chart.Axes{Left: plot.yTicks, Bottom: plot.xTicks, Label: label}, func(area ui.Element) {
			area.Draw(func(p *ui.Painter, rect ui.Rect) {
				for _, tick := range plot.yTicks {
					yy := chart.Y(rect, tick.At)
					p.Line(rect.X, yy, rect.X+rect.W, yy, 1, hairlineColor(t).Alpha(0.7))
				}
				for _, item := range plot.series {
					p.StrokePath(chart.Line(rect, plot.xs, item.ys, chart.CurveMonotone), 2,
						compareSeriesColor(t, item.sourceIndex))
				}
			})
		}).Height(240).Gap(6)
	})
}

// compareSeriesColor 返回对比折线的稳定颜色。
func compareSeriesColor(t *ui.Theme, index int) ui.Color {
	colors := []ui.Color{
		t.Accent, PaletteFor(t).Secondary, t.Success, t.Warning, t.Danger,
		ui.Hex("#6E7F96"), ui.Hex("#8C6FA8"), ui.Hex("#4C8C8A"),
	}
	return colors[index%len(colors)]
}

// renderSearchMetrics 绘制 GSC 风格的四张指标卡。
func renderSearchMetrics(c *ui.Context, t *ui.Theme, overview dashboard.Overview) {
	ui.Grid(c).Columns(gridColumns(c, 4)).Gap(12).Children(func() {
		overviewMetric(c, t, "点击次数", formatCount(overview.Search.Clicks),
			metricDelta(overview.Search.Clicks, overview.Previous.Clicks, false, t))
		overviewMetric(c, t, "展示次数", formatCount(overview.Search.Impressions),
			metricDelta(overview.Search.Impressions, overview.Previous.Impressions, false, t))
		overviewMetric(c, t, "平均点击率", formatPercent(overview.Search.CTR),
			metricDelta(overview.Search.CTR, overview.Previous.CTR, false, t))
		overviewMetric(c, t, "平均排名", formatPosition(overview.Search.Position),
			metricDelta(overview.Search.Position, overview.Previous.Position, true, t))
	})
}

// overviewMetric 绘制一张指标卡。
func overviewMetric(c *ui.Context, t *ui.Theme, label, value string, delta deltaText) {
	ui.Column(c).FillWidth().Gap(5).Padding(16).Radius(12).
		Background(cardColor(t)).Border(1, hairlineColor(t).Alpha(0.55)).
		Shadow(0, 1, 3, 0, cardShadow(t)).Children(func() {
		ui.Text(c, label).FontSize(12).TextColor(t.TextMuted)
		ui.Text(c, value).Font(displayFont()).FontSize(28).FontWeight(600).LetterSpacing(-0.4).SingleLine()
		ui.Text(c, delta.Text).FontSize(11).FontWeight(500).TextColor(delta.Color)
	})
}

// deltaText 是环比文案与颜色。
type deltaText struct {
	Text  string
	Color ui.Color
}

// metricDelta 计算环比；没有上一周期数据时明确显示为不可用。
func metricDelta(current, previous float64, lowerIsBetter bool, t *ui.Theme) deltaText {
	if previous <= 0 {
		return deltaText{Text: "对比上一周期 —", Color: t.TextMuted}
	}
	change := (current - previous) / previous * 100
	if math.Abs(change) < 0.05 {
		return deltaText{Text: "与上一周期持平", Color: t.TextMuted}
	}
	arrow := "↑"
	if change < 0 {
		arrow = "↓"
	}
	good := (change > 0) != lowerIsBetter
	color := t.Danger
	if good {
		color = t.Success
	}
	return deltaText{
		Text:  fmt.Sprintf("%s %.1f%% · 对比上一周期", arrow, math.Abs(change)),
		Color: color,
	}
}

// trendMetric 是趋势图支持的指标，与 dashboard.DayPoint 字段一一对应。
type trendMetric int

const (
	trendClicks trendMetric = iota
	trendImpressions
	trendSessions
)

// trendMetricValue 读取指标在单个趋势点上的值。
func trendMetricValue(point dashboard.DayPoint, metric trendMetric) float64 {
	switch metric {
	case trendImpressions:
		return point.Impressions
	case trendSessions:
		return point.Sessions
	default:
		return point.Clicks
	}
}

// trendPlot 是一张趋势图预计算好的绘图数据；Draw 回调只做线段绘制。
type trendPlot struct {
	xs     []float32
	ys     []float32
	xTicks []chart.Tick
	yTicks []chart.Tick
}

// sameDayPoints 判断两段趋势点内容是否完全一致。
// 复用依据是内容而不是地址：快照指针换入新对象时即便底层数组地址被回收复用，
// 也不会被误判成同一份数据；内容不同必然重算。
func sameDayPoints(a, b []dashboard.DayPoint) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// trendPlotCache 复用同一段趋势点列的绘图数据；按内容全等匹配。
type trendPlotCache struct {
	points []dashboard.DayPoint
	plots  map[trendMetric]*trendPlot
}

var (
	trendPlotCacheMu sync.Mutex
	trendPlotCached  trendPlotCache
)

// overviewTrendPlot 返回该段趋势点对应指标的绘图数据；内容不变就不重复解析日期。
func overviewTrendPlot(points []dashboard.DayPoint, metric trendMetric) *trendPlot {
	if len(points) == 0 {
		return nil
	}
	trendPlotCacheMu.Lock()
	defer trendPlotCacheMu.Unlock()
	if !sameDayPoints(trendPlotCached.points, points) {
		// 复制逐日切片：缓存留快照值，原地改写也能被比较出来。
		trendPlotCached = trendPlotCache{
			points: append([]dashboard.DayPoint(nil), points...),
			plots:  make(map[trendMetric]*trendPlot, 3),
		}
	}
	if plot, ok := trendPlotCached.plots[metric]; ok {
		return plot
	}
	plot := buildTrendPlot(points, metric)
	trendPlotCached.plots[metric] = plot
	return plot
}

// buildTrendPlot 解析日期并换算成绘图坐标，只在快照更新时执行一次。
func buildTrendPlot(points []dashboard.DayPoint, metric trendMetric) *trendPlot {
	plot := &trendPlot{}
	at := make([]time.Time, 0, len(points))
	values := make([]float64, 0, len(points))
	maxValue := float64(1)
	for _, point := range points {
		parsed, err := overviewParseDate(point.Date)
		if err != nil {
			continue
		}
		value := trendMetricValue(point, metric)
		if value > maxValue {
			maxValue = value
		}
		at = append(at, parsed)
		values = append(values, value)
	}
	if len(at) == 0 {
		return plot
	}
	end := at[len(at)-1]
	if end.Equal(at[0]) {
		end = end.AddDate(0, 0, 1)
	}
	x := chart.NewTime(at[0], end)
	y := chart.NewLinear(0, maxValue).Nice(4)
	plot.xTicks = x.Ticks(4)
	plot.yTicks = y.Ticks(4)
	plot.xs = make([]float32, len(at))
	plot.ys = make([]float32, len(at))
	for i, moment := range at {
		plot.xs[i] = x.At(moment)
		plot.ys[i] = y.At(values[i])
	}
	return plot
}

// renderSearchCharts 绘制点击与展示趋势。
func renderSearchCharts(c *ui.Context, t *ui.Theme, overview dashboard.Overview) {
	ui.Grid(c).Columns(gridColumns(c, 2)).Gap(12).Children(func() {
		uiCard(c, t, func() {
			renderTrendChart(c, t, "点击次数趋势", overviewTrendPlot(overview.Daily, trendClicks), t.Accent)
		})
		uiCard(c, t, func() {
			renderTrendChart(c, t, "展示次数趋势", overviewTrendPlot(overview.Daily, trendImpressions), impressionsColor(t))
		})
	})
}

// renderTrendChart 绘制一张面积折线图；点列由快照预计算，这里只绘制。
func renderTrendChart(c *ui.Context, t *ui.Theme, title string, plot *trendPlot, color ui.Color) {
	sectionHeading(c, t, title, "")
	if plot == nil || len(plot.xs) == 0 {
		ui.Text(c, "当前范围没有趋势数据").FontSize(12).TextColor(t.TextMuted)
		return
	}
	label := func(_ chart.Side, tick chart.Tick) {
		ui.Text(c, tick.Label).NoWrap().FontSize(10).TextColor(t.TextMuted)
	}
	chart.Plot(c, chart.Axes{Left: plot.yTicks, Bottom: plot.xTicks, Label: label}, func(area ui.Element) {
		area.Draw(func(p *ui.Painter, r ui.Rect) {
			for _, tick := range plot.yTicks {
				yy := chart.Y(r, tick.At)
				p.Line(r.X, yy, r.X+r.W, yy, 1, hairlineColor(t).Alpha(0.7))
			}
			p.FillPath(chart.Area(r, plot.xs, nil, plot.ys, chart.CurveMonotone), color.Alpha(0.14))
			p.StrokePath(chart.Line(r, plot.xs, plot.ys, chart.CurveMonotone), 2, color)
		})
	}).Height(180).Gap(6)
}

// renderGA4Section 绘制 GA4 指标、会话趋势与落地页，或绑定入口。
func renderGA4Section(c *ui.Context, s *Shell, t *ui.Theme, overview dashboard.Overview) {
	ga4 := overview.GA4
	if !ga4.Connected {
		uiCard(c, t, func() {
			sectionHeading(c, t, "Google Analytics 4", "未连接")
			settingsNote(c, "为当前站点绑定 GA4 属性后，可查看全部渠道的会话、活跃用户与关键事件；口径与自然搜索不同。", t.TextMuted)
			if ga4.Error != "" && ga4.Error != "尚未绑定 GA4 属性" {
				renderStatus(c, t, StatusError, ga4.Error)
				if ui.Button(c, "重新读取").Clicked() {
					s.ReloadOverview(c)
				}
			}
			if s.currentSite != nil {
				site := *s.currentSite
				if site.GA4Property == "" {
					site.GA4Property = ga4.PropertyID
				}
				s.renderGA4Binding(c, t, site, ga4.Properties)
			}
		})
		return
	}

	uiCard(c, t, func() {
		sectionHeading(c, t, "Google Analytics 4", ga4.PropertyName)
		ui.Grid(c).Columns(gridColumns(c, 4)).Gap(12).Children(func() {
			overviewMetricPlain(c, t, "会话", formatCount(ga4.Sessions),
				metricDelta(ga4.Sessions, ga4.PrevSessions, false, t))
			overviewMetricPlain(c, t, "活跃用户", formatCount(ga4.Users),
				metricDelta(ga4.Users, ga4.PrevUsers, false, t))
			overviewMetricPlain(c, t, "参与率", formatPercent(engagementRate(ga4)),
				deltaText{Text: "GA4 全部渠道", Color: t.TextMuted})
			overviewMetricPlain(c, t, "关键事件", formatCount(ga4.KeyEvents),
				deltaText{Text: "GA4 全部渠道", Color: t.TextMuted})
		})
		renderTrendChart(c, t, "会话趋势", overviewTrendPlot(overview.Daily, trendSessions), ga4Color(t))
	})

	if len(ga4.Landings) > 0 {
		rows := make([][]string, 0, len(ga4.Landings))
		for _, item := range ga4.Landings {
			rows = append(rows, []string{
				displayPage(item.Page), formatCount(item.Sessions),
				formatCount(item.Users), formatCount(item.KeyEvents),
			})
		}
		overviewTableCardPaged(c, t, "GA4 热门落地页", "全部渠道", []string{"落地页", "会话", "用户", "关键事件"},
			[]float32{2.4, 1, 1, 1}, rows, &s.overviewLandingPage, "", nil)
	}
}

// overviewMetricPlain 是卡片内部使用的紧凑指标。
func overviewMetricPlain(c *ui.Context, t *ui.Theme, label, value string, delta deltaText) {
	ui.Column(c).Gap(3).Children(func() {
		ui.Text(c, label).FontSize(11).TextColor(t.TextMuted)
		ui.Text(c, value).Font(displayFont()).FontSize(22).FontWeight(600).LetterSpacing(-0.3).SingleLine()
		ui.Text(c, delta.Text).FontSize(10).TextColor(delta.Color).SingleLine()
	})
}

// renderSearchTables 绘制热门查询与热门页面。
func renderSearchTables(c *ui.Context, s *Shell, t *ui.Theme, overview dashboard.Overview) {
	ui.Grid(c).Columns(gridColumns(c, 2)).Gap(12).Children(func() {
		queryRows := make([][]string, 0, len(overview.Queries))
		for _, row := range overview.Queries {
			queryRows = append(queryRows, []string{
				row.Query, formatCount(row.Clicks), formatCount(row.Impressions),
				formatPercent(row.CTR), formatPosition(row.Position),
				positionChange(row.Position, row.PrevPosition, row.HasPrev),
			})
		}
		overviewTableCardPaged(c, t, "热门查询", "按点击排序 · 含排名变化", []string{"查询", "点击", "展示", "CTR", "排名", "变化"},
			[]float32{2.4, 0.9, 0.9, 0.8, 0.8, 0.9}, queryRows, &s.overviewQueryPage,
			"查看全部", func() { s.openOverviewDetail(detailQueriesTab) })

		pageRows := make([][]string, 0, len(overview.Pages))
		for _, row := range overview.Pages {
			pageRows = append(pageRows, []string{
				displayPage(row.Page), formatCount(row.Clicks), formatCount(row.Impressions),
			})
		}
		overviewTableCardPaged(c, t, "热门页面", "按点击排序", []string{"页面", "点击", "展示"},
			[]float32{2.6, 1, 1}, pageRows, &s.overviewPagePage,
			"查看全部", func() { s.openOverviewDetail(detailPagesTab) })
	})
}

// openOverviewDetail 从概览表跳到当前站点档案的对应标签，
// 并同步概览的日期范围，避免两处口径不一致。
func (s *Shell) openOverviewDetail(tab int) {
	if s.currentSite == nil {
		return
	}
	s.openSiteDetail(*s.currentSite)
	s.setDetailDays(s.overviewDays)
	s.selectDetailTab(tab)
}

// overviewTableCard 绘制一张只读数据表卡片（整表渲染，不分页）。
func overviewTableCard(c *ui.Context, t *ui.Theme, title, note string,
	columns []string, weights []float32, rows [][]string) {
	overviewTableCardPaged(c, t, title, note, columns, weights, rows, nil, "", nil)
}

// overviewTableCardPaged 绘制只读数据表卡片：page 非 nil 时只渲染当前页并在表尾挂翻页条；
// actionLabel 与 action 非 nil 时在标题行尾挂全量入口。
//
// 分页只裁剪渲染行数，行本身仍由调用方从快照里预格式化好，不引入任何 I/O。
func overviewTableCardPaged(c *ui.Context, t *ui.Theme, title, note string,
	columns []string, weights []float32, rows [][]string, page *pagedList,
	actionLabel string, action func()) {
	visible := rows
	if page != nil {
		if page.name == "" {
			page.name = title
		}
		page.SetTotal(len(rows))
		start, end := page.Window()
		visible = rows[start:end]
	}
	uiCard(c, t, func() {
		if len(rows) == 0 {
			// 没有行时不挂全量入口，避免跳到一份空列表。
			sectionHeading(c, t, title, note)
			ui.Text(c, "当前范围暂无数据").FontSize(12).TextColor(t.TextMuted)
			return
		}
		sectionHeadingAction(c, t, title, note, actionLabel, action)
		ui.Column(c).FillWidth().Clip().Radius(10).
			Border(1, hairlineColor(t).Alpha(0.7)).Children(func() {
			ui.Row(c).FillWidth().Padding(7, 10).Gap(10).
				Background(subtleColor(t)).Children(func() {
				for i, column := range columns {
					ui.Text(c, column).FontSize(11).FontWeight(600).TextColor(t.TextMuted).
						Grow(weightAt(weights, i)).MinWidth(0).SingleLine()
				}
			})
			for _, row := range visible {
				ui.Divider(c)
				ui.Row(c).FillWidth().Padding(7, 10).Gap(10).AlignItems(ui.Center).Children(func() {
					for i, cell := range row {
						text := ui.Text(c, cell).FontSize(12).
							Grow(weightAt(weights, i)).MinWidth(0).SingleLine()
						if i == 0 {
							text.Tooltip(cell)
						}
					}
				})
			}
		})
		if page == nil {
			return
		}
		if _, pages := page.PageInfo(); pages > 1 {
			ui.Divider(c)
			if renderPager(c, t, page) {
				c.Invalidate()
			}
		}
	})
}

// weightAt 返回第 i 列的占比。
func weightAt(weights []float32, i int) float32 {
	if i >= 0 && i < len(weights) && weights[i] > 0 {
		return weights[i]
	}
	return 1
}

// formatCount 用千位分隔符显示整数。
func formatCount(value float64) string {
	rounded := int64(math.Round(value))
	text := strconv.FormatInt(rounded, 10)
	negative := false
	if rounded < 0 {
		negative = true
		text = text[1:]
	}
	var out []byte
	for i, ch := range []byte(text) {
		if i > 0 && (len(text)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, ch)
	}
	if negative {
		return "-" + string(out)
	}
	return string(out)
}

// formatPercent 显示一位小数的百分比。
func formatPercent(value float64) string {
	return fmt.Sprintf("%.1f%%", value*100)
}

// formatPosition 显示平均排名。
func formatPosition(value float64) string {
	if value <= 0 {
		return "—"
	}
	return fmt.Sprintf("%.1f", value)
}

// engagementRate 是参与会话占比。
func engagementRate(ga4 dashboard.GA4Overview) float64 {
	if ga4.Sessions <= 0 {
		return 0
	}
	return ga4.Engaged / ga4.Sessions
}

// displayPage 去掉协议与域名，保留路径，便于表格阅读。
func displayPage(value string) string {
	if value == "" {
		return "—"
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" {
		return value
	}
	path := parsed.Path
	if path == "" {
		path = "/"
	}
	if parsed.RawQuery != "" {
		path += "?" + parsed.RawQuery
	}
	return path
}

// impressionsColor 是展示次数曲线的颜色。
func impressionsColor(t *ui.Theme) ui.Color {
	return PaletteFor(t).Secondary
}

// ga4Color 是 GA4 会话曲线的颜色。
func ga4Color(t *ui.Theme) ui.Color {
	return PaletteFor(t).Secondary
}

// containsLabel 判断下拉选项是否包含当前选择。
func containsLabel(labels []string, value string) bool {
	for _, label := range labels {
		if label == value {
			return true
		}
	}
	return false
}

// renderHealthCard 绘制站点健康分与影响因子。
func renderHealthCard(c *ui.Context, t *ui.Theme, health dashboard.Health) {
	uiCard(c, t, func() {
		ui.Row(c).AlignItems(ui.Center).Gap(12).Children(func() {
			ui.Column(c).Gap(1).Children(func() {
				ui.Text(c, "站点健康").FontSize(12).TextColor(t.TextMuted)
				ui.Text(c, health.Grade).FontSize(12).FontWeight(600).
					TextColor(healthColor(t, health))
			})
			if health.Known {
				ui.Text(c, fmt.Sprint(health.Score)).Font(displayFont()).
					FontSize(30).FontWeight(600).LetterSpacing(-0.5).
					TextColor(healthColor(t, health))
			} else {
				ui.Text(c, "—").Font(displayFont()).FontSize(30).FontWeight(600).
					TextColor(t.TextMuted)
			}
			ui.Spacer(c)
			ui.Text(c, "基于当前周期可用信号的相对分数，不是 Google 官方指标").
				FontSize(10).TextColor(t.TextMuted)
		})
		if health.Known {
			track := ui.Row(c).FillWidth().Height(6).Radius(999).
				Background(subtleColor(t))
			track.Children(func() {
				ui.Box(c).WidthPercent(float32(health.Score)).Height(6).Radius(999).
					Background(healthColor(t, health))
			})
			ui.Column(c).Gap(2).Children(func() {
				for _, factor := range health.Factors {
					ui.Text(c, "· "+factor).FontSize(11).TextColor(t.TextMuted)
				}
			})
		}
	})
}

func healthColor(t *ui.Theme, health dashboard.Health) ui.Color {
	if !health.Known {
		return t.TextMuted
	}
	switch {
	case health.Score >= 85:
		return t.Success
	case health.Score >= 70:
		return t.Accent
	case health.Score >= 50:
		return t.Warning
	default:
		return t.Danger
	}
}

// positionChange 展示排名变化；排名数字下降表示名次提升。
func positionChange(current, previous float64, hasPrevious bool) string {
	if !hasPrevious || previous <= 0 || current <= 0 {
		return "—"
	}
	delta := current - previous
	if delta <= -0.05 {
		return fmt.Sprintf("↑ %.1f", -delta)
	}
	if delta >= 0.05 {
		return fmt.Sprintf("↓ %.1f", delta)
	}
	return "持平"
}
