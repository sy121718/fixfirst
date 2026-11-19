package ui

import (
	"context"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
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
	Token      int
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
				if ui.PrimaryButton(c, "重试").Clicked() {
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

	if compare := s.compareSites(); len(compare) > 1 {
		s.renderOverviewComparison(c, compare)
		return
	}

	s.ensureOverview(c)
	overview, errText, loading := s.overviewSnapshot()
	cacheAt, refreshing := s.overviewMeta()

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
		if ui.Segmented(c, &choice, "7 天", "28 天", "90 天").Label("日期范围").Changed() {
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
			if ui.PrimaryButton(c, "重试").Clicked() {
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
	if overview.GA4.Connected && overview.GA4.PropertyID != "" &&
		(s.currentSite == nil || s.currentSite.GA4Property != overview.GA4.PropertyID) {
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
	renderSearchTables(c, t, *overview)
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
		if ui.Segmented(c, &choice, "7 天", "28 天", "90 天").Label("日期范围").Changed() {
			s.SetOverviewDays(c, overviewDayOptions[choice])
		}
		if ui.Button(c, "刷新").Clicked() {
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
		ui.Segmented(c, &s.compareMetric, metricLabels...).Label("对比指标")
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

// ensureCompareOverviews 读取对比站点缓存，并在后台刷新过期数据。
func (s *Shell) ensureCompareOverviews(c *ui.Context, sites []Site, days int) {
	if s.dep.Overview == nil || len(sites) == 0 {
		return
	}
	keys := make([]string, 0, len(sites))
	for _, site := range sites {
		keys = append(keys, site.Key)
	}
	key := fmt.Sprintf("%d|%s", days, strings.Join(keys, "|"))
	now := time.Now()

	s.compareMu.Lock()
	if key != s.compareKey {
		s.compareKey = key
		s.compareStates = make(map[string]*compareOverviewState, len(sites))
		s.compareMu.Unlock()
		for _, site := range sites {
			state := &compareOverviewState{}
			if s.dep.Cache != nil {
				overview, at, ok, err := s.dep.Cache.LoadOverview(site.Key, days)
				if err == nil && ok {
					state.Overview = &overview
					state.CacheAt = at
				}
			}
			s.compareMu.Lock()
			if s.compareKey == key {
				s.compareStates[site.Key] = state
			}
			s.compareMu.Unlock()
		}
		s.compareMu.Lock()
	}
	type job struct {
		site  Site
		token int
	}
	jobs := make([]job, 0, len(sites))
	for _, site := range sites {
		state := s.compareStates[site.Key]
		if state == nil {
			state = &compareOverviewState{}
			s.compareStates[site.Key] = state
		}
		if state.Loading || state.Refreshing {
			continue
		}
		if !state.NextRetry.IsZero() && now.Before(state.NextRetry) {
			continue
		}
		stale := state.CacheAt.IsZero() || now.Sub(state.CacheAt) >= siteRefreshInterval
		if state.Overview != nil && !stale {
			continue
		}
		state.Token++
		state.Refreshing = true
		if state.Overview == nil {
			state.Loading = true
		}
		jobs = append(jobs, job{site: site, token: state.Token})
	}
	s.compareMu.Unlock()

	for _, item := range jobs {
		s.fetchCompareOverview(c, item.site, days, key, item.token)
	}
}

// fetchCompareOverview 在后台读取一个对比站点并写入缓存。
func (s *Shell) fetchCompareOverview(c *ui.Context, site Site, days int, key string, token int) {
	go func() {
		s.compareSem <- struct{}{}
		defer func() { <-s.compareSem }()
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		overview, err := s.dep.Overview.Load(ctx, dashboard.Site{
			Key: site.Key, Domain: site.Domain, Label: site.Label,
		}, days)
		if err == nil && s.dep.Cache != nil {
			_ = s.dep.Cache.SaveOverview(site.Key, days, overview)
		}
		s.compareMu.Lock()
		if s.compareKey == key {
			if state := s.compareStates[site.Key]; state != nil && state.Token == token {
				state.Loading = false
				state.Refreshing = false
				if err != nil {
					state.Err = err.Error()
					state.NextRetry = time.Now().Add(time.Minute)
				} else {
					state.Overview = &overview
					state.CacheAt = time.Now()
					state.Err = ""
					state.NextRetry = time.Time{}
				}
			}
		}
		s.compareMu.Unlock()
		c.Invalidate()
	}()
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

// renderCompareChart 绘制多站点趋势折线，缺失站点不补零冒充真实值。
func renderCompareChart(c *ui.Context, t *ui.Theme, sites []Site,
	states map[string]compareOverviewState, metric int) {
	var rangeOverview *dashboard.Overview
	for _, site := range sites {
		if state, ok := states[site.Key]; ok && state.Overview != nil {
			rangeOverview = state.Overview
			break
		}
	}
	if rangeOverview == nil {
		return
	}
	start, err := time.Parse("2006-01-02", rangeOverview.Range.StartDate)
	if err != nil {
		return
	}
	end, err := time.Parse("2006-01-02", rangeOverview.Range.EndDate)
	if err != nil || !end.After(start) {
		return
	}
	type series struct {
		label  string
		color  ui.Color
		points []dashboard.DayPoint
	}
	value := func(point dashboard.DayPoint) float64 {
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
	seriesList := make([]series, 0, len(sites))
	maxValue := float64(1)
	for index, site := range sites {
		state, ok := states[site.Key]
		if !ok || state.Overview == nil {
			continue
		}
		seriesList = append(seriesList, series{
			label: site.Label, color: compareSeriesColor(t, index), points: state.Overview.Daily,
		})
		if state.Overview.GA4.Connected || metric <= 1 {
			for _, point := range state.Overview.Daily {
				if v := value(point); v > maxValue {
					maxValue = v
				}
			}
		}
	}
	if len(seriesList) == 0 {
		return
	}
	uiCard(c, t, func() {
		ui.Row(c).AlignItems(ui.Center).Gap(12).Wrap().Children(func() {
			for _, item := range seriesList {
				ui.Row(c).AlignItems(ui.Center).Gap(5).Children(func() {
					ui.Box(c).Size(8, 8).Radius(4).Background(item.color)
					ui.Text(c, item.label).FontSize(11).TextColor(t.TextMuted).SingleLine()
				})
			}
		})
		x := chart.NewTime(start, end)
		y := chart.NewLinear(0, maxValue).Nice(4)
		ticks := y.Ticks(4)
		xs := make([]float32, 0)
		for day := start; !day.After(end); day = day.AddDate(0, 0, 1) {
			xs = append(xs, x.At(day))
		}
		label := func(_ chart.Side, tick chart.Tick) {
			ui.Text(c, tick.Label).NoWrap().FontSize(10).TextColor(t.TextMuted)
		}
		chart.Plot(c, chart.Axes{Left: ticks, Bottom: x.Ticks(4), Label: label}, func(area ui.Element) {
			area.Draw(func(p *ui.Painter, rect ui.Rect) {
				for _, tick := range ticks {
					yy := chart.Y(rect, tick.At)
					p.Line(rect.X, yy, rect.X+rect.W, yy, 1, hairlineColor(t).Alpha(0.7))
				}
				for _, item := range seriesList {
					byDate := make(map[string]float64, len(item.points))
					for _, point := range item.points {
						byDate[point.Date] = value(point)
					}
					ys := make([]float32, 0, len(xs))
					for day := start; !day.After(end); day = day.AddDate(0, 0, 1) {
						ys = append(ys, y.At(byDate[day.Format("2006-01-02")]))
					}
					p.StrokePath(chart.Line(rect, xs, ys, chart.CurveMonotone), 2, item.color)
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

// renderSearchCharts 绘制点击与展示趋势。
func renderSearchCharts(c *ui.Context, t *ui.Theme, overview dashboard.Overview) {
	ui.Grid(c).Columns(gridColumns(c, 2)).Gap(12).Children(func() {
		uiCard(c, t, func() {
			renderTrendChart(c, t, "点击次数趋势", overview.Daily,
				func(point dashboard.DayPoint) float64 { return point.Clicks },
				t.Accent)
		})
		uiCard(c, t, func() {
			renderTrendChart(c, t, "展示次数趋势", overview.Daily,
				func(point dashboard.DayPoint) float64 { return point.Impressions },
				impressionsColor(t))
		})
	})
}

// renderTrendChart 绘制一张面积折线图；不依赖图表库的默认外观。
func renderTrendChart(c *ui.Context, t *ui.Theme, title string,
	points []dashboard.DayPoint, value func(dashboard.DayPoint) float64, color ui.Color) {
	sectionHeading(c, t, title, "")
	type sample struct {
		at  time.Time
		val float64
	}
	samples := make([]sample, 0, len(points))
	maxValue := float64(1)
	for _, point := range points {
		at, err := time.Parse("2006-01-02", point.Date)
		if err != nil {
			continue
		}
		v := value(point)
		if v > maxValue {
			maxValue = v
		}
		samples = append(samples, sample{at: at, val: v})
	}
	if len(samples) == 0 {
		ui.Text(c, "当前范围没有趋势数据").FontSize(12).TextColor(t.TextMuted)
		return
	}
	end := samples[len(samples)-1].at
	if end.Equal(samples[0].at) {
		end = end.AddDate(0, 0, 1)
	}
	x := chart.NewTime(samples[0].at, end)
	y := chart.NewLinear(0, maxValue).Nice(4)
	ticks := y.Ticks(4)
	xs := make([]float32, len(samples))
	ys := make([]float32, len(samples))
	for i, point := range samples {
		xs[i] = x.At(point.at)
		ys[i] = y.At(point.val)
	}
	label := func(_ chart.Side, tick chart.Tick) {
		ui.Text(c, tick.Label).NoWrap().FontSize(10).TextColor(t.TextMuted)
	}
	chart.Plot(c, chart.Axes{Left: ticks, Bottom: x.Ticks(4), Label: label}, func(area ui.Element) {
		area.Draw(func(p *ui.Painter, r ui.Rect) {
			for _, tick := range ticks {
				yy := chart.Y(r, tick.At)
				p.Line(r.X, yy, r.X+r.W, yy, 1, hairlineColor(t).Alpha(0.7))
			}
			p.FillPath(chart.Area(r, xs, nil, ys, chart.CurveMonotone), color.Alpha(0.14))
			p.StrokePath(chart.Line(r, xs, ys, chart.CurveMonotone), 2, color)
		})
	}).Height(180).Gap(6)
}

// renderGA4Section 绘制 GA4 指标、会话趋势与落地页，或绑定入口。
func renderGA4Section(c *ui.Context, s *Shell, t *ui.Theme, overview dashboard.Overview) {
	ga4 := overview.GA4
	if !ga4.Connected {
		uiCard(c, t, func() {
			sectionHeading(c, t, "Google Analytics 4", "未绑定")
			if len(ga4.Properties) > 0 {
				ui.Text(c, "为当前站点选择一个 GA4 属性，首页会合并会话、活跃用户与关键事件。").
					FontSize(12).TextColor(t.TextMuted)
				labels := make([]string, 0, len(ga4.Properties))
				for _, property := range ga4.Properties {
					labels = append(labels, property.Name)
				}
				if !containsLabel(labels, s.overviewGA4Choice) {
					s.overviewGA4Choice = labels[0]
				}
				selected := s.overviewGA4Choice
				if ui.Select(c, &selected, labels).Width(320).Label("GA4 属性").Changed() {
					s.overviewGA4Choice = selected
				}
				if ui.PrimaryButton(c, "绑定此属性").Clicked() {
					for _, property := range ga4.Properties {
						if property.Name == s.overviewGA4Choice {
							s.bindOverviewGA4(c, property.ID)
							break
						}
					}
				}
				ui.Text(c, "GA4 数据为全部渠道口径，与 Search Console 的自然搜索口径不同。").
					FontSize(11).TextColor(t.TextMuted)
			} else if ga4.Error != "" && ga4.Error != "尚未绑定 GA4 属性" {
				renderStatus(c, t, StatusError, ga4.Error)
				if ui.Button(c, "重新读取").Clicked() {
					s.ReloadOverview(c)
				}
			} else {
				ui.Text(c, "没有可用的 GA4 属性。请确认授权包含 Analytics 只读权限。").
					FontSize(12).TextColor(t.TextMuted)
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
		renderTrendChart(c, t, "会话趋势", overview.Daily,
			func(point dashboard.DayPoint) float64 { return point.Sessions },
			ga4Color(t))
	})

	if len(ga4.Landings) > 0 {
		rows := make([][]string, 0, len(ga4.Landings))
		for _, item := range ga4.Landings {
			rows = append(rows, []string{
				displayPage(item.Page), formatCount(item.Sessions),
				formatCount(item.Users), formatCount(item.KeyEvents),
			})
		}
		overviewTableCard(c, t, "GA4 热门落地页", "全部渠道", []string{"落地页", "会话", "用户", "关键事件"},
			[]float32{2.4, 1, 1, 1}, rows)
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
func renderSearchTables(c *ui.Context, t *ui.Theme, overview dashboard.Overview) {
	ui.Grid(c).Columns(gridColumns(c, 2)).Gap(12).Children(func() {
		queryRows := make([][]string, 0, len(overview.Queries))
		for _, row := range overview.Queries {
			queryRows = append(queryRows, []string{
				row.Query, formatCount(row.Clicks), formatCount(row.Impressions),
				formatPercent(row.CTR), formatPosition(row.Position),
				positionChange(row.Position, row.PrevPosition, row.HasPrev),
			})
		}
		overviewTableCard(c, t, "热门查询", "按点击排序 · 含排名变化", []string{"查询", "点击", "展示", "CTR", "排名", "变化"},
			[]float32{2.4, 0.9, 0.9, 0.8, 0.8, 0.9}, queryRows)

		pageRows := make([][]string, 0, len(overview.Pages))
		for _, row := range overview.Pages {
			pageRows = append(pageRows, []string{
				displayPage(row.Page), formatCount(row.Clicks), formatCount(row.Impressions),
			})
		}
		overviewTableCard(c, t, "热门页面", "按点击排序", []string{"页面", "点击", "展示"},
			[]float32{2.6, 1, 1}, pageRows)
	})
}

// overviewTableCard 绘制一张只读数据表卡片。
func overviewTableCard(c *ui.Context, t *ui.Theme, title, note string,
	columns []string, weights []float32, rows [][]string) {
	uiCard(c, t, func() {
		sectionHeading(c, t, title, note)
		if len(rows) == 0 {
			ui.Text(c, "当前范围暂无数据").FontSize(12).TextColor(t.TextMuted)
			return
		}
		ui.Column(c).FillWidth().Clip().Radius(10).
			Border(1, hairlineColor(t).Alpha(0.7)).Children(func() {
			ui.Row(c).FillWidth().Padding(7, 10).Gap(10).
				Background(subtleColor(t)).Children(func() {
				for i, column := range columns {
					ui.Text(c, column).FontSize(11).FontWeight(600).TextColor(t.TextMuted).
						Grow(weightAt(weights, i)).MinWidth(0).SingleLine()
				}
			})
			for _, row := range rows {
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
