package ui

import (
	"testing"
	"time"

	"mygo-seo/internal/automation"
	"mygo-seo/internal/contracts"
	"mygo-seo/internal/dashboard"
)

func TestSplitCommandArgs(t *testing.T) {
	args := splitCommandArgs(`report --section quick-wins --params '{"site":"demo.example"}' --json`)
	want := []string{"report", "--section", "quick-wins", "--params", `{"site":"demo.example"}`, "--json"}
	if len(args) != len(want) {
		t.Fatalf("args = %#v", args)
	}
	for i := range want {
		if args[i] != want[i] {
			t.Fatalf("args[%d] = %q，期望 %q", i, args[i], want[i])
		}
	}
}

func TestAlertsDeriveFromTaskAndData(t *testing.T) {
	now := time.Now()
	tasks := []automation.Task{
		{ID: "a", Title: "失败任务", SiteLabel: "站点 A", Status: automation.StatusFailed,
			Error: "网络失败", UpdatedAt: now},
		{ID: "b", Title: "警告任务", SiteLabel: "站点 A", Status: automation.StatusComplete,
			UpdatedAt: now.Add(-time.Minute), Result: &contracts.Result{
				Status: contracts.StatusPartial, Warnings: []string{"GA4 未连接"},
			}},
	}
	items := deriveAlerts(tasks)
	if len(items) != 2 || items[0].Severity != "error" || items[1].Severity != "warning" {
		t.Fatalf("任务警报 = %+v", items)
	}
	overview := &dashboard.Overview{
		Site: dashboard.Site{Label: "站点 A"}, LoadedAt: now,
		Search:   dashboard.SearchTotals{Clicks: 50, Position: 10},
		Previous: dashboard.SearchTotals{Clicks: 100, Position: 8},
	}
	dataItems := deriveDataAlerts(overview)
	if len(dataItems) < 2 {
		t.Fatalf("数据警报 = %+v", dataItems)
	}
	found := false
	for _, item := range dataItems {
		if item.Title == "点击次数异常" {
			found = true
		}
	}
	if !found {
		t.Fatalf("缺少点击下降警报: %+v", dataItems)
	}
}
