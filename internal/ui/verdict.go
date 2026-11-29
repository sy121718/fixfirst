package ui

import (
	"fmt"
	"sort"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/dashboard"
)

// overviewVerdict 是首屏的一句话结论：先说涨跌，再给可点击的下跌页面。
// 只陈述数字与日期，不替用户下结论、不猜原因。
type overviewVerdict struct {
	Headline string
	Detail   string
	Worst    []dashboard.PageRow
	Unknown  bool
}

// buildOverviewVerdict 从已加载的概览数据生成结论，数据缺失时显式标 Unknown。
func buildOverviewVerdict(o *dashboard.Overview) overviewVerdict {
	if o == nil || o.Status != "complete" {
		return overviewVerdict{Unknown: true, Headline: "本期数据尚未就绪", Detail: "等数据加载完成后再给结论，不用空数据冒充。"}
	}
	change := o.Search.Clicks - o.Previous.Clicks
	pct := 0.0
	if o.Previous.Clicks > 0 {
		pct = change / o.Previous.Clicks * 100
	}
	headline := fmt.Sprintf("点击 %s%.0f（%+.1f%%）", signSymbol(change), abs(change), pct)
	if change == 0 {
		headline = fmt.Sprintf("点击持平 %.0f", o.Search.Clicks)
	}
	// 点击最高的三个页面作为直达入口；不称其为"跌幅最大"，因为没有上期行级数据。
	pages := append([]dashboard.PageRow(nil), o.Pages...)
	sort.Slice(pages, func(i, j int) bool { return pages[i].Clicks > pages[j].Clicks })
	worst := make([]dashboard.PageRow, 0, 3)
	for _, page := range pages {
		if page.Page == "" {
			continue
		}
		worst = append(worst, page)
		if len(worst) == 3 {
			break
		}
	}
	detail := fmt.Sprintf("展示 %.0f · CTR %.1f%% · 排名 %.1f · 数据截至 %s",
		o.Search.Impressions, o.Search.CTR, o.Search.Position, o.Range.EndDate)
	return overviewVerdict{Headline: headline, Detail: detail, Worst: worst}
}

func signSymbol(v float64) string {
	if v < 0 {
		return "−"
	}
	if v > 0 {
		return "+"
	}
	return ""
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

// renderVerdict 绘制首屏结论卡：一句话 + 三个跌幅页面直达。
func renderVerdict(c *ui.Context, t *ui.Theme, verdict overviewVerdict) {
	uiCard(c, t, func() {
		ui.Text(c, "本期结论").FontSize(13).FontWeight(600).TextColor(t.TextMuted)
		if verdict.Unknown {
			ui.Text(c, verdict.Headline).FontSize(17).FontWeight(600)
			ui.Text(c, verdict.Detail).FontSize(12).TextColor(t.TextMuted)
			return
		}
		ui.Text(c, verdict.Headline).FontSize(22).FontWeight(700)
		ui.Text(c, verdict.Detail).FontSize(12).TextColor(t.TextMuted)
		if len(verdict.Worst) > 0 {
			ui.Text(c, "点击最高的页面").FontSize(12).FontWeight(600)
			for _, page := range verdict.Worst {
				ui.Text(c, "· "+page.Page).FontSize(12).TextColor(t.TextMuted)
			}
		}
	})
}
