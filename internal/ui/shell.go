package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/aicfg"
	"mygo-seo/internal/automation"
	"mygo-seo/internal/contracts"
	"mygo-seo/internal/dashboard"
	"mygo-seo/internal/docbase"
	"mygo-seo/internal/memory"
	"mygo-seo/internal/notify"
	"mygo-seo/internal/reports"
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
	Sites         SiteSource
	Tasks         TaskSource
	Events        EventSource
	TaskCtl       TaskController
	Reports       ReportRunner
	Approvals     ApprovalSource
	Content       ContentSource
	Skills        SkillSource
	Knowledge     KnowledgeSource
	Settings      SettingsSource
	Audit         AuditSource
	AuthLogin     AuthLoginSource
	Overview      dashboard.Runner
	Automation    AutomationSource
	Preferences   PreferencesSource
	Memory        MemorySource
	SkillRunner   automation.SkillRunner
	Notifications NotificationSource
	Rankings      RankSource
	Documents     DocumentSource
}

// MemorySource 提供本地资料与任务记忆的关键词召回。
type MemorySource interface {
	Search(query string, limit int) []memory.Hit
	Add(entry memory.Entry) (memory.Entry, bool, error)
	SyncTasks(tasks []automation.Task) (int, error)
}

// AutomationSource 提供本地自动化任务与预设。
type AutomationSource interface {
	Presets() []automation.Workflow
	List() []automation.Task
	Get(id string) (automation.Task, bool)
	Start(ctx context.Context, site Site, workflowID string) (automation.Task, error)
	SetOnChange(fn func())
	ListSchedules() []automation.Schedule
	AddSchedule(site Site, workflowID, frequency string, hour, minute int) error
	ToggleSchedule(id string, enabled bool)
	EnsureScheduler()
	StopScheduler()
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
	siteLoading  bool
	siteLoads    chan siteLoadResult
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

	reportMu        sync.Mutex
	reportView      *ReportView
	reportErr       string
	reportID        string
	reportTitle     string
	reportRunning   bool
	reportToken     int
	showErrorDetail bool

	overviewMu        sync.Mutex
	overview          *dashboard.Overview
	overviewErr       string
	overviewLoading   bool
	overviewKey       string
	overviewToken     int
	overviewDays      int
	overviewGA4Choice string

	automationFilter   int
	selectedAutomation string
	automationWired    bool
	scheduleWorkflow   string
	scheduleFrequency  int
	scheduleTime       string
	scheduleNotice     string
	schedulerNotice    string

	prefsLoaded    bool
	systemCaptured bool
	systemDark     bool
	themeMode      string
	themeID        string
	defaultSiteKey string
	settingsTab    string

	memoryQuery        string
	memoryTitle        string
	memoryBody         string
	memoryNotice       string
	memoryComposerOpen bool

	knowledgeTab     int
	docKB            string
	docKBCreateOpen  bool
	docKBName        string
	docKBDescription string
	docKBNotice      string
	docWikiID        string
	docQuery         string
	docCategory      string
	docNewCategory   string
	docTags          string
	docDir           string
	docTitle         string
	docSourceURL     string
	docBody          string
	docNotice        string
	docComposerOpen  bool

	docQuestion     string
	docJobMu        sync.Mutex
	docAnswer       *docbase.Answer
	docAnswerErr    string
	docAsking       bool
	docAnswerToken  int
	docRebuilding   bool
	docRebuildNote  string
	docRebuildToken int

	notifyLoaded    bool
	notifyConfig    notify.Config
	notifyEmailPort string
	notifyNotice    string

	aiLoaded     bool
	aiConfig     aicfg.Config
	aiBackend    int
	aiTimeout    string
	aiNotice     string
	aiTestMu     sync.Mutex
	aiTesting    bool
	aiTestNotice string
	aiTestToken  int

	rankPhrase      string
	rankCountry     int
	rankDevice      int
	rankConfirmCost bool
	rankNotice      string
	rankMu          sync.Mutex
	rankRunning     bool
	rankToken       int
	alertNotice     string

	capabilityQuery   string
	capabilitySurface int
	commandInput      string
	commandMu         sync.Mutex
	commandOutput     string
	commandRunning    bool
	commandToken      int
}

