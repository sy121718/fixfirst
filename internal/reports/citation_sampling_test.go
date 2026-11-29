package reports

import (
	"math"
	"strings"
	"testing"
)

func TestWilsonIntervalHandCalculated(t *testing.T) {
	// z=1.959963984540054；3/5 与 8/10 的手算对拍。
	cases := []struct {
		cited, runs int
		wantLow     float64
		wantHigh    float64
	}{
		{3, 5, 0.230724, 0.882379},
		{8, 10, 0.490162, 0.943318},
		{0, 5, 0.0, 0.434482},
		{5, 5, 0.565518, 1.0},
	}
	for _, tc := range cases {
		low, high := WilsonInterval(tc.cited, tc.runs)
		if math.Abs(low-tc.wantLow) > 1e-5 || math.Abs(high-tc.wantHigh) > 1e-5 {
			t.Fatalf("Wilson(%d,%d) = %.6f..%.6f，期望 %.6f..%.6f",
				tc.cited, tc.runs, low, high, tc.wantLow, tc.wantHigh)
		}
	}
}

func TestWilsonIntervalZeroRuns(t *testing.T) {
	low, high := WilsonInterval(0, 0)
	if low != 0 || high != 0 {
		t.Fatalf("零次采样应返回 0..0: %v..%v", low, high)
	}
}

func TestCitationVerdicts(t *testing.T) {
	// <5 次 = too few runs。
	if got := CitationVerdict(4, 4); got != "too few runs" {
		t.Fatalf("4 次 = %q", got)
	}
	// 下界 >50% = most runs cited（8/10 下界 0.4868，不够；10/10 下界 0.722）。
	if got := CitationVerdict(10, 10); got != "cited in most runs" {
		t.Fatalf("10/10 = %q", got)
	}
	// 上界 <30% = rarely or never cited（0/10 上界 0.2775）。
	if got := CitationVerdict(0, 10); got != "rarely or never cited" {
		t.Fatalf("0/10 = %q", got)
	}
	// 中间 = inconsistent。
	if got := CitationVerdict(5, 10); got != "inconsistent" {
		t.Fatalf("5/10 = %q", got)
	}
}

func TestCitationSampleSummary(t *testing.T) {
	summary := SummarizeCitation(9, 10)
	if summary.Runs != 10 || summary.CitedRuns != 9 || math.Abs(summary.Rate-0.9) > 1e-9 {
		t.Fatalf("摘要不符: %+v", summary)
	}
	if summary.Verdict != "cited in most runs" || summary.Lower == 0 || summary.Upper == 0 {
		t.Fatalf("摘要区间与判定不符: %+v", summary)
	}
}

func intervalOf(cited, runs int) [2]float64 {
	low, high := WilsonInterval(cited, runs)
	return [2]float64{low, high}
}

func TestCitationIntervalsOverlapMeansNoProvenDifference(t *testing.T) {
	// 5/10 与 6/10 区间大量重叠，不能声称有差异。
	if !IntervalsOverlap(intervalOf(5, 10), intervalOf(6, 10)) {
		t.Fatal("重叠区间应判为无已证明差异")
	}
	// 0/10 与 10/10 区间不重叠，可判为有差异。
	if IntervalsOverlap(intervalOf(0, 10), intervalOf(10, 10)) {
		t.Fatal("不重叠区间不应判为重叠")
	}
}

func TestCitationSamplingCSV(t *testing.T) {
	csv := "date,engine,prompt,run,cited,mentioned,cited_domains,answer\n" +
		"2026-11-29,chatgpt,best seo tool,1,yes,yes,example.com;other.com,answer one\n" +
		"2026-11-29,chatgpt,best seo tool,2,no,yes,other.com,answer two\n"
	rows, err := ParseCitationCSV(strings.NewReader(csv))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("解析行数 = %d", len(rows))
	}
	if !rows[0].Cited || rows[1].Cited {
		t.Fatalf("cited 解析不符: %+v", rows)
	}
	if rows[0].Engine != "chatgpt" || rows[0].Prompt != "best seo tool" {
		t.Fatalf("CSV 字段解析不符: %+v", rows[0])
	}
}

// 边界：引用率只能来自真实记录，绝不输出估计/伪精确数字。
func TestCitationSamplingNeverEstimates(t *testing.T) {
	summary := SummarizeCitation(0, 0)
	if summary.Rate != 0 || summary.Verdict != "too few runs" || summary.Estimated {
		t.Fatalf("无记录时不得估算引用率: %+v", summary)
	}
}
