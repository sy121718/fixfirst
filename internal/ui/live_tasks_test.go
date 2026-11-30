package ui

import (
	"context"
	"testing"
	"time"

	"mygo-seo/internal/automation"
	"mygo-seo/internal/contracts"
)

type fakeLocalAutomation struct {
	tasks []automation.Task
}

func (f *fakeLocalAutomation) Presets() []automation.Workflow { return nil }
func (f *fakeLocalAutomation) List() []automation.Task {
	return append([]automation.Task(nil), f.tasks...)
}
func (f *fakeLocalAutomation) ListForSite(siteKey string) []automation.Task {
	var out []automation.Task
	for _, task := range f.tasks {
		if task.SiteKey == siteKey {
			out = append(out, task)
		}
	}
	return out
}
func (f *fakeLocalAutomation) Get(id string) (automation.Task, bool) {
	for _, task := range f.tasks {
		if task.ID == id {
			return task, true
		}
	}
	return automation.Task{}, false
}
func (f *fakeLocalAutomation) Start(context.Context, Site, string) (automation.Task, error) {
	return automation.Task{}, nil
}
func (f *fakeLocalAutomation) SetOnChange(func())                   {}
func (f *fakeLocalAutomation) ListSchedules() []automation.Schedule { return nil }
func (f *fakeLocalAutomation) AddSchedule(Site, string, string, int, int) error {
	return nil
}
func (f *fakeLocalAutomation) ToggleSchedule(string, bool) {}
func (f *fakeLocalAutomation) EnsureScheduler()            {}
func (f *fakeLocalAutomation) StopScheduler()              {}

func TestLocalTaskCenterMapsAutomationTask(t *testing.T) {
	now := time.Now().UTC()
	fake := &fakeLocalAutomation{tasks: []automation.Task{{
		ID: "task-1", SiteKey: "https://a.example/", Title: "每日检查",
		WorkflowTitle: "每日搜索机会检查", Status: automation.StatusComplete,
		CreatedAt: now.Add(-time.Minute), UpdatedAt: now,
		Steps: []automation.Step{
			{Title: "读取 GSC", Status: automation.StatusComplete, UpdatedAt: now.Add(-time.Minute)},
			{Title: "生成报告", Status: automation.StatusComplete, UpdatedAt: now},
		},
		Evidence: []automation.Evidence{{Label: "报告", Detail: "quick-wins", At: now}},
	}}}
	center := LocalTaskCenter{Automation: fake}
	tasks, status, err := center.ListTasks(context.Background(), contracts.Scope{})
	if err != nil || status != StatusReady || len(tasks) != 1 {
		t.Fatalf("ListTasks: tasks=%d status=%s err=%v", len(tasks), status, err)
	}
	task := tasks[0]
	if task.SiteKey != "https://a.example/" || task.State != contracts.JobSucceeded {
		t.Fatalf("任务映射错误: %+v", task)
	}
	if len(task.Nodes) != 2 || len(task.Evidence) != 1 || task.CompletionFrom != "store" {
		t.Fatalf("步骤/证据映射错误: %+v", task)
	}
	events, err := center.ReadEvents(context.Background(), contracts.Scope{}, "task-1", 0)
	if err != nil || len(events) < 4 {
		t.Fatalf("事件派生: %d %v", len(events), err)
	}
	after, err := center.ReadEvents(context.Background(), contracts.Scope{}, "task-1", events[1].Seq)
	if err != nil || len(after) != len(events)-2 {
		t.Fatalf("事件游标过滤: %d %v", len(after), err)
	}

	audit := LocalAuditSource{Automation: fake}
	entries, auditStatus, err := audit.ListAudit(context.Background(), contracts.Scope{}, "https://a.example/")
	if err != nil || auditStatus != StatusReady || len(entries) != 1 {
		t.Fatalf("本地审计: %+v %s %v", entries, auditStatus, err)
	}
	other, otherStatus, err := audit.ListAudit(context.Background(), contracts.Scope{}, "https://b.example/")
	if err != nil || otherStatus != StatusEmpty || len(other) != 0 {
		t.Fatalf("跨站审计隔离: %+v %s %v", other, otherStatus, err)
	}
}