// 侧栏分区 ID，与 docs/01 §7 的桌面信息架构一致。
const (
	// PanelOverview 是首页总览。
	PanelOverview = "overview"
	// PanelAutomation 是自动化任务中心。
	PanelAutomation = "automation"
	// PanelAlerts 是派生自任务的异常/警告中心。
	PanelAlerts = "alerts"
	// PanelRankings 是独立关键词排名跟踪。
	PanelRankings = "rankings"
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
	// PanelTools 是 MCP 工具目录。
	PanelTools = "tools"
	// PanelCapabilities 是完整能力目录与兼容命令台。
	PanelCapabilities = "capabilities"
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

// siteLoadResult 是后台站点加载的结果，只由界面线程消费。
type siteLoadResult struct {
	Sites  []Site
	Status LoadStatus
	Err    error
}

// NewShell 创建操作面；依赖可以为空，缺失时显式显示。
func NewShell(dep Deps) *Shell {
	return &Shell{dep: dep, siteLoads: make(chan siteLoadResult, 1),
		panel: PanelOverview, overviewDays: 28, capabilitySurface: 1,
		themeID: "ink-gold"}
}

// Deps 返回当前注入依赖，供各面板判断能力是否可用。
func (s *Shell) Deps() Deps { return s.dep }

// NavTo 切换当前分区；未知分区回退到站点工作区。
func (s *Shell) NavTo(panel string) {
	if panel == PanelTasks {
		// 作业内核页面保留给高级诊断，不出现在主导航中。
		s.panel = panel
		return
	}
	for _, known := range Panels() {
		if known.ID == panel {
			s.panel = panel
			return
		}
	}
	s.panel = PanelOverview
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

// LoadSites 同步加载站点列表；失败时保留明确的状态而不是空数据。
// 界面首帧与刷新使用 beginSiteLoad，避免网络请求阻塞窗口绘制。
func (s *Shell) LoadSites(ctx context.Context) error {
	if s.dep.Sites == nil {
		s.sitesStatus = StatusDependencyMissing
		return ErrDependencyMissing
	}
	s.sitesStatus = StatusLoading
	sites, status, err := s.dep.Sites.ListSites(ctx)
	return s.applySites(context.Background(), sites, status, err)
}

// applySites 把一次站点加载结果写入界面状态，只应由界面线程调用。
func (s *Shell) applySites(ctx context.Context, sites []Site, status LoadStatus, err error) error {
	if err != nil {
		// 刷新失败时保留上一次成功读取的属性，界面标记为陈旧而不是清空。
		if len(s.sites) == 0 {
			s.sites = sites
		}
		s.sitesStatus = normalizeStatus(status, err, len(s.sites))
		s.setError(err)
		return err
	}
	s.sites = sites
	s.sitesStatus = normalizeStatus(status, nil, len(sites))
	s.errText = ""
	// 当前站点仍存在时保持不变，否则切到第一个属性。
	if s.currentSite != nil {
		stillThere := false
		for i := range s.sites {
			if s.sites[i].ID == s.currentSite.ID {
				stillThere = true
				break
			}
		}
		if !stillThere {
			s.currentSite = nil
		}
	}
	if s.currentSite == nil && len(s.sites) > 0 {
		chosen := &s.sites[0]
		if s.defaultSiteKey != "" {
			for i := range s.sites {
				if s.sites[i].Key == s.defaultSiteKey || s.sites[i].Domain == s.defaultSiteKey {
					chosen = &s.sites[i]
					break
				}
			}
		}
		s.currentSite = chosen
		if s.dep.Tasks != nil {
			_ = s.loadTasks(ctx)
		}
	}
	return nil
}

// beginSiteLoad 在后台读取站点；结果通过 channel 回到界面线程。
func (s *Shell) beginSiteLoad(c *ui.Context) {
	if s.dep.Sites == nil || s.siteLoading {
		return
	}
	s.siteLoading = true
	s.sitesStatus = StatusLoading
	s.errText = ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		sites, status, err := s.dep.Sites.ListSites(ctx)
		select {
		case s.siteLoads <- siteLoadResult{Sites: sites, Status: status, Err: err}:
		default:
			// 已有未消费的结果时丢弃本次结果；下一次刷新会重新读取。
		}
		c.Invalidate()
	}()
}

// drainSiteLoad 在每帧开头消费后台结果，保证状态只在界面线程变更。
func (s *Shell) drainSiteLoad() {
	select {
	case result := <-s.siteLoads:
		s.siteLoading = false
		_ = s.applySites(context.Background(), result.Sites, result.Status, result.Err)
	default:
	}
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
	s.CloseReport()
	s.invalidateOverview()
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
		{PanelOverview, "概览"},
		{PanelRankings, "排名"},
		{PanelSites, "站点组合"},
		{PanelAlerts, "警报"},
		{PanelReports, "分析中心"},
		{PanelAutomation, "自动化"},
		{PanelContent, "内容 / GEO"},
		{PanelKnowledge, "知识库"},
		{PanelSkills, "Skills"},
		{PanelTools, "工具"},
		{PanelApprovals, "审批"},
		{PanelCapabilities, "能力与命令"},
		{PanelSettings, "设置 / 审计"},
	}
}

