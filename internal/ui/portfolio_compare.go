package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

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

// portfolioLoad 缓存当前站点集合与周期的结果，并合并重绘触发的加载。
// 结果在后台解码一次并预格式化表格行，渲染路径只读缓存。
type portfolioLoad struct {
	key       string
	result    contracts.Result
	view      *portfolioCompareView
	rows      [][]string
	decodeErr error
	err       error
	next      time.Time
	loading   bool
	cancel    context.CancelFunc
}

// clearPortfolio 在授权切换后取消旧请求并清空快照。
func (s *Shell) clearPortfolio() {
	s.portfolioMu.Lock()
	defer s.portfolioMu.Unlock()
	if s.portfolio != nil && s.portfolio.cancel != nil {
		s.portfolio.cancel()
	}
	s.portfolio = nil
}

// refreshPortfolio 让当前快照在下一帧后台更新。
func (s *Shell) refreshPortfolio() {
	s.portfolioMu.Lock()
	defer s.portfolioMu.Unlock()
	if s.portfolio != nil {
		s.portfolio.next = time.Time{}
	}
}

// portfolioDecodeView 解码跨站对比结果；包级变量便于测试统计解码次数。
var portfolioDecodeView = func(data json.RawMessage, view *portfolioCompareView) error {
	return json.Unmarshal(data, view)
}

// decodePortfolioCompare 在后台把结果解码一次，并预格式化表格行。
// 返回的 view 为 nil 表示结果没有数据（未就绪），调用方必须显式呈现。
func decodePortfolioCompare(result contracts.Result) (*portfolioCompareView, [][]string, error) {
	if len(result.Data) == 0 {
		return nil, nil, nil
	}
	view := &portfolioCompareView{}
	if err := portfolioDecodeView(result.Data, view); err != nil {
		return nil, nil, err
	}
	return view, portfolioRows(view), nil
}

// portfolioRows 预格式化跨站对比表格；只在结果更新时执行一次。
func portfolioRows(view *portfolioCompareView) [][]string {
	rows := make([][]string, 0, len(view.Sites))
	for _, site := range view.Sites {
		rows = append(rows, []string{
			site.Site, formatCount(site.Clicks), fmt.Sprintf("%+.0f", site.Change),
			fmt.Sprintf("%+.1f%%", site.ChangePct), formatCount(site.Impressions),
			fmt.Sprintf("%+.1f%%", site.ImprChangePct),
			fmt.Sprintf("%.1f%%", site.CTR), fmt.Sprintf("%.1f", site.Position),
		})
	}
	return rows
}

// portfolioSnapshot 发起有期限的后台请求，并返回当前快照。
func (s *Shell) portfolioSnapshot(c *ui.Context, sites []Site) portfolioLoad {
	keys := make([]string, 0, len(sites))
	first := Site{}
	for _, site := range sites {
		keys = append(keys, site.Key)
		if site.ID > 0 && site.WorkspaceID > 0 && (first.Key == "" || site.Key < first.Key) {
			first = site
		}
	}
	sort.Strings(keys)
	// 缓存 key 直接拼接，避免每帧序列化整个请求参数。
	var cacheKey strings.Builder
	cacheKey.WriteString(strconv.FormatInt(first.WorkspaceID, 10))
	cacheKey.WriteByte('|')
	cacheKey.WriteString(first.GrantID)
	cacheKey.WriteByte('|')
	cacheKey.WriteString(strconv.Itoa(s.overviewDays))
	for _, key := range keys {
		cacheKey.WriteByte('\x1f')
		cacheKey.WriteString(key)
	}
	key := cacheKey.String()
	scope := first.Scope()

	s.portfolioMu.Lock()
	defer s.portfolioMu.Unlock()
	if s.portfolio == nil || s.portfolio.key != key {
		if s.portfolio != nil && s.portfolio.cancel != nil {
			s.portfolio.cancel()
		}
		s.portfolio = &portfolioLoad{key: key}
	}
	state := s.portfolio
	if !state.loading && !time.Now().Before(state.next) {
		// 只有真正发起请求时才序列化参数。
		params, _ := json.Marshal(map[string]any{"sites": keys, "days": s.overviewDays})
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		state.loading, state.cancel = true, cancel
		go func() {
			defer cancel()
			result, err := s.dep.Portfolio.PortfolioCompare(ctx, scope, params)
			s.portfolioMu.Lock()
			if s.portfolio != state {
				s.portfolioMu.Unlock()
				return
			}
			if err == nil || len(state.result.Data) == 0 {
				state.result = result
				state.view, state.rows, state.decodeErr = decodePortfolioCompare(result)
			}
			interval := siteRefreshInterval
			if err != nil || result.Status == contracts.StatusDependencyMissing {
				interval = time.Minute
			}
			state.err, state.loading, state.cancel = err, false, nil
			state.next = time.Now().Add(interval)
			s.portfolioMu.Unlock()
			c.Invalidate()
		}()
	}
	return *state
}

// renderPortfolioCompare 绘制跨站全量对比：按点击变化排序，跌得最狠的在最前。
func (s *Shell) renderPortfolioCompare(c *ui.Context, t *ui.Theme, sites []Site) {
	if s.dep.Portfolio == nil || len(sites) == 0 {
		return
	}
	state := s.portfolioSnapshot(c, sites)
	if state.loading && len(state.result.Data) == 0 {
		renderStatus(c, t, StatusLoading, "正在读取跨站对比…")
		return
	}
	result, err := state.result, state.err
	if state.loading {
		err = nil
	}
	var cause *contracts.Error
	switch {
	case errors.As(err, &cause) && (cause.Code == contracts.CodeScopeRequired || cause.Code == contracts.CodeScopeMismatch):
		renderStatus(c, t, StatusError, "跨站对比范围无效："+shortError(errText(err), 80))
		return
	case err != nil || result.Status == contracts.StatusDependencyMissing:
		renderStatus(c, t, StatusDependencyMissing, "跨站对比暂不可用："+shortError(errText(err), 80))
		return
	}
	// 解码与表格行预格式化都在后台完成，渲染路径不再 json.Unmarshal。
	if state.decodeErr != nil {
		renderStatus(c, t, StatusError, "跨站对比数据解析失败")
		return
	}
	view := state.view
	if view == nil {
		renderStatus(c, t, StatusError, "跨站对比暂未返回数据")
		return
	}
	uiCard(c, t, func() {
		ui.Text(c, "跨站涨跌对比").FontSize(15).FontWeight(600)
		ui.Text(c, fmt.Sprintf("全部 %d 个站点 · 当期 %s 至 %s · 按点击变化从差到好排序",
			len(view.Sites), view.CurrentStart, view.CurrentEnd)).
			FontSize(11).TextColor(t.TextMuted)
		overviewTableCardPaged(c, t, "全部站点对比", "点击/展示/CTR/排名均来自 GSC，排名按展示量加权",
			[]string{"站点", "点击", "变化", "涨跌", "展示", "展示变化", "CTR", "排名"},
			[]float32{2.4, 0.9, 0.8, 0.8, 0.9, 1.0, 0.8, 0.8}, state.rows, &s.portfolioPage, "", nil)
		if view.Warning != "" {
			ui.Text(c, view.Warning).FontSize(11).TextColor(t.Warning)
		}
	})
}
