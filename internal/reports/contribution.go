package reports

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// 波动贡献拆解的维度常量：与竞品仪表盘一致，Discover 模式只保留页面与国家。
const (
	ContributionByQuery   = "query"
	ContributionByPage    = "page"
	ContributionByCountry = "country"
	ContributionByDevice  = "device"
)

// 波动贡献拆解的指标常量：只支持点击与展示，口径与 mainsecTotalsOf 一致。
const (
	ContributionClicks      = "clicks"
	ContributionImpressions = "impressions"
)

// ContributionTopN 是左右两侧各展示的条目数。
const ContributionTopN = 5

// ContributionOptions 是波动贡献拆解的维度与指标选项。
// 非法值由 ContributionBreakdownChecked 显式报错；ContributionBreakdown 对非法值降级为默认。
type ContributionOptions struct {
	Dimension string
	Metric    string
}

// ContributionEntry 是一个维度的贡献条目；Current/Previous 为已载入行的指标合计，
// Change = Current - Previous，Share 以已载入同向总变化为分母（0 变化为 0）。
type ContributionEntry struct {
	Key      string  `json:"key"`
	Current  float64 `json:"current"`
	Previous float64 `json:"previous"`
	Change   float64 `json:"change"`
	Share    float64 `json:"share"`
}

// ContributionResult 是波动贡献拆解结果。
// TotalDown/TotalUp 为已载入明细的同向总变化（Down 为负数、Up 为正数），
// NetChange 为所有已载入 key 的净变化；占比一律以同向总变化为分母，
// 禁止改写成全站比例。DefaultDimension/TopN 供 UI 阶段 4 接线使用。
type ContributionResult struct {
	Dimension        string              `json:"dimension"`
	Metric           string              `json:"metric"`
	Down             []ContributionEntry `json:"down"`
	Up               []ContributionEntry `json:"up"`
	NetChange        float64             `json:"netChange"`
	TotalDown        float64             `json:"totalDown"`
	TotalUp          float64             `json:"totalUp"`
	DownShareOfTotal float64             `json:"downShareOfTotal"`
	UpShareOfTotal   float64             `json:"upShareOfTotal"`
	Summary          string              `json:"summary"`
	DefaultDimension string              `json:"defaultDimension"`
	TopN             int                 `json:"topN"`
}

// ContributionBreakdownChecked 在非法选项时返回错误。
func ContributionBreakdownChecked(current, previous []GSCRow, options ContributionOptions) (ContributionResult, error) {
	if !validContributionDimension(options.Dimension) {
		return ContributionResult{}, fmt.Errorf("未知拆解维度: %q", options.Dimension)
	}
	if !validContributionMetric(options.Metric) {
		return ContributionResult{}, fmt.Errorf("未知拆解指标: %q", options.Metric)
	}
	return contributionBreakdown(current, previous, options), nil
}

// ContributionBreakdown 对当期与上期明细行做本地波动贡献拆解；
// 纯函数、无 I/O、不触发任何 API 调用，输入为已载入的明细行。
// 非法选项降级为 query/clicks；需要显式失败时用 ContributionBreakdownChecked。
//
// UI 接入点（阶段 4 统一处理，本函数不依赖 UI 包）：
//   - internal/ui/contribution.go：接收 ReportView 已加载的两期明细行，直接调用本函数；
//   - internal/ui/site_detail.go：维度切换传 options.Dimension，Discover 模式只暴露 page/country；
//   - 左右列表与文案分别取 Down/Up/Summary，占比口径必须用「已载入同向总变化」。
func ContributionBreakdown(current, previous []GSCRow, options ContributionOptions) ContributionResult {
	if !validContributionDimension(options.Dimension) {
		options.Dimension = ContributionByQuery
	}
	if !validContributionMetric(options.Metric) {
		options.Metric = ContributionClicks
	}
	return contributionBreakdown(current, previous, options)
}

func validContributionDimension(dimension string) bool {
	switch dimension {
	case ContributionByQuery, ContributionByPage, ContributionByCountry, ContributionByDevice:
		return true
	}
	return false
}

func validContributionMetric(metric string) bool {
	switch metric {
	case ContributionClicks, ContributionImpressions:
		return true
	}
	return false
}

// contributionKey 按维度取分组键；维度已校验，故不需要 default 之外的分支。
func contributionKey(row GSCRow, dimension string) string {
	switch dimension {
	case ContributionByPage:
		return row.Page
	case ContributionByCountry:
		return row.Country
	case ContributionByDevice:
		return row.Device
	default:
		return row.Query
	}
}

// contributionValue 按指标取值；缺失指标返回 ok=false，调用方按未提供处理，
// 与 mainsecTotalsOf 的 HasClicks/HasImpr 口径一致。
func contributionValue(row GSCRow, metric string) (float64, bool) {
	if metric == ContributionImpressions {
		return row.Impressions, row.HasImpr
	}
	return row.Clicks, row.HasClicks
}

