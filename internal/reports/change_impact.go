package reports

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"mygo-seo/internal/contracts"
)

// changeImpactWindows 是默认对比窗口天数。改动记录与效果回看复用同一组口径。
var changeImpactWindows = []int{7, 14, 28}

// changeImpactMetrics 是一段窗口内的原始指标；未采集的字段不补零。
type changeImpactMetrics struct {
	Start       string  `json:"start"`
	End         string  `json:"end"`
	Days        int     `json:"days"`
	Clicks      float64 `json:"clicks"`
	Impressions float64 `json:"impressions"`
	CTR         float64 `json:"ctr"`
	HasData     bool    `json:"hasData"`
}

// changeImpactWindow 是一次"改动后 N 天"的前后对比。
type changeImpactWindow struct {
	Days     int                 `json:"days"`
	Before   changeImpactMetrics `json:"before"`
	After    changeImpactMetrics `json:"after"`
	Complete bool                `json:"complete"`
}

// changeImpactData 是 ChangeImpact 的数据载荷。
type changeImpactData struct {
	Site    string               `json:"site"`
	Date    string               `json:"date"`
	URL     string               `json:"url"`
	Windows []changeImpactWindow `json:"windows"`
	Summary string               `json:"summary"`
}

// ChangeImpact 按用户登记的改动日期对比改动前后的点击与展示。
// 与冻结的 28 报告目录分离：这是"改动回看"标签的取数能力，不注册为新报告。
// 参数：site、date（YYYY-MM-DD）、url（可选，为空表示全站）。
func (s *Service) ChangeImpact(ctx context.Context, scope contracts.Scope, raw json.RawMessage) (contracts.Result, error) {
	deps := s.deps
	if result, missing, err := oppRequireGSC(deps); missing {
		return result, err
	}
	params, err := ParseParams(raw)
	if err != nil {
		return contracts.Result{}, err
	}
	site, err := params.RequiredString("site")
	if err != nil {
		return contracts.Result{}, err
	}
	date, err := params.RequiredString("date")
	if err != nil {
		return contracts.Result{}, err
	}
	changedAt, err := time.Parse("2006-01-02", date)
	if err != nil {
		return contracts.Result{}, &contracts.Error{Code: contracts.CodeInvalidParams, Message: "date 必须是 YYYY-MM-DD"}
	}
	url, _ := params.String("url")
	now := deps.NowOr()
	// GSC 数据通常晚几天；数据截止日以注入时钟的前一天为准，end 不越过它。
	dataEnd := now.AddDate(0, 0, -1).Format("2006-01-02")

	query := GSCQuery{Site: site, Dimensions: []string{"date", "page"}, SearchType: "web", RowLimit: 250000}
	// 一次取数覆盖最大 28 天窗口后本地切分；尚未到数据截止日时只取到截止日为止。
	fetchEnd := minDate(changedAt.AddDate(0, 0, 27).Format("2006-01-02"), maxDate(date, dataEnd))
	query.StartDate, query.EndDate = changedAt.AddDate(0, 0, -28).Format("2006-01-02"), fetchEnd
	data, err := deps.GSC(ctx, scope, query)
	if err != nil {
		return contracts.Result{}, err
	}
	rows := filterImpactRows(data.Rows, url)
	windows := make([]changeImpactWindow, 0, len(changeImpactWindows))
	for _, days := range changeImpactWindows {
		beforeEnd := changedAt.AddDate(0, 0, -1).Format("2006-01-02")
		beforeStart := changedAt.AddDate(0, 0, -days).Format("2006-01-02")
		afterEnd := minDate(changedAt.AddDate(0, 0, days-1).Format("2006-01-02"), dataEnd)
		before := aggregateImpact(rows, beforeStart, beforeEnd)
		after := aggregateImpact(rows, date, afterEnd)
		complete := after.Days == days
		if afterEnd < date {
			complete = false
		}
		windows = append(windows, changeImpactWindow{Days: days, Before: before, After: after, Complete: complete})
	}
	caveat := "时间相关不等于因果；以上仅为原始指标对比，不代表改动造成了变化。"
	summary := fmt.Sprintf("改动日期 %s；%s", date, caveat)
	if url != "" {
		summary = fmt.Sprintf("页面 %s · 改动日期 %s；%s", url, date, caveat)
	}
	warnings := append([]string{caveat}, data.Warnings...)
	return JSONResult(contracts.StatusComplete, changeImpactData{
		Site: site, Date: date, URL: url, Windows: windows, Summary: summary,
	}, warnings)
}

// minDate 返回字典序较小的日期（YYYY-MM-DD 可直接按字典序比较）。
func minDate(a, b string) string {
	if a < b {
		return a
	}
	return b
}

// maxDate 返回字典序较大的日期。
func maxDate(a, b string) string {
	if a > b {
		return a
	}
	return b
}

// filterImpactRows 按 URL 精确过滤；url 为空表示保留全部行。
func filterImpactRows(rows []GSCRow, url string) []GSCRow {
	if url == "" {
		return rows
	}
	out := make([]GSCRow, 0, len(rows))
	for _, row := range rows {
		if row.Page == url {
			out = append(out, row)
		}
	}
	return out
}

// aggregateImpact 把日期窗口内的行按天聚合；重复日期只计一次，缺指标的行不补零。
func aggregateImpact(rows []GSCRow, start, end string) changeImpactMetrics {
	if start > end {
		return changeImpactMetrics{Start: start, End: end}
	}
	byDate := make(map[string]GSCRow, len(rows))
	dates := make([]string, 0)
	for _, row := range rows {
		if row.Date < start || row.Date > end || (!row.HasClicks && !row.HasImpr) {
			continue
		}
		if _, ok := byDate[row.Date]; !ok {
			dates = append(dates, row.Date)
		}
		byDate[row.Date] = row
	}
	sort.Strings(dates)
	var clicks, impressions float64
	for _, date := range dates {
		if byDate[date].HasClicks {
			clicks += byDate[date].Clicks
		}
		if byDate[date].HasImpr {
			impressions += byDate[date].Impressions
		}
	}
	metrics := changeImpactMetrics{Start: start, End: end, Days: len(dates), Clicks: clicks, Impressions: impressions, HasData: len(dates) > 0}
	if impressions > 0 {
		metrics.CTR = clicks / impressions * 100
	}
	return metrics
}
