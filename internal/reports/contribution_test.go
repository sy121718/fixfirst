package reports

import (
	"math"
	"strings"
	"testing"
)

// gscRow 是构造测试明细行的助手；缺失指标不置位，以覆盖口径分支。
func gscRow(query, page, country, device string, clicks, impressions float64) GSCRow {
	return GSCRow{
		Query: query, Page: page, Country: country, Device: device,
		Clicks: clicks, Impressions: impressions,
		HasClicks: true, HasImpr: true,
	}
}

// TestContributionBreakdown 校验 Top5 涨跌、净变化、占已载入同向总变化比例与维度/指标切换。
func TestContributionBreakdown(t *testing.T) {
	// 跌幅：a=-8, b=-6, c=-4, d=-2, e=-1, z=-1（同向总跌幅 22）
	// 涨幅：p=+5, q=+3, r=+2, s=+1（同向总涨幅 11）
	// 净变化 = 11 - 22 = -11
	current := []GSCRow{
		gscRow("a", "/a", "US", "mobile", 4, 40),
		gscRow("b", "/b", "US", "mobile", 4, 40),
		gscRow("c", "/c", "DE", "desktop", 6, 60),
		gscRow("d", "/d", "DE", "tablet", 8, 80),
		gscRow("e", "/e", "FR", "mobile", 9, 90),
		gscRow("z", "/z", "FR", "mobile", 9, 90),
		gscRow("p", "/p", "US", "mobile", 15, 150),
		gscRow("q", "/q", "US", "desktop", 13, 130),
		gscRow("r", "/r", "DE", "desktop", 12, 120),
		gscRow("s", "/s", "DE", "mobile", 11, 110),
		gscRow("flat", "/flat", "US", "mobile", 10, 100),
	}
	previous := []GSCRow{
		gscRow("a", "/a", "US", "mobile", 12, 120),
		gscRow("b", "/b", "US", "mobile", 10, 100),
		gscRow("c", "/c", "DE", "desktop", 10, 100),
		gscRow("d", "/d", "DE", "tablet", 10, 100),
		gscRow("e", "/e", "FR", "mobile", 10, 100),
		gscRow("z", "/z", "FR", "mobile", 10, 100),
		gscRow("p", "/p", "US", "mobile", 10, 100),
		gscRow("q", "/q", "US", "desktop", 10, 100),
		gscRow("r", "/r", "DE", "desktop", 10, 100),
		gscRow("s", "/s", "DE", "mobile", 10, 100),
		gscRow("flat", "/flat", "US", "mobile", 10, 100),
	}

	got := ContributionBreakdown(current, previous, ContributionOptions{Dimension: ContributionByQuery, Metric: ContributionClicks})
	if got.Dimension != ContributionByQuery || got.Metric != ContributionClicks {
		t.Errorf("维度/指标回显不符: %+v", got)
	}
	if len(got.Down) != 5 || len(got.Up) != 4 {
		t.Fatalf("Top5 数量不符: down=%d up=%d", len(got.Down), len(got.Up))
	}
	if got.Down[0].Key != "a" || got.Down[0].Change != -8 || got.Down[0].Current != 4 || got.Down[0].Previous != 12 {
		t.Errorf("跌幅第一项不符: %+v", got.Down[0])
	}
	if got.Up[0].Key != "p" || got.Up[0].Change != 5 {
		t.Errorf("涨幅第一项不符: %+v", got.Up[0])
	}
	if got.NetChange != -11 {
		t.Errorf("净变化 = %v，期望 -11", got.NetChange)
	}
	if got.TotalDown != -22 || got.TotalUp != 11 {
		t.Errorf("同向总变化不符: down=%v up=%v", got.TotalDown, got.TotalUp)
	}
	if math.Abs(got.DownShareOfTotal-21.0/22.0) > 1e-12 {
		t.Errorf("跌幅占比 = %v，期望 %v", got.DownShareOfTotal, 21.0/22.0)
	}
	if got.UpShareOfTotal != 1 {
		t.Errorf("涨幅占比 = %v，期望 1", got.UpShareOfTotal)
	}
	for _, entry := range append(append([]ContributionEntry{}, got.Down...), got.Up...) {
		if entry.Share < 0 || entry.Share > 1 {
			t.Errorf("单项占比越界: %+v", entry)
		}
	}
	if sum := sumShares(got.Down); sum > 1 {
		t.Errorf("跌幅占比之和 = %v，应 ≤1", sum)
	}
	if !strings.Contains(got.Summary, "已载入") {
		t.Errorf("文案缺少「已载入」口径: %s", got.Summary)
	}
	if !strings.Contains(got.Summary, "前 5 个下跌项合计 -21") || !strings.Contains(got.Summary, "前 4 个上涨项合计 +11") {
		t.Errorf("文案缺少前五项/上涨项合计: %s", got.Summary)
	}
	if got.DefaultDimension != ContributionByQuery || got.TopN != 5 {
		t.Errorf("UI 接入元数据不符: %+v", got)
	}
}

func sumShares(entries []ContributionEntry) float64 {
	var total float64
	for _, entry := range entries {
		total += entry.Share
	}
	return total
}

