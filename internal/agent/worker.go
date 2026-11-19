package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/store"
)

// 执行阶段的稳定错误/信号。
var (
	// ErrPaused 表示任务已暂停，Worker 不再启动新节点。
	ErrPaused = errors.New("任务已暂停，停止启动新节点")
	// ErrCancelled 表示任务已取消。
	ErrCancelled = errors.New("任务已取消")
	// ErrJobNotRunnable 表示任务状态不允许执行。
	ErrJobNotRunnable = errors.New("任务状态不允许执行")
	// ErrPlanNotBound 表示任务尚未绑定计划。
	ErrPlanNotBound = errors.New("任务尚未绑定计划")
	// ErrUnsupportedExecutor 表示没有可用的节点执行器。
	ErrUnsupportedExecutor = errors.New("没有注入节点执行器")
)

// CodeNodeUnauthorized 表示 Worker 试图执行未授权节点。
const CodeNodeUnauthorized = "node_unauthorized"

// Executor 执行一个已授权计划节点。实现应经统一 Dispatcher 调用原生操作，
// 不得另开绕过审批的 shell 通路。
type Executor interface {
	Execute(ctx context.Context, scope contracts.Scope, jobID string, node PlanNode) (contracts.Result, error)
}

// WorkerConfig 是 Worker 的依赖配置。
type WorkerConfig struct {
	// Store 提供任务、节点与租约；为 nil 时拒绝执行。
	Store *store.Store
	// Scope 是任务所在站点作用域。
	Scope contracts.Scope
	// Executor 执行节点；为 nil 时拒绝执行。
	Executor Executor
	// Validator 校验计划的 DAG 与授权；为 nil 时拒绝所有节点。
	Validator *PlanValidator
	// Name 是租约上的 worker 标识。
	Name string
}

// NodeResult 是一个节点的执行结果记录。
type NodeResult struct {
	NodeID  string
	Node    PlanNode
	Result  contracts.Result
	Elapsed time.Duration
}

// boundJob 是一个任务的内存执行状态；节点映射与服务端任务节点一一对应。
type boundJob struct {
	plan      Plan
	nodeIDs   map[string]string // 计划节点 ID -> job_nodes.id
	completed map[string]bool
	results   []NodeResult
}

// Worker 只执行已授权节点，并在每次领取前检查任务状态。
// 暂停的任务不会被 ClaimInScope 领取，Worker 因而不会启动新的工具调用。
type Worker struct {
	cfg  WorkerConfig
	mu   sync.Mutex
	jobs map[string]*boundJob
}

// NewWorker 创建 Worker。
func NewWorker(cfg WorkerConfig) *Worker {
	return &Worker{cfg: cfg, jobs: make(map[string]*boundJob)}
}

// BindPlan 校验计划并在任务下创建对应的待执行节点。
// 计划必须已通过 DAG 与授权校验，否则不创建任何节点。
func (w *Worker) BindPlan(ctx context.Context, jobID string, plan Plan) error {
	if w.cfg.Store == nil {
		return &contracts.Error{Code: CodePlanInvalidNode, Message: "Worker 缺少存储"}
	}
	if strings.TrimSpace(jobID) == "" {
		return &contracts.Error{Code: CodePlanInvalidNode, Message: "缺少任务 ID"}
	}
	validator := w.cfg.Validator
	if validator == nil {
		validator = &PlanValidator{}
	}
	ordered, err := validator.Validate(plan)
	if err != nil {
		return err
	}
	binding := &boundJob{
		plan:      Plan{Goal: plan.Goal, Nodes: ordered},
		nodeIDs:   make(map[string]string, len(ordered)),
		completed: make(map[string]bool, len(ordered)),
	}
	for _, node := range ordered {
		nodeID, err := w.cfg.Store.CreateJobNode(ctx, w.cfg.Scope, jobID, "pending")
		if err != nil {
			return fmt.Errorf("创建任务节点 %s 失败: %w", node.ID, err)
		}
		binding.nodeIDs[node.ID] = nodeID
	}
	w.mu.Lock()
	w.jobs[jobID] = binding
	w.mu.Unlock()
	return nil
}

