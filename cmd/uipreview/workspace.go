package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"mygo-seo/internal/localdb"
	"mygo-seo/internal/seoteam"
	"mygo-seo/internal/sitefile"
	appui "mygo-seo/internal/ui"
)

const (
	previewSiteKey   = "https://demo-a.example/"
	previewPageURL   = previewSiteKey + "guide"
	previewPageTitle = "产品使用指南 · 演示站点 A"
)

// 明细窗口与概览使用同一演示日期；缓存键保留工作区、完整站点、维度和精确过滤值。
func previewSearchKey(site appui.Site, days int, dimension, filterDimension, filter string) sitefile.SearchKey {
	end := time.Date(2026, 11, 19, 0, 0, 0, 0, time.UTC)
	return sitefile.SearchKey{WorkspaceID: site.WorkspaceID, Account: "offline-demo", Site: site.Key,
		Start: end.AddDate(0, 0, 1-days).Format(time.DateOnly), End: end.Format(time.DateOnly),
		Dimension: dimension, FilterDimension: filterDimension, Filter: filter}
}

type previewSearch struct{ db *sql.DB }

// Cached 只在本次 SQLite 中按完整范围读已发布的演示行。
func (s previewSearch) Cached(ctx context.Context, site appui.Site, days int, dimension, filterDimension, filter string) (sitefile.SearchSnapshot, bool, error) {
	return sitefile.CachedSearch(ctx, s.db, previewSearchKey(site, days, dimension, filterDimension, filter))
}

// Refresh 仍只回读合成快照，不接入 GSC，也不把未知范围显示为已采集的空列表。
func (s previewSearch) Refresh(ctx context.Context, site appui.Site, days int, dimension, filterDimension, filter string) (sitefile.SearchSnapshot, error) {
	snap, found, err := s.Cached(ctx, site, days, dimension, filterDimension, filter)
	if err == nil && !found {
		err = fmt.Errorf("所选范围没有演示快照；预览不发起采集")
	}
	return snap, err
}

// seedWorkspace 只在 runPreview 的临时库里保存合成快照、页面证据和一条可离线回放的团队运行。
func seedWorkspace(ctx context.Context, db *sql.DB) (string, error) {
	site := appui.Site{WorkspaceID: 1, Key: previewSiteKey}
	row := func(value string, clicks, impressions, position float64) sitefile.SearchRow {
		return sitefile.SearchRow{Value: value, Clicks: &clicks, Impressions: &impressions, CTR: new(clicks / impressions), Position: &position}
	}
	for _, sample := range []struct {
		key  sitefile.SearchKey
		rows []sitefile.SearchRow
	}{
		{previewSearchKey(site, 28, "page", "", ""), []sitefile.SearchRow{
			row(previewSiteKey, 520, 9800, 6.7), row(previewPageURL, 388, 7600, 8.4), row(previewSiteKey+"blog/a", 214, 4100, 11.2),
		}},
		{previewSearchKey(site, 28, "query", "page", previewPageURL), []sitefile.SearchRow{
			row("演示关键词 A", 250, 4000, 4.2), row("演示关键词 B", 96, 1600, 6.8),
		}},
	} {
		if _, err := sitefile.PublishSearch(ctx, db, sample.key, sitefile.SearchSnapshot{Start: sample.key.Start, End: sample.key.End,
			FetchedAt: time.Now(), Note: "离线演示：搜索行与指标均为合成数据。", Rows: sample.rows}); err != nil {
			return "", err
		}
	}
	history, err := sitefile.Open(db)
	if err != nil {
		return "", err
	}
	scope := sitefile.Scope{WorkspaceID: site.WorkspaceID, SiteKey: site.Key}
	audit, err := history.Begin(ctx, scope, "audit-page", previewPageURL)
	if err != nil {
		return "", err
	}
	audit.Status, audit.Requested, audit.Checked, audit.Failed = "succeeded", new(1), new(1), new(0)
	if err := history.Record(ctx, scope, audit, []sitefile.Page{{URL: previewPageURL, FinalURL: previewPageURL, Title: previewPageTitle,
		Requested: true, Checked: true, Crawled: true, HTTPStatus: 200, CanonicalStatus: "未声明",
		Evidence: []sitefile.Issue{{RuleID: "canonical_missing", Severity: "low", Category: "canonical", Title: "缺少规范链接", Detail: "演示指南未声明首选地址。"}},
	}}); err != nil {
		return "", err
	}
	// 改动回看演示数据：一条登记改动 + 一条字段级 drift，数值都是合成数据。
	manualDetail, _ := json.Marshal(map[string]string{"kind": "title", "note": "把标题改成更具体的产品描述（离线演示）"})
	if err := localdb.AppendChange(db, site.Key, "manual", previewPageURL,
		time.Date(2026, 11, 12, 9, 0, 0, 0, time.UTC).Unix(), string(manualDetail)); err != nil {
		return "", err
	}
	if err := localdb.AppendChange(db, site.Key, "drift:title", previewPageURL,
		time.Date(2026, 11, 11, 9, 0, 0, 0, time.UTC).Unix(),
		`{"kind":"title","severity":"high","before":"旧标题 · 演示站点 A","after":"产品使用指南 · 演示站点 A"}`); err != nil {
		return "", err
	}
	if err := localdb.AppendChange(db, site.Key, "drift:baseline", previewPageURL,
		time.Date(2026, 10, 28, 9, 0, 0, 0, time.UTC).Unix(),
		`{"title":"旧标题 · 演示站点 A","description":"旧摘要","canonical":"https://demo-a.example/guide","robots":"","sitemaps":[],"h1":["产品使用指南"]}`); err != nil {
		return "", err
	}
	team, err := seoteam.Open(db)
	if err != nil {
		return "", err
	}
	teamScope := seoteam.Scope(scope)
	return team.Start(ctx, seoteam.Request{Scope: teamScope, Template: "opportunities", Question: "演示站点 A 有哪些搜索机会和技术问题值得跟进？",
		Engine: seoteam.EngineTeam, Analyst: "search", Technical: "technical", Reviewer: "review", Confirmed: true,
		Evidence: []seoteam.Evidence{
			{Scope: teamScope, ID: "E1", Kind: "gsc", Target: site.Key, Summary: "clicks=2680;impressions=58400"},
			{Scope: teamScope, ID: "E2", Kind: "audit", Target: audit.ID, Summary: "checked=1;issues=1"},
		},
	}, previewTeamModel{})
}

type previewTeamModel struct{}

// Chat 只供预置记录时使用；三个固定回复走引擎的正常校验、交接及报告生成，窗口不持有该模型。
func (previewTeamModel) Chat(ctx context.Context, profile, _, _ string) (seoteam.Reply, error) {
	if err := ctx.Err(); err != nil {
		return seoteam.Reply{}, err
	}
	var text string
	switch profile {
	case "search":
		text = `{"findings":[{"kind":"fact","point":"observed","evidence_ids":["E1"]}]}`
	case "technical":
		text = `{"findings":[{"kind":"recommendation","point":"check_coverage","evidence_ids":["E2"]}]}`
	case "review":
		text = `{"reviews":[{"id":"S1","decision":"accept"},{"id":"T1","decision":"accept"}]}`
	default:
		return seoteam.Reply{}, fmt.Errorf("未知演示角色 %q", profile)
	}
	return seoteam.Reply{Text: text, Model: "preview-" + profile}, nil
}