// TestContributionDimensionAndMetric 验证维度与指标切换各自重算。
func TestContributionDimensionAndMetric(t *testing.T) {
	current := []GSCRow{
		gscRow("x", "/a", "US", "mobile", 2, 4),
		gscRow("y", "/a", "DE", "desktop", 3, 5),
		gscRow("z", "/b", "US", "mobile", 1, 2),
	}
	previous := []GSCRow{
		gscRow("x", "/a", "US", "mobile", 10, 40),
		gscRow("y", "/a", "DE", "desktop", 10, 50),
		gscRow("z", "/b", "US", "mobile", 10, 20),
	}
	cases := []struct {
		dimension string
		metric    string
		wantKey   string
		wantValue float64
	}{
		{ContributionByPage, ContributionClicks, "/a", -15},
		{ContributionByCountry, ContributionClicks, "US", -17},
		{ContributionByDevice, ContributionClicks, "mobile", -17},
		{ContributionByQuery, ContributionImpressions, "y", -45},
		{ContributionByPage, ContributionImpressions, "/a", -81},
	}
	for _, tc := range cases {
		t.Run(tc.dimension+"/"+tc.metric, func(t *testing.T) {
			got := ContributionBreakdown(current, previous, ContributionOptions{Dimension: tc.dimension, Metric: tc.metric})
			if len(got.Down) == 0 {
				t.Fatal("跌幅列表为空")
			}
			if got.Down[0].Key != tc.wantKey || got.Down[0].Change != tc.wantValue {
				t.Errorf("首项 = %+v，期望 key=%s change=%v", got.Down[0], tc.wantKey, tc.wantValue)
			}
		})
	}
}

// TestContributionMissingMetrics 校验缺失指标行按未提供处理，与 mainsecTotalsOf 同口径。
func TestContributionMissingMetrics(t *testing.T) {
	current := []GSCRow{
		{Query: "a", Clicks: 5, HasClicks: true}, // 展示缺失
		{Query: "b", Clicks: 5, HasClicks: true, Impressions: 10, HasImpr: true},
	}
	previous := []GSCRow{
		{Query: "a", Clicks: 10, HasClicks: true}, // 展示缺失
		{Query: "b", Clicks: 10, HasClicks: true, Impressions: 20, HasImpr: true},
	}
	clicks := ContributionBreakdown(current, previous, ContributionOptions{Dimension: ContributionByQuery, Metric: ContributionClicks})
	if len(clicks.Down) != 2 || clicks.TotalDown != -10 {
		t.Errorf("点击口径不符: %+v", clicks)
	}
	impr := ContributionBreakdown(current, previous, ContributionOptions{Dimension: ContributionByQuery, Metric: ContributionImpressions})
	if len(impr.Down) != 1 || impr.Down[0].Key != "b" || impr.TotalDown != -10 {
		t.Errorf("展示缺失行不应按 0 参与: %+v", impr)
	}
	if clicksClicks, clicksImpr, _, _, hasClicks, hasImpr := mainsecTotalsOf(current); clicksClicks != 10 || clicksImpr != 10 || !hasClicks || !hasImpr {
		t.Errorf("总计口径异常: %v %v %v %v", clicksClicks, clicksImpr, hasClicks, hasImpr)
	}
}

// TestContributionEmpty 校验空数据与零同向变化时显式返回零值，不产生 NaN。
func TestContributionEmpty(t *testing.T) {
	for _, tc := range []struct {
		name                      string
		current, previous         []GSCRow
		wantDown, wantUp, wantNet float64
	}{
		{"两期为空", nil, nil, 0, 0, 0},
		{"当期为空按 0 计", nil, []GSCRow{gscRow("a", "/a", "US", "mobile", 10, 100)}, -10, 0, -10},
		{"上期为空按 0 计", []GSCRow{gscRow("a", "/a", "US", "mobile", 10, 100)}, nil, 0, 10, 10},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := ContributionBreakdown(tc.current, tc.previous, ContributionOptions{})
			if got.NetChange != tc.wantNet || got.TotalDown != tc.wantDown || got.TotalUp != tc.wantUp {
				t.Errorf("单期缺失应按 0 计，结果不符: %+v", got)
			}
			if tc.wantDown == 0 && tc.wantUp == 0 && (got.DownShareOfTotal != 0 || got.UpShareOfTotal != 0 || len(got.Down) != 0 || len(got.Up) != 0) {
				t.Errorf("两期为空应有零值: %+v", got)
			}
		})
	}
	// 同向总变化为 0 时占比必须为 0，不得出现除零。
	same := []GSCRow{gscRow("a", "/a", "US", "mobile", 10, 100)}
	got := ContributionBreakdown(same, same, ContributionOptions{})
	if got.DownShareOfTotal != 0 || got.UpShareOfTotal != 0 || len(got.Down) != 0 || len(got.Up) != 0 {
		t.Errorf("零变化占比应为 0: %+v", got)
	}
}

// TestContributionInvalidOptions 校验非法维度/指标显式失败。
func TestContributionInvalidOptions(t *testing.T) {
	for _, tc := range []ContributionOptions{
		{Dimension: "engine"},
		{Metric: "ctr"},
	} {
		if _, err := ContributionBreakdownChecked(nil, nil, tc); err == nil {
			t.Errorf("非法选项应返回错误: %+v", tc)
		}
	}
}
