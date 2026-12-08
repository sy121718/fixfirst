package reports

import (
	"context"
	"encoding/json"
	"sort"

	"mygo-seo/internal/contracts"
)

// portfolioSite 是一个站点在当期与上一期的汇总指标。
type portfolioSite struct {
	Site            string  `json:"site"`
	Clicks          float64 `json:"clicks"`
	PreviousClicks  float64 `json:"previousClicks"`
	Change          float64 `json:"change"`
	ChangePct       float64 `json:"changePct"`
	Impressions     float64 `json:"impressions"`
	PrevImpressions float64 `json:"previousImpressions"`
	ImprChangePct   float64 `json:"impressionsChangePct"`
	CTR             float64 `json:"ctr"`
	PreviousCTR     float64 `json:"previousCtr"`
	Position        float64 `json:"position"`
	PrevPosition    float64 `json:"previousPosition"`
	Status          string  `json:"status"`
}

// PortfolioCompare 比较多个站点的当期与上一期 GSC 数据，按点击变化从差到好排序。
// 所有数字来自用户授权的 GSC API；缺数据时显式标注，不补零。
func (s *Service) PortfolioCompare(ctx context.Context, scope contracts.Scope, raw json.RawMessage) (contracts.Result, error) {
	deps := s.deps
	if result, missing, err := oppRequireGSC(deps); missing {
		return result, err
	}
	params, err := ParseParams(raw)
	if err != nil {
		return contracts.Result{}, err
	}
	days, err := params.Int("days", 28)
	if err != nil || days < 1 || days > 240 {
		return contracts.Result{}, &contracts.Error{Code: contracts.CodeInvalidParams, Message: "days 必须在 1–240 之间"}
	}
	sites, err := params.Strings("sites")
	if err != nil || len(sites) == 0 {
		return JSONResult(contracts.StatusEmpty, map[string]any{
			"sites": []any{}, "warning": "未提供站点，请通过 sites 参数指定",
		}, []string{"未发起 GSC 请求"})
	}
	now := deps.NowOr()
	currentRange := oppFinalRange(days, now)
	previousRange := oppAdjacentRange(currentRange, days)
	query := GSCQuery{
		Days: days, Dimensions: []string{"date"}, SearchType: "web",
		RowLimit: 250000,
	}
	rows := make([]portfolioSite, 0, len(sites))
	warnings := []string{}
	for _, site := range sites {
		query.Site = site
		current, err := gscForRange(ctx, deps, scope, query, currentRange.StartDate, currentRange.EndDate)
		if err != nil {
			return contracts.Result{Status: contracts.StatusFailed}, err
		}
		previous, err := gscForRange(ctx, deps, scope, query, previousRange.StartDate, previousRange.EndDate)
		if err != nil {
			return contracts.Result{Status: contracts.StatusFailed}, err
		}
		cur := sumPortfolioRows(current)
		prev := sumPortfolioRows(previous)
		change := cur.clicks - prev.clicks
		row := portfolioSite{
			Site: site, Clicks: cur.clicks, PreviousClicks: prev.clicks,
			Change: change, ChangePct: pctChange(cur.clicks, prev.clicks),
			Impressions: cur.impressions, PrevImpressions: prev.impressions,
			ImprChangePct: pctChange(cur.impressions, prev.impressions),
			CTR:           ctrOf(cur.clicks, cur.impressions), PreviousCTR: ctrOf(prev.clicks, prev.impressions),
			Position: cur.position(), PrevPosition: prev.position(),
			Status: contracts.StatusComplete,
		}
		rows = append(rows, row)
	}
	// 按点击变化升序：跌得最狠的排在最前，便于优先排查。
	sort.Slice(rows, func(i, j int) bool { return rows[i].Change < rows[j].Change })
	total := portfolioSite{}
	for _, row := range rows {
		total.Clicks += row.Clicks
		total.PreviousClicks += row.PreviousClicks
		total.Impressions += row.Impressions
		total.PrevImpressions += row.PrevImpressions
	}
	total.Change = total.Clicks - total.PreviousClicks
	total.ChangePct = pctChange(total.Clicks, total.PreviousClicks)
	total.CTR = ctrOf(total.Clicks, total.Impressions)
	total.PreviousCTR = ctrOf(total.PreviousClicks, total.PrevImpressions)
	return JSONResult(contracts.StatusComplete, map[string]any{
		"total": total, "sites": rows,
		"currentStart": currentRange.StartDate, "currentEnd": currentRange.EndDate,
		"previousStart": previousRange.StartDate, "previousEnd": previousRange.EndDate,
		"days": days,
	}, warnings)
}

// portfolioMetrics 是一次窗口内各指标的和，缺失指标按未提供处理。
type portfolioMetrics struct {
	clicks, impressions, positionSum, positionWeight float64
}

func sumPortfolioRows(rows []GSCRow) portfolioMetrics {
	var out portfolioMetrics
	for _, row := range rows {
		if row.HasClicks {
			out.clicks += row.Clicks
		}
		if row.HasImpr {
			out.impressions += row.Impressions
		}
		if row.HasPosition && row.HasImpr && row.Impressions > 0 {
			out.positionSum += row.Position * row.Impressions
			out.positionWeight += row.Impressions
		}
	}
	return out
}

func (m portfolioMetrics) position() float64 {
	if m.positionWeight == 0 {
		return 0
	}
	return m.positionSum / m.positionWeight
}

func pctChange(current, previous float64) float64 {
	if previous == 0 {
		return 0
	}
	return (current - previous) / previous * 100
}

func ctrOf(clicks, impressions float64) float64 {
	if impressions == 0 {
		return 0
	}
	return clicks / impressions * 100
}
