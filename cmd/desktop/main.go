// desktop 是 MyGo SEO 工作台的桌面入口。
// 有 DSN 时接入 T02 存储与统一 Dispatcher；无 DSN 或 PG 不可达时显式降级。
package main

import (
	"context"
	"log"
	"os"

	"github.com/egoist/mygo"

	"mygo-seo/internal/app"
	"mygo-seo/internal/contracts"
	"mygo-seo/internal/mcp"
	"mygo-seo/internal/reports"
	"mygo-seo/internal/store"
	appui "mygo-seo/internal/ui"
)

func main() {
	registry := contracts.NewRegistry()

	var db *store.Store
	if dsn := os.Getenv("MYGO_SEO_DSN"); dsn != "" {
		opened, err := store.Open(context.Background(), dsn)
		if err != nil {
			log.Printf("PostgreSQL 不可达，桌面以 dependency_missing 启动: %v", err)
		} else {
			db = opened
			defer db.Close()
		}
	} else {
		log.Printf("未设置 MYGO_SEO_DSN，桌面以 dependency_missing 启动")
	}

	dispatcher := app.New(registry, db)
	// 报告经统一 Dispatcher；生产数据依赖尚未注入时显式 dependency_missing。
	reportService := reports.NewService(reports.ProductionDepsFromEnv())
	mcp.RegisterReportHandlers(dispatcher, reportService)
	mcp.RegisterAllReportOperations(dispatcher, reportService)
	shell := appui.NewDesktopShell(appui.DesktopOptions{
		Store:      db,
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
