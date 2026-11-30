package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/contracts"
)

// PortfolioSource 提供跨站全部数据的当期与上一期对比。
// 与 ReportRunner 分离：跨站对比不属于冻结的 28 报告目录。
type PortfolioSource interface {
	PortfolioCompare(ctx context.Context, scope contracts.Scope, params json.RawMessage) (contracts.Result, error)
}

type portfolioSiteView struct {
	Site           string  `json:"site"`
	Clicks         float64 `json:"clicks"`
	PreviousClicks float64 `json:"previousClicks"`
	Change         float64 `json:"change"`
	ChangePct      float64 `json:"changePct"`
	Impressions    float64 `json:"impressions"`
	ImprChangePct  float64 `json:"impressionsChangePct"`
	CTR            float64 `json:"ctr"`
	PreviousCTR    float64 `json:"previousCtr"`
	Position       float64 `json:"position"`
	PrevPosition   float64 `json:"previousPosition"`
}

type portfolioCompareView struct {
	Status       string              `json:"status"`
	Total        portfolioSiteView   `json:"total"`
	Sites        []portfolioSiteView `json:"sites"`
	CurrentStart string              `json:"currentStart"`
	CurrentEnd   string              `json:"currentEnd"`
	Warning      string              `json:"warning"`
}

// renderPortfolioCompare 绘制跨站全量对比：按点击变化排序，跌得最狠的在最前。
func (s *Shell) renderPortfolioCompare(c *ui.Context, t *ui.Theme, sites []Site) {
	if s.dep.Portfolio == nil {
		return
	}
	keys := make([]string, 0, len(sites))
	for _, site := range sites {
		keys = append(keys, site.Key)
	}
	if len(keys) == 0 {
		return
	}
	params, _ := json.Marshal(map[string]any{"sites": keys, "days": s.overviewDays})
	// 提供方按 site 作用域校验授权，空 scope 会被判为 scope_required；
	// 属性清单由 params 指定，这里用当前站点的完整 site 作用域作为读取边界。
	scope := contracts.Scope{}
	for _, site := range sites {
		if site.ID > 0 && site.WorkspaceID > 0 {
			scope = site.Scope()
			break
		}
	}
	result, err := s.dep.Portfolio.PortfolioCompare(context.Background(), scope, params)
	var cause *contracts.Error
	switch {
	case errors.As(err, &cause) && (cause.Code == contracts.CodeScopeRequired || cause.Code == contracts.CodeScopeMismatch):
		renderStatus(c, t, StatusError, "跨站对比范围无效："+shortError(errText(err), 80))
		return
	case err != nil || result.Status == contracts.StatusDependencyMissing:
		renderStatus(c, t, StatusDependencyMissing, "跨站对比暂不可用："+shortError(errText(err), 80))
		return
	}
	var view portfolioCompareView
	if err := json.Unmarshal(result.Data, &view); err != nil {
		renderStatus(c, t, StatusError, "跨站对比数据解析失败")
		return
	}
	uiCard(c, t, func() {
		ui.Text(c, "跨站涨跌对比").FontSize(15).FontWeight(600)
		ui.Text(c, fmt.Sprintf("全部 %d 个站点 · 当期 %s 至 %s · 按点击变化从差到好排序",
			len(view.Sites), view.CurrentStart, view.CurrentEnd)).
			FontSize(11).TextColor(t.TextMuted)
		rows := make([][]string, 0, len(view.Sites))
		for _, site := range view.Sites {
			rows = append(rows, []string{
				site.Site, formatCount(site.Clicks), fmt.Sprintf("%+.0f", site.Change),
				fmt.Sprintf("%+.1f%%", site.ChangePct), formatCount(site.Impressions),
				fmt.Sprintf("%+.1f%%", site.ImprChangePct),
				fmt.Sprintf("%.1f%%", site.CTR), fmt.Sprintf("%.1f", site.Position),
			})
		}
		overviewTableCard(c, t, "全部站点对比", "点击/展示/CTR/排名均来自 GSC，排名按展示量加权",
			[]string{"站点", "点击", "变化", "涨跌", "展示", "展示变化", "CTR", "排名"},
			[]float32{2.4, 0.9, 0.8, 0.8, 0.9, 1.0, 0.8, 0.8}, rows)
		if view.Warning != "" {
			ui.Text(c, view.Warning).FontSize(11).TextColor(t.Warning)
		}
	})
}
