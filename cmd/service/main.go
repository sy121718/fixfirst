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
	"mygo-seo/internal/knowledge"
	"mygo-seo/internal/netproxy"
	"mygo-seo/internal/reports"
	"mygo-seo/internal/service"
	"mygo-seo/internal/store"
)

// agentEnabled 报告是否启用 agent 编排；只有显式设置为 1 才启用高成本路径。
func agentEnabled(raw string) bool { return raw == "1" }

// knowledgeEnabled 报告是否启用可选 PG 知识库；产品默认仍走 SQLite docbase。
func knowledgeEnabled(raw string) bool { return raw == "1" }

// agentDAGPlanEntry 是 MYGO_SEO_AGENT_PLANS 中一条计划配置。
type agentDAGPlanEntry struct {
	WorkspaceID int64  `json:"workspaceId"`
	SiteID      int64  `json:"siteId"`
	ScheduleKey string `json:"scheduleKey"`
	Timezone    string `json:"timezone"`
	Hour        int    `json:"hour"`
	Minute      int    `json:"minute"`
}

// parseAgentDAGPlans 解析显式配置的 agent DAG 计划；空配置表示不装载任何计划。
func parseAgentDAGPlans(raw string) ([]service.AgentDAGPlan, error) {
	if raw == "" {
		return nil, nil
	}
	var entries []agentDAGPlanEntry
	if err := json.Unmarshal([]byte(raw), &entries); err != nil {
		return nil, fmt.Errorf("解析 MYGO_SEO_AGENT_PLANS 失败: %w", err)
	}
	plans := make([]service.AgentDAGPlan, 0, len(entries))
	for _, entry := range entries {
		scope := contracts.Scope{
			Level: contracts.ScopeSite, WorkspaceID: entry.WorkspaceID, SiteID: entry.SiteID,
		}
		if err := scope.Validate(); err != nil {
			return nil, err
		}
		if entry.ScheduleKey == "" || entry.Hour < 0 || entry.Hour > 23 || entry.Minute < 0 || entry.Minute > 59 {
			return nil, fmt.Errorf("agent DAG 计划配置非法: %+v", entry)
		}
		plans = append(plans, service.AgentDAGPlan{
			Scope: scope, ScheduleKey: entry.ScheduleKey,
			Timezone: entry.Timezone, Hour: entry.Hour, Minute: entry.Minute,
		})
	}
	return plans, nil
}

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
	agentOn := agentEnabled(os.Getenv("MYGO_SEO_AGENT_ENABLED"))
	// 默认路径保持原行为：只有周审计执行器。
	opts := []service.SchedulerOption{
		service.WithSites(sites...),
		service.WithWeekly(weekly),
	}
	if agentOn {
		knowledgeOn := knowledgeEnabled(os.Getenv("MYGO_SEO_KNOWLEDGE_ENABLED"))
		var dagOpts []service.AgentDAGOption
		if knowledgeOn {
			// PG 知识库是显式可选后端；nil embedder 表示只走关键词，不产生模型费用。
			dagOpts = append(dagOpts, service.WithAgentDAGKnowledge(knowledge.New(st, nil)))
		}
		dag := service.NewAgentDAGExecutor(st, reportService.Runner, dagOpts...)
		opts = []service.SchedulerOption{
			service.WithSites(sites...),
			service.WithExecutor(service.NewKindExecutor(weekly, dag)),
		}
		log.Printf("agent 编排已启用（显式开关）；PG 知识库=%v", knowledgeOn)
	}
	scheduler := service.NewScheduler(st, opts...)
	if agentOn {
		plans, err := parseAgentDAGPlans(os.Getenv("MYGO_SEO_AGENT_PLANS"))
		if err != nil {
			log.Printf("agent DAG 计划配置非法，常驻服务不启动: %v", err)
			os.Exit(2)
		}
		count, err := service.BootstrapAgentDAGPlans(ctx, scheduler, plans)
		if err != nil {
			log.Printf("装载 agent DAG 计划失败，常驻服务不启动: %v", err)
			os.Exit(2)
		}
		log.Printf("已装载 %d 条 agent DAG 计划", count)
	}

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
