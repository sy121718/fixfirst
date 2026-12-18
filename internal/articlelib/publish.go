package articlelib

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"time"
)

// RemoteResult 是只读回查确认的远端文章状态。
type RemoteResult struct {
	ID, URL, Status string
}

// PublishAdapter 发送已冻结的请求并通过独立读取确认远端状态。
type PublishAdapter interface {
	Send(context.Context, ApprovalClaim) error
	Readback(context.Context, ApprovalClaim) (RemoteResult, error)
}

// Publisher 执行已批准的单次写入及只读对账。
type Publisher struct {
	Store   *Store
	Adapter PublishAdapter
}

const noConfirmation = "远端状态未确认，请对账"

// Execute 只在精确版本的快照领取成功后发送；所有不明结果均进入对账状态。
func (p Publisher) Execute(ctx context.Context, id, approvalID, worker string) error {
	claim, err := p.Store.ClaimApproval(ctx, id, approvalID, worker)
	if err != nil {
		return err
	}
	if err := p.Adapter.Send(ctx, claim); err != nil {
		saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		return errors.Join(errors.New(noConfirmation), p.Store.recordPublishResult(saveCtx, id, approvalID, "publishing", "unknown", RemoteResult{}, noConfirmation))
	}
	result, readErr := p.Adapter.Readback(ctx, claim)
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if readErr != nil || !confirmed(claim, result) {
		return errors.Join(errors.New(noConfirmation), p.Store.recordPublishResult(saveCtx, id, approvalID, "publishing", "unknown", result, noConfirmation))
	}
	return p.Store.recordPublishResult(saveCtx, id, approvalID, "publishing", localPublishStatus(result), result, "")
}

// Reconcile 读取未知目标的原始请求，不重新发送。
func (p Publisher) Reconcile(ctx context.Context, id, approvalID string) error {
	claim, err := p.Store.readUnknownClaim(ctx, id, approvalID)
	if err != nil {
		return err
	}
	result, err := p.Adapter.Readback(ctx, claim)
	if err != nil || !confirmed(claim, result) {
		return errors.Join(errors.New(noConfirmation), p.Store.recordPublishResult(ctx, id, approvalID, "unknown", "unknown", result, noConfirmation))
	}
	return p.Store.recordPublishResult(ctx, id, approvalID, "unknown", localPublishStatus(result), result, "")
}

// ResolveUnknown 保存人工核对结果。只有明确未生效才允许再次送审。
func (s *Store) ResolveUnknown(ctx context.Context, id, approvalID string, result RemoteResult, confirmedNotApplied bool) error {
	claim, err := s.readUnknownClaim(ctx, id, approvalID)
	if err != nil {
		return err
	}
	if confirmedNotApplied {
		return s.recordPublishResult(ctx, id, approvalID, "unknown", "failed", RemoteResult{}, "人工确认写入未生效")
	}
	if !confirmed(claim, result) {
		return errors.New("人工对账须填写与审批动作一致的远端 ID 和状态")
	}
	return s.recordPublishResult(ctx, id, approvalID, "unknown", localPublishStatus(result), result, "")
}

func confirmed(claim ApprovalClaim, r RemoteResult) bool {
	if r.ID == "" || (claim.Snapshot.RemoteID != "" && r.ID != claim.Snapshot.RemoteID) {
		return false
	}
	if claim.Snapshot.Action == "draft" {
		return r.Status == "draft"
	}
	u, err := url.Parse(r.URL)
	return r.Status == "publish" && err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil
}

func localPublishStatus(r RemoteResult) string {
	if r.Status == "publish" {
		return "published"
	}
	return "draft_confirmed"
}

func (s *Store) readUnknownClaim(ctx context.Context, id, approvalID string) (ApprovalClaim, error) {
	var claim ApprovalClaim
	var payload string
	err := s.db.QueryRowContext(ctx, `SELECT approved_payload_json,approved_payload_sha256,idempotency_key FROM publish_targets
 WHERE id=? AND approval_id=? AND status='unknown'`, id, approvalID).Scan(&payload, &claim.PayloadSHA256, &claim.IdempotencyKey)
	if errors.Is(err, sql.ErrNoRows) {
		return ApprovalClaim{}, ErrConflict
	}
	if err != nil {
		return ApprovalClaim{}, err
	}
	if digest(payload) != claim.PayloadSHA256 || json.Unmarshal([]byte(payload), &claim.Snapshot) != nil {
		return ApprovalClaim{}, errors.New("发布快照校验失败")
	}
	return claim, nil
}

func (s *Store) recordPublishResult(ctx context.Context, id, approvalID, from, to string, r RemoteResult, summary string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// 未确认结果不能替换已知远端 ID，也不能引入未验证的外部链接。
	if to == "unknown" {
		r = RemoteResult{}
	}
	if strings.TrimSpace(r.URL) != "" {
		parsed, parseErr := url.Parse(r.URL)
		if parseErr != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil {
			r.URL = ""
		}
	}
	now := time.Now().UnixMilli()
	err = changed(tx.ExecContext(ctx, `UPDATE publish_targets SET status=?,remote_id=coalesce(nullif(?,''),remote_id),
 remote_url=coalesce(nullif(?,''),remote_url),remote_status=coalesce(nullif(?,''),remote_status),last_error=?,
 published_at=CASE WHEN ?='published' THEN ? ELSE published_at END,updated_at=?
 WHERE id=? AND approval_id=? AND status=?`, to, r.ID, r.URL, r.Status, summary, to, now, now, id, approvalID, from))
	if err != nil {
		return err
	}
	action := "write_and_readback"
	if from == "unknown" {
		action = "reconcile"
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO publish_attempts(target_id,approval_id,action,outcome,summary,created_at) VALUES(?,?,?,?,?,?)`, id, approvalID, action, to, summary, now)
	if err != nil {
		return err
	}
	return tx.Commit()
}
