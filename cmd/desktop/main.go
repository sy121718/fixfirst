// desktop 是 MyGo SEO 工作台的桌面入口。
// 单机模式只使用本机 SQLite；不连接 PostgreSQL。
package main

import (
	"log"

	"github.com/egoist/mygo"

	"mygo-seo/internal/app"
	"mygo-seo/internal/contracts"
	"mygo-seo/internal/mcp"
	"mygo-seo/internal/netproxy"
	"mygo-seo/internal/reports"
	appui "mygo-seo/internal/ui"
)

func main() {
	// 默认启用自动代理，必须在任何网络客户端发起请求前安装到默认 Transport。
	netproxy.Bootstrap()
	registry := contracts.NewRegistry()
	dispatcher := app.New(registry)
	// 报告经统一 Dispatcher；生产数据依赖尚未注入时显式 dependency_missing。
	reportService := reports.NewService(reports.ProductionDepsFromEnv())
	mcp.RegisterReportHandlers(dispatcher, reportService)
	mcp.RegisterAllReportOperations(dispatcher, reportService)
	shell := appui.NewDesktopShell(appui.DesktopOptions{
		Dispatcher: dispatcher,
		Deps: appui.Deps{
			Sites:       appui.LiveSiteSource{},
			Skills:      appui.LiveSkillSource{},
			Settings:    appui.LiveSettingsSource{},
			Overview:    &appui.LiveOverviewRunner{},
			SkillRunner: appui.NewLiveSkillRunner(reportService),
		},
	})

	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{
			Title:     "MyGo SEO 工作台",
			Width:     1180,
			Height:    760,
			MinWidth:  900,
			MinHeight: 560,
			StateKey:  "main",
			Content:   shell.Content(),
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
