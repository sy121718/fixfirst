package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"mygo-seo/internal/contracts"
)

// Coordinator 接受目标，驱动 Planner→Worker→Reviewer 的只读工作流。
// 每个角色使用独立上下文与权限：Planner 只能规划，Worker 只能执行已授权节点，
// Reviewer 只能独立验收。
type Coordinator struct {
	// Planner 生成可校验 DAG。
	Planner *Planner
	// Worker 执行已授权节点。
	Worker *Worker
	// Reviewer 独立验收。
	Reviewer *Reviewer
}

// NewCoordinator 组装协调器；缺失角色组件直接失败。
func NewCoordinator(planner *Planner, worker *Worker, reviewer *Reviewer) (*Coordinator, error) {
	if planner == nil || worker == nil || reviewer == nil {
		return nil, &contracts.Error{
			Code:    CodePlanInvalidNode,
			Message: "协调器缺少角色组件（planner/worker/reviewer 均为必需）",
		}
	}
	return &Coordinator{Planner: planner, Worker: worker, Reviewer: reviewer}, nil
}

// Dispatch 生成计划并交给 Worker 执行；返回拓扑排序后的计划，供事件与界面展示。
func (c *Coordinator) Dispatch(ctx context.Context, jobID string, goal Goal) (Plan, error) {
	if strings.TrimSpace(jobID) == "" {
		return Plan{}, &contracts.Error{Code: CodePlanInvalidNode, Message: "缺少任务 ID"}
	}
	plan, err := c.Planner.Plan(ctx, goal)
	if err != nil {
		return Plan{}, err
	}
	if err := c.Worker.BindPlan(ctx, jobID, plan); err != nil {
		return Plan{}, err
	}
	if err := c.Worker.Run(ctx, jobID); err != nil {
		return plan, err
	}
	return plan, nil
}

// sha256Hex 返回字节内容的十六进制 SHA-256。
func sha256Hex(value []byte) string {
	sum := sha256.Sum256(value)
	return hex.EncodeToString(sum[:])
}
