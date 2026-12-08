package ui

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/contracts"
)

// fixedSites 提供固定的站点清单，避免切站测试发起网络请求。
type fixedSites struct{ sites []Site }

func (f fixedSites) ListSites(context.Context) ([]Site, LoadStatus, error) {
	return f.sites, StatusReady, nil
}

// blockingTasks 让任务列表一直挂在后台，用来证明切站不等回包。
type blockingTasks struct{ release chan struct{} }

func (b blockingTasks) ListTasks(ctx context.Context, scope contracts.Scope) ([]Task, LoadStatus, error) {
	select {
	case <-b.release:
		return nil, StatusReady, nil
	case <-ctx.Done():
		return nil, StatusError, ctx.Err()
	}
}

// TestSelectSiteAsyncSwitchesImmediatelyWithoutBlocking 验证 UI 点击路径当帧切站：
// SelectSiteAsync 返回时 currentSite 已是新站点，且任务列表未在 UI 线程同步等待。
func TestSelectSiteAsyncSwitchesImmediatelyWithoutBlocking(t *testing.T) {
	t.Setenv("MYGO_SEO_HOME", t.TempDir())

	sites := []Site{
		{ID: 1, Key: "sc-domain:a.test", Label: "A"},
		{ID: 2, Key: "sc-domain:b.test", Label: "B"},
	}
	release := make(chan struct{})
	s := NewShell(Deps{Sites: fixedSites{sites: sites}, Tasks: blockingTasks{release: release}})
	s.sites = sites
	current := sites[0]
	s.currentSite = &current

	var (
		switchErr error
		seenID    int64
		elapsed   time.Duration
	)
	tt := ui.NewTester(func(c *ui.Context) {
		start := time.Now()
		switchErr = s.SelectSiteAsync(c, 2)
		elapsed = time.Since(start)
		if s.currentSite != nil {
			seenID = s.currentSite.ID
		}
	}, 900, 600)
	tt.Frame()

	if switchErr != nil {
		t.Fatalf("切站失败: %v", switchErr)
	}
	if seenID != 2 {
		t.Fatalf("当帧当前站点 = %d，期望 2（切站必须立即生效）", seenID)
	}
	if elapsed > 200*time.Millisecond {
		t.Fatalf("切站在 UI 线程耗时 %v，期望只做状态切换", elapsed)
	}

	// 放开后台任务回包：任务列表异步补齐，当前站点不被打回。
	close(release)
	tt.Frame()
	if s.currentSite == nil || s.currentSite.ID != 2 {
		t.Fatalf("后台回包后当前站点被改动")
	}
}
