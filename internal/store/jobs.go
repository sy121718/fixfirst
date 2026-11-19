package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"mygo-seo/internal/contracts"
)

var (
	// ErrNoJob 表示当前作用域没有可领取的节点。
	ErrNoJob = errors.New("没有可领取的任务节点")
	// ErrVersionConflict 表示终态 CAS 失败。
	ErrVersionConflict = errors.New("任务版本冲突")
)

// JobNode 是租约领取后的任务节点快照。
type JobNode struct {
	ID          string
	JobID       string
	WorkspaceID int64
	SiteID      int64
	State       string
	Version     int64
	Attempts    int
	Worker      string
	LeaseUntil  time.Time
}

// CreateJob 在 site 作用域创建任务。
func (s *Store) CreateJob(ctx context.Context, scope contracts.Scope, state, goal string) (string, error) {
	if err := requireSiteScope(scope); err != nil {
		return "", err
	}
	var jobID string
	err := s.WithScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx,
			`INSERT INTO jobs(workspace_id, site_id, state, goal) VALUES ($1, $2, $3, $4) RETURNING id::text`,
			scope.WorkspaceID, scope.SiteID, state, goal,
		).Scan(&jobID)
	})
	if err != nil {
		return "", err
	}
	return jobID, nil
}

// CreateJobNode 在 site 作用域创建任务节点；组合外键阻止跨站引用。
func (s *Store) CreateJobNode(ctx context.Context, scope contracts.Scope, jobID, state string) (string, error) {
	if err := requireSiteScope(scope); err != nil {
		return "", err
	}
	var nodeID string
	err := s.WithScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx,
			`INSERT INTO job_nodes(job_id, workspace_id, site_id, state) VALUES ($1::uuid, $2, $3, $4) RETURNING id::text`,
			jobID, scope.WorkspaceID, scope.SiteID, state,
		).Scan(&nodeID)
	})
	if err != nil {
		return "", err
	}
	return nodeID, nil
}

// ClaimInScope 以 PG 行锁与 SKIP LOCKED 领取一个就绪节点。
// 暂停的任务不会被领取；租约过期后可重新领取。
func (s *Store) ClaimInScope(ctx context.Context, scope contracts.Scope, worker string) (*JobNode, error) {
	if err := requireSiteScope(scope); err != nil {
		return nil, err
	}
	var node *JobNode
	err := s.WithScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		var claimed JobNode
		err := tx.QueryRow(ctx, `
			WITH candidate AS (
				SELECT n.id
				FROM job_nodes n
				JOIN jobs j ON j.id = n.job_id
				WHERE n.workspace_id = $1
				  AND n.site_id = $2
				  AND n.state IN ('pending', 'running')
				  AND (n.lease_until IS NULL OR n.lease_until < now())
				  AND j.state IN ('ready', 'running')
				ORDER BY n.created_at
				FOR UPDATE OF n SKIP LOCKED
				LIMIT 1
			)
			UPDATE job_nodes n
			SET state = 'running',
			    version = n.version + 1,
			    worker = $3,
			    attempts = n.attempts + 1,
			    lease_until = now() + interval '30 seconds',
			    updated_at = now()
			FROM candidate c
			WHERE n.id = c.id
			RETURNING n.id::text, n.job_id::text, n.workspace_id, n.site_id,
			          n.state, n.version, n.attempts, COALESCE(n.worker, ''), n.lease_until
		`, scope.WorkspaceID, scope.SiteID, worker).Scan(
			&claimed.ID, &claimed.JobID, &claimed.WorkspaceID, &claimed.SiteID,
			&claimed.State, &claimed.Version, &claimed.Attempts, &claimed.Worker, &claimed.LeaseUntil,
		)
		if isNotFound(err) {
			return ErrNoJob
		}
		if err != nil {
			return err
		}
		node = &claimed
		return nil
	})
	if err != nil {
		return nil, err
	}
	return node, nil
}

// Claim 使用 context 中绑定的作用域领取节点。
func (s *Store) Claim(ctx context.Context, worker string) (*JobNode, error) {
	scope, err := scopeFromContextOrError(ctx)
	if err != nil {
		return nil, err
	}
	return s.ClaimInScope(ctx, scope, worker)
}

