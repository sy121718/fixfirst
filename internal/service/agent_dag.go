package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"mygo-seo/internal/agent"
	"mygo-seo/internal/contracts"
	"mygo-seo/internal/knowledge"
	"mygo-seo/internal/store"
)

// AgentDAGExecutor 把 agent 编排接到 PG 常驻服务的计划执行路径。
// 默认只跑确定性的只读规则计划，不调用模型；模型池仅作为显式开关的预留入口，
// 守卫 profile 在任何实际调用时都显式失败，避免意外产生高成本请求。
type AgentDAGExecutor struct {
	store     *store.Store
	reports   ReportRunner
	planner   *agent.Planner
	reviewer  *agent.Reviewer
	pool      *agent.Pool
	knowledge AgentDAGKnowledge
}

// AgentDAGKnowledge 是编排结论沉淀所需的最小知识库接口。
// SQLite 产品路径不实现它；只有显式配置 PG 时才注入 knowledge.Engine。
type AgentDAGKnowledge interface {
	RecordConclusion(ctx context.Context, scope contracts.Scope, nodeID string, conclusion knowledge.Conclusion) error
}

// AgentDAGOption 配置编排执行器。
type AgentDAGOption func(*AgentDAGExecutor)

// WithAgentDAGKnowledge 注入可选的 PG 知识库；不注入时结论只留在 artifacts 证据中。
func WithAgentDAGKnowledge(engine AgentDAGKnowledge) AgentDAGOption {
	return func(e *AgentDAGExecutor) { e.knowledge = engine }
}

// guardModel 是默认模型池的守卫：规则计划阶段不应调用模型，误调用时显式失败。
type guardModel struct{}

// Name 返回守卫配置名。
func (guardModel) Name() string { return "rule-only-guard" }

// Stream 拒绝实际调用，不发起任何网络请求。
func (guardModel) Stream(context.Context, agent.ModelRequest, func(agent.ModelEvent) error) error {
	return &contracts.Error{
		Code:    agent.CodeProviderUnavailable,
		Message: "规则计划未启用模型调用；启用模型路径前必须显式配置",
	}
}

// NewAgentDAGExecutor 构造编排执行器；store 为 nil 时执行会显式失败而不是伪装成功。
func NewAgentDAGExecutor(st *store.Store, reports ReportRunner, opts ...AgentDAGOption) *AgentDAGExecutor {
	registry := contracts.NewRegistry()
	validator := &agent.PlanValidator{Registry: registry}
	planner, _ := agent.NewPlanner(agent.Actor{Role: agent.RolePlanner, ID: "service-planner"}, validator, nil)
	var verdicts agent.VerdictStore = agent.NewMemoryVerdictStore()
	if st != nil {
		verdicts = agent.NewStoreVerdictStore(st)
	}
	reviewer, _ := agent.NewReviewer(agent.Actor{Role: agent.RoleReviewer, ID: "service-reviewer"}, verdicts, st)
	pool := agent.NewPool([]agent.Profile{{
		ID: 1, Name: "rule-only-guard", Model: "none", Provider: guardModel{}, Priority: 1,
	}}, agent.NewHealthRegistry())
	exec := &AgentDAGExecutor{
		store:    st,
		reports:  reports,
		planner:  planner,
		reviewer: reviewer,
		pool:     pool,
	}
	for _, opt := range opts {
		opt(exec)
	}
	return exec
}

// newCoordinator 按单次任务的作用域组装角色；Worker 的站点作用域不可跨任务复用。
func (e *AgentDAGExecutor) newCoordinator(scope contracts.Scope, site string) *agent.Coordinator {
	worker := agent.NewWorker(agent.WorkerConfig{
		Store:     e.store,
		Scope:     scope,
		Executor:  &dagNodeExecutor{owner: e, site: site},
		Validator: &agent.PlanValidator{Registry: contracts.NewRegistry()},
		Name:      "service-agent-worker",
	})
	coordinator, err := agent.NewCoordinator(e.planner, worker, e.reviewer)
	if err != nil {
		return nil
	}
	return coordinator
}

// dagNodeExecutor 把计划节点映射到统一报告执行器。
type dagNodeExecutor struct {
	owner *AgentDAGExecutor
	site  string
}

// Execute 调用报告执行器；operation 必须是 report.<id> 的只读节点。
func (d *dagNodeExecutor) Execute(ctx context.Context, scope contracts.Scope, _ string, node agent.PlanNode) (contracts.Result, error) {
	return d.owner.executeNode(ctx, scope, d.site, node)
}

// executeNode 执行一个已授权节点，请求参数始终带站点，缺依赖时原样返回。
func (e *AgentDAGExecutor) executeNode(ctx context.Context, scope contracts.Scope, site string, node agent.PlanNode) (contracts.Result, error) {
	if e.reports == nil {
		return contracts.Result{Status: contracts.StatusDependencyMissing}, nil
	}
	id, ok := strings.CutPrefix(node.Operation, "report.")
	if !ok || id == "" {
		return contracts.Result{Status: contracts.StatusFailed}, &contracts.Error{
			Code:    agent.CodePlanUnauthorized,
			Message: "节点不是只读报告操作: " + node.Operation,
		}
	}
	params, err := json.Marshal(map[string]any{"site": site})
	if err != nil {
		return contracts.Result{Status: contracts.StatusFailed}, err
	}
	return e.reports.Run(ctx, scope, id, params)
}

