package researchdata

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// 批次状态独立于单次运行，只用于汇总用户一次确认后的动作。
const (
	BatchStatusRunning  = "running"
	BatchStatusComplete = "complete"
	BatchStatusPartial  = "partial"
	BatchStatusFailed   = "failed"
	BatchStatusUnknown  = "unknown"
)

// BatchAction 是批次中的一个动作草稿；Action 始终来自冻结研究动作集。
type BatchAction struct {
	Action        string   `json:"action"`
	View          string   `json:"view,omitempty"`
	Target        string   `json:"target,omitempty"`
	External      bool     `json:"external,omitempty"`
	AllowExternal bool     `json:"allowExternal,omitempty"`
	Keywords      []string `json:"keywords,omitempty"`
	Competitors   []string `json:"competitors,omitempty"`
}

// Batch 是一组用户确认后执行的研究动作；结果仍在 research_runs。
type Batch struct {
	WorkspaceID   int64
	SiteKey       string
	ID            string
	Title         string
	Status        string
	ActionsJSON   string
	PlanJSON      string
	CostEstimated string
	CostActual    string
	CostCurrency  string
	Note          string
	CreatedAt     time.Time
	FinishedAt    *time.Time
}

// BatchInput 是一次批次运行的完整输入；Confirmed 必须由用户显式确认。
type BatchInput struct {
	Title         string
	Actions       []BatchAction
	PlanJSON      string
	CostEstimated string
	Confirmed     bool
	Semantic      bool
}

// Actions 解析批次动作；损坏的 JSON 返回空。
func (b Batch) Actions() []BatchAction {
	var actions []BatchAction
	if err := json.Unmarshal([]byte(b.ActionsJSON), &actions); err != nil {
		return nil
	}
	return actions
}

// BeginBatch 写入一个 running 批次；网络调用在事务之外。
func (s *Store) BeginBatch(ctx context.Context, scope Scope, input BatchInput) (Batch, error) {
	if !scope.Valid() {
		return Batch{}, fmt.Errorf("研究批次缺少工作区或站点")
	}
	if !input.Confirmed {
		return Batch{}, fmt.Errorf("研究批次需要费用确认")
	}
	if len(input.Actions) == 0 {
		return Batch{}, fmt.Errorf("请选择至少一个研究动作")
	}
	title := strings.TrimSpace(input.Title)
	if title == "" {
		title = "研究方案"
	}
	plan := strings.TrimSpace(input.PlanJSON)
	if plan == "" {
		plan = "{}"
	}
	actions, err := json.Marshal(input.Actions)
	if err != nil {
		return Batch{}, fmt.Errorf("保存研究批次失败: %w", err)
	}
	now := time.Now().UTC()
	batch := Batch{
		WorkspaceID: scope.WorkspaceID, SiteKey: scope.SiteKey, ID: rand.Text(),
		Title: title, Status: BatchStatusRunning, ActionsJSON: string(actions), PlanJSON: plan,
		CostEstimated: input.CostEstimated, CostCurrency: "USD", CreatedAt: now,
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO research_batches
		(id,workspace_id,site_key,title,status,actions_json,plan_json,cost_estimated,cost_currency,created_at)
		VALUES(?,?,?,?,?,?,?,?,?,?)`,
		batch.ID, batch.WorkspaceID, batch.SiteKey, batch.Title, batch.Status, batch.ActionsJSON,
		batch.PlanJSON, batch.CostEstimated, batch.CostCurrency, now.UnixNano())
	if err != nil {
		return Batch{}, fmt.Errorf("创建研究批次失败: %w", err)
	}
	return batch, nil
}

// FinishBatch 写入批次终态与已知实际费用；不做自动重试。
func (s *Store) FinishBatch(ctx context.Context, scope Scope, batchID, status, actual, note string) (Batch, error) {
	if !scope.Valid() {
		return Batch{}, fmt.Errorf("研究批次缺少工作区或站点")
	}
	switch status {
	case BatchStatusComplete, BatchStatusPartial, BatchStatusFailed, BatchStatusUnknown:
	default:
		return Batch{}, fmt.Errorf("未知批次状态: %s", status)
	}
	var finished any
	if status != BatchStatusRunning {
		finished = time.Now().UTC().UnixNano()
	}
	_, err := s.db.ExecContext(ctx, `UPDATE research_batches SET status=?,cost_actual=?,note=?,finished_at=?
		WHERE workspace_id=? AND site_key=? AND id=?`, status, actual, note, finished,
		scope.WorkspaceID, scope.SiteKey, batchID)
	if err != nil {
		return Batch{}, err
	}
	return s.GetBatch(ctx, scope, batchID)
}

// GetBatch 返回一个批次。
func (s *Store) GetBatch(ctx context.Context, scope Scope, batchID string) (Batch, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id,workspace_id,site_key,title,status,actions_json,plan_json,
		cost_estimated,cost_actual,cost_currency,note,created_at,finished_at
		FROM research_batches WHERE workspace_id=? AND site_key=? AND id=?`,
		scope.WorkspaceID, scope.SiteKey, batchID)
	batch, err := scanBatch(scope, row)
	if err == sql.ErrNoRows {
		return Batch{}, fmt.Errorf("找不到此站点下的研究批次")
	}
	return batch, err
}

// Batches 返回最近的批次。
func (s *Store) Batches(ctx context.Context, scope Scope, limit int) ([]Batch, error) {
	if !scope.Valid() {
		return nil, fmt.Errorf("研究批次缺少工作区或站点")
	}
	if limit <= 0 || limit > 300 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id,workspace_id,site_key,title,status,actions_json,plan_json,
		cost_estimated,cost_actual,cost_currency,note,created_at,finished_at
		FROM research_batches WHERE workspace_id=? AND site_key=? ORDER BY created_at DESC, id DESC LIMIT ?`,
		scope.WorkspaceID, scope.SiteKey, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Batch, 0)
	for rows.Next() {
		batch, scanErr := scanBatch(scope, rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, batch)
	}
	return out, rows.Err()
}

// RunsByBatch 返回一个批次下的所有运行。
func (s *Store) RunsByBatch(ctx context.Context, scope Scope, batchID string) ([]Run, error) {
	if !scope.Valid() {
		return nil, fmt.Errorf("研究批次缺少工作区或站点")
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+runColumns+` FROM research_runs
		WHERE workspace_id=? AND site_key=? AND batch_id=? ORDER BY started_at, id`, scope.WorkspaceID, scope.SiteKey, batchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRuns(scope, rows)
}

func scanBatch(scope Scope, row scanner) (Batch, error) {
	var batch Batch
	var created int64
	var finished sql.NullInt64
	if err := row.Scan(&batch.ID, &batch.WorkspaceID, &batch.SiteKey, &batch.Title, &batch.Status,
		&batch.ActionsJSON, &batch.PlanJSON, &batch.CostEstimated, &batch.CostActual, &batch.CostCurrency,
		&batch.Note, &created, &finished); err != nil {
		return Batch{}, err
	}
	batch.WorkspaceID, batch.SiteKey = scope.WorkspaceID, scope.SiteKey
	batch.CreatedAt = time.Unix(0, created).UTC()
	if finished.Valid {
		value := time.Unix(0, finished.Int64).UTC()
		batch.FinishedAt = &value
	}
	return batch, nil
}
