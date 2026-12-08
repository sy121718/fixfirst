package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// 本文件是任务书 WP-03 的量化闸门：稳态帧耗时目标 < 5ms/帧。
//
// 口径与 render_perf_test.go 的 WP-02 闸门互补：
//   - WP-02 断言"就绪后 30 帧内数据源调用为 0"（零 I/O，布尔结论）；
//   - WP-03 度量"就绪后每帧实际花费多少时间与分配"（连续量，可看退化趋势）。
//
// 数据规模与内容全部来自 render_perf_test.go 的 buildPerfDataset/newPerfShell：
// 基准与闸门必须跑在同一份负载上，否则"闸门绿"和"基准快"会各自成立而互不相干。
// 历史教训：警报页的 200 条任务曾全是完成态，deriveAlerts 产出 0 条警报，
// 基准测到的是空态页的 0.11ms/帧，据此得出的"无需分页"结论是错的。

// benchPanel 是一个被单独度量的面板：如何进入。
type benchPanel struct {
	name  string
	enter func(s *Shell)
}

// benchPanels 覆盖任务书点名的 5 个核心面板，外加知识库与记忆页。
// 自动化/警报已由 wp07 改成异步快照，数值可直接与改造后基线对比。
func benchPanels() []benchPanel {
	knowledge := func(tab int) func(*Shell) {
		return func(s *Shell) {
			s.NavTo(PanelKnowledge)
			s.knowledgeTab = tab
		}
	}
	return []benchPanel{
		{"概览", func(s *Shell) { s.NavTo(PanelOverview) }},
		{"站点组合", func(s *Shell) { s.NavTo(PanelSites) }},
		{"自动化", func(s *Shell) { s.NavTo(PanelAutomation) }},
		{"警报", func(s *Shell) { s.NavTo(PanelAlerts) }},
		{"排名", func(s *Shell) { s.NavTo(PanelRankings) }},
		{"知识库", knowledge(0)},
		{"记忆", knowledge(3)},
	}
}

// newBenchFixture 组装一份与 newPerfFixture 完全同源、同规模的 Shell。
func newBenchFixture(b *testing.B) (*Shell, *ui.Tester, *perfCounters) {
	b.Helper()
	c := &perfCounters{}
	s := newPerfShell(c)

	tt := ui.NewTester(func(ctx *ui.Context) { s.Render(ctx) }, 1280, 900)
	return s, tt, c
}

// warmBenchFrames 渲染到数据源调用数连续多次不变，表示后台加载已完成。
func warmBenchFrames(b *testing.B, tt *ui.Tester, c *perfCounters) {
	b.Helper()
	deadline := time.Now().Add(700 * time.Millisecond)
	var last map[string]int64
	stable := 0
	for time.Now().Before(deadline) {
		tt.Frame()
		time.Sleep(2 * time.Millisecond)
		current := c.sample()
		if sameCounts(current, last) {
			stable++
			if stable >= 3 {
				return
			}
		} else {
			stable = 0
		}
		last = current
	}
}

// waitBenchSite 等到站点列表就绪并自动选中首个站点。
func waitBenchSite(b *testing.B, s *Shell, tt *ui.Tester) {
	b.Helper()
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
		tt.Frame()
		if s.currentSite != nil && s.sitesStatus == StatusReady {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	b.Fatalf("站点列表未就绪：status=%s sites=%d", StatusLabel(s.sitesStatus), len(s.sites))
}

// msPerFrame 把本次基准的平均耗时换算成毫秒，便于直接对照 5ms 目标。
func msPerFrame(b *testing.B) float64 {
	if b.N == 0 {
		return 0
	}
	return float64(b.Elapsed().Nanoseconds()) / float64(b.N) / 1e6
}

// benchWholeTables 把本批新接入的四处分页的页大小放到全量，
// 用来度量"整表渲染"的原状，与新分页后的数字在同一份夹具上成对对比。
func benchWholeTables(s *Shell) {
	const whole = 1 << 20
	s.alertsPage.pageSize = whole
	s.overviewQueryPage.pageSize = whole
	s.overviewPagePage.pageSize = whole
	s.overviewLandingPage.pageSize = whole
	s.portfolioPage.pageSize = whole
	s.memoryPage.pageSize = whole
}

// BenchmarkShellRender 度量整机稳态帧耗时（默认落在概览面板），
// 并逐面板给出子基准，用来定位"哪一块把一帧拖过 5ms"。
// 带"-整表"后缀的子基准关掉本批新接入的分页裁剪，用于对比分页收益。
func BenchmarkShellRender(b *testing.B) {
	b.Run("整机", func(b *testing.B) {
		s, tt, c := newBenchFixture(b)
		waitBenchSite(b, s, tt)
		warmBenchFrames(b, tt, c)
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			tt.Frame()
		}
		b.StopTimer()
		b.ReportMetric(msPerFrame(b), "ms/frame")
	})

	run := func(name string, enter func(*Shell), whole bool) {
		b.Run(name, func(b *testing.B) {
			s, tt, c := newBenchFixture(b)
			waitBenchSite(b, s, tt)
			enter(s)
			if whole {
				benchWholeTables(s)
			}
			warmBenchFrames(b, tt, c)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				tt.Frame()
			}
			b.StopTimer()
			b.ReportMetric(msPerFrame(b), "ms/frame")
		})
	}

	for _, panel := range benchPanels() {
		panel := panel
		run(panel.name, panel.enter, false)
	}
	for _, panel := range benchPanels() {
		panel := panel
		switch panel.name {
		case "概览", "警报", "记忆":
			run(panel.name+"-整表", panel.enter, true)
		}
	}
}
