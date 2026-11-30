package automation

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"mygo-seo/internal/contracts"
)

// ReportRunner 通过统一 Dispatcher 执行报告。
type ReportRunner interface {
	RunReport(ctx context.Context, req contracts.Request) (contracts.Result, error)
}

// SkillRunner 执行一个原生 Skill 工作流。
type SkillRunner interface {
	RunSkill(ctx context.Context, skill string, scope contracts.Scope, params json.RawMessage) (contracts.Result, error)
}

// Site 是任务绑定的站点与作用域。
type Site struct {
	Key    string
	Domain string
	Label  string
	Scope  contracts.Scope
}

// Workflow 是一个可运行的自动化工作流。
type Workflow struct {
	ID          string
	Title       string
	Description string
	ReportID    string
	Kind        string // report / skill
	Skill       string
	URLParam    bool // 报告需要站点首页 URL，而不是 site 参数
}

// Workflows 返回首页与任务中心提供的自动化预设。
func Workflows() []Workflow {
	return []Workflow{
		{
			ID: "daily-opportunities", Title: "每日搜索机会检查",
			Description: "读取最近 28 天 Search Console，找出首页点击机会。",
			ReportID:    "quick-wins",
		},
		{
			ID: "index-health", Title: "索引覆盖检查",
			Description: "检查索引覆盖信号，标出需要复查的页面。",
			ReportID:    "index-coverage",
		},
		{
			ID: "content-decay", Title: "内容衰减检查",
			Description: "找出正在失去搜索点击的页面。",
			ReportID:    "decaying-pages",
		},
		{
			ID: "technical-queue", Title: "技术整改队列",
			Description: "按优先级整理技术 SEO 整改项。",
			ReportID:    "top-fixes",
		},
		{
			ID: "daily-monitoring-skill", Title: "每日监控（原生 Skill）",
			Description: "运行点击机会、索引覆盖、主报告与刷新优先级，并写出摘要。",
			Kind:        "skill", Skill: "seo-daily-monitoring",
		},
		{
			ID: "site-onboarding-skill", Title: "站点入驻检查（原生 Skill）",
			Description: "运行设置检查、索引覆盖与搜索表现，生成入驻摘要。",
			Kind:        "skill", Skill: "seo-site-onboarding",
		},
		{
			ID: "performance-health", Title: "性能与 CWV 检查",
			Description: "对站点首页运行 Lighthouse 与 CrUX 性能检查。",
			ReportID:    "performance-audit", URLParam: true,
		},
	}
}

// Service 创建并执行自动化任务。
type Service struct {
	store    *Store
	reports  ReportRunner
	skills   SkillRunner
	onChange func()
	notifier func(Task)
}

// NewService 创建任务服务。
func NewService(store *Store, reports ReportRunner) *Service {
	return &Service{store: store, reports: reports}
}

// SetOnChange 设置任务状态变化时的回调，通常用于请求重绘。
func (s *Service) SetOnChange(fn func()) { s.onChange = fn }

// SetSkillRunner 注入原生 Skill 执行器。
func (s *Service) SetSkillRunner(runner SkillRunner) { s.skills = runner }

// SetNotifier 设置任务终态通知回调；不要在这里阻塞执行。
func (s *Service) SetNotifier(fn func(Task)) { s.notifier = fn }

// Presets 返回可运行的工作流。
func (s *Service) Presets() []Workflow { return Workflows() }

// List 返回全部任务。
func (s *Service) List() []Task { return s.store.List() }

// ListForSite 只返回目标站点的任务；档案首屏用它避免全表反序列化。
func (s *Service) ListForSite(siteKey string) []Task { return s.store.ListForSite(siteKey) }

// Get 读取任务。
func (s *Service) Get(id string) (Task, bool) { return s.store.Get(id) }

// Start 创建并异步执行一个工作流。
func (s *Service) Start(ctx context.Context, site Site, workflowID string) (Task, error) {
	return s.start(site, workflowID, TriggerManual)
}

// StartScheduled 由计划任务触发一个工作流。
func (s *Service) StartScheduled(site Site, workflowID string) (Task, error) {
	return s.start(site, workflowID, TriggerScheduled)
}

func (s *Service) start(site Site, workflowID string, trigger Trigger) (Task, error) {
	if s.reports == nil {
		return Task{}, fmt.Errorf("报告执行通道未接入")
	}
	workflow, ok := lookupWorkflow(workflowID)
	if !ok {
		return Task{}, fmt.Errorf("未知自动化工作流: %s", workflowID)
	}
	task, err := s.store.Create(Task{
		Title: workflow.Title, SiteKey: site.Key, SiteLabel: site.Label,
		Workflow: workflow.ID, WorkflowTitle: workflow.Title,
		Status: StatusQueued, Trigger: trigger,
		Steps: []Step{
			{Title: "读取数据并运行报告", Status: StatusQueued},
			{Title: "整理证据与缺失状态", Status: StatusQueued},
			{Title: "完成", Status: StatusQueued},
		},
	})
	if err != nil {
		return Task{}, err
	}
	s.notify()
	go s.run(site, workflow, task.ID)
	return task, nil
}

