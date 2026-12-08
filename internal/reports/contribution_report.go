package reports

import (
	"context"
	"encoding/json"
	"fmt"

	"mygo-seo/internal/contracts"
)

// contribution-breakdown 报告：基于当期与紧邻上一期的 GSC 明细，
// 输出跌幅与涨幅 Top5 及占已载入同向总变化的比例。
// 所有计算在本地完成，不新增任何上游 API 调用。
// Contribution 读取两期 GSC 明细并返回波动贡献拆解结果。
// 与冻结的 28 报告目录分离，避免为新 UI 能力污染冻结契约。
func (s *Service) Contribution(ctx context.Context, scope contracts.Scope, raw json.RawMessage) (contracts.Result, error) {
	deps := s.deps

	if result, missing, err := oppRequireGSC(deps); missing {
		return result, err
	}
	params, site, err := oppParamsSite(raw)
	if err != nil {
		return contracts.Result{}, err
	}
	days, err := diagNumberParam(params, "days", 28, 1, 240)
	if err != nil {
		return contracts.Result{}, err
	}
	dimension, _ := params.String("dimension")
	if dimension == "" {
		dimension = ContributionByQuery
	}
	metric, _ := params.String("metric")
	if metric == "" {
		metric = ContributionClicks
	}
	refresh, err := oppBoolParam(params, "refresh", false)
	if err != nil {
		return contracts.Result{}, err
	}
	now := deps.NowOr()
	currentRange := oppFinalRange(int(days), now)
	previousRange := oppAdjacentRange(currentRange, int(days))
	dimensions := contributionDimensions(dimension)
	query := GSCQuery{
		Site: site, Days: int(days), Dimensions: dimensions,
		SearchType: "web", RowLimit: oppMaxSourceRows, Refresh: refresh,
	}
	current, err := gscForRange(ctx, deps, scope, query, currentRange.StartDate, currentRange.EndDate)
	if err != nil {
		return contracts.Result{}, err
	}
	previous, err := gscForRange(ctx, deps, scope, query, previousRange.StartDate, previousRange.EndDate)
	if err != nil {
		return contracts.Result{}, err
	}
	result := ContributionBreakdown(current, previous, ContributionOptions{Dimension: dimension, Metric: metric})
	data, err := json.Marshal(struct {
		Status        string             `json:"status"`
		Site          string             `json:"site"`
		CurrentStart  string             `json:"currentStart"`
		CurrentEnd    string             `json:"currentEnd"`
		PreviousStart string             `json:"previousStart"`
		PreviousEnd   string             `json:"previousEnd"`
		Result        ContributionResult `json:"result"`
	}{
		Status: contracts.StatusComplete, Site: site,
		CurrentStart: currentRange.StartDate, CurrentEnd: currentRange.EndDate,
		PreviousStart: previousRange.StartDate, PreviousEnd: previousRange.EndDate,
		Result: result,
	})
	if err != nil {
		return contracts.Result{}, err
	}
	return contracts.Result{
		Data:   data,
		Status: contracts.StatusComplete,
		Warnings: []string{
			fmt.Sprintf("波动拆解仅基于已载入的 %d + %d 行明细，占比分母为同向总变化，不是全站比例。", len(current), len(previous)),
		},
	}, nil
}

// gscForRange 用指定日期窗口读取一次 GSC 明细。
func gscForRange(ctx context.Context, deps DataDeps, scope contracts.Scope, query GSCQuery, start, end string) ([]GSCRow, error) {
	query.StartDate, query.EndDate = start, end
	data, err := deps.GSC(ctx, scope, query)
	if err != nil {
		return nil, err
	}
	return data.Rows, nil
}

// contributionDimensions 把拆解维度映射为 GSC 请求维度。
func contributionDimensions(dimension string) []string {
	switch dimension {
	case ContributionByQuery:
		return []string{"query"}
	case ContributionByPage:
		return []string{"page"}
	case ContributionByCountry:
		return []string{"country"}
	case ContributionByDevice:
		return []string{"device"}
	default:
		return []string{"query"}
	}
}