// Execute 实现 Executor：创建 PG 任务，运行 DAG，沉淀证据与独立验收结论。
func (e *AgentDAGExecutor) Execute(ctx context.Context, job ScheduledJob) (string, error) {
	if e.store == nil {
		return contracts.StatusDependencyMissing, nil
	}
	coordinator := e.newCoordinator(job.Scope, job.SiteDomain)
	if coordinator == nil {
		return contracts.StatusFailed, fmt.Errorf("组装 agent 编排角色失败")
	}
	jobID, err := e.store.CreateJob(ctx, job.Scope, string(contracts.JobReady), "计划 "+job.ScheduleID+" 的只读 DAG")
	if err != nil {
		return contracts.StatusFailed, fmt.Errorf("创建 agent 任务失败: %w", err)
	}
	plan, err := coordinator.Dispatch(ctx, jobID, agent.Goal{
		Text:    "站点 " + job.SiteDomain + " 的只读诊断",
		Context: "计划 " + job.ScheduleID,
	})
	if err != nil {
		return contracts.StatusFailed, err
	}
	worker := coordinator.Worker
	results := worker.Results(jobID)
	status := contracts.StatusComplete
	for _, result := range results {
		switch result.Result.Status {
		case contracts.StatusFailed, contracts.StatusDependencyMissing, contracts.StatusPartial, contracts.StatusEmpty:
			status = result.Result.Status
		}
	}
	// 健康快照只作为证据，不触发任何模型调用。
	e.pool.Health().Pass(1)
	summary, err := json.Marshal(map[string]any{
		"jobId": jobID, "status": status, "nodes": len(plan.Nodes),
		"health": e.pool.Health().Snapshot(),
	})
	if err != nil {
		return contracts.StatusFailed, fmt.Errorf("序列化编排摘要失败: %w", err)
	}
	artifactID, err := e.store.CreateArtifact(ctx, job.Scope, "agent_dag_summary",
		sha256Hex(summary), "agent://dag/"+jobID, string(summary), time.Now().UTC())
	if err != nil {
		return contracts.StatusFailed, fmt.Errorf("保存编排证据失败: %w", err)
	}
	verdict := agent.Verdict{
		ArtifactID: artifactID, Writer: "worker", Decision: agent.VerdictPass,
		Evidence: []contracts.EvidenceRef{{ArtifactID: artifactID, Source: "agent_dag_summary"}},
	}
	if status != contracts.StatusComplete {
		verdict.Decision = agent.VerdictBlocked
		verdict.Findings = []string{"节点结果不完整，状态: " + status}
	}
	if err := e.reviewer.Record(ctx, job.Scope, verdict); err != nil {
		return contracts.StatusFailed, fmt.Errorf("记录独立验收结论失败: %w", err)
	}
	if e.knowledge != nil {
		body, err := json.Marshal(map[string]any{"jobId": jobID, "status": status, "summary": string(summary)})
		if err != nil {
			return contracts.StatusFailed, fmt.Errorf("序列化知识结论失败: %w", err)
		}
		if err := e.knowledge.RecordConclusion(ctx, job.Scope, jobID, knowledge.Conclusion{
			Kind: "agent_dag", State: status, Body: string(body),
		}); err != nil {
			return contracts.StatusFailed, fmt.Errorf("沉淀知识结论失败: %w", err)
		}
	}
	return status, nil
}

// AgentDAGPlan 描述一条显式装载的 agent DAG 计划。
type AgentDAGPlan struct {
	// Scope 是计划所属站点。
	Scope contracts.Scope
	// ScheduleKey 是站点内稳定的计划键。
	ScheduleKey string
	// Timezone、Hour、Minute 是每天的执行时刻。
	Timezone string
	Hour     int
	Minute   int
}

// BootstrapAgentDAGPlans 显式写入 agent DAG 计划并返回新写入的条数。
// 它只在调用方启用编排时执行；未启用时计划表不会被写入。
func BootstrapAgentDAGPlans(ctx context.Context, sched *Scheduler, plans []AgentDAGPlan) (int, error) {
	if sched == nil {
		return 0, &contracts.Error{Code: contracts.CodeInvalidParams, Message: "调度器未初始化"}
	}
	var count int
	for _, plan := range plans {
		if _, err := sched.UpsertSchedule(ctx, ScheduleSpec{
			Scope: plan.Scope, Kind: KindAgentDAG, ScheduleKey: plan.ScheduleKey,
			Timezone: plan.Timezone, Hour: plan.Hour, Minute: plan.Minute, Enabled: true,
		}); err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}

// sha256Hex 计算证据正文摘要。
func sha256Hex(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

// KindExecutor 按计划类型分派执行器，未配置的类型显式 dependency_missing。
type KindExecutor struct {
	weekly *Weekly
	agent  Executor
}

// NewKindExecutor 组装按类型分派的执行器。
func NewKindExecutor(weekly *Weekly, dag Executor) *KindExecutor {
	return &KindExecutor{weekly: weekly, agent: dag}
}

// Execute 实现 Executor：只处理显式接线过的计划类型。
func (k *KindExecutor) Execute(ctx context.Context, job ScheduledJob) (string, error) {
	switch job.Kind {
	case KindWeeklyAudit:
		if k.weekly != nil {
			return WeeklyExecutor{weekly: k.weekly}.Execute(ctx, job)
		}
	case KindAgentDAG:
		if k.agent != nil {
			return k.agent.Execute(ctx, job)
		}
	}
	return contracts.StatusDependencyMissing, nil
}
