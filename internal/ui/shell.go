package ui

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/contracts"
)

// JobEvent 是任务事件流中的一项，序号在同一任务内单调递增。
type JobEvent struct {
	JobID     string          `json:"jobId"`
	Seq       int64           `json:"seq"`
	Kind      string          `json:"kind"`
	Payload   json.RawMessage `json:"payload,omitempty"`
	CreatedAt time.Time       `json:"createdAt"`
}

// Deps 是桌面操作面的全部注入依赖。
// 未注入的依赖在对应面板显示 dependency_missing，而不是伪造数据。
type Deps struct {
	Sites     SiteSource
	Tasks     TaskSource
	Events    EventSource
	TaskCtl   TaskController
	Reports   ReportRunner
	Approvals ApprovalSource
	Content   ContentSource
	Skills    SkillSource
	Knowledge KnowledgeSource
	Settings  SettingsSource
	Audit     AuditSource
	AuthLogin AuthLoginSource
}

// AuthState 是桌面登录状态快照。
type AuthState struct {
	Status string
	URL    string
	Err    string
	Busy   bool
}

// ViewState 是操作面的只读状态快照，供测试与渲染读取。
type ViewState struct {
	Sites          []Site
	SitesStatus    LoadStatus
	Site           *Site
	Tasks          []Task
	TasksStatus    LoadStatus
	SelectedTaskID string
	Task           *Task
	Events         []JobEvent
	Cursor         int64
	Approvals      []Approval
	ApprovalStatus LoadStatus
	Err            string
}

// Shell 是桌面操作面的状态与协调层，不依赖具体 MyGo 控件。
type Shell struct {
	dep Deps

	sites        []Site
	sitesStatus  LoadStatus
	currentSite  *Site
	tasks        []Task
	tasksStatus  LoadStatus
	selectedTask string
	task         *Task
	events       []JobEvent
	cursor       int64
	approvals    []Approval
	apprStatus   LoadStatus
	errText      string

	// 界面内部状态（纯 UI，可测试时直接读取）。
	panel            string
	selectedApproval string
	showDiff         bool
	taskPage         int

	authMu     sync.Mutex
	authStatus string
	authURL    string
	authErr    string
	authBusy   bool

	reportView *ReportView
	reportErr  string
}

// 侧栏分区 ID，与 docs/01 §7 的桌面信息架构一致。
const (
	// PanelSites 是站点工作区。
	PanelSites = "sites"
	// PanelTasks 是任务中心。
	PanelTasks = "tasks"
	// PanelReports 是分析中心。
	PanelReports = "reports"
	// PanelContent 是内容 / GEO。
	PanelContent = "content"
	// PanelSkills 是 Skills。
	PanelSkills = "skills"
	// PanelKnowledge 是知识库。
	PanelKnowledge = "knowledge"
	// PanelApprovals 是审批。
	PanelApprovals = "approvals"
	// PanelSettings 是设置与操作审计。
	PanelSettings = "settings"
)

// 界面内部有界常量：长列表分页，流式日志只保留最近若干条。
const (
	// MaxEventRows 是事件日志保留的条数上限，避免长任务拖垮界面。
	MaxEventRows = 500
	// TaskPageSize 是任务列表的分页大小。
	TaskPageSize = 20
)

// NewShell 创建操作面；依赖可以为空，缺失时显式显示。
func NewShell(dep Deps) *Shell {
	return &Shell{dep: dep}
}

// Deps 返回当前注入依赖，供各面板判断能力是否可用。
func (s *Shell) Deps() Deps { return s.dep }

// NavTo 切换当前分区；未知分区回退到站点工作区。
func (s *Shell) NavTo(panel string) {
	for _, known := range Panels() {
		if known.ID == panel {
			s.panel = panel
			return
		}
	}
	s.panel = PanelSites
}

