package ui

import (
	"context"
	"fmt"
	"sync"
	"time"

	"mygo-seo/internal/automation"
	"mygo-seo/internal/localcfg"
	"mygo-seo/internal/localdb"
)

// LiveAutomation 把本地任务存储与当前报告通道接到桌面。
type LiveAutomation struct {
	reports  ReportRunner
	skills   automation.SkillRunner
	notifier func(automation.Task)

	mu      sync.Mutex
	service *automation.Service
	err     error
	// 读路径用独立只读池，写路径仍走单写连接。
	readService *automation.Service
	readErr     error
	onChange    func()
	scheduled   bool
	stop        chan struct{}
}

// NewLiveAutomation 创建自动化任务来源。
func NewLiveAutomation(reports ReportRunner, skills automation.SkillRunner,
	notifier func(automation.Task)) *LiveAutomation {
	return &LiveAutomation{reports: reports, skills: skills, notifier: notifier}
}

// Service 返回底层的自动化服务实例（初始化失败时返回 nil）。
func (l *LiveAutomation) Service() *automation.Service {
	if l == nil {
		return nil
	}
	svc, err := l.serviceOrError()
	if err != nil {
		return nil
	}
	return svc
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
	db, err := localdb.OpenDefault()
	if err != nil {
		l.err = err
		return nil, err
	}
	store, err := automation.OpenSQLite(db, storeCfg.Path("automation-tasks.json"))
	if err != nil {
		l.err = err
		return nil, err
	}
	service := automation.NewService(store, l.reports)
	service.SetSkillRunner(l.skills)
	service.SetNotifier(l.notifier)
	if l.onChange != nil {
		service.SetOnChange(l.onChange)
	}
	l.service = service
	return service, nil
}

// readServiceOrError 返回只读任务服务；显式注入的 service 优先，不得越过它开默认库。
func (l *LiveAutomation) readServiceOrError() (*automation.Service, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.service != nil {
		return l.service, nil
	}
	if l.readService != nil {
		return l.readService, nil
	}
	if l.readErr != nil {
		return nil, l.readErr
	}
	db, err := localdb.OpenReadOnlyDefault()
	if err != nil {
		l.readErr = err
		return nil, err
	}
	// 只读池上跳过旧 JSON 导入：导入是写操作，会被 query_only 拒绝。
	store, err := automation.OpenSQLite(db, "")
	if err != nil {
		l.readErr = err
		return nil, err
	}
	l.readService = automation.NewService(store, nil)
	return l.readService, nil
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
	service, err := l.readServiceOrError()
	if err != nil {
		return nil
	}
	return service.List()
}

// ListForSite 只返回目标站点的任务，档案首屏用它避免全表反序列化。
func (l *LiveAutomation) ListForSite(siteKey string) []automation.Task {
	service, err := l.readServiceOrError()
	if err != nil {
		return nil
	}
	return service.ListForSite(siteKey)
}

// Get 按 ID 读取任务。
func (l *LiveAutomation) Get(id string) (automation.Task, bool) {
	service, err := l.readServiceOrError()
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
	service, err := l.readServiceOrError()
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
	l.mu.Unlock()
	// 常驻执行器已经在运行时不再启动进程内调度，避免同一计划双跑。
	if SchedulerStatus().Running {
		return
	}
	service, err := l.serviceOrError()
	if err != nil {
		return
	}
	stop := make(chan struct{})
	l.mu.Lock()
	l.scheduled = true
	l.stop = stop
	l.mu.Unlock()
	go func() {
		service.RunDue(time.Now())
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case now := <-ticker.C:
				// 外部启动常驻执行器后，进程内调度自动让位。
				if SchedulerStatus().Running {
					return
				}
				service.RunDue(now)
			}
		}
	}()
}

// StopScheduler 停止桌面进程内调度，用于切换到常驻执行器。
func (l *LiveAutomation) StopScheduler() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.stop != nil {
		close(l.stop)
		l.stop = nil
	}
	l.scheduled = false
}