// PanelGroup 是侧栏的一个分组。
type PanelGroup struct {
	Title string
	Items []struct{ ID, Label string }
}

// PanelGroups 返回桌面侧栏的分组导航；作业内核等高级页面不在其中。
func PanelGroups() []PanelGroup {
	return []PanelGroup{
		{Title: "运营", Items: []struct{ ID, Label string }{
			{PanelOverview, "概览"},
			{PanelRankings, "排名"},
			{PanelSites, "站点组合"},
			{PanelAlerts, "警报"},
			{PanelReports, "分析中心"},
		}},
		{Title: "自动化", Items: []struct{ ID, Label string }{
			{PanelAutomation, "自动化"},
			{PanelContent, "内容 / GEO"},
		}},
		{Title: "知识与能力", Items: []struct{ ID, Label string }{
			{PanelKnowledge, "知识库"},
			{PanelSkills, "Skills"},
			{PanelTools, "工具"},
		}},
		{Title: "系统", Items: []struct{ ID, Label string }{
			{PanelApprovals, "审批"},
			{PanelCapabilities, "能力与命令"},
			{PanelSettings, "设置 / 审计"},
		}},
	}
}

// Render 绘制整个操作面：左侧全高 Sidebar，右侧标题栏与滚动内容区。
// 布局遵循 MyGo 的 Row/Column 约束：Row 必须 Stretch，右列必须 Grow 且 MinWidth(0)。
func (s *Shell) Render(c *ui.Context) {
	s.ensurePreferences()
	if !s.systemCaptured {
		s.systemDark = c.Theme() != nil && c.Theme().Dark
		s.systemCaptured = true
	}
	t := themeForMode(c, s.themeMode, s.systemDark, s.themeID)
	if s.dep.Automation != nil && !s.automationWired {
		s.dep.Automation.SetOnChange(func() { c.Invalidate() })
		s.dep.Automation.EnsureScheduler()
		s.automationWired = true
	}
	s.drainSiteLoad()
	if s.dep.Sites != nil && s.sitesStatus == "" {
		// 首帧立即绘制，站点在后台读取；完成后请求重绘。
		s.beginSiteLoad(c)
	}
	if compactLayout(c) {
		ui.Column(c).Fill().Background(t.Background).Children(func() {
			s.renderCompactNav(c, t)
			s.renderMainColumn(c, t, true)
		})
		return
	}
	ui.Row(c).Fill().AlignItems(ui.Stretch).Background(t.Background).Children(func() {
		s.renderSidebar(c, t)
		s.renderMainColumn(c, t, false)
	})
}

// renderMainColumn 绘制标题栏、全局提示与滚动内容。
func (s *Shell) renderMainColumn(c *ui.Context, t *ui.Theme, compact bool) {
	ui.Column(c).Grow(1).MinWidth(0).Children(func() {
		s.renderHeader(c, t)
		// 站点与概览会把失败原因与重试操作放在内容区，避免重复横幅。
		if s.errText != "" && s.panel != PanelSites && s.panel != PanelOverview {
			s.renderErrorBanner(c, t)
		}
		ui.Scroll(c).Grow(1).Children(func() {
			// 宽屏下限制阅读宽度，避免表格与卡片被拉得过散。
			content := ui.Column(c).FillWidth().Gap(22)
			if compact {
				content.Padding(12, 20, 24)
			} else {
				content.MaxWidth(1320).Margin(0, ui.Auto).Padding(16, 32, 32)
			}
			content.Children(func() { s.renderPanel(c) })
		})
	})
}

