package automation

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"mygo-seo/internal/contracts"
)

// fakeRunner 返回固定报告结果。
type fakeRunner struct {
	result contracts.Result
	err    error
	last   contracts.Request
}

func (f *fakeRunner) RunReport(_ context.Context, req contracts.Request) (contracts.Result, error) {
	f.last = req
	return f.result, f.err
}

func testSite() Site {
	return Site{
		Key: "https://demo.example/", Domain: "https://demo.example/", Label: "演示站点",
		Scope: contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 7, SiteID: 1},
	}
}

// TestTaskRunsAndPersists 验证任务会执行报告、记录步骤与证据，并持久化。
func TestTaskRunsAndPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tasks.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	runner := &fakeRunner{result: contracts.Result{
		Status:   contracts.StatusComplete,
		Data:     []byte(`{"rows":[]}`),
		Warnings: []string{"演示警告"},
	}}
	service := NewService(store, runner)
	done := make(chan Task, 8)
	service.SetOnChange(func() {
		for _, task := range service.List() {
			if task.Status == StatusComplete || task.Status == StatusFailed {
				select {
				case done <- task:
				default:
				}
			}
		}
	})
	task, err := service.Start(context.Background(), testSite(), "daily-opportunities")
	if err != nil {
		t.Fatal(err)
	}
	select {
	case final := <-done:
		if final.Status != StatusComplete {
			t.Fatalf("任务状态 = %s，期望 complete", final.Status)
		}
		if final.Result == nil || len(final.Evidence) < 2 {
			t.Fatalf("任务缺少结果或证据: %+v", final)
		}
		if final.Steps[0].Status != StatusComplete || final.Steps[2].Status != StatusComplete {
			t.Fatalf("步骤未完成: %+v", final.Steps)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("任务未在时限内完成")
	}
	if runner.last.Operation != "report.quick-wins" {
		t.Fatalf("执行操作 = %q，期望 report.quick-wins", runner.last.Operation)
	}
	if runner.last.Scope != testSite().Scope {
		t.Fatalf("作用域 = %+v", runner.last.Scope)
	}

	reopened, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	tasks := reopened.List()
	if len(tasks) != 1 || tasks[0].ID != task.ID {
		t.Fatalf("任务未持久化: %+v", tasks)
	}
}

// TestTaskFailureIsRecorded 验证报告错误会落成失败任务。
func TestTaskFailureIsRecorded(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "tasks.json"))
	if err != nil {
		t.Fatal(err)
	}
	runner := &fakeRunner{err: errors.New("网络失败")}
	service := NewService(store, runner)
	done := make(chan struct{}, 4)
	service.SetOnChange(func() {
		select {
		case done <- struct{}{}:
		default:
		}
	})
	task, err := service.Start(context.Background(), testSite(), "index-health")
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.After(3 * time.Second)
	for {
		select {
		case <-done:
			current, ok := service.Get(task.ID)
			if ok && current.Status == StatusFailed {
				if current.Error != "网络失败" {
					t.Fatalf("错误 = %q", current.Error)
				}
				return
			}
		case <-deadline:
			t.Fatal("失败任务未在时限内记录")
		}
	}
}
