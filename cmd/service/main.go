// service 是可选常驻入口：按间隔运行调度器，执行到期计划（含周审计）。
// 未设置 DSN 或 PG 不可达时明确提示“暂停/无执行器”，不假装后台仍在运行。
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/netproxy"
	"mygo-seo/internal/reports"
	"mygo-seo/internal/service"
	"mygo-seo/internal/store"
)

// main 启动常驻服务；所有计划站点必须显式配置，否则不承诺后台继续。
func main() {
	netproxy.Bootstrap()
	dsn := os.Getenv("MYGO_SEO_DSN")
	if dsn == "" {
		log.Printf("未设置 MYGO_SEO_DSN：常驻服务不启动，计划任务显示为“暂停/无执行器”")
		os.Exit(2)
	}
	interval := 30 * time.Second
	if raw := os.Getenv("MYGO_SEO_SERVICE_INTERVAL"); raw != "" {
		if parsed, err := time.ParseDuration(raw); err == nil && parsed > 0 {
			interval = parsed
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(ctx, dsn)
	if err != nil {
		log.Printf("PostgreSQL 不可达，常驻服务不启动: %v", err)
		os.Exit(2)
	}
	defer st.Close()

	sites, err := loadSites()
	if err != nil {
		log.Printf("站点配置非法，常驻服务不启动: %v", err)
		os.Exit(2)
	}
	if len(sites) == 0 {
		log.Printf("未配置 MYGO_SEO_SERVICE_SITES：没有执行器，计划任务显示为“暂停/无执行器”")
		os.Exit(2)
	}

	reportService := reports.NewService(reports.ProductionDepsFromEnv())
	weekly := service.NewWeekly(service.ReportRunnerAdapter{Runner: reportService.Runner})
	scheduler := service.NewScheduler(st,
		service.WithSites(sites...),
		service.WithWeekly(weekly),
	)

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	log.Printf("常驻服务启动：%d 个站点，间隔 %s", len(sites), interval)
	for {
		if err := scheduler.Tick(ctx, time.Now()); err != nil {
			log.Printf("调度 Tick 失败: %v", err)
		}
		select {
		case <-ctx.Done():
			log.Printf("常驻服务停止；此后计划任务不会在后台继续")
			return
		case <-ticker.C:
		}
	}
}

// loadSites 从 MYGO_SEO_SERVICE_SITES 读取形如 [[workspaceId, siteId], ...] 的站点列表。
func loadSites() ([]contracts.Scope, error) {
	raw := os.Getenv("MYGO_SEO_SERVICE_SITES")
	if raw == "" {
		return nil, nil
	}
	var pairs [][]int64
	if err := json.Unmarshal([]byte(raw), &pairs); err != nil {
		return nil, fmt.Errorf("解析 MYGO_SEO_SERVICE_SITES 失败: %w", err)
	}
	scopes := make([]contracts.Scope, 0, len(pairs))
	for _, pair := range pairs {
		if len(pair) != 2 {
			return nil, fmt.Errorf("站点配置必须是 [workspaceId, siteId]，实际 %s", strconv.Itoa(len(pair))+" 项")
		}
		scope := contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: pair[0], SiteID: pair[1]}
		if err := scope.Validate(); err != nil {
			return nil, err
		}
		scopes = append(scopes, scope)
	}
	return scopes, nil
}
