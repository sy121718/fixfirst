package ui

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/dashboard"
	"mygo-seo/internal/providers"
)

type overviewSiteSource func(context.Context) ([]Site, LoadStatus, error)

func (f overviewSiteSource) ListSites(ctx context.Context) ([]Site, LoadStatus, error) {
	return f(ctx)
}

type overviewCacheFixture struct {
	DataCache
	loadSites    func() ([]Site, time.Time, bool, error)
	saveSites    func([]Site) error
	loadOverview func(string, int) (dashboard.Overview, time.Time, bool, error)
}

func (f overviewCacheFixture) LoadSites() ([]Site, time.Time, bool, error) {
	return f.loadSites()
}

func (f overviewCacheFixture) SaveSites(sites []Site) error {
	return f.saveSites(sites)
}

func (f overviewCacheFixture) LoadOverview(site string, days int) (dashboard.Overview, time.Time, bool, error) {
	return f.loadOverview(site, days)
}

type unusedOverviewRunner struct{ dashboard.Runner }

// 缺授权结果只触发一次加载，显式重试和登录后的加载仍可执行。
func TestOverviewSiteLoadStopsWithoutAuthorization(t *testing.T) {
	var calls atomic.Int32
	s := NewShell(Deps{Sites: overviewSiteSource(func(context.Context) ([]Site, LoadStatus, error) {
		calls.Add(1)
		return nil, StatusDependencyMissing, nil
	})})
	// 重试请求必须"消费一次"：普通 bool 在异步帧循环里会被多帧观察到，
	// 触发多次 beginSiteLoad，令 -race 下的计数不稳定。
	var retry atomic.Bool
	tt := ui.NewTester(func(c *ui.Context) {
		s.drainSiteLoad(c)
		s.ensureSiteCache(c)
		if retry.Swap(false) {
			s.beginSiteLoad(c)
		}
	}, 800, 600)
	settled := func() bool { return !s.siteLoading && s.sitesStatus == StatusDependencyMissing }
	waitChat(t, tt, settled)
	for range 10 {
		tt.Frame()
	}
	if got := calls.Load(); got != 1 || s.siteLoading {
		t.Fatalf("缺授权后仍在重复加载：%d", got)
	}
	retry.Store(true)
	tt.Frame()
	waitChat(t, tt, settled)
	s.authMu.Lock()
	s.authChanged = true
	s.authMu.Unlock()
	s.resetChangedGrant()
	waitChat(t, tt, settled)
	if got := calls.Load(); got != 3 {
		t.Fatalf("显式重试或授权切换未重新加载：%d", got)
	}
}

// 缓存读写被阻塞时仍能构建后续帧，并可先显示后台获取的站点和概览。
func TestOverviewCacheIOLeavesRenderResponsive(t *testing.T) {
	readSites := make(chan struct{})
	writeSites := make(chan struct{})
	readOverview := make(chan struct{})
	var openRead, openWrite, openOverview sync.Once
	t.Cleanup(func() {
		openRead.Do(func() { close(readSites) })
		openWrite.Do(func() { close(writeSites) })
		openOverview.Do(func() { close(readOverview) })
	})
	saveStarted := make(chan struct{}, 2)
	overviewStarted := make(chan struct{}, 2)
	site := Site{ID: 1, WorkspaceID: 1, Key: "https://a.example/", Label: "测试站点"}
	cache := overviewCacheFixture{
		loadSites: func() ([]Site, time.Time, bool, error) {
			<-readSites
			return nil, time.Time{}, false, nil
		},
		saveSites: func([]Site) error {
			saveStarted <- struct{}{}
			<-writeSites
			return nil
		},
		loadOverview: func(key string, days int) (dashboard.Overview, time.Time, bool, error) {
			overviewStarted <- struct{}{}
			<-readOverview
			return dashboard.Overview{Site: dashboard.Site{Key: key}, Days: days}, time.Now(), true, nil
		},
	}
	s := NewShell(Deps{
		Sites: overviewSiteSource(func(context.Context) ([]Site, LoadStatus, error) {
			return []Site{site}, StatusReady, nil
		}),
		Cache: cache, Overview: unusedOverviewRunner{},
	})
	s.overviewTickerOnce = true
	frames := 0
	tt := ui.NewTester(func(c *ui.Context) {
		s.drainSiteLoad(c)
		s.ensureSiteCache(c)
		s.ensureOverview(c)
		frames++
		ui.Text(c, "界面可绘制")
	}, 800, 600)
	tt.Frame()
	if !s.siteLoading || !tt.HasText("界面可绘制") {
		t.Fatal("等待读取站点缓存期间未完成渲染")
	}
	openRead.Do(func() { close(readSites) })
	waitChat(t, tt, func() bool { return s.currentSite != nil })
	for _, started := range []<-chan struct{}{saveStarted, overviewStarted} {
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("预期的后台缓存读写未开始")
		}
	}
	previous := frames
	tt.Frame()
	if frames <= previous || s.currentSite.Key != site.Key {
		t.Fatal("缓存读写等待期间页面没有继续渲染")
	}
	openOverview.Do(func() { close(readOverview) })
	waitChat(t, tt, func() bool {
		o, _, _ := s.overviewSnapshot()
		return o != nil && o.Site.Key == site.Key
	})
	openWrite.Do(func() { close(writeSites) })
}

