package ui

import (
	"context"
	"sort"
	"time"
)

// alertsSnapshot 是警报页从自动化任务派生的警报。
//
// 不复用 automationSnapshot：警报页不需要工作流预设与调度项，而派生过程要对
// 报告数据做 json.Unmarshal（specificResultAlerts）——每帧反序列化 200 份报告
// 才是真的帧开销，所以派生整体搬进后台。两个面板共用的是
// refreshAutomationSnapshot 的 TTL 与变化回调语义，不是同一份数据结构。
type alertsSnapshot struct {
	// items 是从任务派生的警报，已按时间倒序排好。
	items    []alertItem
	loadedAt time.Time
}

// loadAlerts 在后台派生任务警报：不碰 *ui.Context。
func (s *Shell) loadAlerts(context.Context) (alertsSnapshot, error) {
	snap := alertsSnapshot{loadedAt: time.Now()}
	if s.dep.Automation == nil {
		return snap, nil
	}
	snap.items = deriveAlerts(s.dep.Automation.List())
	sort.SliceStable(snap.items, func(i, j int) bool { return snap.items[i].At.After(snap.items[j].At) })
	return snap, nil
}

// refreshedAt 暴露加载时刻，供 refreshAutomationSnapshot 判断 TTL。
func (snap alertsSnapshot) refreshedAt() time.Time { return snap.loadedAt }
