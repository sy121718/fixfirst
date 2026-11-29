package ui

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/contracts"
)

// ContributionSource 提供波动贡献拆解数据。
// 与 ReportRunner 分离：该能力不属于冻结的 28 报告目录。
type ContributionSource interface {
	Contribution(ctx context.Context, scope contracts.Scope, params json.RawMessage) (contracts.Result, error)
}

// contributionEntry 是拆解结果中的一条涨跌贡献。
type contributionEntry struct {
	Key      string  `json:"key"`
	Current  float64 `json:"current"`
	Previous float64 `json:"previous"`
	Change   float64 `json:"change"`
	Share    float64 `json:"share"`
}

// contributionData 是报告服务返回的拆解结果。
type contributionData struct {
	Status        string `json:"status"`
	Site          string `json:"site"`
	CurrentStart  string `json:"currentStart"`
	CurrentEnd    string `json:"currentEnd"`
	PreviousStart string `json:"previousStart"`
	PreviousEnd   string `json:"previousEnd"`
	Result        struct {
		Dimension string              `json:"dimension"`
		Metric    string              `json:"metric"`
		Down      []contributionEntry `json:"down"`
		Up        []contributionEntry `json:"up"`
		NetChange float64             `json:"netChange"`
		Summary   string              `json:"summary"`
	} `json:"result"`
}

// contributionState 缓存当前维度与指标的一次拆解结果，避免每次渲染重复读 GSC。
// 切换维度或指标会重置缓存并重新读取对应维度的 GSC 明细。
type contributionState struct {
	siteKey   string
	days      int
	dimension string
	metric    string
	loaded    bool
	loading   bool
	data      contributionData
	err       string
}

// 拆解维度的界面标签与内部取值一一对应。
var contributionDimensions = [...]struct{ label, value string }{
	{"查询词", "query"}, {"页面", "page"}, {"国家", "country"}, {"设备", "device"},
}

// 拆解指标的界面标签与内部取值一一对应。
var contributionMetrics = [...]struct{ label, value string }{
	{"点击", "clicks"}, {"展示", "impressions"},
}

// contributionChoiceIndex 返回当前取值在选项中的位置，找不到时为 0。
func contributionChoiceIndex(options []struct{ label, value string }, value string) int {
	for i, option := range options {
		if option.value == value {
			return i
		}
	}
	return 0
}

// renderContribution 绘制波动贡献拆解面板：左右并列涨跌 Top5。
func (s *Shell) renderContribution(c *ui.Context, t *ui.Theme, site Site) {
	ui.Text(c, "波动贡献拆解").FontSize(18).FontWeight(600)
	ui.Text(c, "基于当期与上一期已载入的明细，在本地计算贡献；占比分母为同向总变化，不是全站比例。").
		FontSize(12).TextColor(t.TextMuted)

	state := &s.siteDetail.contribution
	if state.dimension == "" {
		state.dimension = contributionDimensions[0].value
	}
	if state.metric == "" {
		state.metric = contributionMetrics[0].value
	}
	if state.siteKey != site.Key || state.days != s.siteDetail.days {
		state.siteKey, state.days = site.Key, s.siteDetail.days
		state.loaded, state.loading, state.err = false, false, ""
	}
	dimIndex := contributionChoiceIndex(contributionDimensions[:], state.dimension)
	if segmented(c, &dimIndex, contributionLabels(contributionDimensions[:])...).Label("拆解维度").Changed() {
		state.dimension = contributionDimensions[dimIndex].value
		state.loaded, state.loading, state.err = false, false, ""
	}
	metricIndex := contributionChoiceIndex(contributionMetrics[:], state.metric)
	if segmented(c, &metricIndex, contributionLabels(contributionMetrics[:])...).Label("拆解指标").Changed() {
		state.metric = contributionMetrics[metricIndex].value
		state.loaded, state.loading, state.err = false, false, ""
	}
	if s.dep.Contribution == nil {
		emptyState(c, t, StatusDependencyMissing, "拆解服务未接入",
			"波动贡献拆解需要 GSC 数据依赖，当前未接入。", nil)
		return
	}
	if !state.loaded && !state.loading {
		state.loading = true
		params := fmt.Sprintf(`{"site":%q,"days":%d,"dimension":%q,"metric":%q}`,
			site.Key, s.siteDetail.days, state.dimension, state.metric)
		result, err := s.dep.Contribution.Contribution(context.Background(), site.Scope(), json.RawMessage(params))
		state.loading = false
		if err != nil {
			errTitle, errDetail := friendlyError(err.Error())
			state.err = errTitle + "：" + errDetail
		} else if result.Status == contracts.StatusDependencyMissing {
			state.err = "GSC 数据依赖缺失，无法计算波动贡献。"
		} else {
			state.err = ""
			_ = json.Unmarshal(result.Data, &state.data)
			state.loaded = true
		}
	}
	if state.err != "" {
		emptyState(c, t, StatusDependencyMissing, "拆解不可用", state.err, nil)
		return
	}
	if !state.loaded {
		renderStatus(c, t, StatusLoading, "正在计算波动贡献…")
		return
	}
	d := state.data
	ui.Row(c).FillWidth().Gap(12).Children(func() {
		renderContributionColumn(c, t, "主要拉低项", d.Result.Down, t.Danger)
		renderContributionColumn(c, t, "主要拉高项", d.Result.Up, t.Success)
	})
	if d.Result.Summary != "" {
		ui.Text(c, d.Result.Summary).FontSize(11).TextColor(t.TextMuted)
	}
}

// renderContributionColumn 绘制一侧的贡献列表。
func renderContributionColumn(c *ui.Context, t *ui.Theme, title string, entries []contributionEntry, color ui.Color) {
	uiCard(c, t, func() {
		ui.Text(c, title).FontSize(14).FontWeight(600).TextColor(color)
		if len(entries) == 0 {
			ui.Text(c, "没有条目").FontSize(12).TextColor(t.TextMuted)
			return
		}
		for _, entry := range entries {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, entry.Key).Grow(1).MinWidth(0).SingleLine().FontSize(12)
				ui.Text(c, fmt.Sprintf("%.0f → %.0f  %+.0f  %.0f%%",
					entry.Previous, entry.Current, entry.Change, entry.Share*100)).
					FontSize(11).TextColor(t.TextMuted)
			})
		}
	})
}

// contributionLabels 返回界面标签列表，供分段控件使用。
func contributionLabels(options []struct{ label, value string }) []string {
	labels := make([]string, 0, len(options))
	for _, option := range options {
		labels = append(labels, option.label)
	}
	return labels
}