// overviewTestDaily 生成一段连续日期的趋势点，供图表预计算用例复用。
func overviewTestDaily(start time.Time, days int) []dashboard.DayPoint {
	daily := make([]dashboard.DayPoint, 0, days)
	for i := range days {
		day := start.AddDate(0, 0, i)
		daily = append(daily, dashboard.DayPoint{
			Date:        day.Format("2006-01-02"),
			Clicks:      float64(10 + i),
			Impressions: float64(100 + i),
			Sessions:    float64(5 + i),
			Users:       float64(4 + i),
			KeyEvents:   float64(i),
		})
	}
	return daily
}

// 趋势图点列必须在快照更新时预计算：连续渲染不得再次解析日期。
func TestTrendChartParsesDatesOncePerSnapshot(t *testing.T) {
	var parses atomic.Int32
	original := overviewParseDate
	overviewParseDate = func(value string) (time.Time, error) {
		parses.Add(1)
		return original(value)
	}
	t.Cleanup(func() { overviewParseDate = original })

	start := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	daily := overviewTestDaily(start, 14)

	tt := ui.NewTester(func(c *ui.Context) {
		renderTrendChart(c, c.Theme(), "点击次数趋势", overviewTrendPlot(daily, trendClicks), c.Theme().Accent)
	}, 640, 320)
	tt.Frame()
	firstFrame := parses.Load()
	if firstFrame != int32(len(daily)) {
		t.Fatalf("首帧日期解析次数 = %d，期望 %d（每个趋势点一次）", firstFrame, len(daily))
	}
	for range 10 {
		tt.Frame()
	}
	if got := parses.Load(); got != firstFrame {
		t.Fatalf("重绘期间仍在解析日期：首帧 %d 次，10 帧后 %d 次", firstFrame, got)
	}
	if overviewTrendPlot(daily, trendClicks) != overviewTrendPlot(daily, trendClicks) {
		t.Fatal("同一份趋势点列未复用预计算结果")
	}
	// 快照更新（新切片）必须重新预计算，不能沿用旧点列。
	fresh := overviewTestDaily(start, 3)
	parses.Store(0)
	if overviewTrendPlot(fresh, trendClicks) == nil || parses.Load() != 3 {
		t.Fatalf("新快照未重新预计算，解析次数 = %d", parses.Load())
	}
}

// 跨站对比的日期解析与日序列对齐同样只在快照更新时执行一次。
func TestCompareChartParsesDatesOncePerSnapshot(t *testing.T) {
	var parses atomic.Int32
	original := overviewParseDate
	overviewParseDate = func(value string) (time.Time, error) {
		parses.Add(1)
		return original(value)
	}
	t.Cleanup(func() { overviewParseDate = original })

	comparePlotCacheMu.Lock()
	comparePlotCache = nil
	comparePlotCacheMu.Unlock()

	start := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	dateRange := providers.DateRange{
		StartDate: start.Format("2006-01-02"),
		EndDate:   start.AddDate(0, 0, 6).Format("2006-01-02"),
	}
	overviewA := &dashboard.Overview{Daily: overviewTestDaily(start, 7), Range: dateRange}
	overviewB := &dashboard.Overview{Daily: overviewTestDaily(start.AddDate(0, 0, 2), 5), Range: dateRange}
	sites := []Site{
		{ID: 1, WorkspaceID: 1, Key: "https://a.example/", Label: "A 站"},
		{ID: 2, WorkspaceID: 1, Key: "https://b.example/", Label: "B 站"},
	}
	states := map[string]compareOverviewState{
		"https://a.example/": {Overview: overviewA},
		"https://b.example/": {Overview: overviewB},
	}

	tt := ui.NewTester(func(c *ui.Context) {
		renderCompareChart(c, c.Theme(), sites, states, 0)
	}, 800, 400)
	tt.Frame()
	// 起止日期各解析一次，与站点数量无关。
	if got := parses.Load(); got != 2 {
		t.Fatalf("首帧日期解析次数 = %d，期望 2（起止日期各一次）", got)
	}
	frames := parses.Load()
	for range 10 {
		tt.Frame()
	}
	if got := parses.Load(); got != frames {
		t.Fatalf("重绘期间仍在解析日期：首帧 %d 次，10 帧后 %d 次", frames, got)
	}
	if comparePlotFor(sites, states, 0) != comparePlotFor(sites, states, 0) {
		t.Fatal("同一站点组合与快照未复用预计算的点列")
	}
	// 指标切换属于新视图，必须重新预计算。
	parses.Store(0)
	if comparePlotFor(sites, states, 1) == nil || parses.Load() != 2 {
		t.Fatalf("切换指标未重新预计算，解析次数 = %d", parses.Load())
	}
}