// renderCompactNav 绘制网页/窄屏使用的顶部导航。
func (s *Shell) renderCompactNav(c *ui.Context, t *ui.Theme) {
	ui.Row(c).FillWidth().Padding(12, 14, 4).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Row(c).Size(24, 24).Radius(7).Gradient(ui.Hex("#0A84FF"), ui.Hex("#0057D9"), 145).
			AlignItems(ui.Center).Justify(ui.Center).Children(func() {
			ui.Text(c, "S").FontSize(13).FontWeight(700).TextColor(ui.Hex("#FFFFFF"))
		})
		ui.Text(c, "MyGo SEO").FontSize(14).FontWeight(600)
		ui.Spacer(c)
		if s.currentSite != nil {
			ui.Text(c, s.currentSite.Label).FontSize(11).TextColor(t.TextMuted).SingleLine()
		}
	})
	ui.ScrollHorizontal(c).FillWidth().Children(func() {
		ui.Row(c).Padding(4, 14, 10).Gap(6).Children(func() {
			for _, panel := range Panels() {
				panel := panel
				button := ui.Button(c, panel.Label).Padding(4, 10).Radius(8)
				if s.panel == panel.ID {
					button.Background(t.Accent.Alpha(0.12)).TextColor(t.Accent)
				} else {
					button.Background(ui.Transparent).TextColor(t.TextMuted)
				}
				if button.Clicked() {
					s.panel = panel.ID
				}
			}
		})
	})
	ui.Divider(c)
}

// renderSidebar 绘制品牌、分区导航与底部状态。
func (s *Shell) renderSidebar(c *ui.Context, t *ui.Theme) {
	ui.Column(c).Width(236).Shrink(0).FillHeight().
		Gradient(sidebarColor(t), sidebarDeepColor(t), 180).
		BorderWidth(0, 1, 0, 0).BorderColor(hairlineColor(t)).Children(func() {
		ui.Row(c).Padding(18, 16, 10).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Size(30, 30).Radius(9).Gradient(ui.Hex("#0A84FF"), ui.Hex("#0057D9"), 145).
				AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				ui.Text(c, "S").FontSize(16).FontWeight(700).TextColor(ui.Hex("#FFFFFF"))
			})
			ui.Column(c).Gap(1).Children(func() {
				ui.Text(c, "MyGo SEO").FontSize(13).FontWeight(600)
				ui.Text(c, "SEO 工作台").FontSize(11).TextColor(t.TextMuted)
			})
		})
		ui.Sidebar(c, &s.panel, func() {
			for _, group := range PanelGroups() {
				ui.SidebarSection(c, group.Title, nil, func() {
					for _, panel := range group.Items {
						ui.SidebarItem(c, panel.ID, panelIcon(panel.ID), panel.Label)
					}
				})
			}
		}).Grow(1).Background(sidebarColor(t)).Label("工作台分区")
		ui.Divider(c)
		ui.Column(c).Gap(5).Padding(14, 16).Children(func() {
			ui.Text(c, "当前站点").FontSize(11).TextColor(t.TextMuted)
			if s.currentSite != nil {
				ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
					ui.Box(c).Size(6, 6).Radius(999).Background(t.Success)
					ui.Text(c, s.currentSite.Label).FontSize(12).FontWeight(600).SingleLine()
				})
			} else {
				ui.Text(c, "未选择").FontSize(12).TextColor(t.TextMuted)
			}
		})
	})
}

// renderPanel 只绘制当前选中的分区。
func (s *Shell) renderPanel(c *ui.Context) {
	switch s.panel {
	case PanelAutomation:
		renderAutomation(c, s)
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
	case PanelTools:
		renderToolsCenter(c, s)
	case PanelCapabilities:
		renderCapabilities(c, s)
	case PanelApprovals:
		renderApprovals(c, s)
	case PanelSettings:
		renderSettingsCenter(c, s)
	case PanelSites:
		renderSiteWorkspace(c, s)
	case PanelRankings:
		renderRankings(c, s)
	case PanelAlerts:
		renderAlerts(c, s)
	default:
		s.panel = PanelOverview
		renderOverview(c, s)
	}
}

// panelLabel 返回分区的侧栏标题；未知分区按站点工作区处理。
func panelLabel(panel string) string {
	for _, known := range Panels() {
		if known.ID == panel {
			return known.Label
		}
	}
	return "概览"
}

