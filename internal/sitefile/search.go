package sitefile

import (
	"context"
	"fmt"
	"strings"
	"time"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/providers"
	"mygo-seo/internal/providers/google"
)

// SearchKey 用本机授权标识、工作区、完整 GSC 属性、实际日期和精确过滤区分快照。
// Account 只能放非凭据标识；Site 不是展示域名，也不是站点列表中的序号。
type SearchKey struct {
	WorkspaceID                                                   int64
	Account, Site, Start, End, Dimension, FilterDimension, Filter string
}

// SearchRow 只保留业务展示所需的单维度值和指标；nil 表示上游未提供，不是零。
type SearchRow struct {
	Value                              string
	Clicks, Impressions, CTR, Position *float64
}

// SearchSnapshot 包含本次实际读取的窗口。FetchedAt 是采集开始时间，也是防迟到的版本。
// Partial 表示本机未读完上游可返回的行；即使读到短页，Google 也不保证返回所有搜索。
type SearchSnapshot struct {
	Rows       []SearchRow
	FetchedAt  time.Time
	Partial    bool
	Note       string
	Start, End string
}

func (k SearchKey) request() google.SearchDetailRequest {
	return google.SearchDetailRequest{Property: k.Site, Range: providers.DateRange{StartDate: k.Start, EndDate: k.End}, Dimension: k.Dimension, FilterDimension: k.FilterDimension, Filter: k.Filter}
}

func (k SearchKey) validate() error {
	if k.WorkspaceID <= 0 || strings.TrimSpace(k.Account) == "" {
		return fmt.Errorf("搜索明细缺少工作区或本机授权标识")
	}
	return k.request().Validate()
}

// CollectSearch 按原始行数推进上游分页，按维度原文去重，记录缺失值与覆盖边界。
// 网络阶段不持有数据库锁；出错或被取消时整批放弃，由调用方读回上次成功快照。
func CollectSearch(ctx context.Context, g *google.GSC, scope contracts.Scope, key SearchKey, at time.Time) (SearchSnapshot, error) {
	if err := key.validate(); err != nil {
		return SearchSnapshot{}, err
	}
	if scope.WorkspaceID != key.WorkspaceID {
		return SearchSnapshot{}, fmt.Errorf("搜索明细的工作区与请求作用域不符")
	}
	snap := SearchSnapshot{Start: key.Start, End: key.End, FetchedAt: at.UTC()}
	seen := make(map[string]struct{})
	missing, duplicates := 0, 0
	partial, err := g.WalkSearchDetail(ctx, scope, key.request(), func(page []google.SearchAnalyticsRow) {
		for _, raw := range page {
			value := raw.Keys[0]
			if _, ok := seen[value]; ok {
				duplicates++
				continue
			}
			seen[value] = struct{}{}
			if raw.Clicks == nil || raw.Impressions == nil || raw.CTR == nil || raw.Position == nil {
				missing++
			}
			snap.Rows = append(snap.Rows, SearchRow{Value: value, Clicks: raw.Clicks, Impressions: raw.Impressions, CTR: raw.CTR, Position: raw.Position})
		}
	})
	if err != nil {
		return SearchSnapshot{}, err
	}
	if err := ctx.Err(); err != nil {
		return SearchSnapshot{}, err
	}
	snap.Partial = partial
	snap.Note = "仅含 Search Console 返回的网页搜索明细，上游可能省略部分行。"
	if key.Dimension == "query" || key.FilterDimension == "query" {
		snap.Note += "匿名查询不会出现在按词明细中。"
	}
	if missing > 0 {
		snap.Note += fmt.Sprintf("%d 行缺少指标，缺失不等于 0。", missing)
	}
	if duplicates > 0 {
		snap.Note += fmt.Sprintf("已按原值去除 %d 条重复行。", duplicates)
	}
	if partial {
		snap.Note += fmt.Sprintf("本次超过 %d 条原始行上限，结果已截断。", google.SearchDetailLimit)
	}
	return snap, nil
}
