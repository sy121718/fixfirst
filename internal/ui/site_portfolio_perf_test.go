package ui

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/automation"
)

// countingPortfolioAutomation 记录组合页对全表任务列表的读取次数。
// 读取现在发生在后台快照的 goroutine 里，所以计数必须原子。
type countingPortfolioAutomation struct {
	tasks []automation.Task
	reads atomic.Int32
}

func (c *countingPortfolioAutomation) Presets() []automation.Workflow { return nil }

func (c *countingPortfolioAutomation) List() []automation.Task {
	c.reads.Add(1)
	return c.tasks
}

func (c *countingPortfolioAutomation) ListForSite(string) []automation.Task { return nil }

func (c *countingPortfolioAutomation) Get(string) (automation.Task, bool) {
	return automation.Task{}, false
}

func (c *countingPortfolioAutomation) Start(context.Context, Site, string) (automation.Task, error) {
	return automation.Task{}, nil
}

func (c *countingPortfolioAutomation) SetOnChange(func()) {}

func (c *countingPortfolioAutomation) ListSchedules() []automation.Schedule { return nil }

func (c *countingPortfolioAutomation) AddSchedule(Site, string, string, int, int) error {
	return nil
}

func (c *countingPortfolioAutomation) ToggleSchedule(string, bool) {}

func (c *countingPortfolioAutomation) EnsureScheduler() {}

func (c *countingPortfolioAutomation) StopScheduler() {}

func (c *countingPortfolioAutomation) count() int { return int(c.reads.Load()) }

// 组合页的任务数据来自后台快照：首屏由后台补齐，普通重绘不重新取数。
func TestSitePortfolioReadsAutomationInBackground(t *testing.T) {
	a := Site{ID: 1, WorkspaceID: 4, Key: "sc-domain:example.test", Label: "演示域名", Domain: "sc-domain:example.test"}
	b := Site{ID: 2, WorkspaceID: 4, Key: "https://example.test/shop/", Label: "演示子目录", Domain: "https://example.test/shop/"}
	now := time.Now()
	auto := &countingPortfolioAutomation{tasks: []automation.Task{
		{ID: "t1", SiteKey: a.Key, Status: automation.StatusRunning, UpdatedAt: now},
		{ID: "t2", SiteKey: b.Key, Status: automation.StatusQueued, UpdatedAt: now.Add(-time.Minute)},
	}}
	s := NewShell(Deps{Sites: auditDemoSites{a, b}, Automation: auto})
	if err := s.LoadSites(context.Background()); err != nil {
		t.Fatal(err)
	}
	s.NavTo(PanelSites)

	tt := ui.NewTester(s.Render, 1000, 800)
	waitAutomationSnapshot(t, tt, s)

	// 后台正好读一次全表。
	if got := auto.count(); got != 1 {
		t.Fatalf("后台读取 Automation.List %d 次，期望 1 次", got)
	}
	list := &s.siteDetail.portfolio
	if len(list.rows) != 2 {
		t.Fatalf("组合列表行数 = %d，期望 2", len(list.rows))
	}

	rebuilds := list.rebuilds
	base := auto.count()
	for frame := 0; frame < 5; frame++ {
		tt.Frame()
	}
	if delta := auto.count() - base; delta != 0 {
		t.Fatalf("5 帧普通重绘又读取 Automation.List %d 次，期望 0 次", delta)
	}
	if delta := list.rebuilds - rebuilds; delta != 0 {
		t.Fatalf("内容未变的普通重绘重新筛选排序 %d 次，期望 0 次", delta)
	}

	// 站点内容真正变化时只重建一次行集合，任务快照仍不重取。
	c := Site{ID: 3, WorkspaceID: 4, Key: "https://example.test/blog/", Label: "演示博客", Domain: "https://example.test/blog/"}
	if err := s.applySites(context.Background(), []Site{a, b, c}, StatusReady, nil); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if delta := list.rebuilds - rebuilds; delta != 1 {
		t.Fatalf("站点内容变化后重建 %d 次，期望 1 次", delta)
	}
	if len(list.rows) != 3 {
		t.Fatalf("内容变化后行数 = %d，期望 3", len(list.rows))
	}
	if delta := auto.count() - base; delta != 0 {
		t.Fatalf("站点内容变化后重新读取 Automation.List，累计 %d 次，期望 0 次", delta)
	}
}
