// desktop 是 MyGo SEO 工作台的桌面入口。
// 单机模式只使用本机 SQLite；不连接 PostgreSQL。
package main

import (
	"context"
	"log"

	"github.com/egoist/mygo"

	"mygo-seo/internal/app"
	"mygo-seo/internal/automation"
	"mygo-seo/internal/browser"
	"mygo-seo/internal/contracts"
	"mygo-seo/internal/crawl"
	"mygo-seo/internal/imbot"
	"mygo-seo/internal/indexing"
	"mygo-seo/internal/localcfg"
	"mygo-seo/internal/localdb"
	"mygo-seo/internal/mcp"
	"mygo-seo/internal/netproxy"
	"mygo-seo/internal/reports"
	appui "mygo-seo/internal/ui"
)

// openDesktopTaskStore 打开桌面任务存储；失败时返回 nil，界面显式降级。
func openDesktopTaskStore() *automation.Store {
	storeCfg, err := localcfg.Open()
	if err != nil {
		log.Printf("打开本地配置失败: %v", err)
		return nil
	}
	db, err := localdb.OpenDefault()
	if err != nil {
		log.Printf("打开本地数据库失败: %v", err)
		return nil
	}
	store, err := automation.OpenSQLite(db, storeCfg.Path("automation-tasks.json"))
	if err != nil {
		log.Printf("打开任务存储失败: %v", err)
		return nil
	}
	return store
}

func main() {
	// 默认启用自动代理，必须在任何网络客户端发起请求前安装到默认 Transport。
	netproxy.Bootstrap()
	registry := contracts.NewRegistryWithExtensions()
	dispatcher := app.New(registry)
	// 报告经统一 Dispatcher；生产数据依赖缺失时显式 dependency_missing。
	productionDeps := reports.ProductionDepsFromEnv()
	reportService := reports.NewService(productionDeps)
	mcp.RegisterReportHandlersWithDeps(dispatcher, reportService, productionDeps, mcp.ProductionToolDeps())
	mcp.RegisterExtendedHandlers(dispatcher, reportService, productionDeps)
	mcp.RegisterAllReportOperations(dispatcher, reportService)
	// 六个提交动作与 CLI/MCP 共用同一份 operation 注册；桌面无数据库时显式降级。
	indexing.RegisterSubmitActions(dispatcher, indexing.NewSubmitter(nil))

	// 浏览器桥：默认关闭；未安装 host 时各工具返回 dependency_missing，不 panic。
	bridgeCfg := browser.LoadConfig(nil)
	if localStore, err := localcfg.Open(); err == nil {
		bridgeCfg = browser.LoadConfig(localStore)
		manager := browser.NewManager(browser.DialDesktop)
		manager.SetEnabled(bridgeCfg.Enabled)
		tools := &browser.Tools{Manager: manager, Policy: browser.NewPolicy(nil)}
		browser.RegisterSpecs(registry)
		browser.RegisterBrowserOperations(dispatcher, tools)
		if bridgeCfg.Enabled {
			crawl.SetBrowserRenderer(&browser.Renderer{Manager: manager, Policy: tools.Policy})
			go func() {
				if err := manager.Serve(context.Background(), browser.DesktopToken()); err != nil {
					log.Printf("浏览器桥监听失败: %v", err)
				}
			}()
		}
	} else {
		log.Printf("浏览器桥配置不可用，保持关闭: %v", err)
	}

	// 任务控制与内容面板共用本机任务存储：SQLite 读操作每次直接查库，多个 Store 实例不产生陈旧缓存。
	taskStore := openDesktopTaskStore()
	siteSource := appui.LiveSiteSource{}
	skillRunner := appui.NewLiveSkillRunner(reportService)
	liveNotify := appui.NewLiveNotifications()
	var liveIMBot *appui.LiveIMBot
	liveAuto := appui.NewLiveAutomation(appui.DispatcherRunner{Dispatcher: dispatcher}, skillRunner, func(task automation.Task) {
		liveNotify.NotifyTask(task)
		if liveIMBot != nil {
			liveIMBot.NotifyTask(task)
		}
	})

	mcpServer := mcp.New(registry, dispatcher)
	localDB, _ := localdb.OpenDefault()
	botMgr, botErr := imbot.NewManager(imbot.ManagerOpts{
		DB:         localDB,
		MCP:        mcpServer,
		Automation: liveAuto.Service(),
		Sites: func(ctx context.Context) ([]imbot.SiteOption, error) {
			list, _, err := siteSource.ListSites(ctx)
			if err != nil {
				return nil, err
			}
			out := make([]imbot.SiteOption, 0, len(list))
			for _, item := range list {
				out = append(out, imbot.SiteOption{
					Key: item.Key, Label: item.Label, GA4Property: item.GA4Property,
				})
			}
			return out, nil
		},
	})
	botCtx, botCancel := context.WithCancel(context.Background())
	defer botCancel()
	if botErr != nil {
		log.Printf("初始化内置机器人失败: %v", botErr)
	} else {
		if err := botMgr.Start(botCtx, "desktop"); err != nil {
			log.Printf("启动内置机器人失败: %v", err)
		}
		defer botMgr.Stop()
	}
	liveIMBot = appui.NewLiveIMBot(botMgr)

	shell := appui.NewDesktopShell(appui.DesktopOptions{
		Dispatcher: dispatcher,
		Deps: appui.Deps{
			Sites:         siteSource,
			Contribution:  reportService,
			ChangeImpact:  reportService,
			Portfolio:     reportService,
			TaskCtl:       DesktopTaskController{Store: taskStore},
			Content:       DesktopContentSource{Tasks: taskStore, Sites: siteSource},
			Skills:        appui.LiveSkillSource{},
			Settings:      appui.LiveSettingsSource{},
			Overview:      &appui.LiveOverviewRunner{},
			SkillRunner:   skillRunner,
			Notifications: liveNotify,
			Automation:    liveAuto,
			IMBot:         liveIMBot,
		},
	})

	if err := registerDesktopIcon(); err != nil {
		log.Printf("注册桌面图标失败: %v", err)
	}
	mygo.App.SetName("FixFirst")
	mygo.App.WhenReady(func() {
		window := mygo.NewWindow(mygo.WindowOptions{
			Title:     "FixFirst · SEO 工作台",
			Width:     1180,
			Height:    760,
			MinWidth:  900,
			MinHeight: 560,
			StateKey:  "main",
			Content:   shell.Content(),
		})
		if err := window.SetIcon(desktopIcon); err != nil {
			log.Printf("设置窗口图标失败: %v", err)
		}
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
