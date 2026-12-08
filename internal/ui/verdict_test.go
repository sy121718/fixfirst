package ui

import (
	"strings"
	"testing"

	"mygo-seo/internal/providers"

	"mygo-seo/internal/dashboard"
)

func TestBuildOverviewVerdictStatesFactsOnly(t *testing.T) {
	o := &dashboard.Overview{
		Status:   "complete",
		Search:   dashboard.SearchTotals{Clicks: 80, Impressions: 2000, CTR: 4.0, Position: 8.5},
		Previous: dashboard.SearchTotals{Clicks: 100},
		Range:    providers.DateRange{StartDate: "2026-11-02", EndDate: "2026-11-29"},
		Pages: []dashboard.PageRow{
			{Page: "/a", Clicks: 30}, {Page: "/b", Clicks: 20}, {Page: "/c", Clicks: 10},
		},
	}
	v := buildOverviewVerdict(o)
	if v.Unknown {
		t.Fatal("完整数据不应标未知")
	}
	if !strings.Contains(v.Headline, "−20") || !strings.Contains(v.Headline, "-20.0%") {
		t.Fatalf("结论 = %q", v.Headline)
	}
	if len(v.Worst) != 3 || v.Worst[0].Page != "/a" {
		t.Fatalf("重点页面 = %+v", v.Worst)
	}
	if !strings.Contains(v.Detail, "2026-11-29") {
		t.Fatalf("缺少数据日期：%q", v.Detail)
	}
	// 结论不得出现原因猜测。
	for _, word := range []string{"因为", "原因", "建议", "应该"} {
		if strings.Contains(v.Headline+v.Detail, word) {
			t.Fatalf("结论含建议或猜测：%q", word)
		}
	}
}

func TestBuildOverviewVerdictMissingData(t *testing.T) {
	v := buildOverviewVerdict(nil)
	if !v.Unknown || !strings.Contains(v.Headline, "尚未就绪") {
		t.Fatalf("缺失数据结论 = %+v", v)
	}
}