func contributionBreakdown(current, previous []GSCRow, options ContributionOptions) ContributionResult {
	type aggregate struct{ current, previous float64 }
	values := make(map[string]*aggregate)
	// 先读上期：只在当期同键有有效指标时才计入差集，避免单期无该指标时按 0 补齐。
	previousValues := make(map[string]float64)
	for _, row := range previous {
		value, ok := contributionValue(row, options.Metric)
		if ok {
			previousValues[contributionKey(row, options.Dimension)] += value
		}
	}
	for _, row := range current {
		key := contributionKey(row, options.Dimension)
		value, ok := contributionValue(row, options.Metric)
		if !ok {
			continue
		}
		agg, exists := values[key]
		if !exists {
			agg = &aggregate{}
			values[key] = agg
		}
		agg.current += value
		if prev, hasPrev := previousValues[key]; hasPrev {
			agg.previous = prev
		}
	}
	// 仅上期出现的 key 也要计入（整项流失）。
	for key, prev := range previousValues {
		if _, exists := values[key]; !exists {
			values[key] = &aggregate{previous: prev}
		}
	}

	result := ContributionResult{
		Dimension:        options.Dimension,
		Metric:           options.Metric,
		Down:             []ContributionEntry{},
		Up:               []ContributionEntry{},
		DefaultDimension: options.Dimension,
		TopN:             ContributionTopN,
	}
	for key, aggregate := range values {
		change := aggregate.current - aggregate.previous
		result.NetChange += change
		if change < 0 {
			result.TotalDown += change
		} else if change > 0 {
			result.TotalUp += change
		}
		result.Down = append(result.Down, ContributionEntry{Key: key, Current: aggregate.current, Previous: aggregate.previous, Change: change})
		result.Up = append(result.Up, result.Down[len(result.Down)-1])
	}

	// 排序按变化绝对值降序，确保跌幅列表取最负的 Top5、涨幅列表取最正的 Top5。
	sort.Slice(result.Down, func(i, j int) bool {
		if result.Down[i].Change == result.Down[j].Change {
			return result.Down[i].Key < result.Down[j].Key
		}
		return result.Down[i].Change < result.Down[j].Change
	})
	sort.Slice(result.Up, func(i, j int) bool {
		if result.Up[i].Change == result.Up[j].Change {
			return result.Up[i].Key < result.Up[j].Key
		}
		return result.Up[i].Change > result.Up[j].Change
	})
	// 无变化项不进入 Top5。
	trim := func(entries []ContributionEntry, negative bool) []ContributionEntry {
		out := entries[:0]
		for _, entry := range entries {
			if (negative && entry.Change >= 0) || (!negative && entry.Change <= 0) {
				continue
			}
			out = append(out, entry)
		}
		return out
	}
	result.Down = trim(result.Down, true)
	result.Up = trim(result.Up, false)
	if len(result.Down) > ContributionTopN {
		result.Down = result.Down[:ContributionTopN]
	}
	if len(result.Up) > ContributionTopN {
		result.Up = result.Up[:ContributionTopN]
	}

	// 占比分母为「已载入同向总变化」，不是全站总变化；零分母取 0，绝不产生 NaN。
	for i := range result.Down {
		result.Down[i].Share = contributionShare(result.Down[i].Change, result.TotalDown)
	}
	for i := range result.Up {
		result.Up[i].Share = contributionShare(result.Up[i].Change, result.TotalUp)
	}
	if result.TotalDown < 0 {
		result.DownShareOfTotal = contributionSumShare(result.Down, result.TotalDown)
	}
	if result.TotalUp > 0 {
		result.UpShareOfTotal = contributionSumShare(result.Up, result.TotalUp)
	}
	result.Summary = contributionSummary(result.Down, result.Up, result.TotalDown, result.TotalUp)
	return result
}

func contributionShare(change, total float64) float64 {
	if total == 0 || math.IsNaN(total) {
		return 0
	}
	return change / total
}

func contributionSumShare(entries []ContributionEntry, total float64) float64 {
	var sum float64
	for _, entry := range entries {
		sum += contributionShare(entry.Change, total)
	}
	return sum
}

// contributionSummary 生成竞品同款文案，明确「已载入同向总变化」口径。
func contributionSummary(down, up []ContributionEntry, totalDown, totalUp float64) string {
	parts := make([]string, 0, 2)
	if len(down) > 0 && totalDown != 0 {
		var sum float64
		for _, entry := range down {
			sum += entry.Change
		}
		parts = append(parts, fmt.Sprintf("前 %d 个下跌项合计 %s（占已载入同向总跌幅 %.0f%%）",
			len(down), formatContributionChange(sum), math.Abs(contributionSumShare(down, totalDown))*100))
	}
	if len(up) > 0 && totalUp != 0 {
		var sum float64
		for _, entry := range up {
			sum += entry.Change
		}
		parts = append(parts, fmt.Sprintf("前 %d 个上涨项合计 %s（占已载入同向总涨幅 %.0f%%）",
			len(up), formatContributionChange(sum), contributionSumShare(up, totalUp)*100))
	}
	return strings.Join(parts, " · ")
}

func formatContributionChange(value float64) string {
	if value >= 0 {
		return fmt.Sprintf("+%.0f", value)
	}
	return fmt.Sprintf("%.0f", value)
}