// panelHint 返回标题栏下的简短说明。
func panelHint(panel string) string {
	switch panel {
	case PanelSites:
		return "Google Search Console 属性与连接状态"
	case PanelRankings:
		return "独立关键词的 SERP 排名与历史变化"
	case PanelAlerts:
		return "失败任务与报告警告的统一收件箱"
	case PanelOverview:
		return "搜索表现与站点流量总览"
	case PanelAutomation:
		return "自动运行 SEO 工作流，记录步骤、证据与结果"
	case PanelTasks:
		return "按站点作用域执行的任务、事件与证据"
	case PanelReports:
		return "28 份冻结报告，结果保留数据完整性与来源"
	case PanelContent:
		return "内容写作、审核与发布读回"
	case PanelSkills:
		return "本机可执行的 Skill 包"
	case PanelKnowledge:
		return "SQLite 文档分类、引用与记忆召回"
	case PanelTools:
		return "15 个标准 MCP 工具与作用域"
	case PanelCapabilities:
		return "冻结契约中的全部能力，以及兼容 CLI 命令台"
	case PanelApprovals:
		return "写操作前的精确差异确认"
	case PanelSettings:
		return "账号、运行环境与操作审计"
	default:
		return ""
	}
}

// renderHeader 绘制大标题、当前站点切换与刷新入口。
func (s *Shell) renderHeader(c *ui.Context, t *ui.Theme) {
	padding := float32(32)
	titleSize := float32(26)
	if compactLayout(c) {
		padding, titleSize = 20, 22
	}
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(16).Padding(24, padding, 12).
		Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, panelLabel(s.panel)).FontSize(titleSize).FontWeight(600)
				if hint := panelHint(s.panel); hint != "" {
					ui.Text(c, hint).FontSize(12).TextColor(t.TextMuted)
				}
			})
			if len(s.sites) > 0 {
				labels := make([]string, 0, len(s.sites))
				for _, site := range s.sites {
					labels = append(labels, site.Label)
				}
				current := labels[0]
				if s.currentSite != nil {
					current = s.currentSite.Label
				}
				if ui.Select(c, &current, labels).Width(210).Label("当前站点").Changed() {
					for _, site := range s.sites {
						if site.Label == current {
							if err := s.SelectSite(context.Background(), site.ID); err != nil {
								s.setError(err)
							}
							break
						}
					}
				}
			}
			if s.dep.Sites != nil && s.panel != PanelOverview {
				if ui.Button(c, "刷新").Tooltip("重新读取站点与连接状态").Clicked() {
					s.beginSiteLoad(c)
				}
			}
		})
}

// renderErrorBanner 绘制全局错误卡片；原始错误收进可折叠详情。
func (s *Shell) renderErrorBanner(c *ui.Context, t *ui.Theme) {
	title, detail := friendlyError(s.errText)
	color := t.Warning
	if strings.Contains(title, "授权") {
		color = t.Danger
	}
	bannerPad := float32(32)
	if compactLayout(c) {
		bannerPad = 20
	}
	ui.Column(c).FillWidth().Padding(0, bannerPad, 12).Children(func() {
		ui.Column(c).FillWidth().Gap(6).Padding(12, 16).Radius(12).
			Background(color.Alpha(0.10)).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(12).Children(func() {
				iconTile(c, iconAlert, color, 28)
				ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
					ui.Text(c, title).FontSize(13).FontWeight(600)
					ui.Text(c, detail).FontSize(12).TextColor(t.TextMuted)
				})
				if ui.Button(c, "重试").Clicked() {
					s.beginSiteLoad(c)
				}
			})
			ui.Collapsible(c, "技术详情", &s.showErrorDetail, func() {
				ui.Text(c, s.errText).FontSize(11).TextColor(t.TextMuted)
			})
		})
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
	site := *s.currentSite
	s.reportMu.Lock()
	s.reportToken++
	token := s.reportToken
	s.reportRunning = true
	s.reportView = nil
	s.reportErr = ""
	s.reportID = reportID
	s.reportTitle = reportTitle(reportID)
	s.reportMu.Unlock()
	return s.runReportForSite(ctx, site, reportID, token)
}

// runReportForSite 在给定站点快照上执行报告；结果只在令牌未失效时写入。
// 这样切换站点或关闭结果后，迟到的网络响应不会覆盖新站点的界面。
func (s *Shell) runReportForSite(ctx context.Context, site Site, reportID string, token int) error {
	params, err := json.Marshal(map[string]string{"site": site.Domain})
	if err != nil {
		return err
	}
	result, err := s.dep.Reports.RunReport(ctx, contracts.Request{
		Scope: site.Scope(), Operation: "report." + reportID, Params: params,
	})
	s.reportMu.Lock()
	if token != s.reportToken {
		s.reportMu.Unlock()
		return nil
	}
	s.reportRunning = false
	if err != nil {
		// 报告错误只写报告状态，不跨线程改全局横幅文本。
		s.reportErr = err.Error()
		s.reportMu.Unlock()
		return err
	}
	s.reportErr = ""
	s.reportView = BuildReportView(result)
	s.reportMu.Unlock()
	return nil
}

