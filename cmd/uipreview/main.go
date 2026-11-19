// uipreview 在内存中渲染桌面操作面并输出 PNG，用于检查布局。
// 仅作为本地调试工具，不参与发行构建。
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"image/png"
	"os"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/dashboard"
	"mygo-seo/internal/providers"
	appui "mygo-seo/internal/ui"
)

type fakes struct{}

func (fakes) ListSites(context.Context) ([]appui.Site, appui.LoadStatus, error) {
	return []appui.Site{
		{ID: 1, WorkspaceID: 1, Key: "https://demo-a.example/", Domain: "https://demo-a.example/",
			Label: "演示站点 A", Connection: "GSC · siteOwner", DataDate: "2026-11-17"},
		{ID: 2, WorkspaceID: 1, Key: "https://demo-b.example/", Domain: "https://demo-b.example/",
			Label: "演示站点 B", Connection: "GSC · siteFullUser", DataDate: "2026-11-17"},
	}, appui.StatusReady, nil
}

func (fakes) ListSkills(context.Context) ([]appui.Skill, appui.LoadStatus, error) {
	return []appui.Skill{
		{Name: "seo", Version: "a1b2c3d4", Enabled: true, Scope: "本机", IndexState: "native"},
		{Name: "on-page-audit", Version: "d4c3b2a1", Enabled: true, Scope: "本机", IndexState: "native"},
		{Name: "geo-content-optimizer", Version: "0f1e2d3c", Enabled: true, Scope: "本机", IndexState: "native"},
		{Name: "semrush", Version: "9a8b7c6d", Enabled: false, Scope: "本机", IndexState: "native"},
	}, appui.StatusReady, nil
}

func (fakes) LoadSettings(context.Context) (appui.Settings, appui.LoadStatus, error) {
	return appui.Settings{
		Database: "未配置", Model: "未配置", Provider: "未连接",
		OAuth: "已登录 · demo@example.com", Browser: "HTTP 抓取（JS 渲染未启用）",
		Budget: "未配置", Schedules: "无常驻服务", Notifications: "未配置",
		Backup: "见运维文档", DataDeletion: "见运维文档",
	}, appui.StatusReady, nil
}

type overviewFake struct{}

func (overviewFake) Load(_ context.Context, site dashboard.Site, days int) (dashboard.Overview, error) {
	start := time.Date(2026, 10, 23, 0, 0, 0, 0, time.UTC)
	daily := make([]dashboard.DayPoint, 0, 28)
	for i := 0; i < 28; i++ {
		day := start.AddDate(0, 0, i)
		clicks := float64(72 + (i*13)%41)
		impressions := float64(2100 + (i*37)%900)
		sessions := float64(140 + (i*17)%70)
		daily = append(daily, dashboard.DayPoint{
			Date: day.Format("2006-01-02"), Clicks: clicks, Impressions: impressions,
			Sessions: sessions, Users: sessions * 0.76, KeyEvents: 5 + float64(i%4),
		})
	}
	return dashboard.Overview{
		Site: site, Days: days,
		Range:     providersRange("2026-10-23", "2026-11-19"),
		PrevRange: providersRange("2026-09-25", "2026-10-22"),
		Search:    dashboard.SearchTotals{Clicks: 2680, Impressions: 58400, CTR: 0.0459, Position: 12.4},
		Previous:  dashboard.SearchTotals{Clicks: 2410, Impressions: 55100, CTR: 0.0437, Position: 13.1},
		Daily:     daily,
		Queries: []dashboard.QueryRow{
			{Query: "演示关键词 A", Clicks: 320, Impressions: 5100, CTR: 0.0627, Position: 4.2},
			{Query: "演示关键词 B", Clicks: 268, Impressions: 4300, CTR: 0.0623, Position: 5.8},
			{Query: "演示关键词 C", Clicks: 214, Impressions: 3900, CTR: 0.0549, Position: 7.1},
			{Query: "演示关键词 D", Clicks: 176, Impressions: 3400, CTR: 0.0518, Position: 8.4},
			{Query: "演示关键词 E", Clicks: 142, Impressions: 2900, CTR: 0.049, Position: 9.6},
		},
		Pages: []dashboard.PageRow{
			{Page: "https://demo-a.example/", Clicks: 520, Impressions: 9800},
			{Page: "https://demo-a.example/guide", Clicks: 388, Impressions: 7600},
			{Page: "https://demo-a.example/blog/a", Clicks: 214, Impressions: 4100},
			{Page: "https://demo-a.example/blog/b", Clicks: 160, Impressions: 3200},
		},
		GA4: dashboard.GA4Overview{
			Connected: true, PropertyID: "properties/123", PropertyName: "演示站点 A — GA4",
			Sessions: 5210, Users: 3980, Engaged: 3520, KeyEvents: 143,
			PrevSessions: 4930, PrevUsers: 3770, Daily: daily,
			Landings: []dashboard.LandingRow{
				{Page: "/", Sessions: 2100, Users: 1620, KeyEvents: 62},
				{Page: "/guide", Sessions: 1280, Users: 980, KeyEvents: 34},
				{Page: "/blog/a", Sessions: 640, Users: 510, KeyEvents: 21},
				{Page: "/blog/b", Sessions: 420, Users: 350, KeyEvents: 12},
			},
		},
		Status: contracts.StatusComplete,
	}, nil
}