// Run 按拓扑顺序执行节点。每次执行前通过租约领取任务节点；
// 任务暂停或取消时停止领取新节点并返回对应信号。
func (w *Worker) Run(ctx context.Context, jobID string) error {
	if w.cfg.Store == nil {
		return &contracts.Error{Code: CodePlanInvalidNode, Message: "Worker 缺少存储"}
	}
	if w.cfg.Executor == nil {
		return ErrUnsupportedExecutor
	}
	w.mu.Lock()
	binding := w.jobs[jobID]
	w.mu.Unlock()
	if binding == nil {
		return ErrPlanNotBound
	}
	workerName := w.cfg.Name
	if workerName == "" {
		workerName = "worker"
	}

	for _, node := range binding.plan.Nodes {
		if binding.completed[node.ID] {
			continue
		}
		if err := ctx.Err(); err != nil {
			return canceledError(err)
		}
		// 领取即包含任务状态门禁：暂停/取消的任务无法被领取。
		claimed, err := w.cfg.Store.ClaimInScope(ctx, w.cfg.Scope, workerName)
		if err != nil {
			if errors.Is(err, store.ErrNoJob) {
				return w.explainNoJob(ctx, jobID, node.ID)
			}
			return err
		}
		expected, ok := binding.nodeIDs[node.ID]
		if !ok || claimed.ID != expected {
			// 领取到的不是本次计划的节点：失败关闭，避免执行未授权节点。
			_ = w.cfg.Store.TransitionInScope(ctx, w.cfg.Scope, claimed.ID, claimed.Version, contracts.JobFailed)
			return &contracts.Error{
				Code:    CodeNodeUnauthorized,
				Message: "领取到的任务节点与计划节点不匹配",
				Details: mustRaw(map[string]string{"planNode": node.ID, "claimed": claimed.ID}),
			}
		}

		// 领取后再次核对任务状态：暂停若发生在领取与执行之间，不得启动新工具。
		if state, stateErr := w.jobState(ctx, jobID); stateErr == nil {
			switch contracts.JobState(state) {
			case contracts.JobPaused:
				// 归还节点，避免占用租约；版本 CAS 防止误改他人进度。
				_ = w.cfg.Store.TransitionInScope(ctx, w.cfg.Scope, claimed.ID, claimed.Version, "pending")
				return ErrPaused
			case contracts.JobCancelled:
				return ErrCancelled
			}
		}

		started := time.Now()
		result, execErr := w.cfg.Executor.Execute(ctx, w.cfg.Scope, jobID, node)
		elapsed := time.Since(started)
		if execErr != nil {
			_ = w.cfg.Store.TransitionInScope(ctx, w.cfg.Scope, claimed.ID, claimed.Version, contracts.JobFailed)
			w.record(binding, NodeResult{NodeID: node.ID, Node: node, Result: result, Elapsed: elapsed})
			if errors.Is(execErr, context.Canceled) || ctx.Err() != nil {
				return canceledError(execErr)
			}
			return execErr
		}
		if err := w.cfg.Store.TransitionInScope(ctx, w.cfg.Scope, claimed.ID, claimed.Version, contracts.JobSucceeded); err != nil {
			return fmt.Errorf("节点 %s 完成落库失败: %w", node.ID, err)
		}
		binding.completed[node.ID] = true
		w.record(binding, NodeResult{NodeID: node.ID, Node: node, Result: result, Elapsed: elapsed})
	}
	return nil
}

// explainNoJob 在没有可领取节点时说明原因：暂停、取消或本计划已全部完成。
func (w *Worker) explainNoJob(ctx context.Context, jobID, nodeID string) error {
	state, err := w.jobState(ctx, jobID)
	if err != nil {
		return &contracts.Error{Code: contracts.CodeJobNotFound, Message: "读取任务状态失败: " + err.Error()}
	}
	switch contracts.JobState(state) {
	case contracts.JobPaused:
		return ErrPaused
	case contracts.JobCancelled:
		return ErrCancelled
	case contracts.JobSucceeded, contracts.JobFailed:
		return ErrJobNotRunnable
	case contracts.JobReady, contracts.JobRunning:
		// 任务仍可运行却没有可领取节点：本计划剩余节点已被其他执行者占用。
		return &contracts.Error{
			Code:    contracts.CodeVersionConflict,
			Message: "任务可运行但没有可领取节点，节点已失效: " + nodeID,
		}
	default:
		return ErrJobNotRunnable
	}
}

// jobState 在站点作用域内读取任务状态。
func (w *Worker) jobState(ctx context.Context, jobID string) (string, error) {
	var state string
	err := w.cfg.Store.WithScope(ctx, w.cfg.Scope, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT state FROM jobs WHERE id = $1::uuid`, jobID).Scan(&state)
	})
	return state, err
}

// record 追加节点结果。
func (w *Worker) record(binding *boundJob, result NodeResult) {
	w.mu.Lock()
	defer w.mu.Unlock()
	binding.results = append(binding.results, result)
}

// Results 返回某任务已记录的节点结果副本。
func (w *Worker) Results(jobID string) []NodeResult {
	w.mu.Lock()
	defer w.mu.Unlock()
	binding := w.jobs[jobID]
	if binding == nil {
		return nil
	}
	return append([]NodeResult(nil), binding.results...)
}
