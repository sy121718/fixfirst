package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/contracts"
)

// Task 是任务中心的展示快照。
// State 使用 contracts.JobState（生命周期），与数据完整性状态分开。
// Text 是模型或 Agent 的输出文本，始终只作展示，绝不作为完成状态。
type Task struct {
	ID             string
	SiteID         int64
	SiteKey        string
	Goal           string
	State          contracts.JobState
	Stage          string
	Lanes          []Lane
	Nodes          []TaskNode
	ToolCalls      []ToolCall
	Evidence       []Evidence
	Cost           Cost
	WaitReason     string
	Text           string
	UpdatedAt      time.Time
	CompletionFrom string // 完成状态的判定来源：只能是 job_state / store
}

// Lane 是 Agent 泳道。
type Lane struct {
	Name      string
	Agent     string
	State     contracts.JobState
	Activity  string
	LastEvent int64
}

// TaskNode 是 DAG 中的一个节点。
type TaskNode struct {
	ID        string
	Label     string
	State     contracts.JobState
	DependsOn []string
	Lane      string
}

// ToolCall 是一次工具调用记录。
type ToolCall struct {
	ID       string
	Tool     string
	State    string
	Summary  string
	Duration time.Duration
}

// Evidence 是一条可追溯证据。
type Evidence struct {
	ArtifactID int64
	Source     string
	Location   string
	ObservedAt time.Time
}

// Cost 是费用与预算。
type Cost struct {
	Currency string
	Spent    string
	Reserved string
	Limit    string
}

// renderTaskCenter 绘制任务中心：目标、DAG、泳道、工具调用、证据、费用、
// 等待原因与暂停/取消/恢复。状态只来自 JobState，不读取模型文本。
func renderTaskCenter(c *ui.Context, s *Shell) {
	t := c.Theme()
	view := s.View()

	switch {
	case s.currentSite == nil:
		emptyState(c, t, StatusDependencyMissing, "先选择站点",
			"任务按站点作用域加载；选择站点后才会显示任务、事件与证据。", func() {
				if ui.Button(c, "去站点组合").Clicked() {
					s.NavTo(PanelSites)
				}
			})
		return
	case s.dep.Tasks == nil:
		emptyState(c, t, StatusDependencyMissing, "任务数据源未接入",
			"本机任务中心需要一个任务存储适配器；未接入前不伪造任务记录。", nil)
		return
	}

	if s.tasksStatus == "" {
		_ = s.loadTasks(context.Background())
	}
	switch view.TasksStatus {
	case StatusLoading:
		emptyState(c, t, StatusLoading, "正在加载任务", "按当前站点读取任务列表。", nil)
		return
	case StatusError:
		emptyState(c, t, StatusError, "任务加载失败", view.Err, nil)
		return
	case StatusEmpty:
		emptyState(c, t, StatusEmpty, "当前站点还没有任务",
			"从分析中心或 Skills 发起的作业会显示在这里。", nil)
		return
	case StatusOffline:
		renderStatus(c, t, StatusOffline, "离线：显示本地缓存，可能过期")
	}

	ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Text(c, "本地任务").FontSize(12).TextColor(t.TextMuted)
		ui.Spacer(c)
		if ui.Button(c, "刷新任务").Clicked() {
			if err := s.loadTasks(context.Background()); err != nil {
				s.setError(err)
			}
		}
	})

	// 长列表分页：只画当前页的任务。
	total := len(view.Tasks)
	pageSize := s.taskPageSize
	if pageSize <= 0 {
		pageSize = TaskPageSize
	}
	pages := (total + pageSize - 1) / pageSize
	if pages < 1 {
		pages = 1
	}
	if s.taskPage >= pages {
		s.taskPage = pages - 1
	}
	start := s.taskPage * pageSize
	end := start + pageSize
	if end > total {
		end = total
	}
	for _, task := range view.Tasks[start:end] {
		task := task
		row := ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).
			Padding(12, 14).Radius(10).Background(cardColor(t)).
			Border(1, hairlineColor(t).Alpha(0.55)).Shadow(0, 1, 2, 0, cardShadow(t))
		row.Children(func() {
			ui.Badge(c, jobStateLabel(task.State)).TextColor(jobStateColor(t, task.State))
			ui.Text(c, task.Goal)
			ui.Text(c, task.Stage).TextColor(t.TextMuted)
			ui.Spacer(c)
			if ui.Button(c, "打开").Clicked() {
				if err := s.SelectTask(context.Background(), task.ID); err != nil {
					s.setError(err)
				}
			}
		})
	}
	if pages > 1 {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
			ui.Textf(c, "第 %d / %d 页", s.taskPage+1, pages).TextColor(t.TextMuted)
			ui.Spacer(c)
			if size, changed := renderPageSizeSelect(c, t, "本地任务每页行数", pageSize); changed {
				s.taskPageSize, s.taskPage = size, 0
			}
			if ui.Button(c, "上一页").Clicked() && s.taskPage > 0 {
				s.taskPage--
			}
			if ui.Button(c, "下一页").Clicked() && s.taskPage < pages-1 {
				s.taskPage++
			}
		})
	}

	if view.Task == nil {
		return
	}
	renderTaskDetail(c, s, view.Task, view.Events, view.Cursor)
}

