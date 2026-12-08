package ui

import (
	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/automation"
)

// sitesSnapshot 是站点组合页自身的只读快照。
//
// 目前组合页要区分的两块数据——站点列表与任务派生量——分别由站点缓存和
// automationSnapshot 提供，所以这里暂时没有字段；保留该类型是为了让站点页
// 将来需要独立取数时不必再改 Shell 的骨架形状。
type sitesSnapshot struct{}

// detailTasks 是站点组合页从任务快照里读到的派生量：
// 每站点最近一条任务，以及「运行中」计数（排队 + 运行中，与自动化页同口径）。
type detailTasks struct {
	bySite  map[string]automation.Task
	running int
}

// portfolioTaskSnapshot 只读后台的自动化快照，本帧不发起任何查询。
//
// 旧实现自带 15 秒 TTL 并在过期那一帧同步调用 Automation.List()：站点组合页
// 的首帧与每个 TTL 之后的帧都会在 UI 线程拉全表任务。现在派生量由
// loadAutomation 在后台算好，未加载时先触发一次后台加载并按空视图渲染。
func (s *Shell) portfolioTaskSnapshot(c *ui.Context) detailTasks {
	refreshAutomationSnapshot(s, c, &s.autoSnap, automationSnapshotKey, automationSnapshot.refreshedAt, s.loadAutomation)
	return s.portfolioTaskSnapshotCurrent()
}

// portfolioTaskSnapshotCurrent 只读当前快照，不触发加载：给需要派生量但不持有
// *ui.Context 的调用方（测试、后台任务）用同一个口径。
func (s *Shell) portfolioTaskSnapshotCurrent() detailTasks {
	snap, _, _ := s.autoSnap.peek()
	return detailTasks{bySite: snap.bySite, running: snap.counts.running}
}
