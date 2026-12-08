package ui

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/rank"
)

// newRankingsPanel 造一个装了 count 个关键词的排名面板，并等到快照落地。
func newRankingsPanel(t *testing.T, count int) (opsJourney, *fakeRankSource) {
	t.Helper()
	source := &fakeRankSource{
		keywords: make([]rank.Keyword, 0, count),
		pairs:    map[string][2]rank.Check{},
	}
	for i := 0; i < count; i++ {
		id := fmt.Sprintf("kw-%03d", i)
		source.keywords = append(source.keywords, rank.Keyword{ID: id, Phrase: id, Domain: "demo.test"})
	}
	journey := newOpsJourney(t, PanelRankings, Deps{Rankings: source})
	// 20 行表格 + 翻页条会顶出默认 800 高窗口，点击需要它落在窗口内。
	journey.SetSize(1280, 1700)
	waitRankingsPanel(t, journey.Tester, &journey.s.rankingsSnap)
	return journey, source
}

// waitRankingsPanel 渲染到排名快照离开加载态；快照落地只由 render 路径触发。
func waitRankingsPanel(t *testing.T, tt *ui.Tester, state *snapshotState[rankingsSnapshot]) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if _, status, _ := state.peek(); status != StatusLoading {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("排名快照未在预算内落地")
}

// nextPage 点一次"下一页"并渲染一帧：点击在渲染期被消费，内容要下一帧才更新。
func (v opsJourney) nextPage() {
	v.t.Helper()
	v.click("关键词列表下一页")
	v.Frame()
}

// lastPage 翻到末页，顺带证明逐页翻页能走完整个列表。
func (v opsJourney) lastPage() {
	v.t.Helper()
	for v.s.rankPage.page < v.s.rankPage.lastPage() {
		v.nextPage()
	}
}

// 200 个关键词：首页 20 行、第 2 页换一批、末页窗口落在 [180,200)。
func TestRankingsTablePaginatesKeywords(t *testing.T) {
	v, _ := newRankingsPanel(t, 200)

	if start, end := v.s.rankPage.Window(); start != 0 || end != 20 {
		t.Fatalf("首页窗口 = [%d,%d)，期望 [0,20)", start, end)
	}
	if !v.HasText("200 条 · 第 1 / 10 页") {
		t.Fatal("首页未显示总条数与页码")
	}
	if !v.HasText("kw-000") || v.HasText("kw-020") {
		t.Fatal("首页渲染的行不在 [0,20) 窗口内")
	}

	v.nextPage()
	if start, end := v.s.rankPage.Window(); start != 20 || end != 40 {
		t.Fatalf("第 2 页窗口 = [%d,%d)，期望 [20,40)", start, end)
	}
	if v.HasText("kw-000") || !v.HasText("kw-020") || !v.HasText("kw-039") {
		t.Fatal("第 2 页没有换成 [20,40) 的行")
	}
	if v.HasText("kw-040") {
		t.Fatal("第 2 页渲染到了窗口之外的行")
	}
	if !v.HasText("200 条 · 第 2 / 10 页") {
		t.Fatal("翻页后页码没有更新")
	}

	v.lastPage()
	if start, end := v.s.rankPage.Window(); start != 180 || end != 200 {
		t.Fatalf("末页窗口 = [%d,%d)，期望 [180,200)", start, end)
	}
	if !v.HasText("kw-199") || v.HasText("kw-179") {
		t.Fatal("末页渲染的行不在 [180,200) 窗口内")
	}
	if !v.HasText("200 条 · 第 10 / 10 页") {
		t.Fatal("末页页码显示错误")
	}
}

// 末页不满一页：195 个关键词的第 10 页只有 15 行（[180,195)）。
func TestRankingsLastPageRowsPartial(t *testing.T) {
	v, _ := newRankingsPanel(t, 195)

	v.lastPage()
	start, end := v.s.rankPage.Window()
	if start != 180 || end != 195 {
		t.Fatalf("末页窗口 = [%d,%d)，期望 [180,195) 即 15 行", start, end)
	}
	if !v.HasText("kw-194") || v.HasText("kw-195") {
		t.Fatal("末页渲染的行不在 [180,195) 窗口内")
	}
	if !v.HasText("195 条 · 第 10 / 10 页") {
		t.Fatal("末页页码显示错误")
	}
}

// 关键词被删到不足一页时，页码必须夹回首页：不能出现空表 + 页码停在旧的 2/2。
func TestRankingsPagerClampsAfterKeywordsShrink(t *testing.T) {
	v, source := newRankingsPanel(t, 45)

	v.nextPage()
	if start, end := v.s.rankPage.Window(); start != 20 || end != 40 {
		t.Fatalf("翻页后窗口 = [%d,%d)，期望 [20,40)", start, end)
	}

	// 删到只剩 5 个：快照重载后 SetTotal 会把越界页码夹回首页。
	source.keywords = source.keywords[:5]
	v.s.rankingsSnap.invalidate()
	waitRankingsPanel(t, v.Tester, &v.s.rankingsSnap)
	v.Frame()

	if v.s.rankPage.page != 0 {
		t.Fatalf("收缩后页码 = %d，期望夹回 0", v.s.rankPage.page)
	}
	if start, end := v.s.rankPage.Window(); start != 0 || end != 5 {
		t.Fatalf("收缩后窗口 = [%d,%d)，期望 [0,5)", start, end)
	}
	if !v.HasText("kw-004") || v.HasText("kw-020") {
		t.Fatal("收缩后渲染的行仍然来自旧页码")
	}
	if v.HasText("下一页") {
		t.Fatal("只有一页时不应渲染翻页条")
	}
}