func providersRange(start, end string) providers.DateRange {
	return providers.DateRange{StartDate: start, EndDate: end}
}

type runner struct{}

func (runner) RunReport(context.Context, contracts.Request) (contracts.Result, error) {
	data := map[string]any{
		"status": "complete",
		"rows": []map[string]any{
			{"query": "演示关键词 A", "clicks": 128, "impressions": 4210, "ctr": "3.0%", "position": 8.4},
			{"query": "演示关键词 B", "clicks": 96, "impressions": 3320, "ctr": "2.9%", "position": 11.2},
			{"query": "演示关键词 C", "clicks": 71, "impressions": 2870, "ctr": "2.5%", "position": 14.6},
		},
	}
	raw, _ := json.Marshal(data)
	return contracts.Result{Status: contracts.StatusComplete, Data: raw}, nil
}

type failingSites struct{}

func (failingSites) ListSites(context.Context) ([]appui.Site, appui.LoadStatus, error) {
	return nil, appui.StatusError,
		fmt.Errorf(`provider_unavailable: GSC sites 网络请求失败: Get "https://www.googleapis.com/webmasters/v3/sites": EOF`)
}

func main() {
	shotSize := func(name string, view func(*ui.Context), width, height int) {
		tester := ui.NewTester(view, width, height)
		time.Sleep(100 * time.Millisecond)
		tester.Frame()
		img := tester.Image()
		file, err := os.Create("/tmp/" + name + ".png")
		if err != nil {
			panic(err)
		}
		defer file.Close()
		if err := png.Encode(file, img); err != nil {
			panic(err)
		}
		fmt.Println("/tmp/" + name + ".png")
	}
	shot := func(name string, view func(*ui.Context)) {
		shotSize(name, view, 1180, 760)
	}
	shotDark := func(name string, view func(*ui.Context)) {
		tester := ui.NewTesterWith(view, 1180, 760, ui.TesterOptions{Dark: true})
		time.Sleep(100 * time.Millisecond)
		tester.Frame()
		img := tester.Image()
		file, err := os.Create("/tmp/" + name + ".png")
		if err != nil {
			panic(err)
		}
		defer file.Close()
		if err := png.Encode(file, img); err != nil {
			panic(err)
		}
		fmt.Println("/tmp/" + name + ".png")
	}

	dep := appui.Deps{
		Sites: fakes{}, Skills: fakes{}, Settings: fakes{}, Reports: runner{}, Overview: overviewFake{},
	}
	shell := appui.NewShell(dep)
	_ = shell.LoadSites(context.Background())

	shell.NavTo(appui.PanelOverview)
	shot("preview-overview", shell.Render)
	shotSize("preview-overview-tall", shell.Render, 1180, 2000)
	shell.NavTo(appui.PanelSites)
	shot("preview-sites", shell.Render)
	shell.NavTo(appui.PanelReports)
	shot("preview-reports-catalog", shell.Render)
	_ = shell.RunReportForCurrentSite(context.Background(), "quick-wins")
	shot("preview-reports-result", shell.Render)
	shell.NavTo(appui.PanelSkills)
	shot("preview-skills", shell.Render)
	shotSize("preview-skills-wide", shell.Render, 1800, 1200)
	shell.NavTo(appui.PanelSettings)
	shot("preview-settings", shell.Render)

	broken := appui.NewShell(appui.Deps{Sites: failingSites{}, Skills: fakes{}, Settings: fakes{}, Overview: overviewFake{}})
	shot("preview-error", broken.Render)

	shell.NavTo(appui.PanelOverview)
	shotDark("preview-overview-dark", shell.Render)
}
