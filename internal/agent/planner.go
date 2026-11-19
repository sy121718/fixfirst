package agent

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"mygo-seo/internal/contracts"
)

// 规划与执行错误的稳定错误码。
const (
	// CodePlanCycle 表示 DAG 存在环。
	CodePlanCycle = "plan_cycle"
	// CodePlanMissingDependency 表示节点依赖了计划内不存在的节点。
	CodePlanMissingDependency = "plan_missing_dependency"
	// CodePlanEmpty 表示计划没有任何节点。
	CodePlanEmpty = "plan_empty"
	// CodePlanDuplicateNode 表示节点 ID 重复。
	CodePlanDuplicateNode = "plan_duplicate_node"
	// CodePlanUnauthorized 表示节点引用了未授权操作或角色无权执行。
	CodePlanUnauthorized = "plan_unauthorized"
	// CodePlanInvalidNode 表示节点缺少必要字段。
	CodePlanInvalidNode = "plan_invalid_node"
)

// Goal 是一次任务目标。
type Goal struct {
	// Text 是用户目标。
	Text string `json:"text"`
	// Context 是可选业务背景。
	Context string `json:"context,omitempty"`
}

// PlanNode 是 DAG 中的一个节点。每个节点对应一个已注册的原生操作。
type PlanNode struct {
	// ID 是计划内唯一标识。
	ID string `json:"id"`
	// Operation 是原生 operation ID，必须存在于统一契约注册表。
	Operation string `json:"operation"`
	// DependsOn 是前置节点 ID 列表。
	DependsOn []string `json:"dependsOn,omitempty"`
	// ReadOnly 表示该节点不产生远程写入。
	ReadOnly bool `json:"readOnly,omitempty"`
	// Summary 是节点目的说明。
	Summary string `json:"summary,omitempty"`
	// Params 是节点参数（JSON 对象）。
	Params map[string]any `json:"params,omitempty"`
}

// Plan 是 Planner 生成的可校验 DAG。
type Plan struct {
	// Goal 是计划对应的目标。
	Goal Goal `json:"goal"`
	// Nodes 是有序节点列表。
	Nodes []PlanNode `json:"nodes"`
}

// OperationLookup 是节点操作存在性校验所需的最小注册表接口。
type OperationLookup interface {
	Lookup(operation string) (contracts.OperationSpec, bool)
}

// Role 是 Agent 角色；不同角色有独立权限。
type Role string

const (
	// RoleCoordinator 接受目标、分派角色。
	RoleCoordinator Role = "coordinator"
	// RolePlanner 生成可校验 DAG。
	RolePlanner Role = "planner"
	// RoleWorker 执行已授权节点。
	RoleWorker Role = "worker"
	// RoleReviewer 独立验收。
	RoleReviewer Role = "reviewer"
	// RoleWriter 编写内容；不能写入自己的验收结论。
	RoleWriter Role = "writer"
)

// Actor 是一次执行的上下文身份。
type Actor struct {
	// Role 是当前角色。
	Role Role `json:"role"`
	// ID 是执行者稳定标识，用于独立性校验。
	ID string `json:"id"`
}

// PlanValidator 校验计划的 DAG 结构与操作授权。
type PlanValidator struct {
	// Registry 是统一契约注册表；为 nil 时拒绝所有节点，避免未授权操作。
	Registry OperationLookup
	// AllowedOperations 是可选的额外白名单；非空时节点操作必须命中。
	AllowedOperations map[string]bool
	// MaxNodes 是节点上限；<=0 使用默认 200。
	MaxNodes int
}

// Validate 校验计划，返回按依赖拓扑排序后的节点顺序。
func (v *PlanValidator) Validate(plan Plan) ([]PlanNode, error) {
	if len(plan.Nodes) == 0 {
		return nil, &contracts.Error{Code: CodePlanEmpty, Message: "计划没有任何节点"}
	}
	maxNodes := v.MaxNodes
	if maxNodes <= 0 {
		maxNodes = 200
	}
	if len(plan.Nodes) > maxNodes {
		return nil, &contracts.Error{
			Code:    CodePlanInvalidNode,
			Message: fmt.Sprintf("计划节点数 %d 超过上限 %d", len(plan.Nodes), maxNodes),
		}
	}

	byID := make(map[string]PlanNode, len(plan.Nodes))
	for _, node := range plan.Nodes {
		if strings.TrimSpace(node.ID) == "" {
			return nil, &contracts.Error{Code: CodePlanInvalidNode, Message: "节点缺少 ID"}
		}
		if strings.TrimSpace(node.Operation) == "" {
			return nil, &contracts.Error{
				Code:    CodePlanInvalidNode,
				Message: "节点 " + node.ID + " 缺少 operation",
			}
		}
		if _, exists := byID[node.ID]; exists {
			return nil, &contracts.Error{
				Code:    CodePlanDuplicateNode,
				Message: "节点 ID 重复: " + node.ID,
			}
		}
		byID[node.ID] = node
	}

	for _, node := range plan.Nodes {
		if err := v.authorize(node); err != nil {
			return nil, err
		}
		for _, dep := range node.DependsOn {
			if dep == node.ID {
				return nil, &contracts.Error{
					Code:    CodePlanCycle,
					Message: "节点 " + node.ID + " 依赖自身",
				}
			}
			if _, ok := byID[dep]; !ok {
				return nil, &contracts.Error{
					Code:    CodePlanMissingDependency,
					Message: "节点 " + node.ID + " 依赖不存在的节点 " + dep,
				}
			}
		}
	}

	return topologicalOrder(plan.Nodes, byID)
}