// renderTaskDetail 绘制选中任务的详情。
func renderTaskDetail(c *ui.Context, s *Shell, task *Task, events []JobEvent, cursor int64) {
	t := c.Theme()
	ui.Text(c, "任务详情").FontSize(15).Bold()
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Badge(c, "生命周期："+jobStateLabel(task.State)).TextColor(jobStateColor(t, task.State))
		ui.Badge(c, "完成判定："+completionSource(task))
		ui.Spacer(c)
		renderTaskActions(c, s, task)
	})

	if task.State == contracts.JobWaitingApproval {
		renderStatus(c, t, StatusWaitingApproval, "等待原因："+orUnknown(task.WaitReason))
	}
	if task.State == contracts.JobFailed && task.WaitReason != "" {
		renderStatus(c, t, StatusError, "失败原因："+task.WaitReason)
	}
	if task.State == contracts.JobWaitingInput {
		renderStatus(c, t, StatusLoading, "等待输入："+orUnknown(task.WaitReason))
	}

	if task.Text != "" {
		ui.Text(c, "Agent 输出（仅展示，不代表完成）").FontSize(12).TextColor(t.TextMuted)
		ui.Text(c, task.Text).TextColor(t.TextMuted)
	}

	renderDAG(c, t, task)
	renderLanes(c, t, task)
	renderToolCalls(c, t, task)
	renderEvidence(c, t, task)
	renderCost(c, t, task)

	ui.Textf(c, "事件流（游标 %d，最多保留 %d 条）", cursor, MaxEventRows).
		FontSize(12).TextColor(t.TextMuted)
	ui.Column(c).Gap(2).Children(func() {
		for _, ev := range events {
			ui.Textf(c, "%d · %s · %s", ev.Seq, ev.Kind, jobEventSummary(ev.Payload)).TextColor(t.TextMuted)
		}
	})
	if len(events) == 0 {
		ui.Text(c, "暂无事件").TextColor(t.TextMuted)
	}
}

func renderTaskActions(c *ui.Context, s *Shell, task *Task) {
	if s.dep.TaskCtl == nil || s.currentSite == nil {
		return
	}
	scope := s.currentSite.Scope()
	switch task.State {
	case contracts.JobRunning, contracts.JobReady:
		if ui.Button(c, "暂停").Clicked() {
			if err := s.dep.TaskCtl.PauseTask(context.Background(), scope, task.ID); err != nil {
				s.setError(err)
			}
		}
		if ui.Button(c, "取消").Clicked() {
			if err := s.dep.TaskCtl.CancelTask(context.Background(), scope, task.ID); err != nil {
				s.setError(err)
			}
		}
	case contracts.JobPaused:
		if ui.Button(c, "恢复").Clicked() {
			if err := s.dep.TaskCtl.ResumeTask(context.Background(), scope, task.ID); err != nil {
				s.setError(err)
			}
		}
	}
	if s.dep.Events != nil {
		if ui.Button(c, "刷新事件").Clicked() {
			if err := s.Resume(context.Background()); err != nil {
				s.setError(err)
			}
		}
	}
}

func renderDAG(c *ui.Context, t *ui.Theme, task *Task) {
	if len(task.Nodes) == 0 {
		return
	}
	ui.Text(c, "DAG").FontSize(13).Bold()
	for _, node := range task.Nodes {
		deps := ""
		if len(node.DependsOn) > 0 {
			deps = "依赖：" + joinStrings(node.DependsOn, ", ")
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Badge(c, jobStateLabel(node.State)).TextColor(jobStateColor(t, node.State))
			ui.Text(c, node.Label)
			if deps != "" {
				ui.Text(c, deps).TextColor(t.TextMuted)
			}
		})
	}
}

