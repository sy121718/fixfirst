package reports

import (
	"testing"
	"time"
)

func TestIndexConservationToleranceAndFreshness(t *testing.T) {
	// 1. 大站差 1 条（1671 vs 1670，容差 ceil(1670*0.01)=17）应在容差内通过
	snap := IndexSnapshot{
		Available:  true,
		Indexed:    82,
		NotIndexed: 1670,
		Total:      1752,
		Reasons: map[string]int{
			"Crawled - currently not indexed": 1000,
			"Excluded by noindex tag":         671,
		},
		ReportDate: "2026-12-10",
		ObservedAt: time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC),
	}
	if !EvaluateIndexConservation(&snap) {
		t.Fatalf("容差内应守恒通过: delta=%d tolerance=%d", snap.UnexplainedDelta, snap.DeltaTolerance)
	}
	if snap.DeltaTolerance != 17 || snap.UnexplainedDelta != 1 || snap.ReasonsTotal != 1671 {
		t.Fatalf("守恒计算异常: %+v", snap)
	}

	// 2. 超出容差应判不守恒
	bad := snap
	bad.Reasons = map[string]int{"Crawled": 1600}
	if EvaluateIndexConservation(&bad) {
		t.Fatalf("超出容差不应通过守恒: delta=%d tolerance=%d", bad.UnexplainedDelta, bad.DeltaTolerance)
	}

	// 3. 7 天保鲜期校验
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	fresh := ComputeIndexFreshness(snap, now)
	if fresh.Stale || !fresh.Reused || fresh.AgeDays != 2 || fresh.AsOfDate != "2026-12-10" {
		t.Fatalf("保鲜期计算异常: %+v", fresh)
	}
	staleSnap := snap
	staleSnap.ReportDate = "2026-12-01"
	stale := ComputeIndexFreshness(staleSnap, now)
	if !stale.Stale || stale.AgeDays != 11 {
		t.Fatalf("超过 7 天应标记 stale: %+v", stale)
	}
}
