package integration_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/knowledge"
	"mygo-seo/internal/reports"
	"mygo-seo/internal/service"
)

// t11ReportDeps 提供无需外部网络的报告数据依赖。
func t11ReportDeps() reports.DataDeps {
	return reports.DataDeps{
		GSC: func(context.Context, contracts.Scope, reports.GSCQuery) (reports.GSCData, error) {
			return reports.GSCData{
				Status:    contracts.StatusComplete,
				StartDate: "2026-10-01",
				EndDate:   "2026-10-28",
				Source:    "test",
				Rows: []reports.GSCRow{{
					Query: "example query", Page: "https://example.com/a",
					Clicks: 1, Impressions: 100, CTR: 0.01, Position: 5,
					HasClicks: true, HasImpr: true, HasCTR: true, HasPosition: true,
				}},
			}, nil
		},
	}
}

// TestAgentDAGThroughScheduler 验证 agent 编排经调度器真实执行并留下证据与验收结论。
func TestAgentDAGThroughScheduler(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "agent-dag-service")
	scope := siteScope(ws, site)
	ctx := context.Background()
	report := reports.NewService(t11ReportDeps())

	dag := service.NewAgentDAGExecutor(testStore, report.Runner)
	sched := service.NewScheduler(testStore,
		service.WithSites(scope),
		service.WithExecutor(service.NewKindExecutor(nil, dag)),
	)
	spec := service.ScheduleSpec{
		Scope: scope, Kind: service.KindAgentDAG, ScheduleKey: "daily-dag",
		Timezone: "UTC", Hour: 9, Minute: 0, Enabled: true,
	}
	if _, err := sched.UpsertSchedule(ctx, spec); err != nil {
		t.Fatalf("写入 agent DAG 计划失败: %v", err)
	}
	at := time.Date(2026, 11, 16, 9, 0, 0, 0, time.UTC)
	if err := sched.Tick(ctx, at); err != nil {
		t.Fatalf("执行 agent DAG 计划失败: %v", err)
	}

	if n := t10Count(t, `SELECT count(*) FROM jobs WHERE workspace_id=$1 AND site_id=$2`, ws, site); n != 1 {
		t.Fatalf("agent 任务数 = %d，期望 1", n)
	}
	if n := t10Count(t, `SELECT count(*) FROM job_nodes WHERE workspace_id=$1 AND site_id=$2 AND state='succeeded'`, ws, site); n != 3 {
		t.Fatalf("成功节点数 = %d，期望 3", n)
	}
	if n := t10Count(t, `SELECT count(*) FROM artifacts WHERE workspace_id=$1 AND site_id=$2 AND kind IN ('agent_dag_summary','review_verdict')`, ws, site); n != 2 {
		t.Fatalf("证据记录数 = %d，期望 2", n)
	}
	var runStatus string
	if err := testAdmin.QueryRow(ctx, `SELECT status FROM scheduled_job_runs WHERE workspace_id=$1 AND site_id=$2`, ws, site).Scan(&runStatus); err != nil {
		t.Fatalf("读取运行记录状态失败: %v", err)
	}
	// 测试数据只提供单日行，报告可能判定 partial；关键是保留真实状态且不为空。
	if runStatus != contracts.StatusComplete && runStatus != contracts.StatusPartial {
		t.Fatalf("运行记录状态 = %q，期望 complete 或 partial", runStatus)
	}

	var summary string
	if err := testAdmin.QueryRow(ctx, `
		SELECT location FROM artifacts WHERE workspace_id=$1 AND site_id=$2 AND kind='agent_dag_summary'
	`, ws, site).Scan(&summary); err != nil {
		t.Fatalf("读取编排摘要失败: %v", err)
	}
	var payload struct {
		Status string `json:"status"`
		Nodes  int    `json:"nodes"`
	}
	if err := json.Unmarshal([]byte(summary), &payload); err != nil {
		t.Fatalf("编排摘要不是 JSON: %v", err)
	}
	if (payload.Status != contracts.StatusComplete && payload.Status != contracts.StatusPartial) || payload.Nodes != 3 {
		t.Fatalf("编排摘要不符: %+v", payload)
	}
}

