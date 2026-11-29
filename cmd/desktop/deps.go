package main

import (
	"context"
	"fmt"
	"strings"

	"mygo-seo/internal/automation"
	"mygo-seo/internal/contracts"
	appui "mygo-seo/internal/ui"
)

// DesktopContentSource 把本机内容相关自动化任务映射为内容/GEO 工作项。
// 站点标识来自当前站点列表的 ID→SiteKey 映射；writer/auditor 与发布读回尚无生产实现，显式标为不可用。
type DesktopContentSource struct {
	Tasks *automation.Store
	Sites appui.SiteSource
}

// ListContent 实现 appui.ContentSource；只展示真实存在的内容相关任务。
func (d DesktopContentSource) ListContent(ctx context.Context, scope contracts.Scope) ([]appui.ContentItem, appui.LoadStatus, error) {
	if d.Tasks == nil || d.Sites == nil {
		return nil, appui.StatusDependencyMissing, nil
	}
	sites, _, err := d.Sites.ListSites(ctx)
	if err != nil {
		return nil, appui.StatusError, err
	}
	key := ""
	for _, site := range sites {
		if site.ID == scope.SiteID && site.WorkspaceID == scope.WorkspaceID {
			key = site.Key
			break
		}
	}
	if key == "" {
		return nil, appui.StatusDependencyMissing, nil
	}
	items := make([]appui.ContentItem, 0)
	for _, task := range d.Tasks.List() {
		if task.SiteKey != key || !isContentWorkflow(task.Workflow) {
			continue
		}
		items = append(items, appui.ContentItem{
			ID: task.ID, URL: task.SiteKey, Title: task.Title,
			WriterState: "not_available", AuditorState: "not_available",
			PublishState: "not_available", WaitingReason: "writer/auditor/发布读回尚未接入",
		})
	}
	if len(items) == 0 {
		return items, appui.StatusEmpty, nil
	}
	return items, appui.StatusReady, nil
}

// isContentWorkflow 判断自动化任务是否属于内容/GEO 工作项。
func isContentWorkflow(workflow string) bool {
	return strings.Contains(workflow, "content") || strings.Contains(workflow, "geo")
}

// DesktopTaskController 用本机自动化任务存储实现暂停/取消/恢复。
// 这里只改持久状态，不试图抢占正在执行的 goroutine；执行器后续按状态收敛。
type DesktopTaskController struct {
	Store *automation.Store
}

func (d DesktopTaskController) update(jobID string, status automation.Status) error {
	if d.Store == nil {
		return appui.ErrDependencyMissing
	}
	if _, ok := d.Store.Update(jobID, func(task *automation.Task) { task.Status = status }); !ok {
		return fmt.Errorf("本地任务不存在: %s", jobID)
	}
	return nil
}

// PauseTask 实现 appui.TaskController。
func (d DesktopTaskController) PauseTask(_ context.Context, _ contracts.Scope, jobID string) error {
	return d.update(jobID, automation.Status("paused"))
}

// CancelTask 实现 appui.TaskController。
func (d DesktopTaskController) CancelTask(_ context.Context, _ contracts.Scope, jobID string) error {
	return d.update(jobID, automation.StatusFailed)
}

// ResumeTask 实现 appui.TaskController。
func (d DesktopTaskController) ResumeTask(_ context.Context, _ contracts.Scope, jobID string) error {
	return d.update(jobID, automation.StatusRunning)
}
