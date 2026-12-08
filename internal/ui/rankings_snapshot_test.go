package ui

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"mygo-seo/internal/rank"
)

// fakeRankSource 是排名数据源的计数器替身：同时实现 RankSource 与 RankPairsSource，
// 用来证明取数只发生在后台快照的首次加载，而不是每帧的 render 路径。
type fakeRankSource struct {
	keywords  []rank.Keyword
	pairs     map[string][2]rank.Check
	listCalls atomic.Int64
	pairCalls atomic.Int64
}

func (f *fakeRankSource) AddKeyword(Site, string, string, string) (bool, error) { return false, nil }

func (f *fakeRankSource) ListKeywords(string) []rank.Keyword {
	f.listCalls.Add(1)
	return f.keywords
}

func (f *fakeRankSource) RemoveKeyword(string) bool { return false }

func (f *fakeRankSource) Latest(string) (rank.Check, bool) { return rank.Check{}, false }

func (f *fakeRankSource) Previous(string) (rank.Check, bool) { return rank.Check{}, false }

func (f *fakeRankSource) CheckSite(context.Context, string) ([]rank.Check, string, error) {
	return nil, "", nil
}

func (f *fakeRankSource) RecentPairs(string) map[string][2]rank.Check {
	f.pairCalls.Add(1)
	return f.pairs
}

// rankCheckAt 构造一次带时间戳的检查，At 非零才算"有这次检查"。
func rankCheckAt(day, position int, found bool) rank.Check {
	return rank.Check{At: time.Date(2026, 12, day, 9, 0, 0, 0, time.UTC), Position: position, Found: found}
}

func TestRankKeywordStatsMatchesRenderSemantics(t *testing.T) {
	keywords := []rank.Keyword{
		{ID: "improved-into-top10"},
		{ID: "slid-down-but-top10"},
		{ID: "dropped-off"},
		{ID: "never-checked"},
		{ID: "newly-listed"},
	}
	pairs := map[string][2]rank.Check{
		// 9 → 5：进前 10，且位置变前。
		"improved-into-top10": {rankCheckAt(2, 5, true), rankCheckAt(1, 9, true)},
		// 3 → 5：仍在前 10，但位置变后，不计入 improved。
		"slid-down-but-top10": {rankCheckAt(2, 5, true), rankCheckAt(1, 3, true)},
		// 最新一次未上榜。
		"dropped-off": {rankCheckAt(2, 0, false), rankCheckAt(1, 4, true)},
		// 没有任何检查。
		"never-checked": {},
		// 首次上榜：最新在 18 名（不在前 10），没有上次可比较。
		"newly-listed": {rankCheckAt(2, 18, true), {}},
	}
	tracked, top10, improved, missing := rankKeywordStats(keywords, pairs)
	if tracked != 5 {
		t.Fatalf("tracked = %d，want 5", tracked)
	}
	if top10 != 2 {
		t.Fatalf("top10 = %d，want 2（9→5 与 3→5）", top10)
	}
	if improved != 2 {
		t.Fatalf("improved = %d，want 2（进前 10 那条 + 首次上榜那条）", improved)
	}
	if missing != 2 {
		t.Fatalf("missing = %d，want 2（最新未上榜 + 从未检查）", missing)
	}
}

func TestLoadRankingsFillsSnapshotAndStats(t *testing.T) {
	source := &fakeRankSource{
		keywords: []rank.Keyword{{ID: "kw-1", Phrase: "seo 工具"}, {ID: "kw-2", Phrase: "排名跟踪"}},
		pairs: map[string][2]rank.Check{
			"kw-1": {rankCheckAt(2, 4, true), rankCheckAt(1, 8, true)},
			"kw-2": {rankCheckAt(2, 0, false), {}},
		},
	}
	shell := &Shell{dep: Deps{Rankings: source}}

	snap, err := shell.loadRankings(context.Background(), "site-a")
	if err != nil {
		t.Fatalf("loadRankings 返回错误: %v", err)
	}
	if snap.siteKey != "site-a" {
		t.Fatalf("siteKey = %q，want site-a", snap.siteKey)
	}
	if len(snap.keywords) != 2 || len(snap.pairs) != 2 {
		t.Fatalf("快照未装满：keywords=%d pairs=%d", len(snap.keywords), len(snap.pairs))
	}
	if snap.tracked != 2 || snap.top10 != 1 || snap.improved != 1 || snap.missing != 1 {
		t.Fatalf("统计错误：tracked=%d top10=%d improved=%d missing=%d",
			snap.tracked, snap.top10, snap.improved, snap.missing)
	}
	// 一次加载只取数一轮：ListKeywords 与 RecentPairs 各一次。
	if got := source.listCalls.Load(); got != 1 {
		t.Fatalf("ListKeywords 调用 %d 次，want 1", got)
	}
	if got := source.pairCalls.Load(); got != 1 {
		t.Fatalf("RecentPairs 调用 %d 次，want 1", got)
	}
}

