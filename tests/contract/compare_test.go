package contract_test

import (
	"encoding/json"
	"testing"

	"mygo-seo/internal/reports"
)

// TestReportComparator 验证报告差分的浮点容差、时间归一化与排序规则。
func TestReportComparator(t *testing.T) {
	opts := reports.CompareOptions{
		FloatTolerance: 0.001,
		NormalizeTimes: true,
		SortArraysBy:   map[string]string{"items": "url"},
	}
	want := json.RawMessage(`{
		"total": 1.2345,
		"observedAt": "2026-11-19T10:00:00+08:00",
		"items": [
			{"url": "https://example.com/b", "clicks": 2},
			{"url": "https://example.com/a", "clicks": 1}
		]
	}`)
	got := json.RawMessage(`{
		"total": 1.2349,
		"observedAt": "2026-11-19T02:00:00Z",
		"items": [
			{"url": "https://example.com/a", "clicks": 1},
			{"url": "https://example.com/b", "clicks": 2}
		]
	}`)
	if err := reports.CompareJSON(want, got, opts); err != nil {
		t.Fatalf("等价报告被判为不一致: %v", err)
	}

	if err := reports.CompareJSON(want, json.RawMessage(`{
		"total": 1.3,
		"observedAt": "2026-11-19T10:00:00+08:00",
		"items": []
	}`), opts); err == nil {
		t.Fatalf("超出容差的数字应判为不一致")
	}
	if err := reports.CompareJSON(want, json.RawMessage(`{
		"total": 1.2345,
		"observedAt": "2026-11-19T02:00:00Z",
		"items": [{"url": "https://example.com/a", "clicks": 1}],
		"extra": true
	}`), opts); err == nil {
		t.Fatalf("缺少数组项或额外字段应失败")
	}

	unsortedWanted := json.RawMessage(`{"items":[{"url":"b"},{"url":"a"}]}`)
	unsortedGot := json.RawMessage(`{"items":[{"url":"a"},{"url":"b"}]}`)
	if err := reports.CompareJSON(unsortedWanted, unsortedGot, reports.CompareOptions{
		SortArraysBy: map[string]string{"items": "url"},
	}); err != nil {
		t.Fatalf("按 key 排序后应相等: %v", err)
	}
	if err := reports.CompareJSON(unsortedWanted, unsortedGot, reports.CompareOptions{}); err == nil {
		t.Fatalf("未配置排序时应保留顺序差异")
	}
}