// TestAgentDAGDefaultUnchanged 验证未启用编排时 agent_dag 计划保持 dependency_missing。
func TestAgentDAGDefaultUnchanged(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "agent-dag-off")
	scope := siteScope(ws, site)
	ctx := context.Background()
	sched := service.NewScheduler(testStore,
		service.WithSites(scope),
		service.WithWeekly(service.NewWeekly(nil)),
	)
	spec := service.ScheduleSpec{
		Scope: scope, Kind: service.KindAgentDAG, ScheduleKey: "daily-dag",
		Timezone: "UTC", Hour: 9, Minute: 0, Enabled: true,
	}
	if _, err := sched.UpsertSchedule(ctx, spec); err != nil {
		t.Fatalf("写入计划失败: %v", err)
	}
	if err := sched.Tick(ctx, time.Date(2026, 11, 16, 9, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("Tick 失败: %v", err)
	}
	if n := t10Count(t, `SELECT count(*) FROM jobs WHERE workspace_id=$1 AND site_id=$2`, ws, site); n != 0 {
		t.Fatalf("未启用编排时不应创建任务，实际 = %d", n)
	}
	if n := t10Count(t, `SELECT count(*) FROM scheduled_job_runs WHERE workspace_id=$1 AND site_id=$2 AND status='dependency_missing'`, ws, site); n != 1 {
		t.Fatalf("dependency_missing 记录数 = %d，期望 1", n)
	}
}

// TestAgentDAGPlanBootstrap 验证显式开启后可从站点域名装载每日 agent DAG 计划。
func TestAgentDAGPlanBootstrap(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "agent-dag-bootstrap")
	scope := siteScope(ws, site)
	ctx := context.Background()
	report := reports.NewService(t11ReportDeps())
	dag := service.NewAgentDAGExecutor(testStore, report.Runner)
	sched := service.NewScheduler(testStore,
		service.WithSites(scope),
		service.WithExecutor(service.NewKindExecutor(nil, dag)),
	)
	count, err := service.BootstrapAgentDAGPlans(ctx, sched, []service.AgentDAGPlan{{
		Scope: scope, ScheduleKey: "daily-dag",
		Timezone: "UTC", Hour: 9, Minute: 0,
	}})
	if err != nil {
		t.Fatalf("装载 agent DAG 计划失败: %v", err)
	}
	if count != 1 {
		t.Fatalf("装载计划数 = %d，期望 1", count)
	}
	if err := sched.Tick(ctx, time.Date(2026, 11, 16, 9, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("Tick 失败: %v", err)
	}
	if n := t10Count(t, `SELECT count(*) FROM jobs WHERE workspace_id=$1 AND site_id=$2`, ws, site); n != 1 {
		t.Fatalf("agent 任务数 = %d，期望 1", n)
	}
	if n := t10Count(t, `SELECT count(*) FROM scheduled_jobs WHERE workspace_id=$1 AND site_id=$2 AND kind='agent_dag'`, ws, site); n != 1 {
		t.Fatalf("agent DAG 计划数 = %d，期望 1", n)
	}
}

// TestAgentDAGKnowledgeBoundary 验证可选 PG 知识库只沉淀结论，不触发 embedding 模型调用。
func TestAgentDAGKnowledgeBoundary(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "agent-dag-kb")
	scope := siteScope(ws, site)
	ctx := context.Background()
	report := reports.NewService(t11ReportDeps())
	eng := knowledge.New(testStore, nil)
	dag := service.NewAgentDAGExecutor(testStore, report.Runner, service.WithAgentDAGKnowledge(eng))
	sched := service.NewScheduler(testStore,
		service.WithSites(scope),
		service.WithExecutor(service.NewKindExecutor(nil, dag)),
	)
	spec := service.ScheduleSpec{
		Scope: scope, Kind: service.KindAgentDAG, ScheduleKey: "kb-dag",
		Timezone: "UTC", Hour: 9, Minute: 0, Enabled: true,
	}
	if _, err := sched.UpsertSchedule(ctx, spec); err != nil {
		t.Fatalf("写入计划失败: %v", err)
	}
	if err := sched.Tick(ctx, time.Date(2026, 11, 16, 9, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("Tick 失败: %v", err)
	}
	if n := t10Count(t, `SELECT count(*) FROM conclusions WHERE workspace_id=$1 AND site_id=$2`, ws, site); n != 1 {
		t.Fatalf("知识结论数 = %d，期望 1", n)
	}
	if n := t10Count(t, `SELECT count(*) FROM memories WHERE workspace_id=$1 AND site_id=$2`, ws, site); n != 1 {
		t.Fatalf("长期记忆数 = %d，期望 1", n)
	}
	// 无 embedder 时结论仍落库，但向量补算保持 0 条。
	if n, err := eng.EmbedPending(ctx, scope, 10); err != nil || n != 0 {
		t.Fatalf("无 embedder 时补算数 = %d, err=%v，期望 0", n, err)
	}
}