// TestRankingsSnapshotRefreshesOnlyOnKeyChangeOrInvalidate 证明 render 路径的
// 重复调用是幂等的：同 key 就绪后不再取数，切站或多帧重复调用不会叠加查询。
func TestRankingsSnapshotRefreshesOnlyOnKeyChangeOrInvalidate(t *testing.T) {
	source := &fakeRankSource{keywords: []rank.Keyword{{ID: "kw-1"}}}
	shell := &Shell{dep: Deps{Rankings: source}}
	state := &snapshotState[rankingsSnapshot]{}
	keyA, keyB := rankingsSnapshotKey("site-a"), rankingsSnapshotKey("site-b")
	loadA := func(ctx context.Context) (rankingsSnapshot, error) { return shell.loadRankings(ctx, "site-a") }
	loadB := func(ctx context.Context) (rankingsSnapshot, error) { return shell.loadRankings(ctx, "site-b") }

	// 模拟进入面板后连续 30 帧的调用：首帧启动加载，其余帧直接返回。
	for frame := 0; frame < 30; frame++ {
		snapshotRefresh(shell, nil, state, keyA, loadA)
	}
	waitRankingsSnapshot(t, state)
	if got := source.listCalls.Load(); got != 1 {
		t.Fatalf("进入面板 30 帧后 ListKeywords 调用 %d 次，want 1", got)
	}

	// 就绪后再跑 30 帧：一次都不该再取数。
	for frame := 0; frame < 30; frame++ {
		snapshotRefresh(shell, nil, state, keyA, loadA)
	}
	if got := source.listCalls.Load(); got != 1 {
		t.Fatalf("就绪后 30 帧又调用 ListKeywords %d 次", got-1)
	}

	// 切站：key 变化必须重载一次。
	snapshotRefresh(shell, nil, state, keyB, loadB)
	waitRankingsSnapshot(t, state)
	if got := source.listCalls.Load(); got != 2 {
		t.Fatalf("切站后 ListKeywords 调用总数 %d，want 2", got)
	}

	// 写操作（新增/删除关键词、付费检查完成）调用 invalidate 后重载一次。
	state.invalidate()
	if _, status, _ := state.peek(); status != StatusLoading {
		t.Fatalf("invalidate 后状态 = %s，want %s", StatusLabel(status), StatusLabel(StatusLoading))
	}
	snapshotRefresh(shell, nil, state, keyB, loadB)
	waitRankingsSnapshot(t, state)
	if got := source.listCalls.Load(); got != 3 {
		t.Fatalf("invalidate 后 ListKeywords 调用总数 %d，want 3", got)
	}
	if status := waitRankingsStatus(t, state); status != StatusReady {
		t.Fatalf("最终状态 = %s，want %s", StatusLabel(status), StatusLabel(StatusReady))
	}
}

// waitRankingsSnapshot 等到快照就绪并返回值；失败即用例失败。
func waitRankingsSnapshot(t *testing.T, state *snapshotState[rankingsSnapshot]) rankingsSnapshot {
	t.Helper()
	if status := waitRankingsStatus(t, state); status != StatusReady {
		t.Fatalf("快照状态 = %s，want %s", StatusLabel(status), StatusLabel(StatusReady))
	}
	value, _, _ := state.peek()
	return value
}

// waitRankingsStatus 在预算内轮询快照状态，避免用 sleep 猜后台加载是否完成。
func waitRankingsStatus(t *testing.T, state *snapshotState[rankingsSnapshot]) LoadStatus {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		_, status, errText := state.peek()
		if status != StatusLoading {
			if status == StatusError {
				t.Fatalf("快照加载失败: %s", errText)
			}
			return status
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal("快照未在预算内离开加载态")
	return StatusLoading
}
