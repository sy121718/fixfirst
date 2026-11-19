// uipreview 在内存中渲染桌面操作面并输出 PNG，用于检查布局。
// 仅作为本地调试工具，不参与发行构建。
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"image/png"
	"os"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/contracts"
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
		Sites: fakes{}, Skills: fakes{}, Settings: fakes{}, Reports: runner{},
	}
	shell := appui.NewShell(dep)
	_ = shell.LoadSites(context.Background())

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

	broken := appui.NewShell(appui.Deps{Sites: failingSites{}, Skills: fakes{}, Settings: fakes{}})
	shot("preview-error", broken.Render)

	shell.NavTo(appui.PanelSettings)
	shotDark("preview-settings-dark", shell.Render)
}