// View 返回只读状态快照。切片是副本，调用方修改不影响内部状态。
func (s *Shell) View() *ViewState {
	out := &ViewState{
		Sites:          append([]Site(nil), s.sites...),
		SitesStatus:    s.sitesStatus,
		Tasks:          append([]Task(nil), s.tasks...),
		TasksStatus:    s.tasksStatus,
		SelectedTaskID: s.selectedTask,
		Events:         append([]JobEvent(nil), s.events...),
		Cursor:         s.cursor,
		Approvals:      append([]Approval(nil), s.approvals...),
		ApprovalStatus: s.apprStatus,
		Err:            s.errText,
	}
	if s.currentSite != nil {
		site := *s.currentSite
		out.Site = &site
	}
	if s.task != nil {
		task := *s.task
		out.Task = &task
	}
	return out
}

// LoadSites 加载站点列表；失败时保留明确的状态而不是空数据。
func (s *Shell) LoadSites(ctx context.Context) error {
	if s.dep.Sites == nil {
		s.sitesStatus = StatusDependencyMissing
		return ErrDependencyMissing
	}
	s.sitesStatus = StatusLoading
	sites, status, err := s.dep.Sites.ListSites(ctx)
	s.sites = sites
	s.sitesStatus = normalizeStatus(status, err, len(sites))
	if err != nil {
		s.setError(err)
		return err
	}
	if s.currentSite == nil && len(s.sites) > 0 {
		s.currentSite = &s.sites[0]
		if s.dep.Tasks != nil {
			_ = s.loadTasks(ctx)
		}
	}
	return nil
}

// SelectSite 切换当前站点。
// 切站会清空任务列表、选中任务、事件与游标以及审批上下文，
// 再按新站点重新加载任务，避免跨站泄漏。
func (s *Shell) SelectSite(ctx context.Context, siteID int64) error {
	if s.dep.Sites == nil {
		return ErrDependencyMissing
	}
	if len(s.sites) == 0 {
		if err := s.LoadSites(ctx); err != nil {
			return err
		}
	}
	var chosen *Site
	for i := range s.sites {
		if s.sites[i].ID == siteID {
			site := s.sites[i]
			chosen = &site
			break
		}
	}
	if chosen == nil {
		return &contracts.Error{
			Code:    contracts.CodeUnknownOperation,
			Message: "站点不存在于当前工作区",
			Details: mustJSON(map[string]any{"siteId": siteID}),
		}
	}

	// 先清空旧站点的一切任务上下文，再设置新站点。
	s.currentSite = chosen
	s.tasks = nil
	s.tasksStatus = ""
	s.selectedTask = ""
	s.task = nil
	s.events = nil
	s.cursor = 0
	s.approvals = nil
	s.apprStatus = ""
	s.selectedApproval = ""
	s.showDiff = false
	s.taskPage = 0
	s.errText = ""

	if s.dep.Tasks == nil {
		s.tasksStatus = StatusDependencyMissing
		return nil
	}
	return s.loadTasks(ctx)
}

// loadTasks 按当前站点作用域加载任务，并丢弃不属于该站点的记录。
func (s *Shell) loadTasks(ctx context.Context) error {
	if s.currentSite == nil {
		return ErrDependencyMissing
	}
	if s.dep.Tasks == nil {
		s.tasksStatus = StatusDependencyMissing
		return ErrDependencyMissing
	}
	scope := s.currentSite.Scope()
	s.tasksStatus = StatusLoading
	tasks, status, err := s.dep.Tasks.ListTasks(ctx, scope)
	kept := make([]Task, 0, len(tasks))
	for _, task := range tasks {
		if task.SiteID == 0 || task.SiteID == scope.SiteID {
			kept = append(kept, task)
		}
	}
	s.tasks = kept
	s.tasksStatus = normalizeStatus(status, err, len(kept))
	if err != nil {
		s.setError(err)
		return err
	}
	return nil
}

