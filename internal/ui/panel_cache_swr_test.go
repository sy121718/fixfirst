package ui

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// panelCache 有旧值时先展示旧值并标记刷新中，不在 UI 线程等磁盘；
// 在途期间的重复绘制不重复发起读取。
func TestPanelCacheServesStaleWhileRefreshing(t *testing.T) {
	var cache panelCache[[]Skill]
	firstGate := make(chan struct{})
	releaseFirst := sync.OnceFunc(func() { close(firstGate) })
	t.Cleanup(releaseFirst)
	refreshGate := make(chan struct{})
	releaseRefresh := sync.OnceFunc(func() { close(refreshGate) })
	t.Cleanup(releaseRefresh)

	var calls atomic.Int32
	fetch := func() ([]Skill, LoadStatus, error) {
		switch calls.Add(1) {
		case 1:
			<-firstGate // 首次读取挂起，模拟慢数据源。
		case 2:
			<-refreshGate // TTL 过期后的刷新也挂起，验证旧值先返回。
		}
		return []Skill{{Name: "seo"}}, StatusReady, nil
	}

	// 首次且没有旧值：不阻塞到数据就绪，返回加载态。
	first := cache.load(time.Now(), fetch, nil)
	if first.HasValue {
		t.Fatalf("首次读取未完成时不应有可用快照：%+v", first)
	}
	if first.Status == StatusReady {
		t.Fatalf("首次读取未完成时状态不应就绪：%+v", first)
	}

	releaseFirst()
	var ready panelSnapshot[[]Skill]
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); {
		ready = cache.load(time.Now(), fetch, nil)
		if ready.HasValue {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !ready.HasValue || len(ready.Value) != 1 || ready.Stale {
		t.Fatalf("后台完成后应返回新鲜快照：%+v", ready)
	}

	// TTL 过期且有旧值：立即返回旧值并标记陈旧，同时只发起一次后台刷新。
	future := time.Now().Add(panelCacheTTL + time.Second)
	before := calls.Load()
	stale := cache.load(future, fetch, nil)
	if !stale.HasValue || !stale.Stale {
		t.Fatalf("TTL 过期时应返回陈旧快照并标记刷新中：%+v", stale)
	}
	if len(stale.Value) != 1 {
		t.Fatalf("陈旧快照应保留旧值：%+v", stale)
	}
	// 刷新在新 goroutine 里起跑，等它就位再断言：load 已不再阻塞 UI 线程，
	// 若立刻读计数会把"是否已发起"测成调度时序。
	for deadline := time.Now().Add(2 * time.Second); calls.Load() != before+1 && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
	if got := calls.Load(); got != before+1 {
		t.Fatalf("TTL 过期后应发起一次后台刷新：%d → %d", before, got)
	}
	for i := 0; i < 3; i++ {
		cache.load(future, fetch, nil)
	}
	if got := calls.Load(); got != before+1 {
		t.Fatalf("刷新在途时重复发起读取：%d → %d", before+1, got)
	}
}

// 读取失败时快照带着错误状态返回，不会被伪装成空数据。
func TestPanelCacheReportsFailure(t *testing.T) {
	var cache panelCache[[]Skill]
	boom := errors.New("读取失败")
	fetch := func() ([]Skill, LoadStatus, error) { return nil, StatusError, boom }
	snapshot := cache.load(time.Now(), fetch, nil)
	if snapshot.Status != StatusError || !errors.Is(snapshot.Err, boom) {
		t.Fatalf("失败应带上错误状态与错误值：%+v", snapshot)
	}
}
