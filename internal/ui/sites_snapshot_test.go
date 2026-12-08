package ui

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/automation"
)

// waitAutomationSnapshot 渲染到自动化快照落地（成功或失败）。
func waitAutomationSnapshot(t *testing.T, tt *ui.Tester, s *Shell) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if snapshotSettled(&s.autoSnap) {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("自动化快照未在预算内落地")
}

// gatedPortfolioAutomation 让 List 卡在闸门上。
//
// 这是区分「后台取数」与「UI 线程同步取数」的硬判据：后台卡住时渲染照常完成，
// 而同步调用会把 Frame 永远吊在那里。闸门可替换，用来模拟快照过期后的第二次加载。
type gatedPortfolioAutomation struct {
	*countingPortfolioAutomation
	mu      sync.Mutex
	gate    chan struct{}
	entered chan struct{}
}

func newGatedPortfolioAutomation(auto *countingPortfolioAutomation) *gatedPortfolioAutomation {
	return &gatedPortfolioAutomation{
		countingPortfolioAutomation: auto,
		gate:                        make(chan struct{}),
		entered:                     make(chan struct{}, 4),
	}
}

func (g *gatedPortfolioAutomation) List() []automation.Task {
	select {
	case g.entered <- struct{}{}:
	default:
	}
	g.mu.Lock()
	gate := g.gate
	g.mu.Unlock()
	<-gate
	return g.countingPortfolioAutomation.List()
}

// swapGate 换一扇新闸门，用于模拟下一次后台加载。
func (g *gatedPortfolioAutomation) swapGate() {
	g.mu.Lock()
	g.gate = make(chan struct{})
	g.mu.Unlock()
}

// open 放开当前闸门，让卡住的后台加载返回。
func (g *gatedPortfolioAutomation) open() {
	g.mu.Lock()
	gate := g.gate
	g.mu.Unlock()
	close(gate)
}

// enter 等后台真正进入 List。
func (g *gatedPortfolioAutomation) enter(t *testing.T) {
	t.Helper()
	select {
	case <-g.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("后台加载没有进入 Automation.List")
	}
}

// TestSitePortfolioNeverReadsAutomationOnRenderThread 证明站点组合页零同步取数：
// 后台被卡住时渲染 30 帧必须全部完成且一次都没读到全表。
func TestSitePortfolioNeverReadsAutomationOnRenderThread(t *testing.T) {
	a := Site{ID: 1, WorkspaceID: 4, Key: "sc-domain:example.test", Label: "演示域名", Domain: "sc-domain:example.test"}
	auto := &countingPortfolioAutomation{tasks: []automation.Task{
		{ID: "t1", SiteKey: a.Key, Status: automation.StatusRunning, UpdatedAt: time.Now()},
	}}
	gated := newGatedPortfolioAutomation(auto)
	s := NewShell(Deps{Sites: auditDemoSites{a}, Automation: gated})
	if err := s.LoadSites(context.Background()); err != nil {
		t.Fatal(err)
	}
	s.NavTo(PanelSites)
	tt := ui.NewTester(s.Render, 1000, 800)

	gated.enter(t)
	// 后台仍卡在 List 里：这 30 帧只要有一次同步取数就会永远挂住。
	for frame := 0; frame < 30; frame++ {
		tt.Frame()
	}
	if got := auto.count(); got != 0 {
		t.Fatalf("渲染线程读取 Automation.List %d 次，期望 0 次", got)
	}

	// 放开闸门：后台补齐，组合列表才出现行。
	gated.open()
	waitAutomationSnapshot(t, tt, s)
	if got := auto.count(); got != 1 {
		t.Fatalf("后台读取 Automation.List %d 次，期望 1 次", got)
	}
	if rows := len(s.siteDetail.portfolio.rows); rows != 1 {
		t.Fatalf("快照就绪后行数 = %d，期望 1", rows)
	}

	// 快照过期后同样只走后台：换一扇闸门，30 帧内仍不许出现同步取数。
	gated.swapGate()
	s.autoSnap.invalidate()
	tt.Frame() // 先起一帧，后台加载才会被派发
	gated.enter(t)
	base := auto.count()
	for frame := 0; frame < 30; frame++ {
		tt.Frame()
		if delta := auto.count() - base; delta != 0 {
			t.Fatalf("第 %d 帧同步读取 Automation.List %d 次，期望 0 次", frame, delta)
		}
	}
	gated.open()
}

// TestPortfolioTaskSnapshotReadsOnlySnapshot 证明 portfolioTaskSnapshot 只读快照：
// 未加载时返回空派生量并触发后台加载，绝不自己拉全表。
func TestPortfolioTaskSnapshotReadsOnlySnapshot(t *testing.T) {
	auto := &countingPortfolioAutomation{tasks: []automation.Task{
		{ID: "t1", SiteKey: "site-a", Status: automation.StatusRunning, UpdatedAt: time.Now()},
	}}
	gated := newGatedPortfolioAutomation(auto)
	s := NewShell(Deps{Automation: gated})

	var (
		got    detailTasks
		reads  int
		loaded bool
	)
	tt := ui.NewTester(func(c *ui.Context) {
		got = s.portfolioTaskSnapshot(c)
		reads = auto.count()
		loaded = snapshotSettled(&s.autoSnap)
	}, 800, 600)
	tt.Frame()

	if loaded {
		t.Fatal("快照不该在首帧就绪")
	}
	if got.bySite != nil || got.running != 0 {
		t.Fatalf("未加载时应返回空派生量，实际 %+v", got)
	}
	if reads != 0 {
		t.Fatalf("未加载时同步读取 Automation.List %d 次，期望 0 次", reads)
	}

	// 放开闸门后由后台补齐，同一入口就能读到派生量。
	gated.open()
	waitAutomationSnapshot(t, tt, s)
	if task, ok := s.portfolioTaskSnapshotCurrent().latest("site-a"); !ok || task.ID != "t1" {
		t.Fatalf("快照就绪后应能取到站点最近任务，实际 %+v %t", task, ok)
	}
	if running := s.portfolioTaskSnapshotCurrent().running; running != 1 {
		t.Fatalf("运行中任务数 = %d，期望 1", running)
	}
}
