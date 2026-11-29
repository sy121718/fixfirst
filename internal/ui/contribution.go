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

// contributionState 缓存一次拆解结果，避免每次渲染重复读 GSC。
type contributionState struct {
	siteKey string
	days    int
	loaded  bool
	loading bool
	data    contributionData
	err     string
}

// renderContribution 绘制波动贡献拆解面板：左右并列涨跌 Top5。
func (s *Shell) renderContribution(c *ui.Context, t *ui.Theme, site Site) {
	ui.Text(c, "波动贡献拆解").FontSize(18).FontWeight(600)
	ui.Text(c, "基于当期与上一期已载入的明细，在本地计算贡献；占比分母为同向总变化，不是全站比例。").
		FontSize(12).TextColor(t.TextMuted)

	state := &s.siteDetail.contribution
	if state.siteKey != site.Key || state.days != s.siteDetail.days {
		state.siteKey, state.days = site.Key, s.siteDetail.days
		state.loaded, state.loading, state.err = false, false, ""
	}
	if s.dep.Contribution == nil {
		emptyState(c, t, StatusDependencyMissing, "拆解服务未接入",
			"波动贡献拆解需要 GSC 数据依赖，当前未接入。", nil)
		return
	}
	if !state.loaded && !state.loading {
		state.loading = true
		params := fmt.Sprintf(`{"site":%q,"days":%d,"dimension":"query","metric":"clicks"}`, site.Key, s.siteDetail.days)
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
