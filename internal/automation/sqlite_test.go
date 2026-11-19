package automation

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"mygo-seo/internal/localdb"
)

func TestSQLiteStoreAndMigration(t *testing.T) {
	dir := t.TempDir()
	db, err := localdb.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	legacy := filepath.Join(dir, "automation-tasks.json")
	payload := struct {
		Tasks     []Task     `json:"tasks"`
		Schedules []Schedule `json:"schedules"`
	}{
		Tasks: []Task{{ID: "old-task", Title: "旧任务", Status: StatusComplete,
			CreatedAt: time.Now().Add(-time.Hour), UpdatedAt: time.Now().Add(-time.Hour)}},
		Schedules: []Schedule{{ID: "old-plan", WorkflowID: "index-health",
			Frequency: "daily", Hour: 9, Enabled: true, NextRun: time.Now().Add(time.Hour)}},
	}
	raw, _ := json.Marshal(payload)
	if err := os.WriteFile(legacy, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := OpenSQLite(db, legacy)
	if err != nil {
		t.Fatal(err)
	}
	if tasks := store.List(); len(tasks) != 1 || tasks[0].ID != "old-task" {
		t.Fatalf("旧任务导入失败: %+v", tasks)
	}
	if schedules := store.ListSchedules(); len(schedules) != 1 || schedules[0].ID != "old-plan" {
		t.Fatalf("旧计划导入失败: %+v", schedules)
	}
	task, err := store.Create(Task{Title: "新任务", Status: StatusQueued})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := store.Get(task.ID); !ok {
		t.Fatal("新任务未持久化")
	}
	updated, ok := store.Update(task.ID, func(task *Task) { task.Status = StatusRunning })
	if !ok || updated.Status != StatusRunning {
		t.Fatalf("任务更新失败: %+v", updated)
	}
	if len(store.List()) != 2 {
		t.Fatalf("任务数量错误: %d", len(store.List()))
	}
	plan, err := store.AddSchedule(Schedule{WorkflowID: "index-health", Frequency: "daily", Hour: 0, Minute: 0}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !store.ToggleSchedule(plan.ID, false, time.Now()) {
		t.Fatal("暂停计划失败")
	}
	if due := store.DueSchedules(time.Now().Add(48 * time.Hour)); len(due) != 1 {
		// 只有旧计划仍启用。
		t.Fatalf("到期计划数 = %d", len(due))
	}
}
