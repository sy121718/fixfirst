package main

import (
	"context"
	"strings"
	"time"

	appui "mygo-seo/internal/ui"

	"mygo-seo/internal/research"
	"mygo-seo/internal/researchdata"
)

const (
	previewResearchOld = "research-serp-old"
	previewResearchNew = "research-serp-new"
	previewResearchKW  = "research-ranked"
)

// researchFake 提供离线研究记录；预览不会发起任何付费调用。
type researchFake struct{}

func previewResearchRuns() []researchdata.Run {
	start := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	base := researchdata.Run{
		WorkspaceID: 1, SiteKey: previewSiteKey, Target: previewSiteKey, TargetDomain: "demo-a.example",
		ScopeMode: research.ScopePrefix, Country: "us", Language: "en", Device: research.DeviceDesktop,
		Depth: 20, Limit: 100, CostActual: "0.060000", CostCurrency: "USD", CostSource: "endpoint",
		KBStatus: researchdata.KBStatusIndexed, Provider: research.ProviderDataForSEO,
	}
	old := base
	old.ID = previewResearchOld
	old.Action = research.ActionSerp
	old.RequestHash = "8f3a9c1d4b7e2a5c8f3a9c1d4b7e2a5c"
	old.Status = researchdata.StatusSucceeded
	old.RowsCount = 4
	old.KBStatus = researchdata.KBStatusLocalOnly
	old.StartedAt = start.Add(-2 * time.Hour)
	oldFinished := start.Add(-118 * time.Minute)
	old.FinishedAt = &oldFinished

	current := base
	current.ID = previewResearchNew
	current.Action = research.ActionSerp
	current.RequestHash = old.RequestHash
	current.Status = researchdata.StatusSucceeded
	current.KBStatus = researchdata.KBStatusLocalOnly
	current.RowsCount = 5
	current.StartedAt = start
	finished := start.Add(2 * time.Minute)
	current.FinishedAt = &finished

	ranked := base
	ranked.ID = previewResearchKW
	ranked.Action = research.ActionRankedKeywords
	ranked.RequestHash = "1c2d3e4f5a6b7c8d9e0f1a2b3c4d5e6f"
	ranked.Status = researchdata.StatusSucceeded
	ranked.KBStatus = researchdata.KBStatusLocalOnly
	ranked.RowsCount = 3
	ranked.CostActual = "0.050000"
	ranked.StartedAt = start.Add(-24 * time.Hour)
	rankedFinished := start.Add(-23 * time.Hour)
	ranked.FinishedAt = &rankedFinished
	return []researchdata.Run{current, ranked, old}
}

func previewOldRows() []researchdata.Row {
	return researchdata.NormalizeRows(research.ActionSerp, []map[string]any{
		{"keyword": "seo audit", "position": 5, "url": "https://demo-a.example/a", "domain": "demo-a.example", "title": "SEO Audit"},
		{"keyword": "seo audit", "position": 2, "url": "https://other.example/b", "domain": "other.example", "title": "Other B"},
		{"keyword": "index coverage", "position": 9, "url": "https://demo-a.example/c", "domain": "demo-a.example", "title": "Index Coverage"},
		{"keyword": "index coverage", "position": 3, "url": "https://other.example/d", "domain": "other.example", "title": "Other D"},
	})
}

func previewNewRows() []researchdata.Row {
	return researchdata.NormalizeRows(research.ActionSerp, []map[string]any{
		{"keyword": "seo audit", "position": 3, "url": "https://demo-a.example/a", "domain": "demo-a.example", "title": "SEO Audit"},
		{"keyword": "seo audit", "position": 2, "url": "https://other.example/b", "domain": "other.example", "title": "Other B"},
		{"keyword": "seo audit", "position": 4, "url": "https://new.example/x", "domain": "new.example", "title": "New X"},
		{"keyword": "index coverage", "position": 6, "url": "https://demo-a.example/c", "domain": "demo-a.example", "title": "Index Coverage"},
		{"keyword": "index coverage", "position": 3, "url": "https://other.example/d", "domain": "other.example", "title": "Other D"},
	})
}

func previewRankedRows() []researchdata.Row {
	return researchdata.NormalizeRows(research.ActionRankedKeywords, []map[string]any{
		{"keyword": "seo audit", "position": 3, "url": "https://demo-a.example/a", "domain": "demo-a.example", "search_volume": 1200, "etv": 42},
		{"keyword": "index coverage", "position": 6, "url": "https://demo-a.example/c", "domain": "demo-a.example", "search_volume": 480, "etv": 12},
		{"keyword": "technical seo", "position": 12, "url": "https://demo-a.example/e", "domain": "demo-a.example", "search_volume": 260, "etv": 3},
	})
}

func (researchFake) Status() appui.ResearchStatus {
	return appui.ResearchStatus{Configured: true, Path: "config.local.json"}
}

func (researchFake) Prepare(_ appui.Site, draft appui.ResearchDraft) (researchdata.Preview, error) {
	keywords := splitPreviewTerms(draft.Keywords)
	estimate := "0.02"
	if len(keywords) > 0 {
		estimate = "0.06"
	}
	return researchdata.Preview{
		Action: draft.Action, Target: previewSiteKey, ScopeMode: research.ScopePrefix,
		Country: "us", Language: "en", Device: research.DeviceDesktop,
		Keywords: keywords, Depth: 20, Limit: 100, Estimate: estimate,
		Notes: []string{"每个关键词单独读取 SERP；实际费用以端点为准"},
	}, nil
}

func splitPreviewTerms(raw string) []string {
	return strings.FieldsFunc(raw, func(r rune) bool {
		return r == '\n' || r == ',' || r == '，' || r == ';' || r == '；'
	})
}

func (researchFake) Run(context.Context, appui.Site, appui.ResearchDraft) (researchdata.Run, error) {
	return previewResearchRuns()[0], nil
}

func (researchFake) Continue(context.Context, appui.Site, string) (researchdata.Run, error) {
	return previewResearchRuns()[0], nil
}

func (researchFake) RetryArchive(context.Context, appui.Site, string) (researchdata.Run, error) {
	return previewResearchRuns()[0], nil
}

func (researchFake) Recent(appui.Site) ([]researchdata.Run, error) {
	return previewResearchRuns(), nil
}

func (f researchFake) Get(_ appui.Site, runID string) (researchdata.Run, error) {
	for _, run := range previewResearchRuns() {
		if run.ID == runID {
			return run, nil
		}
	}
	return previewResearchRuns()[0], nil
}

func (researchFake) Runs(_ appui.Site, action string, _ time.Time) ([]researchdata.Run, error) {
	runs := previewResearchRuns()
	matched := make([]researchdata.Run, 0, 2)
	for _, run := range runs {
		if run.Action == action {
			matched = append(matched, run)
		}
	}
	return matched, nil
}

func (researchFake) Rows(_ appui.Site, runID string) ([]researchdata.Row, error) {
	switch runID {
	case previewResearchOld:
		return previewOldRows(), nil
	case previewResearchNew:
		return previewNewRows(), nil
	case previewResearchKW:
		return previewRankedRows(), nil
	}
	return nil, nil
}

func (researchFake) Tasks(appui.Site, string) ([]researchdata.Task, error) { return nil, nil }

func (researchFake) Diff(_ appui.Site, before, after researchdata.Run) (researchdata.Diff, error) {
	return researchdata.DiffRuns(before, after, previewOldRows(), previewNewRows()), nil
}
