package reports

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"

	"mygo-seo/internal/contracts"
)

// changeImpactGSC 用按日期的 GSC 行模拟改动前后的点击与展示。
func changeImpactGSC(rows []GSCRow) func(context.Context, contracts.Scope, GSCQuery) (GSCData, error) {
	return func(_ context.Context, _ contracts.Scope, query GSCQuery) (GSCData, error) {
		var out []GSCRow
		for _, row := range rows {
			if row.Date >= query.StartDate && row.Date <= query.EndDate {
				out = append(out, row)
			}
		}
		return GSCData{Rows: out, Status: contracts.StatusComplete, StartDate: query.StartDate, EndDate: query.EndDate}, nil
	}
}

func changeImpactRow(date, page string, clicks, impressions float64) GSCRow {
	return GSCRow{Date: date, Page: page, Clicks: clicks, Impressions: impressions,
		CTR: clicks / impressions, HasClicks: true, HasImpr: true, HasCTR: true}
}

// 无 GSC 依赖时显式 dependency_missing，不伪造数字。
func TestChangeImpactMissingGSC(t *testing.T) {
	svc := NewService(DataDeps{})
	result, err := svc.ChangeImpact(context.Background(), contracts.Scope{}, json.RawMessage(`{"site":"s","date":"2026-11-20"}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != contracts.StatusDependencyMissing {
		t.Fatalf("状态 = %s，期望 dependency_missing", result.Status)
	}
}

// 7/14/28 天窗口按改动日期切分，URL 精确过滤，CTR 由原始点击与展示计算。
func TestChangeImpactWindowsAndPageFilter(t *testing.T) {
	page := "https://demo-a.example/guide"
	rows := []GSCRow{
		// before 7 天：11/13..11/19 共 30 点击、2000 展示（1.5% CTR）。
		changeImpactRow("2026-11-13", page, 10, 1000),
		changeImpactRow("2026-11-14", page, 5, 200),
		changeImpactRow("2026-11-15", page, 5, 200),
		changeImpactRow("2026-11-16", page, 5, 200),
		changeImpactRow("2026-11-17", page, 2, 200),
		changeImpactRow("2026-11-18", page, 2, 100),
		changeImpactRow("2026-11-19", page, 1, 100),
		changeImpactRow("2026-11-13", "https://demo-a.example/other", 999, 9999),
		// after 7 天：11/20..11/26 共 70 点击、2000 展示（3.5% CTR）。
		changeImpactRow("2026-11-20", page, 30, 1000),
		changeImpactRow("2026-11-21", page, 10, 200),
		changeImpactRow("2026-11-22", page, 10, 200),
		changeImpactRow("2026-11-23", page, 10, 200),
		changeImpactRow("2026-11-24", page, 5, 200),
		changeImpactRow("2026-11-25", page, 3, 100),
		changeImpactRow("2026-11-26", page, 2, 100),
		changeImpactRow("2026-11-26", "https://demo-a.example/other", 888, 8888),
	}
	svc := NewService(DataDeps{
		GSC: changeImpactGSC(rows),
		Now: func() time.Time { return time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC) },
	})
	result, err := svc.ChangeImpact(context.Background(), contracts.Scope{},
		json.RawMessage(`{"site":"s","date":"2026-11-20","url":"`+page+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != contracts.StatusComplete {
		t.Fatalf("状态 = %s", result.Status)
	}
	var data changeImpactData
	if err := json.Unmarshal(result.Data, &data); err != nil {
		t.Fatal(err)
	}
	if len(data.Windows) != 3 {
		t.Fatalf("窗口数 = %d，期望 3", len(data.Windows))
	}
	// 7 天：before=11/13..11/19 共 30 点击、2000 展示；after=11/20..11/26 共 70 点击、2000 展示。
	w := data.Windows[0]
	if w.Days != 7 || w.Before.Start != "2026-11-13" || w.Before.End != "2026-11-19" || w.After.Start != "2026-11-20" || w.After.End != "2026-11-26" {
		t.Fatalf("7 天窗口错误：%+v", w)
	}
	if w.Before.Clicks != 30 || w.Before.Impressions != 2000 || math.Abs(w.Before.CTR-1.5) > 1e-9 {
		t.Fatalf("7 天前窗口指标错误：%+v", w.Before)
	}
	if w.After.Clicks != 70 || w.After.Impressions != 2000 || math.Abs(w.After.CTR-3.5) > 1e-9 || !w.Complete {
		t.Fatalf("7 天后窗口指标错误：%+v", w.After)
	}
	if data.Summary == "" || !containsAll(result.Warnings, "时间相关") {
		t.Fatalf("缺少因果声明：summary=%q warnings=%v", data.Summary, result.Warnings)
	}
}

// 数据不足时只展示已有天数，complete=false，不补零、不下结论。
func TestChangeImpactIncompleteWindow(t *testing.T) {
	page := "https://demo-a.example/blog/a"
	rows := []GSCRow{changeImpactRow("2026-11-18", page, 5, 500), changeImpactRow("2026-11-21", page, 9, 600)}
	svc := NewService(DataDeps{
		GSC: changeImpactGSC(rows),
		Now: func() time.Time { return time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC) },
	})
	result, err := svc.ChangeImpact(context.Background(), contracts.Scope{},
		json.RawMessage(`{"site":"s","date":"2026-11-20","url":"`+page+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	var data changeImpactData
	if err := json.Unmarshal(result.Data, &data); err != nil {
		t.Fatal(err)
	}
	if len(data.Windows) != 3 {
		t.Fatalf("窗口数 = %d", len(data.Windows))
	}
	w := data.Windows[0]
	if w.After.Days != 1 || w.Complete {
		t.Fatalf("不完整窗口应如实显示 1 天且 complete=false：%+v", w.After)
	}
	if w.After.Clicks != 9 || w.Before.Clicks != 5 {
		t.Fatalf("缺失日不得补零：%+v", w)
	}
}

// 缺字段的行不能当成 0 混入合计。
func TestChangeImpactSkipsRowsWithoutMetrics(t *testing.T) {
	page := "https://demo-a.example/guide"
	rows := []GSCRow{
		{Date: "2026-11-19", Page: page, HasClicks: false, HasImpr: false},
		changeImpactRow("2026-11-21", page, 7, 700),
	}
	svc := NewService(DataDeps{
		GSC: changeImpactGSC(rows),
		Now: func() time.Time { return time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC) },
	})
	result, err := svc.ChangeImpact(context.Background(), contracts.Scope{},
		json.RawMessage(`{"site":"s","date":"2026-11-20","url":"`+page+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	var data changeImpactData
	if err := json.Unmarshal(result.Data, &data); err != nil {
		t.Fatal(err)
	}
	if data.Windows[0].Before.Days != 0 || data.Windows[0].Before.HasData {
		t.Fatalf("无指标的行不应计为有数据：%+v", data.Windows[0].Before)
	}
}

func containsAll(warnings []string, text string) bool {
	for _, warning := range warnings {
		if strings.Contains(warning, text) {
			return true
		}
	}
	return false
}
