package ui

import (
	"testing"

	"mygo-seo/internal/dashboard"
	"mygo-seo/internal/providers"
)

func TestComparePlotMatchesNilOverviewStateDoesNotPanic(t *testing.T) {
	sites := []Site{
		{Key: "site-a", Label: "a.example"},
		{Key: "site-b", Label: "b.example"},
	}
	ovA := &dashboard.Overview{
		Range: providers.DateRange{
			StartDate: "2026-11-01",
			EndDate:   "2026-11-03",
		},
		Daily: []dashboard.DayPoint{
			{Date: "2026-11-01", Clicks: 10},
			{Date: "2026-11-02", Clicks: 15},
			{Date: "2026-11-03", Clicks: 20},
		},
	}
	states := map[string]compareOverviewState{
		"site-a": {Overview: ovA},
		"site-b": {Overview: nil, Loading: true},
	}

	comparePlotCacheMu.Lock()
	comparePlotCache = nil
	comparePlotCacheMu.Unlock()

	first := comparePlotFor(sites, states, 0)
	if first == nil || len(first.series) != 1 {
		t.Fatalf("expected 1 series when second site overview is nil, got %+v", first)
	}

	// Second call hits cached.matches(...) while site-b still has Overview == nil.
	second := comparePlotFor(sites, states, 0)
	if second != first {
		t.Fatalf("expected cached comparePlot to be reused when state unchanged")
	}

	// Once site-b finishes loading, cache must invalidate and include both series.
	ovB := &dashboard.Overview{
		Range: ovA.Range,
		Daily: []dashboard.DayPoint{
			{Date: "2026-11-01", Clicks: 5},
			{Date: "2026-11-02", Clicks: 8},
			{Date: "2026-11-03", Clicks: 12},
		},
	}
	states["site-b"] = compareOverviewState{Overview: ovB}
	third := comparePlotFor(sites, states, 0)
	if third == nil || len(third.series) != 2 {
		t.Fatalf("expected 2 series after second site loads, got %+v", third)
	}
}
