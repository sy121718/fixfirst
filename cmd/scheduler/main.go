// scheduler 是 MyGo SEO 的本地常驻调度器。
// 它独立于桌面窗口运行，读取本机自动化任务与通知配置，按计划触发任务。
package main

import (
	"context"
	"encoding/json"
	"flag"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"mygo-seo/internal/app"
	"mygo-seo/internal/automation"
	"mygo-seo/internal/contracts"
	"mygo-seo/internal/imbot"
	"mygo-seo/internal/localcfg"
	"mygo-seo/internal/localdb"
	"mygo-seo/internal/mcp"
	"mygo-seo/internal/netproxy"
	"mygo-seo/internal/notify"
	"mygo-seo/internal/reports"
	"mygo-seo/internal/skills/native"
)

type reportAdapter struct{ service *reports.Service }

func (a reportAdapter) RunReport(ctx context.Context, request contracts.Request) (contracts.Result, error) {
	id := strings.TrimPrefix(request.Operation, "report.")
	return a.service.RunReport(ctx, request.Scope, id, request.Params)
}

type skillAdapter struct{ registry *native.Registry }

func (a skillAdapter) RunSkill(ctx context.Context, skill string, scope contracts.Scope,
	params json.RawMessage) (contracts.Result, error) {
	return a.registry.Run(ctx, skill, native.Input{Scope: scope, Params: params})
}

func main() {
	once := flag.Bool("once", false, "只执行一次到期检查后退出")
	interval := flag.Duration("interval", 30*time.Second, "调度检查间隔")
	flag.Parse()

	storeCfg, err := localcfg.Open()
	if err != nil {
		log.Fatalf("读取本机配置失败: %v", err)
	}
	netproxy.Bootstrap()
	db, err := localdb.OpenDefault()
	if err != nil {
		log.Fatalf("打开本地 SQLite 失败: %v", err)
	}
	taskStore, err := automation.OpenSQLite(db, storeCfg.Path("automation-tasks.json"))
	if err != nil {
		log.Fatalf("读取自动化任务失败: %v", err)
	}
	productionDeps := reports.ProductionDepsFromEnv()
	reportService := reports.NewService(productionDeps)
	mcpRegistry := contracts.NewRegistryWithExtensions()
	dispatcher := app.New(mcpRegistry)
	mcp.RegisterReportHandlersWithDeps(dispatcher, reportService, productionDeps, mcp.ProductionToolDeps())
	mcp.RegisterExtendedHandlers(dispatcher, reportService, productionDeps)
	mcp.RegisterAllReportOperations(dispatcher, reportService)
	mcpServer := mcp.New(mcpRegistry, dispatcher)

	workDir := storeCfg.Path("skill-runs")
	_ = os.MkdirAll(workDir, 0o700)
	registry := native.NewRegistry(native.Deps{Reports: reportService, WorkDir: workDir})
	service := automation.NewService(taskStore, reportAdapter{service: reportService})
	service.SetSkillRunner(skillAdapter{registry: registry})
	botMgr, botErr := imbot.NewManager(imbot.ManagerOpts{
		ConfigDir:  storeCfg.Root,
		DB:         db,
		MCP:        mcpServer,
		Automation: service,
	})
	if botErr != nil {
		log.Printf("初始化内置机器人失败（仅影响机器人接入）: %v", botErr)
	}
	service.SetNotifier(func(task automation.Task) {
		sendNotification(storeCfg, task)
		if botMgr != nil {
			botMgr.NotifyTask(task)
		}
	})

	heartbeatPath := storeCfg.Path("scheduler-heartbeat.json")
	if heartbeat, running := automation.ReadHeartbeat(heartbeatPath, 90*time.Second); running {
		log.Fatalf("常驻调度器已在运行（PID %d）", heartbeat.PID)
	}
	writeHeartbeat(heartbeatPath, taskStore, service)
	if *once {
		ran := service.RunDue(time.Now())
		automation.RemoveHeartbeat(heartbeatPath)
		log.Printf("常驻调度器单次检查完成，触发 %d 个计划任务", ran)
		return
	}

	botCtx, botCancel := context.WithCancel(context.Background())
	defer botCancel()
	if botMgr != nil {
		if err := botMgr.Start(botCtx, "scheduler"); err != nil {
			log.Printf("启动内置机器人失败: %v", err)
		}
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	ticker := time.NewTicker(*interval)
	defer ticker.Stop()
	log.Printf("常驻调度器已启动（PID %d，间隔 %s）", os.Getpid(), interval.String())
	for {
		select {
		case <-stop:
			botCancel()
			if botMgr != nil {
				botMgr.Stop()
			}
			automation.RemoveHeartbeat(heartbeatPath)
			log.Printf("常驻调度器已停止")
			return
		case now := <-ticker.C:
			if botMgr != nil {
				botMgr.ReloadFromDiskIfChanged(botCtx)
			}
			ran := service.RunDue(now)
			if ran > 0 {
				log.Printf("触发 %d 个计划任务", ran)
			}
			writeHeartbeat(heartbeatPath, taskStore, service)
		}
	}
}

func writeHeartbeat(path string, store *automation.Store, service *automation.Service) {
	_ = automation.WriteHeartbeat(path, automation.Heartbeat{
		PID: os.Getpid(), UpdatedAt: time.Now(), Schedules: len(store.ListSchedules()),
	})
}

func sendNotification(storeCfg *localcfg.Store, task automation.Task) {
	cfg, err := notify.Load(storeCfg.Path("notifications.json"))
	if err != nil || !cfg.Enabled {
		return
	}
	title := "FixFirst · 任务完成"
	if task.Status == automation.StatusFailed {
		title = "FixFirst · 任务失败"
	}
	body := "站点：" + task.SiteLabel + "\n工作流：" + task.WorkflowTitle + "\n状态：" + string(task.Status)
	if task.Result != nil {
		body += " · 报告：" + task.Result.Status
	}
	if task.Error != "" {
		body += "\n错误：" + task.Error
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := notify.NewClient(cfg).Send(ctx, notify.Message{
		Title: title, Body: body, Site: task.SiteLabel, Status: string(task.Status), At: task.UpdatedAt,
	}); err != nil {
		log.Printf("通知发送失败: %v", err)
	}
}
