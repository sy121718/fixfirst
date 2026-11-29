package service

import (
	"context"
	"encoding/json"
	"testing"

	"mygo-seo/internal/agent"
	"mygo-seo/internal/contracts"
	"mygo-seo/internal/knowledge"
)

// TestAgentDAGExecutorConstruction 验证编排器各角色真实构造，且默认计划为只读规则计划。
func TestAgentDAGExecutorConstruction(t *testing.T) {
	exec := NewAgentDAGExecutor(nil, nil)
	if exec == nil {
		t.Fatal("编排执行器不应为 nil")
	}
	if exec.planner == nil || exec.reviewer == nil {
		t.Fatal("规划器与验收器必须真实构造")
	}
	if exec.pool == nil || len(exec.pool.Members()) != 1 {
		t.Fatalf("默认模型池应有 1 个守卫配置，实际 %+v", exec.pool)
	}
	// 守卫模型在规则计划路径上永不调用；被调用时显式报错，不产生模型费用。
	if err := exec.pool.Stream(context.Background(), agent.ModelRequest{}, func(agent.ModelEvent) error {
		return nil
	}); err == nil {
		t.Fatal("守卫模型不应可成功调用")
	}
	scope := contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 2}
	coordinator := exec.newCoordinator(scope, "example.com")
	if coordinator == nil || coordinator.Planner == nil ||
		coordinator.Worker == nil || coordinator.Reviewer == nil {
		t.Fatalf("Coordinator 角色组件不完整: %+v", coordinator)
	}

	plan, err := exec.planner.Plan(context.Background(), agent.Goal{Text: "只读日检"})
	if err != nil {
		t.Fatalf("规则规划失败: %v", err)
	}
	if len(plan.Nodes) != 3 {
		t.Fatalf("规则计划节点数 = %d，期望 3", len(plan.Nodes))
	}
	for _, node := range plan.Nodes {
		if !node.ReadOnly {
			t.Fatalf("计划节点 %s 不是只读", node.ID)
		}
	}
}

// TestAgentKnowledgeBoundary 验证可选知识后端只在显式注入后挂载。
func TestAgentKnowledgeBoundary(t *testing.T) {
	if NewAgentDAGExecutor(nil, nil).knowledge != nil {
		t.Fatal("默认不应挂载 PG 知识库")
	}
	exec := NewAgentDAGExecutor(nil, nil, WithAgentDAGKnowledge(&agentDAGKnowledgeStub{}))
	if exec.knowledge == nil {
		t.Fatal("显式注入后应挂载 PG 知识库")
	}
}

// agentDAGKnowledgeStub 是知识结论写入的最小替身。
type agentDAGKnowledgeStub struct{}

// RecordConclusion 实现知识结论写入接口。
func (agentDAGKnowledgeStub) RecordConclusion(context.Context, contracts.Scope, string, knowledge.Conclusion) error {
	return nil
}

// TestKindExecutorDispatch 验证按计划类型分派，未知类型显式 dependency_missing。
func TestKindExecutorDispatch(t *testing.T) {
	exec := NewKindExecutor(nil, nil)
	jobs := []ScheduledJob{
		{Kind: KindWeeklyAudit},
		{Kind: KindAgentDAG},
		{Kind: "unknown"},
	}
	for _, job := range jobs {
		status, err := exec.Execute(context.Background(), job)
		if err != nil {
			t.Fatalf("类型 %s 不应返回错误: %v", job.Kind, err)
		}
		if status != contracts.StatusDependencyMissing {
			t.Fatalf("类型 %s 状态 = %s，期望 dependency_missing", job.Kind, status)
		}
	}
}

// TestAgentDAGNodeExecutor 验证节点操作映射到报告执行器，且请求参数带站点。
func TestAgentDAGNodeExecutor(t *testing.T) {
	report := &fakeReportRunner{}
	exec := NewAgentDAGExecutor(nil, report)
	scope := contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 7, SiteID: 8}
	result, err := exec.executeNode(context.Background(), scope, "example.com", agent.PlanNode{
		ID: "collect", Operation: "report.quick-wins", ReadOnly: true,
	})
	if err != nil {
		t.Fatalf("节点执行失败: %v", err)
	}
	if result.Status != contracts.StatusComplete {
		t.Fatalf("节点状态 = %s，期望 complete", result.Status)
	}
	if report.operation != "quick-wins" || report.scope != scope {
		t.Fatalf("报告调用参数不符: operation=%s scope=%+v", report.operation, report.scope)
	}
	var params map[string]any
	if err := json.Unmarshal(report.params, &params); err != nil {
		t.Fatalf("报告参数不是 JSON: %v", err)
	}
	if params["site"] != "example.com" {
		t.Fatalf("报告站点参数 = %v，期望 example.com", params["site"])
	}
}

// fakeReportRunner 记录最近一次报告调用。
type fakeReportRunner struct {
	operation string
	scope     contracts.Scope
	params    json.RawMessage
}

// Run 实现报告执行接口，返回完整状态与最小证据。
func (f *fakeReportRunner) Run(_ context.Context, scope contracts.Scope, id string, params json.RawMessage) (contracts.Result, error) {
	f.operation, f.scope, f.params = id, scope, params
	return contracts.Result{Status: contracts.StatusComplete, Text: "ok"}, nil
}