// 快照指针不变但数据被原地改写时，对比图缓存必须失效重建。
func TestCompareChartInvalidatesOnSnapshotMutation(t *testing.T) {
	comparePlotCacheMu.Lock()
	comparePlotCache = nil
	comparePlotCacheMu.Unlock()

	start := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	dateRange := providers.DateRange{
		StartDate: start.Format("2006-01-02"),
		EndDate:   start.AddDate(0, 0, 13).Format("2006-01-02"),
	}
	sites := []Site{{ID: 1, WorkspaceID: 1, Key: "https://a.example/", Label: "A 站"}}
	overview := &dashboard.Overview{Daily: overviewTestDaily(start, 14), Range: dateRange}
	states := map[string]compareOverviewState{"https://a.example/": {Overview: overview}}

	tt := ui.NewTester(func(c *ui.Context) {
		renderCompareChart(c, c.Theme(), sites, states, 0)
	}, 800, 400)
	for range 2 {
		tt.Frame()
	}
	comparePlotCacheMu.Lock()
	first := comparePlotCache
	comparePlotCacheMu.Unlock()
	if first == nil {
		t.Fatal("首帧应建立对比图缓存")
	}

	// 指针不变、数据被原地改写（窗口平移一天）：指纹必须失配并重建。
	overview.Daily = append(overview.Daily[1:], dashboard.DayPoint{Date: start.AddDate(0, 0, 14).Format(overviewDateLayout)})
	for range 2 {
		tt.Frame()
	}
	comparePlotCacheMu.Lock()
	second := comparePlotCache
	comparePlotCacheMu.Unlock()
	if second == first {
		t.Fatal("快照内容变化后仍命中旧缓存（内容指纹失效）")
	}
}

// 只改动中间某一天的数据（首尾不变）时，对比图缓存同样必须失效重建。
func TestCompareChartInvalidatesOnMiddleDayMutation(t *testing.T) {
	comparePlotCacheMu.Lock()
	comparePlotCache = nil
	comparePlotCacheMu.Unlock()

	start := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	dateRange := providers.DateRange{
		StartDate: start.Format("2006-01-02"),
		EndDate:   start.AddDate(0, 0, 6).Format("2006-01-02"),
	}
	sites := []Site{{ID: 1, WorkspaceID: 1, Key: "https://a.example/", Label: "A 站"}}
	overview := &dashboard.Overview{Daily: overviewTestDaily(start, 7), Range: dateRange}
	states := map[string]compareOverviewState{"https://a.example/": {Overview: overview}}

	tt := ui.NewTester(func(c *ui.Context) {
		renderCompareChart(c, c.Theme(), sites, states, 0)
	}, 800, 400)
	for range 2 {
		tt.Frame()
	}
	comparePlotCacheMu.Lock()
	first := comparePlotCache
	comparePlotCacheMu.Unlock()
	if first == nil {
		t.Fatal("首帧应建立对比图缓存")
	}

	// 指针不变、长度不变、首尾不变，只有中间一天（下标 3）的数据被增量更新。
	overview.Daily[3].Clicks += 500
	overview.Daily[3].Impressions += 900
	for range 2 {
		tt.Frame()
	}
	comparePlotCacheMu.Lock()
	second := comparePlotCache
	comparePlotCacheMu.Unlock()
	if second == first {
		t.Fatal("中间某天数据变化后仍命中旧缓存（指纹取样未覆盖全量）")
	}
}

// 趋势图缓存同样不能只看切片身份：中间某天原地变化必须重建折线。
func TestTrendChartInvalidatesOnMiddleDayMutation(t *testing.T) {
	trendPlotCacheMu.Lock()
	trendPlotCached = trendPlotCache{}
	trendPlotCacheMu.Unlock()

	start := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	daily := overviewTestDaily(start, 7)
	tt := ui.NewTester(func(c *ui.Context) {
		renderTrendChart(c, c.Theme(), "点击趋势", overviewTrendPlot(daily, trendClicks), c.Theme().Accent)
	}, 800, 300)
	for range 2 {
		tt.Frame()
	}
	trendPlotCacheMu.Lock()
	first := trendPlotCached.plots[trendClicks]
	trendPlotCacheMu.Unlock()
	if first == nil {
		t.Fatal("首帧应建立趋势图缓存")
	}

	daily[3].Clicks += 500
	for range 2 {
		tt.Frame()
	}
	trendPlotCacheMu.Lock()
	second := trendPlotCached.plots[trendClicks]
	trendPlotCacheMu.Unlock()
	if second == first {
		t.Fatal("中间某天数据变化后仍命中旧趋势图缓存")
	}
}