// run 执行报告并记录每一步；状态只来自实际执行结果。
func (s *Service) run(site Site, workflow Workflow, taskID string) {
	s.update(taskID, func(task *Task) {
		task.Status = StatusRunning
		task.Steps[0].Status = StatusRunning
		task.Steps[0].Detail = "正在调用统一 Dispatcher"
	})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	requestParams := map[string]string{"site": site.Domain}
	if workflow.URLParam {
		requestParams = map[string]string{"url": siteHomeURL(site.Domain), "strategy": "mobile"}
	}
	params, _ := json.Marshal(requestParams)
	var result contracts.Result
	var err error
	if workflow.Kind == "skill" {
		if s.skills == nil {
			err = fmt.Errorf("原生 Skill 执行器未接入")
		} else {
			result, err = s.skills.RunSkill(ctx, workflow.Skill, site.Scope, params)
		}
	} else {
		result, err = s.reports.RunReport(ctx, contracts.Request{
			Scope: site.Scope, Operation: "report." + workflow.ReportID, Params: params,
		})
	}
	if err != nil {
		s.update(taskID, func(task *Task) {
			task.Status = StatusFailed
			task.Error = err.Error()
			task.Steps[0].Status = StatusFailed
			task.Steps[0].Detail = err.Error()
		})
		s.notifyFinished(taskID)
		return
	}
	if result.Status == contracts.StatusFailed {
		s.update(taskID, func(task *Task) {
			task.Status = StatusFailed
			task.Error = "报告返回失败状态"
			task.Steps[0].Status = StatusFailed
			task.Steps[0].Detail = "报告返回失败状态"
		})
		s.notifyFinished(taskID)
		return
	}
	s.update(taskID, func(task *Task) {
		task.Steps[0].Status = StatusComplete
		task.Steps[0].Detail = "报告返回状态：" + result.Status
		task.Steps[1].Status = StatusRunning
		task.Steps[1].Detail = "正在汇总结果与警告"
		task.Result = &result
		for _, warning := range result.Warnings {
			task.Evidence = append(task.Evidence, Evidence{
				Label: "警告", Detail: warning, At: time.Now().UTC(),
			})
		}
		task.Evidence = append(task.Evidence, Evidence{
			Label: "报告数据", Detail: summarizeData(result), At: time.Now().UTC(),
		})
	})
	s.update(taskID, func(task *Task) {
		task.Status = StatusComplete
		task.Steps[1].Status = StatusComplete
		task.Steps[1].Detail = fmt.Sprintf("整理 %d 条证据", len(task.Evidence))
		task.Steps[2].Status = StatusComplete
		task.Steps[2].Detail = "任务完成（报告状态：" + task.Result.Status + "）"
	})
	s.notifyFinished(taskID)
}

// summarizeData 生成有界的证据摘要，避免把完整 JSON 塞进列表。
func summarizeData(result contracts.Result) string {
	if len(result.Data) == 0 {
		return "报告没有返回数据"
	}
	text := string(result.Data)
	if len(text) > 600 {
		text = text[:600] + "…"
	}
	return text
}

// update 更新任务并通知界面。
func (s *Service) update(id string, mutate func(*Task)) {
	if _, ok := s.store.Update(id, mutate); ok {
		s.notify()
	}
}

// notifyFinished 在任务进入终态后触发一次外部通知。
func (s *Service) notifyFinished(taskID string) {
	if s.notifier == nil {
		return
	}
	if task, ok := s.store.Get(taskID); ok {
		s.notifier(task)
	}
}

func (s *Service) notify() {
	if s.onChange != nil {
		s.onChange()
	}
}

func lookupWorkflow(id string) (Workflow, bool) {
	for _, workflow := range Workflows() {
		if workflow.ID == id {
			return workflow, true
		}
	}
	return Workflow{}, false
}

// AddSchedule 新增一个本地计划任务。
func (s *Service) AddSchedule(site Site, workflowID, frequency string, hour, minute int) (Schedule, error) {
	workflow, ok := lookupWorkflow(workflowID)
	if !ok {
		return Schedule{}, fmt.Errorf("未知自动化工作流: %s", workflowID)
	}
	if frequency != "daily" && frequency != "weekly" && frequency != "monthly" {
		return Schedule{}, fmt.Errorf("不支持的频率: %s", frequency)
	}
	return s.store.AddSchedule(Schedule{
		SiteKey: site.Key, SiteDomain: site.Domain, SiteLabel: site.Label,
		WorkspaceID: site.Scope.WorkspaceID, SiteID: site.Scope.SiteID,
		WorkflowID: workflow.ID, WorkflowTitle: workflow.Title,
		Frequency: frequency, Hour: hour, Minute: minute,
	}, time.Now())
}

// ListSchedules 返回计划任务。
func (s *Service) ListSchedules() []Schedule { return s.store.ListSchedules() }

// ToggleSchedule 启用或暂停计划任务。
func (s *Service) ToggleSchedule(id string, enabled bool) bool {
	return s.store.ToggleSchedule(id, enabled, time.Now())
}

// RunDue 运行所有到期的计划任务；只应在桌面进程内调用。
func (s *Service) RunDue(now time.Time) int {
	due := s.store.DueSchedules(now)
	for _, schedule := range due {
		s.store.MarkScheduleRun(schedule.ID, now)
		site := Site{
			Key: schedule.SiteKey, Domain: schedule.SiteDomain, Label: schedule.SiteLabel,
			Scope: contracts.Scope{
				Level: contracts.ScopeSite, WorkspaceID: schedule.WorkspaceID, SiteID: schedule.SiteID,
			},
		}
		_, _ = s.StartScheduled(site, schedule.WorkflowID)
	}
	return len(due)
}

// siteHomeURL 从 GSC 属性推导可审计的首页 URL。
func siteHomeURL(domain string) string {
	domain = strings.TrimSpace(domain)
	if strings.HasPrefix(domain, "sc-domain:") {
		return "https://" + strings.TrimPrefix(domain, "sc-domain:") + "/"
	}
	if strings.HasPrefix(domain, "http://") || strings.HasPrefix(domain, "https://") {
		return domain
	}
	return "https://" + domain + "/"
}
