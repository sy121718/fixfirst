package main

import (
	"context"
	"testing"

	"mygo-seo/internal/automation"
	"mygo-seo/internal/contracts"
	appui "mygo-seo/internal/ui"
)

type testSiteSource struct{ sites []appui.Site }

func (s testSiteSource) ListSites(context.Context) ([]appui.Site, appui.LoadStatus, error) {
	return s.sites, appui.StatusReady, nil
}

// TestDesktopContentSourceScope 确保内容源只返回当前站点的内容相关工作项，
// 且不把未实现的 writer/auditor 状态伪造成已完成。
func TestDesktopContentSourceScope(t *testing.T) {
	store, err := automation.OpenStore(t.TempDir() + "/tasks.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range []automation.Task{
		{ID: "1", SiteKey: "https://a.example/", Workflow: "content-decay", Title: "内容衰减检查"},
		{ID: "2", SiteKey: "https://b.example/", Workflow: "content-decay", Title: "其他站点"},
		{ID: "3", SiteKey: "https://a.example/", Workflow: "daily-opportunities", Title: "机会检查"},
	} {
		if _, err := store.Create(task); err != nil {
			t.Fatal(err)
		}
	}
	src := DesktopContentSource{
		Tasks: store,
		Sites: testSiteSource{sites: []appui.Site{
			{ID: 2, WorkspaceID: 1, Key: "https://a.example/"},
		}},
	}
	items, status, err := src.ListContent(context.Background(), contracts.Scope{
		Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 2,
	})
	if err != nil || status != appui.StatusReady {
		t.Fatalf("ListContent = %s, %v", status, err)
	}
	if len(items) != 1 || items[0].ID != "1" {
		t.Fatalf("应按站点与工作流过滤内容工作项，得到 %+v", items)
	}
	if items[0].WriterState != "not_available" || items[0].PublishState != "not_available" {
		t.Fatalf("未实现的阶段应显式标注不可用，得到 %+v", items[0])
	}
}

// TestDesktopTaskController 确保任务控制走本地任务存储的 Update，
// 不存在的任务显式失败。
func TestDesktopTaskController(t *testing.T) {
	store, err := automation.OpenStore(t.TempDir() + "/tasks.json")
	if err != nil {
		t.Fatal(err)
	}
	task, err := store.Create(automation.Task{ID: "t1", SiteKey: "https://a.example/", Title: "任务", Status: automation.StatusRunning})
	if err != nil {
		t.Fatal(err)
	}
	ctl := DesktopTaskController{Store: store}
	if err := ctl.PauseTask(context.Background(), contracts.Scope{}, task.ID); err != nil {
		t.Fatalf("PauseTask 失败: %v", err)
	}
	got, ok := store.Get(task.ID)
	if !ok || got.Status != "paused" {
		t.Fatalf("暂停后状态 = %s（存在=%v），期望 paused", got.Status, ok)
	}
	if err := ctl.ResumeTask(context.Background(), contracts.Scope{}, task.ID); err != nil {
		t.Fatalf("ResumeTask 失败: %v", err)
	}
	if err := ctl.CancelTask(context.Background(), contracts.Scope{}, task.ID); err != nil {
		t.Fatalf("CancelTask 失败: %v", err)
	}
	got, _ = store.Get(task.ID)
	if got.Status != automation.StatusFailed {
		t.Fatalf("取消后状态 = %s，期望 failed", got.Status)
	}
	if err := ctl.PauseTask(context.Background(), contracts.Scope{}, "missing"); err == nil {
		t.Fatal("不存在的任务应报错")
	}
}
