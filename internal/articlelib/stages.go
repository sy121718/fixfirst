package articlelib

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// StageClaim 标识一个运行阶段的单次执行权。
type StageClaim struct {
	RunID, Stage, Worker string
	Revision, Attempt    int
}

// StartRun 创建文章的持久化运行，第一阶段为选题。
func (s *Store) StartRun(ctx context.Context, articleID string) (string, error) {
	id := newID("ar_")
	now := time.Now().UnixMilli()
	_, err := s.db.ExecContext(ctx, `INSERT INTO article_runs (id,article_id,current_stage,status,created_at,updated_at) VALUES (?,?,'topic','running',?,?)`, id, articleID, now, now)
	if err != nil {
		return "", err
	}
	return id, nil
}

// ClaimStage 只领取当前阶段。未知结果、已提交或正在执行的阶段不会被自动重领。
func (s *Store) ClaimStage(ctx context.Context, runID, stage string, revision int, inputSHA256, worker string) (StageClaim, error) {
	if strings.TrimSpace(worker) == "" || stage == "done" {
		return StageClaim{}, ErrConflict
	}
	claim := StageClaim{RunID: runID, Stage: stage, Worker: worker, Revision: revision}
	err := s.db.QueryRowContext(ctx, `INSERT INTO article_run_stages (run_id,stage,revision_no,attempt,input_sha256,status,claimed_by,claimed_at)
		SELECT r.id,r.current_stage,r.revision_count,COALESCE((SELECT MAX(attempt) FROM article_run_stages WHERE run_id=r.id AND stage=r.current_stage AND revision_no=r.revision_count),0)+1,?,'claimed',?,?
		FROM article_runs r WHERE r.id=? AND r.current_stage=? AND r.revision_count=? AND r.status='running'
		AND NOT EXISTS (SELECT 1 FROM article_run_stages WHERE run_id=r.id AND status IN ('claimed','in_flight','unknown'))
		AND NOT EXISTS (SELECT 1 FROM article_run_stages WHERE run_id=r.id AND stage=r.current_stage AND revision_no=r.revision_count AND status='committed')
		RETURNING attempt`, inputSHA256, worker, time.Now().UnixMilli(), runID, stage, revision).Scan(&claim.Attempt)
	if errors.Is(err, sql.ErrNoRows) {
		return StageClaim{}, ErrConflict
	}
	return claim, err
}

// MarkStageInFlight 必须在首次发送付费请求前成功提交。
func (s *Store) MarkStageInFlight(ctx context.Context, c StageClaim) error {
	return changed(s.db.ExecContext(ctx, `UPDATE article_run_stages SET status='in_flight' WHERE run_id=? AND stage=? AND revision_no=? AND attempt=? AND claimed_by=? AND status='claimed'`, c.RunID, c.Stage, c.Revision, c.Attempt, c.Worker))
}

// CommitStage 原子提交产物并推进运行。已查证的未知产物可沿原领取记录接续提交。
func (s *Store) CommitStage(ctx context.Context, c StageClaim, output json.RawMessage, next string) error {
	if !json.Valid(output) {
		return errors.New("阶段产物必须是有效 JSON")
	}
	valid := false
	switch c.Stage {
	case "topic":
		valid = next == "brief"
	case "brief":
		valid = next == "draft"
	case "draft", "revise":
		valid = next == "hard_gate"
	case "hard_gate":
		valid = next == "audit" || next == "revise"
	case "audit":
		valid = next == "manifest" || next == "revise"
	case "manifest":
		valid = next == "done"
	}
	if !valid || (next == "revise" && c.Revision >= 4) {
		return ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().UnixMilli()
	var oldStatus string
	err = tx.QueryRowContext(ctx, `UPDATE article_runs SET current_stage=?,revision_count=revision_count+?,status=CASE WHEN ?='done' THEN 'completed' ELSE 'running' END,updated_at=?
		WHERE id=? AND current_stage=? AND revision_count=? AND status IN ('running','paused')
		RETURNING (SELECT status FROM article_run_stages WHERE run_id=? AND stage=? AND revision_no=? AND attempt=? AND claimed_by=?)`, next, boolInt(c.Stage == "revise"), next, now, c.RunID, c.Stage, c.Revision, c.RunID, c.Stage, c.Revision, c.Attempt, c.Worker).Scan(&oldStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	if oldStatus != "claimed" && oldStatus != "in_flight" && oldStatus != "unknown" {
		return ErrConflict
	}
	if err := changed(tx.ExecContext(ctx, `UPDATE article_run_stages SET status='committed',output_json=?,committed_at=? WHERE run_id=? AND stage=? AND revision_no=? AND attempt=? AND claimed_by=? AND status=?`, string(output), now, c.RunID, c.Stage, c.Revision, c.Attempt, c.Worker, oldStatus)); err != nil {
		return err
	}
	return tx.Commit()
}

// RecoverStages 仅在确认执行者已退出后调用；未发送的阶段可重领，已发送的暂停等待核实。
func (s *Store) RecoverStages(ctx context.Context, exitedWorker string) error {
	if strings.TrimSpace(exitedWorker) == "" {
		return ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE article_runs SET status='paused',updated_at=? WHERE status='running' AND id IN (SELECT run_id FROM article_run_stages WHERE claimed_by=? AND status='in_flight')`, time.Now().UnixMilli(), exitedWorker); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE article_run_stages SET status=CASE status WHEN 'claimed' THEN 'failed' ELSE 'unknown' END WHERE claimed_by=? AND status IN ('claimed','in_flight')`, exitedWorker); err != nil {
		return err
	}
	return tx.Commit()
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
