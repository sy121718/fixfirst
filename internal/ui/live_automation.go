package ui

import (
	"context"
	"fmt"
	"sync"
	"time"

	"mygo-seo/internal/automation"
	"mygo-seo/internal/localcfg"
)

// LiveAutomation 把本地任务存储与当前报告通道接到桌面。
type LiveAutomation struct {
	reports ReportRunner
	skills  automation.SkillRunner

	mu        sync.Mutex
	service   *automation.Service
	err       error
	onChange  func()
	scheduled bool
}

// NewLiveAutomation 创建自动化任务来源。
func NewLiveAutomation(reports ReportRunner, skills automation.SkillRunner) *LiveAutomation {
	return &LiveAutomation{reports: reports, skills: skills}
}

// serviceOrError 打开本地任务文件；失败时保留可解释错误。
func (l *LiveAutomation) serviceOrError() (*automation.Service, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.service != nil {
		return l.service, nil
	}
	if l.err != nil {
		return nil, l.err
	}
	storeCfg, err := localcfg.Open()
	if err != nil {
		l.err = err
		return nil, err
	}
	store, err := automation.OpenStore(storeCfg.Path("automation-tasks.json"))
	if err != nil {
		l.err = err
		return nil, err
	}
	service := automation.NewService(store, l.reports)
	service.SetSkillRunner(l.skills)
	if l.onChange != nil {
		service.SetOnChange(l.onChange)
	}
	l.service = service
	return service, nil
}

// SetOnChange 设置任务变化回调。
func (l *LiveAutomation) SetOnChange(fn func()) {
	l.mu.Lock()
	l.onChange = fn
	service := l.service
	l.mu.Unlock()
	if service != nil {
		service.SetOnChange(fn)
	}
}

// Presets 返回工作流列表。
func (l *LiveAutomation) Presets() []automation.Workflow {
	service, err := l.serviceOrError()
	if err != nil {
		return nil
	}
	return service.Presets()
}

// List 返回全部任务。
func (l *LiveAutomation) List() []automation.Task {
	service, err := l.serviceOrError()
	if err != nil {
		return nil
	}
	return service.List()
}

// Get 按 ID 读取任务。
func (l *LiveAutomation) Get(id string) (automation.Task, bool) {
	service, err := l.serviceOrError()
	if err != nil {
		return automation.Task{}, false
	}
	return service.Get(id)
}

// Start 为当前站点启动工作流。
func (l *LiveAutomation) Start(ctx context.Context, site Site, workflowID string) (automation.Task, error) {
	service, err := l.serviceOrError()
	if err != nil {
		return automation.Task{}, err
	}
	if site.WorkspaceID == 0 || site.ID == 0 {
		return automation.Task{}, fmt.Errorf("站点作用域不完整")
	}
	return service.Start(ctx, automation.Site{
		Key: site.Key, Domain: site.Domain, Label: site.Label, Scope: site.Scope(),
	}, workflowID)
}

// ListSchedules 返回本地计划任务。
func (l *LiveAutomation) ListSchedules() []automation.Schedule {
	service, err := l.serviceOrError()
	if err != nil {
		return nil
	}
	return service.ListSchedules()
}

// AddSchedule 为站点新增计划任务。
func (l *LiveAutomation) AddSchedule(site Site, workflowID, frequency string, hour, minute int) error {
	service, err := l.serviceOrError()
	if err != nil {
		return err
	}
	_, err = service.AddSchedule(automation.Site{
		Key: site.Key, Domain: site.Domain, Label: site.Label, Scope: site.Scope(),
	}, workflowID, frequency, hour, minute)
	return err
}

// ToggleSchedule 启用或暂停计划任务。
func (l *LiveAutomation) ToggleSchedule(id string, enabled bool) {
	service, err := l.serviceOrError()
	if err != nil {
		return
	}
	service.ToggleSchedule(id, enabled)
}

// EnsureScheduler 启动进程内调度器；关闭桌面后计划任务暂停。
func (l *LiveAutomation) EnsureScheduler() {
	l.mu.Lock()
	if l.scheduled {
		l.mu.Unlock()
		return
	}
	l.scheduled = true
	l.mu.Unlock()
	service, err := l.serviceOrError()
	if err != nil {
		return
	}
	go func() {
		service.RunDue(time.Now())
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for now := range ticker.C {
			service.RunDue(now)
		}
	}()
}
