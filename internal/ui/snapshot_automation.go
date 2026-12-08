package ui

import (
	"context"
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/automation"
)

// automationRefreshTTL 是自动化快照的最长有效期。
//
// 调度器在后台推进任务状态，但变化通知只带一个回调、读不到是哪份数据过期；
// 用一个短 TTL 保证面板打开期间最多滞后这么久，又不会把每次重绘都变成一次
// 任务表读取（重绘频率远高于任务状态变化）。
const automationRefreshTTL = 5 * time.Second

// automationSnapshotKey 是任务列表的快照 key。
//
// Automation.List 返回的是全部站点的任务（跨站视图），所以 key 不含站点：
// 切站不该让同一份任务表重读一遍。
const automationSnapshotKey = "automation"

// automationTaskView 是与 tasks 一一对应的预格式化展示串。
//
// 这些串原本在 render 里按行现算（fmt.Sprintf + time.Format），200 个任务就是
// 每帧数百次格式化；放进快照后 render 只做字符串拼接。
type automationTaskView struct {
	siteLine string // "站点 · 01-02 15:04"
	stepLine string // "3 步 · 2 条证据"
}

// automationScheduleView 是调度项的展示视图。
type automationScheduleView struct {
	automation.Schedule
	frequencyLine string // "站点 · 每天 09:00"
	nextRunLine   string // "下次：01-02 15:04" / "下次：—"
}

// automationCounts 是任务状态计数，避免每帧重新遍历一遍任务。
type automationCounts struct {
	running  int
	complete int
	failed   int
	total    int
}

// automationSnapshot 是自动化页的只读快照。
type automationSnapshot struct {
	presets []automation.Workflow
	tasks   []automation.Task
	views   []automationTaskView
	// groups 是按筛选分组后的 tasks 下标：0 全部、1 运行中、2 已完成、3 失败。
	// 存下标而不是复制 Task，避免把整份任务（含步骤与证据）复制四份。
	groups [4][]int
	// bySite 是每站点最近一条任务：站点组合页每个站点只关心这一条，
	// 在这里一次算好，组合页就不必再全表扫描一遍。
	bySite    map[string]automation.Task
	counts    automationCounts
	schedules []automationScheduleView
	// loadedAt 是本次加载完成的时刻，用来判断快照是否该按 TTL 失效。
	loadedAt time.Time
}

// loadAutomation 在后台取任务、预设与调度项：不碰 *ui.Context。
func (s *Shell) loadAutomation(context.Context) (automationSnapshot, error) {
	snap := automationSnapshot{loadedAt: time.Now()}
	if s.dep.Automation == nil {
		return snap, nil
	}
	snap.presets = s.dep.Automation.Presets()
	snap.tasks = s.dep.Automation.List()
	snap.views = make([]automationTaskView, len(snap.tasks))
	snap.bySite = make(map[string]automation.Task, len(snap.tasks))
	snap.counts.total = len(snap.tasks)
	for index, task := range snap.tasks {
		snap.views[index] = automationTaskView{
			siteLine: task.SiteLabel + " · " + formatTaskTime(task.CreatedAt),
			stepLine: fmt.Sprintf("%d 步 · %d 条证据", len(task.Steps), len(task.Evidence)),
		}
		if prev, ok := snap.bySite[task.SiteKey]; !ok || task.UpdatedAt.After(prev.UpdatedAt) {
			snap.bySite[task.SiteKey] = task
		}
		snap.groups[0] = append(snap.groups[0], index)
		switch task.Status {
		case automation.StatusQueued, automation.StatusRunning:
			snap.counts.running++
			snap.groups[1] = append(snap.groups[1], index)
		case automation.StatusComplete:
			snap.counts.complete++
			snap.groups[2] = append(snap.groups[2], index)
		case automation.StatusFailed:
			snap.counts.failed++
			snap.groups[3] = append(snap.groups[3], index)
		}
	}
	for _, schedule := range s.dep.Automation.ListSchedules() {
		snap.schedules = append(snap.schedules, automationScheduleView{
			Schedule:      schedule,
			frequencyLine: schedule.SiteLabel + " · " + scheduleFrequencyLabel(schedule.Frequency, schedule.Hour, schedule.Minute),
			nextRunLine:   "下次：" + formatTaskTime(schedule.NextRun),
		})
	}
	return snap, nil
}

// hookAutomationChange 把调度器的变化通知接到快照失效上。
//
// SetOnChange 是单一回调：接管它才能让调度器的状态推进直接作废快照，而不是
// 靠轮询。标记放在 Shell 上而不是全局表里——用 *Shell 当键的全局表会让关闭
// 后的 Shell 永远无法回收。
func (s *Shell) hookAutomationChange(c *ui.Context) {
	if s.dep.Automation == nil || s.autoHooked {
		return
	}
	s.autoHooked = true
	s.dep.Automation.SetOnChange(func() {
		// 自动化与警报读的是同一份任务表：状态一变，两份快照都过期。
		s.autoSnap.invalidate()
		s.alertsSnap.invalidate()
		c.Invalidate()
	})
}

// refreshAutomationSnapshot 每帧调用，零 I/O：负责 TTL 失效、变化回调接管与
// 后台加载。自动化页与警报页共用这一个入口，因此也共用同一套过期语义。
func refreshAutomationSnapshot[T any](s *Shell, c *ui.Context, st *snapshotState[T], key string, at func(T) time.Time, load func(context.Context) (T, error)) {
	if value, _, _ := st.peek(); at != nil {
		if stamp := at(value); !stamp.IsZero() && time.Since(stamp) > automationRefreshTTL {
			// 过期只作废、不阻塞：已经显示的任务继续显示，下一帧后台换成新的。
			st.invalidate()
		}
	}
	s.hookAutomationChange(c)
	snapshotRefresh(s, c, st, key, load)
}

// refreshedAt 暴露加载时刻，供 refreshAutomationSnapshot 判断 TTL。
func (snap automationSnapshot) refreshedAt() time.Time { return snap.loadedAt }