// startReport 在后台执行报告并请求重绘，避免网络请求阻塞界面。
func (s *Shell) startReport(c *ui.Context, reportID string) {
	if s.currentSite == nil || s.dep.Reports == nil {
		return
	}
	site := *s.currentSite
	s.reportMu.Lock()
	if s.reportRunning {
		s.reportMu.Unlock()
		return
	}
	s.reportToken++
	token := s.reportToken
	s.reportRunning = true
	s.reportView = nil
	s.reportErr = ""
	s.reportID = reportID
	s.reportTitle = reportTitle(reportID)
	s.reportMu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		_ = s.runReportForSite(ctx, site, reportID, token)
		c.Invalidate()
	}()
}

// reportTitle 返回报告的人类可读标题，未知 ID 原样显示。
func reportTitle(reportID string) string {
	if spec, ok := reports.Get(reportID); ok {
		return spec.Name
	}
	return reportID
}

// CloseReport 关闭当前报告结果，返回报告目录。
func (s *Shell) CloseReport() {
	s.reportMu.Lock()
	s.reportToken++
	s.reportView = nil
	s.reportErr = ""
	s.reportID = ""
	s.reportTitle = ""
	s.reportRunning = false
	s.reportMu.Unlock()
}

// reportSnapshot 返回报告状态的一致快照。
func (s *Shell) reportSnapshot() (view *ReportView, errText, id, title string, running bool) {
	s.reportMu.Lock()
	defer s.reportMu.Unlock()
	return s.reportView, s.reportErr, s.reportID, s.reportTitle, s.reportRunning
}

// ensureOverview 在后台加载首页数据；同一站点与日期范围只加载一次。
func (s *Shell) ensureOverview(c *ui.Context) {
	if s.dep.Overview == nil || s.currentSite == nil {
		return
	}
	days := s.overviewDays
	key := fmt.Sprintf("%s|%d", s.currentSite.Key, days)
	s.overviewMu.Lock()
	if s.overviewKey == key && (s.overviewLoading || s.overview != nil || s.overviewErr != "") {
		s.overviewMu.Unlock()
		return
	}
	s.overviewToken++
	token := s.overviewToken
	s.overviewKey = key
	s.overviewLoading = true
	s.overview = nil
	s.overviewErr = ""
	s.overviewMu.Unlock()

	site := dashboard.Site{
		Key: s.currentSite.Key, Domain: s.currentSite.Domain, Label: s.currentSite.Label,
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		overview, err := s.dep.Overview.Load(ctx, site, days)
		s.overviewMu.Lock()
		if token == s.overviewToken {
			s.overviewLoading = false
			if err != nil {
				s.overviewErr = err.Error()
			} else {
				s.overview = &overview
			}
		}
		s.overviewMu.Unlock()
		c.Invalidate()
	}()
}

// overviewSnapshot 返回首页数据的一致快照。
func (s *Shell) overviewSnapshot() (*dashboard.Overview, string, bool) {
	s.overviewMu.Lock()
	defer s.overviewMu.Unlock()
	return s.overview, s.overviewErr, s.overviewLoading
}

// invalidateOverview 丢弃当前首页结果，并让迟到的响应失效。
func (s *Shell) invalidateOverview() {
	s.overviewMu.Lock()
	s.overviewToken++
	s.overviewKey = ""
	s.overview = nil
	s.overviewErr = ""
	s.overviewLoading = false
	s.overviewMu.Unlock()
}

// ReloadOverview 强制重新加载首页。
func (s *Shell) ReloadOverview(c *ui.Context) {
	s.invalidateOverview()
	c.Invalidate()
}

// SetOverviewDays 切换首页日期范围并按新范围重新加载。
func (s *Shell) SetOverviewDays(c *ui.Context, days int) {
	if days != 7 && days != 28 && days != 90 {
		days = 28
	}
	if s.overviewDays == days {
		return
	}
	s.overviewDays = days
	s.invalidateOverview()
	c.Invalidate()
}

// bindOverviewGA4 手动绑定当前站点的 GA4 属性并重新加载。
func (s *Shell) bindOverviewGA4(c *ui.Context, property string) {
	if s.currentSite == nil || property == "" {
		return
	}
	if binder, ok := s.dep.Overview.(interface{ BindGA4(string, string) }); ok {
		binder.BindGA4(s.currentSite.Key, property)
	}
	s.invalidateOverview()
	c.Invalidate()
}