// SelectTask 选中任务并从游标 0 读取事件。
// 未选站点时拒绝，避免把任务上下文挂到错误的站点。
func (s *Shell) SelectTask(ctx context.Context, jobID string) error {
	if s.currentSite == nil {
		return ErrDependencyMissing
	}
	s.selectedTask = jobID
	s.task = nil
	for i := range s.tasks {
		if s.tasks[i].ID == jobID {
			task := s.tasks[i]
			s.task = &task
			break
		}
	}
	s.events = nil
	s.cursor = 0
	if s.dep.Events == nil {
		return ErrDependencyMissing
	}
	return s.readEvents(ctx)
}

// Resume 从当前游标之后继续读取事件。
// 只追加序号大于游标的记录，游标单调递增，重复恢复不会产生重复日志。
func (s *Shell) Resume(ctx context.Context) error {
	if s.currentSite == nil || s.selectedTask == "" {
		return ErrDependencyMissing
	}
	if s.dep.Events == nil {
		return ErrDependencyMissing
	}
	return s.readEvents(ctx)
}

func (s *Shell) readEvents(ctx context.Context) error {
	scope := s.currentSite.Scope()
	events, err := s.dep.Events.ReadEvents(ctx, scope, s.selectedTask, s.cursor)
	if err != nil {
		s.setError(err)
		return err
	}
	for _, ev := range events {
		// 数据源理论上已按 after 过滤，这里再按游标去重，防止重复恢复。
		if ev.Seq <= s.cursor {
			continue
		}
		s.events = append(s.events, ev)
		s.cursor = ev.Seq
	}
	if len(s.events) > MaxEventRows {
		s.events = append([]JobEvent(nil), s.events[len(s.events)-MaxEventRows:]...)
	}
	return nil
}

// LoadApprovals 加载当前站点的待审记录。
func (s *Shell) LoadApprovals(ctx context.Context) error {
	if s.currentSite == nil {
		return ErrDependencyMissing
	}
	if s.dep.Approvals == nil {
		s.apprStatus = StatusDependencyMissing
		return ErrDependencyMissing
	}
	s.apprStatus = StatusLoading
	list, err := s.dep.Approvals.ListApprovals(ctx, s.currentSite.Scope())
	s.approvals = list
	s.apprStatus = normalizeStatus("", err, len(list))
	if err != nil {
		s.setError(err)
		return err
	}
	if len(list) == 0 {
		s.selectedApproval = ""
		s.showDiff = false
	}
	return nil
}

// ApprovalDecision 是一次审批处置的结果。
type ApprovalDecision string

const (
	// ApprovalApprove 表示批准。
	ApprovalApprove ApprovalDecision = "approve"
	// ApprovalReject 表示拒绝。
	ApprovalReject ApprovalDecision = "reject"
)

// ResolveApproval 处理一条审批并刷新待审列表。
// 参数与对象是否匹配由服务端校验；界面只负责发起与刷新。
func (s *Shell) ResolveApproval(ctx context.Context, id string, decision ApprovalDecision) error {
	if s.currentSite == nil {
		return ErrDependencyMissing
	}
	if s.dep.Approvals == nil {
		return ErrDependencyMissing
	}
	switch decision {
	case ApprovalApprove, ApprovalReject:
	default:
		return &contracts.Error{Code: contracts.CodeInvalidParams, Message: "未知审批处置"}
	}
	if err := s.dep.Approvals.RemoveApproval(ctx, s.currentSite.Scope(), id); err != nil {
		s.setError(err)
		return err
	}
	return s.LoadApprovals(ctx)
}

// setError 记录最近一次错误文本，供界面显示。
func (s *Shell) setError(err error) {
	if err == nil {
		s.errText = ""
		return
	}
	s.errText = err.Error()
}

// mustJSON 序列化内部错误细节；失败时退回空对象。
func mustJSON(v any) json.RawMessage {
	raw, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return raw
}

// Panels 返回侧栏分区顺序与标题。
func Panels() []struct{ ID, Label string } {
	return []struct{ ID, Label string }{
		{PanelSites, "站点工作区"},
		{PanelTasks, "任务中心"},
		{PanelReports, "分析中心"},
		{PanelContent, "内容 / GEO"},
		{PanelSkills, "Skills"},
		{PanelKnowledge, "知识库"},
		{PanelApprovals, "审批"},
		{PanelSettings, "设置 / 审计"},
	}
}

