package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"mygo-seo/internal/automation"
	"mygo-seo/internal/contracts"
)

// LocalTaskCenter 把 SQLite 自动化任务适配成任务中心的数据源。
// 它不依赖 PostgreSQL，也不复制自动化执行逻辑。
type LocalTaskCenter struct {
	Automation AutomationSource
}

// ListTasks 返回本机自动化任务；站点过滤由 Shell 按稳定 SiteKey 完成。
func (l LocalTaskCenter) ListTasks(context.Context, contracts.Scope) ([]Task, LoadStatus, error) {
	if l.Automation == nil {
		return nil, StatusDependencyMissing, nil
	}
	tasks := l.Automation.List()
	out := make([]Task, 0, len(tasks))
	for _, task := range tasks {
		out = append(out, localTaskFromAutomation(task))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	if len(out) == 0 {
		return out, StatusEmpty, nil
	}
	return out, StatusReady, nil
}

// ReadEvents 从任务步骤与证据派生事件流；Seq 在单任务内稳定递增。
func (l LocalTaskCenter) ReadEvents(_ context.Context, _ contracts.Scope, jobID string, after int64) ([]JobEvent, error) {
	if l.Automation == nil {
		return nil, ErrDependencyMissing
	}
	task, ok := l.Automation.Get(jobID)
	if !ok {
		return nil, fmt.Errorf("本地任务不存在: %s", jobID)
	}
	events := make([]JobEvent, 0, len(task.Steps)+len(task.Evidence)+2)
	add := func(kind string, payload map[string]any, at time.Time) {
		raw, _ := json.Marshal(payload)
		if at.IsZero() {
			at = task.CreatedAt
		}
		events = append(events, JobEvent{
			JobID: task.ID, Seq: int64(len(events) + 1), Kind: kind,
			Payload: raw, CreatedAt: at,
		})
	}
	add("task", map[string]any{
		"title": task.Title, "workflow": task.WorkflowTitle, "status": string(task.Status),
	}, task.CreatedAt)
	for _, step := range task.Steps {
		add("step", map[string]any{
			"title": step.Title, "status": string(step.Status), "detail": step.Detail,
		}, step.UpdatedAt)
	}
	for _, evidence := range task.Evidence {
		add("evidence", map[string]any{"label": evidence.Label, "detail": evidence.Detail}, evidence.At)
	}
	add("status", map[string]any{"status": string(task.Status)}, task.UpdatedAt)
	out := make([]JobEvent, 0, len(events))
	for _, event := range events {
		if event.Seq > after {
			out = append(out, event)
		}
	}
	return out, nil
}

// localTaskFromAutomation 把本地任务转换为任务中心展示快照。
func localTaskFromAutomation(task automation.Task) Task {
	state := localJobState(task.Status)
	stage := task.WorkflowTitle
	if stage == "" {
		stage = task.Workflow
	}
	active := false
	for _, step := range task.Steps {
		if step.Status == automation.StatusRunning {
			stage = step.Title
			active = true
			break
		}
	}
	if !active {
		problem := false
		for _, step := range task.Steps {
			if step.Status == automation.StatusFailed || step.Status == automation.StatusWaitingApproval {
				stage = step.Title
				problem = true
				break
			}
		}
		if !problem && len(task.Steps) > 0 {
			stage = task.Steps[len(task.Steps)-1].Title
		}
	}
	nodes := make([]TaskNode, 0, len(task.Steps))
	for index, step := range task.Steps {
		node := TaskNode{
			ID:    fmt.Sprintf("step-%d", index+1),
			Label: step.Title, State: localJobState(step.Status), Lane: "local",
		}
		if index > 0 {
			node.DependsOn = []string{fmt.Sprintf("step-%d", index)}
		}
		nodes = append(nodes, node)
	}
	evidence := make([]Evidence, 0, len(task.Evidence))
	for _, item := range task.Evidence {
		evidence = append(evidence, Evidence{
			Source: item.Label, Location: item.Detail, ObservedAt: item.At,
		})
	}
	lanes := []Lane{{
		Name: task.WorkflowTitle, Agent: "本地执行器", State: state, Activity: stage,
	}}
	if lanes[0].Name == "" {
		lanes[0].Name = "本地任务"
	}
	text := ""
	if task.Result != nil {
		text = task.Result.Text
	}
	completion := ""
	if state == contracts.JobSucceeded || state == contracts.JobFailed || state == contracts.JobCancelled {
		completion = "store"
	}
	return Task{
		ID: task.ID, SiteKey: task.SiteKey, Goal: task.Title, State: state, Stage: stage,
		Nodes: nodes, Lanes: lanes, Evidence: evidence, WaitReason: task.Error,
		Text: text, UpdatedAt: task.UpdatedAt, CompletionFrom: completion,
	}
}

// localJobState 把自动化状态映射为任务生命周期状态。
func localJobState(status automation.Status) contracts.JobState {
	switch status {
	case automation.StatusQueued:
		return contracts.JobReady
	case automation.StatusRunning:
		return contracts.JobRunning
	case automation.StatusComplete:
		return contracts.JobSucceeded
	case automation.StatusFailed:
		return contracts.JobFailed
	case automation.StatusWaitingApproval:
		return contracts.JobWaitingApproval
	default:
		return contracts.JobDraft
	}
}

// LocalApprovals 是桌面本地审批列表；当前自动化工作流不产生写审批。
type LocalApprovals struct{}

// ListApprovals 返回本地待审记录；没有本地审批流时为空而不是依赖缺失。
func (LocalApprovals) ListApprovals(context.Context, contracts.Scope) ([]Approval, error) {
	return nil, nil
}

// RemoveApproval 处理本地审批；没有记录时视为已处理。
func (LocalApprovals) RemoveApproval(context.Context, contracts.Scope, string) error {
	return nil
}

// LocalAuditSource 把本地自动化任务的完成状态作为操作审计。
type LocalAuditSource struct {
	Automation AutomationSource
}

// ListAudit 返回当前站点的本地任务审计，按更新时间倒序。
func (l LocalAuditSource) ListAudit(_ context.Context, _ contracts.Scope, siteKey string) ([]AuditEntry, LoadStatus, error) {
	if l.Automation == nil {
		return nil, StatusDependencyMissing, nil
	}
	tasks := l.Automation.List()
	type item struct {
		at    time.Time
		entry AuditEntry
	}
	items := make([]item, 0)
	for _, task := range tasks {
		if siteKey != "" && task.SiteKey != siteKey {
			continue
		}
		outcome := automationStatusLabel(task.Status)
		if task.Error != "" {
			outcome += "：" + task.Error
		}
		operation := task.WorkflowTitle
		if operation == "" {
			operation = task.Workflow
		}
		items = append(items, item{
			at: task.UpdatedAt,
			entry: AuditEntry{
				At: task.UpdatedAt.Format("2006-01-02 15:04"), Actor: "本地执行器",
				Operation: operation, Target: task.Title, Outcome: outcome,
			},
		})
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].at.After(items[j].at) })
	entries := make([]AuditEntry, 0, len(items))
	for _, item := range items {
		entries = append(entries, item.entry)
	}
	if len(entries) == 0 {
		return entries, StatusEmpty, nil
	}
	return entries, StatusReady, nil
}