// authorize 校验节点操作存在且允许当前角色执行。
func (v *PlanValidator) authorize(node PlanNode) error {
	if v.Registry == nil {
		return &contracts.Error{
			Code:    CodePlanUnauthorized,
			Message: "没有契约注册表，无法授权操作: " + node.Operation,
		}
	}
	spec, ok := v.Registry.Lookup(node.Operation)
	if !ok {
		return &contracts.Error{
			Code:    CodePlanUnauthorized,
			Message: "节点引用了未注册的操作: " + node.Operation,
			Details: mustRaw(map[string]string{"node": node.ID, "operation": node.Operation}),
		}
	}
	if spec.Removed || spec.Group {
		return &contracts.Error{
			Code:    CodePlanUnauthorized,
			Message: "操作不可执行（已移除或为分组入口）: " + node.Operation,
		}
	}
	if len(v.AllowedOperations) > 0 && !v.AllowedOperations[node.Operation] {
		return &contracts.Error{
			Code:    CodePlanUnauthorized,
			Message: "操作不在授权白名单内: " + node.Operation,
		}
	}
	return nil
}

// topologicalOrder 用 Kahn 算法排序；剩余节点即存在环。
func topologicalOrder(nodes []PlanNode, byID map[string]PlanNode) ([]PlanNode, error) {
	indegree := make(map[string]int, len(nodes))
	dependents := make(map[string][]string, len(nodes))
	for _, node := range nodes {
		indegree[node.ID] = len(node.DependsOn)
		for _, dep := range node.DependsOn {
			dependents[dep] = append(dependents[dep], node.ID)
		}
	}
	// 同层按原始顺序保持稳定，便于事件可复现。
	order := make([]PlanNode, 0, len(nodes))
	ready := make([]string, 0, len(nodes))
	for _, node := range nodes {
		if indegree[node.ID] == 0 {
			ready = append(ready, node.ID)
		}
	}
	for len(ready) > 0 {
		sort.SliceStable(ready, func(i, j int) bool {
			return indexOf(nodes, ready[i]) < indexOf(nodes, ready[j])
		})
		id := ready[0]
		ready = ready[1:]
		order = append(order, byID[id])
		for _, child := range dependents[id] {
			indegree[child]--
			if indegree[child] == 0 {
				ready = append(ready, child)
			}
		}
	}
	if len(order) != len(nodes) {
		return nil, &contracts.Error{Code: CodePlanCycle, Message: "计划 DAG 存在环"}
	}
	return order, nil
}

// indexOf 返回节点在原始列表中的位置。
func indexOf(nodes []PlanNode, id string) int {
	for i, node := range nodes {
		if node.ID == id {
			return i
		}
	}
	return len(nodes)
}

// Planner 生成可校验 DAG。当前实现使用确定性的规则规划器，
// 模型规划在后续任务接入；接口保持不变。
type Planner struct {
	// Actor 是规划角色身份。
	Actor Actor
	// Validator 校验生成的计划。
	Validator *PlanValidator
	// Source 是可选的计划来源；为 nil 使用规则规划器。
	Source PlanSource
}

// PlanSource 是可插拔的计划生成器（确定性规则或模型）。
type PlanSource interface {
	Generate(ctx context.Context, goal Goal) (Plan, error)
}

// NewPlanner 创建规划器；非 planner 角色直接失败。
func NewPlanner(actor Actor, validator *PlanValidator, source PlanSource) (*Planner, error) {
	if actor.Role != RolePlanner {
		return nil, &contracts.Error{
			Code:    CodePlanUnauthorized,
			Message: "只有 planner 角色可以生成计划",
			Details: mustRaw(map[string]string{"role": string(actor.Role)}),
		}
	}
	if validator == nil {
		validator = &PlanValidator{}
	}
	return &Planner{Actor: actor, Validator: validator, Source: source}, nil
}

// Plan 生成并校验计划，返回拓扑排序后的节点顺序。
func (p *Planner) Plan(ctx context.Context, goal Goal) (Plan, error) {
	if strings.TrimSpace(goal.Text) == "" {
		return Plan{}, &contracts.Error{Code: CodePlanInvalidNode, Message: "目标不能为空"}
	}
	if err := ctx.Err(); err != nil {
		return Plan{}, canceledError(err)
	}
	source := p.Source
	if source == nil {
		source = RulePlanSource{}
	}
	plan, err := source.Generate(ctx, goal)
	if err != nil {
		return Plan{}, err
	}
	ordered, err := p.Validator.Validate(plan)
	if err != nil {
		return Plan{}, err
	}
	plan.Nodes = ordered
	return plan, nil
}

// RulePlanSource 生成确定性的只读计划：先数据读取，再分析报告，最后汇总。
// 它只引用已注册的原生操作，不调用旧脚本或上游 CLI。
type RulePlanSource struct{}

// Generate 依据目标生成只读 DAG。目标未提供站点数据依赖时仍给出可审计骨架。
func (RulePlanSource) Generate(ctx context.Context, goal Goal) (Plan, error) {
	if err := ctx.Err(); err != nil {
		return Plan{}, canceledError(err)
	}
	nodes := []PlanNode{
		{ID: "collect", Operation: "report.quick-wins", ReadOnly: true, Summary: "读取 GSC 快速机会数据"},
		{ID: "diagnose", Operation: "report.second-page", ReadOnly: true, DependsOn: []string{"collect"}, Summary: "分页机会诊断"},
		{ID: "summarise", Operation: "report.search-performance-overview", ReadOnly: true, DependsOn: []string{"diagnose"}, Summary: "汇总搜索表现变化"},
	}
	return Plan{Goal: goal, Nodes: nodes}, nil
}