// TransitionInScope 以版本号 CAS 推进节点状态，并追加单调事件。
func (s *Store) TransitionInScope(ctx context.Context, scope contracts.Scope, nodeID string, expected int64, to contracts.JobState) error {
	if err := requireSiteScope(scope); err != nil {
		return err
	}
	return s.WithScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		var jobID string
		var newVersion int64
		err := tx.QueryRow(ctx, `
			UPDATE job_nodes
			SET state = $1, version = version + 1, updated_at = now()
			WHERE id = $2::uuid AND version = $3
			RETURNING job_id::text, version
		`, string(to), nodeID, expected).Scan(&jobID, &newVersion)
		if isNotFound(err) {
			return ErrVersionConflict
		}
		if err != nil {
			return fmt.Errorf("推进节点状态失败: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO job_events(job_id, workspace_id, site_id, seq, kind, payload)
			VALUES ($1::uuid, $2, $3,
			        (SELECT COALESCE(MAX(seq), 0) + 1 FROM job_events WHERE job_id = $1::uuid),
			        'transition', jsonb_build_object('to', $4::text))
		`, jobID, scope.WorkspaceID, scope.SiteID, string(to)); err != nil {
			return fmt.Errorf("追加任务事件失败: %w", err)
		}
		return nil
	})
}

// Transition 使用 context 中绑定的作用域推进节点状态。
func (s *Store) Transition(ctx context.Context, nodeID string, expected int64, to contracts.JobState) error {
	scope, err := scopeFromContextOrError(ctx)
	if err != nil {
		return err
	}
	return s.TransitionInScope(ctx, scope, nodeID, expected, to)
}

// Outcome 是外部调用核对结果。
type Outcome struct {
	CallID   string          `json:"callId"`
	Status   string          `json:"status"`
	Readback json.RawMessage `json:"readback,omitempty"`
}

// ReconcileInScope 读取外部写入的本地状态；unknown 只返回 requires_readback，不盲重试。
func (s *Store) ReconcileInScope(ctx context.Context, scope contracts.Scope, callID string) (Outcome, error) {
	if err := requireSiteScope(scope); err != nil {
		return Outcome{}, err
	}
	var status string
	var readback []byte
	err := s.WithScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx,
			`SELECT status, COALESCE(readback, 'null'::jsonb)::text FROM tool_calls WHERE id = $1::uuid`,
			callID,
		).Scan(&status, &readback)
	})
	if isNotFound(err) {
		return Outcome{}, &contracts.Error{
			Code:    contracts.CodeToolCallNotFound,
			Message: "外部调用记录不存在",
			Details: mustJSON(map[string]string{"callId": callID}),
		}
	}
	if err != nil {
		return Outcome{}, err
	}
	outcome := Outcome{CallID: callID, Status: status, Readback: json.RawMessage(readback)}
	if status == "unknown" {
		outcome.Status = "requires_readback"
	}
	return outcome, nil
}

// Reconcile 使用 context 中绑定的作用域核对调用结果。
func (s *Store) Reconcile(ctx context.Context, callID string) (Outcome, error) {
	scope, err := scopeFromContextOrError(ctx)
	if err != nil {
		return Outcome{}, err
	}
	return s.ReconcileInScope(ctx, scope, callID)
}

// RetryToolCallInScope 拒绝 unknown 或进行中的外部调用，避免重复写入。
func (s *Store) RetryToolCallInScope(ctx context.Context, scope contracts.Scope, callID string) error {
	if err := requireSiteScope(scope); err != nil {
		return err
	}
	var status string
	err := s.WithScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT status FROM tool_calls WHERE id = $1::uuid`, callID).Scan(&status)
	})
	if isNotFound(err) {
		return &contracts.Error{
			Code:    contracts.CodeToolCallNotFound,
			Message: "外部调用记录不存在",
			Details: mustJSON(map[string]string{"callId": callID}),
		}
	}
	if err != nil {
		return err
	}
	switch status {
	case "unknown":
		return &contracts.Error{
			Code:    contracts.CodeUnknownOutcome,
			Message: "上次外部写入结果未知，必须先核对远端状态，不得盲重试",
			Details: mustJSON(map[string]string{"callId": callID}),
		}
	case "started":
		return &contracts.Error{
			Code:    contracts.CodeCallInProgress,
			Message: "外部调用仍在进行中，不能重试",
			Details: mustJSON(map[string]string{"callId": callID}),
		}
	case "failed", "succeeded":
		return nil
	default:
		return fmt.Errorf("未知的外部调用状态: %s", status)
	}
}

// RetryToolCall 使用 context 中绑定的作用域判断是否允许重试。
func (s *Store) RetryToolCall(ctx context.Context, callID string) error {
	scope, err := scopeFromContextOrError(ctx)
	if err != nil {
		return err
	}
	return s.RetryToolCallInScope(ctx, scope, callID)
}
