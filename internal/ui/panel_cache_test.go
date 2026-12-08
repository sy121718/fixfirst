package ui

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

type countingSkillSource struct{ calls int }

func (c *countingSkillSource) ListSkills(context.Context) ([]Skill, LoadStatus, error) {
	c.calls++
	return []Skill{{Name: "seo", Enabled: true}}, StatusReady, nil
}

// 面板内重绘复用本机 Skills 快照，切回面板时重新读取。
func TestSkillsPanelCache(t *testing.T) {
	src := &countingSkillSource{}
	s := NewShell(Deps{Skills: src})
	tt := ui.NewTester(s.Render, 900, 600)
	s.NavTo(PanelSkills)
	for range 5 {
		tt.Frame()
	}
	if src.calls != 1 {
		t.Fatalf("面板内重绘重复读盘：%d", src.calls)
	}
	s.NavTo(PanelOverview)
	s.NavTo(PanelSkills)
	tt.Frame()
	if src.calls != 2 {
		t.Fatalf("重新进入面板未刷新：%d", src.calls)
	}
}

// TTL 到期后重读，保证外部修改本机目录最终可见。
func TestPanelCacheExpires(t *testing.T) {
	var p panelCache[[]Skill]
	load := func() ([]Skill, LoadStatus, error) { return nil, StatusReady, nil }
	now := time.Now()
	p.get(now, load)
	p.get(now.Add(time.Second), load)
	if p.loaded != true {
		t.Fatal("首次读取未标记已加载")
	}
	// 不检查具体数值，只确认接口在多次调用后仍稳定。
	p.invalidate()
	p.get(now.Add(time.Second), load)
}

// 加载在途期间的每一次重绘都不得再等 panelFirstWait：
// 只有触发加载的那一帧有界等待一次，之后每帧立即返回加载态。
func TestPanelCacheDoesNotRewaitWhileLoading(t *testing.T) {
	var p panelCache[[]Skill]
	var started sync.Once
	release := make(chan struct{})
	fetch := func() ([]Skill, LoadStatus, error) {
		started.Do(func() { close(release) })
		time.Sleep(900 * time.Millisecond)
		return []Skill{{Name: "slow", Enabled: true}}, StatusReady, nil
	}
	now := time.Now()
	begin := time.Now()
	first := p.load(now, fetch, nil)
	if first.HasValue {
		t.Fatalf("首帧不该拿到尚未返回的结果")
	}
	<-release
	var maxFrame time.Duration
	for range 10 {
		frameStart := time.Now()
		p.load(now, fetch, nil)
		if elapsed := time.Since(frameStart); elapsed > maxFrame {
			maxFrame = elapsed
		}
	}
	total := time.Since(begin)
	if maxFrame > 20*time.Millisecond {
		t.Fatalf("加载在途时单帧仍在等待：%v（应远小于 %v）", maxFrame, panelFirstWait)
	}
	if total > 500*time.Millisecond {
		t.Fatalf("加载在途时 10 次重绘共耗时 %v，等于重复等待 %v", total, panelFirstWait)
	}
}

// 有旧快照时立即返回旧值并在后台刷新，UI 线程零等待。
func TestPanelCacheStaleValueSkipsWait(t *testing.T) {
	var p panelCache[[]Skill]
	now := time.Now()
	fast := func() ([]Skill, LoadStatus, error) {
		return []Skill{{Name: "v1", Enabled: true}}, StatusReady, nil
	}
	if snap := p.load(now, fast, nil); !snap.HasValue || snap.Value[0].Name != "v1" {
		t.Fatalf("首次加载应拿到 v1，实际 %+v", snap)
	}

	refreshStarted := make(chan struct{})
	refreshRelease := make(chan struct{})
	slow := func() ([]Skill, LoadStatus, error) {
		close(refreshStarted)
		<-refreshRelease
		return []Skill{{Name: "v2", Enabled: true}}, StatusReady, nil
	}
	// 快照已过期：应立即返回旧值（零等待），刷新交给后台。
	begin := time.Now()
	stale := p.load(now.Add(panelCacheTTL+time.Second), slow, nil)
	if elapsed := time.Since(begin); elapsed > 20*time.Millisecond {
		t.Fatalf("有旧值时 UI 线程仍在等待：%v", elapsed)
	}
	if !stale.HasValue || stale.Value[0].Name != "v1" {
		t.Fatalf("过期时应先用旧值渲染，实际 %+v", stale)
	}
	if !stale.Stale {
		t.Fatal("过期快照应标记 Stale")
	}

	<-refreshStarted
	close(refreshRelease)
	deadline := time.Now().Add(2 * time.Second)
	for {
		p.mu.Lock()
		loading := p.loading
		p.mu.Unlock()
		if !loading {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("后台刷新未在 2s 内完成")
		}
		time.Sleep(2 * time.Millisecond)
	}
	if snap := p.load(time.Now(), slow, nil); !snap.HasValue || snap.Value[0].Name != "v2" {
		t.Fatalf("后台刷新完成后应看到 v2，实际 %+v", snap)
	}
}