func renderLanes(c *ui.Context, t *ui.Theme, task *Task) {
	if len(task.Lanes) == 0 {
		return
	}
	ui.Text(c, "Agent 泳道").FontSize(13).Bold()
	for _, lane := range task.Lanes {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, lane.Name).Bold()
			ui.Text(c, "Agent："+lane.Agent).TextColor(t.TextMuted)
			ui.Badge(c, jobStateLabel(lane.State)).TextColor(jobStateColor(t, lane.State))
			ui.Text(c, lane.Activity).TextColor(t.TextMuted)
		})
	}
}

func renderToolCalls(c *ui.Context, t *ui.Theme, task *Task) {
	if len(task.ToolCalls) == 0 {
		return
	}
	ui.Text(c, "工具调用").FontSize(13).Bold()
	for _, call := range task.ToolCalls {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Badge(c, call.State)
			ui.Text(c, call.Tool)
			ui.Text(c, call.Summary).TextColor(t.TextMuted)
			if call.Duration > 0 {
				ui.Text(c, call.Duration.String()).TextColor(t.TextMuted)
			}
		})
	}
}

func renderEvidence(c *ui.Context, t *ui.Theme, task *Task) {
	if len(task.Evidence) == 0 {
		return
	}
	ui.Text(c, "证据").FontSize(13).Bold()
	for _, ev := range task.Evidence {
		if ev.ArtifactID != 0 {
			ui.Textf(c, "工件 %d · %s · %s · %s",
				ev.ArtifactID, ev.Source, ev.Location, ev.ObservedAt.Format(time.RFC3339)).
				TextColor(t.TextMuted)
		} else {
			ui.Textf(c, "%s · %s · %s", ev.Source, orUnknown(ev.Location),
				ev.ObservedAt.Format(time.RFC3339)).TextColor(t.TextMuted)
		}
	}
}

func renderCost(c *ui.Context, t *ui.Theme, task *Task) {
	cost := task.Cost
	if cost.Currency == "" && cost.Spent == "" && cost.Limit == "" {
		return
	}
	ui.Text(c, "费用").FontSize(13).Bold()
	ui.Textf(c, "已用 %s %s · 预留 %s · 上限 %s",
		orUnknown(cost.Currency), orUnknown(cost.Spent),
		orUnknown(cost.Reserved), orUnknown(cost.Limit)).TextColor(t.TextMuted)
}

// jobStateLabel 把生命周期状态显示为中文；未知状态明确标注。
func jobStateLabel(state contracts.JobState) string {
	switch state {
	case contracts.JobDraft:
		return "草稿"
	case contracts.JobReady:
		return "排队中"
	case contracts.JobRunning:
		return "运行中"
	case contracts.JobWaitingApproval:
		return "等待审批"
	case contracts.JobWaitingInput:
		return "等待输入"
	case contracts.JobPaused:
		return "已暂停"
	case contracts.JobSucceeded:
		return "已完成"
	case contracts.JobFailed:
		return "失败"
	case contracts.JobCancelled:
		return "已取消"
	default:
		return string(state)
	}
}

// jobEventSummary 从事件载荷提取一行摘要；不把模型文本当状态。
func jobEventSummary(payload []byte) string {
	if len(payload) == 0 {
		return ""
	}
	var values map[string]any
	if err := json.Unmarshal(payload, &values); err != nil {
		return ""
	}
	for _, key := range []string{"title", "label", "status", "detail"} {
		if value, ok := values[key]; ok {
			text := fmt.Sprint(value)
			if text != "" && text != "<nil>" {
				return text
			}
		}
	}
	return ""
}

// completionSource 明确完成状态的判定来源；模型文本永远不能作为来源。
func completionSource(task *Task) string {
	switch task.CompletionFrom {
	case "store", "job_state":
		return "任务状态（存储）"
	default:
		return "未完成"
	}
}

func jobStateColor(t *ui.Theme, state contracts.JobState) ui.Color {
	switch state {
	case contracts.JobSucceeded:
		return t.Success
	case contracts.JobFailed, contracts.JobCancelled:
		return t.Danger
	case contracts.JobWaitingApproval, contracts.JobWaitingInput:
		return t.Warning
	case contracts.JobRunning:
		return t.Accent
	default:
		return t.TextMuted
	}
}

func joinStrings(values []string, sep string) string {
	out := ""
	for i, value := range values {
		if i > 0 {
			out += sep
		}
		out += value
	}
	return out
}