// Render 绘制整个操作面：左侧原生 Sidebar 分区，右侧滚动内容区。
func (s *Shell) Render(c *ui.Context) {
	t := c.Theme()
	if s.dep.Sites != nil && s.sitesStatus == "" {
		// 首帧自动加载站点，失败时面板显示明确状态。
		_ = s.LoadSites(context.Background())
	}
	ui.Column(c).Fill().Gap(0).Background(t.Background).Children(func() {
		s.renderHeader(c, t)
		ui.Divider(c)
		ui.Row(c).Fill().Children(func() {
			ui.Sidebar(c, &s.panel, func() {
				for _, panel := range Panels() {
					ui.SidebarItem(c, panel.ID, nil, panel.Label)
				}
			}).Width(190)
			ui.Scroll(c).Grow(1).Children(func() {
				ui.Column(c).FillWidth().Gap(14).Padding(16, 18).Children(func() {
					s.renderPanel(c)
				})
			})
		})
	})
}

// renderPanel 只绘制当前选中的分区。
func (s *Shell) renderPanel(c *ui.Context) {
	switch s.panel {
	case PanelTasks:
		renderTaskCenter(c, s)
	case PanelReports:
		renderReportCenter(c, s)
	case PanelContent:
		renderContentCenter(c, s)
	case PanelSkills:
		renderSkillsCenter(c, s)
	case PanelKnowledge:
		renderKnowledgeCenter(c, s)
	case PanelApprovals:
		renderApprovals(c, s)
	case PanelSettings:
		renderSettingsCenter(c, s)
	default:
		s.panel = PanelSites
		ui.Text(c, "站点工作区").FontSize(17).Bold()
		renderSiteWorkspace(c, s)
	}
}

// renderHeader 绘制顶部标题与全局状态。
func (s *Shell) renderHeader(c *ui.Context, t *ui.Theme) {
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(12).Padding(12, 18).
		Background(t.Surface).Children(func() {
		ui.Text(c, "MyGo SEO 工作台").FontSize(16).Bold()
		if s.currentSite != nil {
			ui.Badge(c, "当前站点："+s.currentSite.Label)
		} else {
			ui.Badge(c, "未选择站点")
		}
		ui.Spacer(c)
		if s.errText != "" {
			ui.Text(c, "错误："+s.errText).TextColor(t.Danger)
		}
	})
}

// SetAuthState 记录登录状态；异步登录完成时由 goroutine 调用。
func (s *Shell) SetAuthState(status, url, errText string, busy bool) {
	s.authMu.Lock()
	defer s.authMu.Unlock()
	s.authStatus = status
	s.authURL = url
	s.authErr = errText
	s.authBusy = busy
}

// AuthState 返回当前登录状态。
func (s *Shell) AuthStateView() AuthState {
	s.authMu.Lock()
	defer s.authMu.Unlock()
	return AuthState{Status: s.authStatus, URL: s.authURL, Err: s.authErr, Busy: s.authBusy}
}

// RunReportForCurrentSite 用统一 Dispatcher 执行一个真实报告并保存视图。
// 桌面只展示结果，不复制分析算法。
func (s *Shell) RunReportForCurrentSite(ctx context.Context, reportID string) error {
	if s.currentSite == nil {
		return ErrDependencyMissing
	}
	if s.dep.Reports == nil {
		return ErrDependencyMissing
	}
	params, err := json.Marshal(map[string]string{"site": s.currentSite.Domain})
	if err != nil {
		return err
	}
	result, err := s.dep.Reports.RunReport(ctx, contracts.Request{
		Scope: s.currentSite.Scope(), Operation: "report." + reportID, Params: params,
	})
	if err != nil {
		s.reportErr = err.Error()
		s.setError(err)
		return err
	}
	s.reportErr = ""
	s.reportView = BuildReportView(result)
	return nil
}
