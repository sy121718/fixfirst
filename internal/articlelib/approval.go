package articlelib

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

const invalidateApprovalSQL = `status='needs_review',approval_id=NULL,approved_payload_json=NULL,approved_payload_sha256=NULL,approved_at=NULL,claimed_by=NULL,claimed_at=NULL,updated_at=?`

// Channel 是站点的发布配置。ConfigJSON 只允许保存非敏感设置。
type Channel struct {
	ID, SiteKey, Kind, Name, ConfigJSON, CredentialRef string
	Enabled                                            bool
}

// SaveChannel 保存发布渠道，配置变化时作废尚未领取的审批。
func (s *Store) SaveChannel(ctx context.Context, c Channel) (Channel, error) {
	siteKey, err := NormalizeSiteKey(c.SiteKey)
	if err != nil {
		return Channel{}, err
	}
	c.SiteKey = siteKey
	var config map[string]json.RawMessage
	if err := json.Unmarshal([]byte(c.ConfigJSON), &config); err != nil || config == nil {
		return Channel{}, errors.New("发布渠道配置必须是 JSON 对象")
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, []byte(c.ConfigJSON)); err != nil {
		return Channel{}, err
	}
	c.ConfigJSON = compact.String()
	if c.ID == "" {
		c.ID = newID("ch_")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Channel{}, err
	}
	defer tx.Rollback()
	now := time.Now().UnixMilli()
	result, err := tx.ExecContext(ctx, `INSERT INTO publish_channels (id,site_key,kind,name,config_json,credential_ref,enabled,created_at,updated_at)
		VALUES (?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name,config_json=excluded.config_json,credential_ref=excluded.credential_ref,enabled=excluded.enabled,updated_at=excluded.updated_at
		WHERE publish_channels.site_key=excluded.site_key AND publish_channels.kind=excluded.kind`, c.ID, c.SiteKey, c.Kind, c.Name, c.ConfigJSON, c.CredentialRef, c.Enabled, now, now)
	if err := changed(result, err); err != nil {
		return Channel{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE publish_targets SET `+invalidateApprovalSQL+` WHERE channel_id=? AND status='approved'`, now, c.ID); err != nil {
		return Channel{}, err
	}
	if err := tx.Commit(); err != nil {
		return Channel{}, err
	}
	return c, nil
}

// CreateTarget 将文章与同一站点下的启用渠道关联。
func (s *Store) CreateTarget(ctx context.Context, articleID, siteKey, channelID, variantID string) (string, error) {
	siteKey, err := NormalizeSiteKey(siteKey)
	if err != nil {
		return "", err
	}
	id := newID("pt_")
	var variant any
	if variantID != "" {
		variant = variantID
	}
	err = changed(s.db.ExecContext(ctx, `INSERT INTO publish_targets (id,article_id,site_key,channel_id,variant_id,status,updated_at)
		SELECT ?,?,site_key,id,?,'pending',? FROM publish_channels WHERE id=? AND site_key=? AND enabled=1`, id, articleID, variant, time.Now().UnixMilli(), channelID, siteKey))
	if err != nil {
		return "", err
	}
	return id, nil
}

// RequestReview 将待审目标或已确认的草稿送审。调用者须先准备并校验目标稿。
func (s *Store) RequestReview(ctx context.Context, targetID string) error {
	return changed(s.db.ExecContext(ctx, `UPDATE publish_targets SET `+invalidateApprovalSQL+` WHERE id=? AND status IN ('pending','draft_confirmed','blocked','failed')`, time.Now().UnixMilli(), targetID))
}

// ApprovalSnapshot 是人工确认的精确请求及其目标和渠道版本。
// Request 必须是已经通过审核及目标站硬门的完整请求，且不含凭据。
type ApprovalSnapshot struct {
	ArticleUpdatedAt    int64           `json:"article_updated_at"`
	ArticleID           string          `json:"article_id"`
	SiteKey             string          `json:"site_key"`
	ChannelID           string          `json:"channel_id"`
	ChannelConfigSHA256 string          `json:"channel_config_sha256"`
	ChannelConfig       json.RawMessage `json:"channel_config"`
	Action              string          `json:"action"`
	RemoteID            string          `json:"remote_id"`
	Request             json.RawMessage `json:"request"`
}

// ChannelConfigSHA256 计算不含凭据值的渠道配置指纹。
func ChannelConfigSHA256(c Channel) string {
	return digest(c.ConfigJSON)
}

// ApproveTarget 持久化经人工确认的快照。调用者须先完成目标站硬门及独立审核。
// 重批必须带上界面显示的旧审批版本，不能覆盖另一个操作者的新审批。
func (s *Store) ApproveTarget(ctx context.Context, targetID, previousApprovalID string, snapshot ApprovalSnapshot) (string, error) {
	if (snapshot.Action != "draft" && snapshot.Action != "publish") || (snapshot.Action == "publish" && snapshot.RemoteID == "") {
		return "", errors.New("必须先确认远端草稿才能批准正式发布")
	}
	var request map[string]json.RawMessage
	if json.Unmarshal(snapshot.Request, &request) != nil || request == nil {
		return "", errors.New("审批请求必须是 JSON 对象")
	}
	if len(snapshot.ChannelConfig) == 0 || !json.Valid(snapshot.ChannelConfig) || digest(string(snapshot.ChannelConfig)) != snapshot.ChannelConfigSHA256 {
		return "", ErrConflict
	}
	payload, err := json.Marshal(snapshot)
	if err != nil {
		return "", err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	// 先执行写语句取得 SQLite 写锁，避免跨池并发升级读事务。
	approvalID := newID("ap_")
	now := time.Now().UnixMilli()
	var config string
	err = tx.QueryRowContext(ctx, `UPDATE publish_targets SET status='approved',approval_id=?,approved_payload_json=?,approved_payload_sha256=?,approved_at=?,claimed_by=NULL,claimed_at=NULL,updated_at=?
		WHERE id=? AND article_id=? AND site_key=? AND channel_id=? AND remote_id=?
		AND ((status IN ('needs_review','draft_confirmed','failed') AND ?='') OR (status='approved' AND approval_id=?))
		AND (?='draft' OR status='draft_confirmed' OR (remote_status='draft' AND status IN ('needs_review','approved','failed')))
		AND EXISTS (SELECT 1 FROM publish_channels WHERE id=channel_id AND enabled=1)
		AND EXISTS (SELECT 1 FROM articles WHERE id=publish_targets.article_id AND updated_at=? AND status='approved')
		AND EXISTS (SELECT 1 FROM publish_preparations p JOIN article_reviews r ON r.id=p.review_id WHERE p.target_id=publish_targets.id AND p.variant_id=publish_targets.variant_id AND p.ready=1 AND p.payload_sha256=? AND r.verdict='pass')
		RETURNING (SELECT config_json FROM publish_channels WHERE id=publish_targets.channel_id)`, approvalID, string(payload), digest(string(payload)), now, now, targetID, snapshot.ArticleID, snapshot.SiteKey, snapshot.ChannelID, snapshot.RemoteID, previousApprovalID, previousApprovalID, snapshot.Action, snapshot.ArticleUpdatedAt, digest(string(payload))).Scan(&config)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && digest(config) != snapshot.ChannelConfigSHA256) {
		return "", ErrConflict
	}
	if err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return approvalID, nil
}

// RevokeApproval 撤销指定版本的未领取审批。
func (s *Store) RevokeApproval(ctx context.Context, targetID, approvalID string) error {
	return changed(s.db.ExecContext(ctx, `UPDATE publish_targets SET `+invalidateApprovalSQL+` WHERE id=? AND approval_id=? AND status='approved'`, time.Now().UnixMilli(), targetID, approvalID))
}

// ApprovalClaim 是已领取且不可更换的请求快照。
type ApprovalClaim struct {
	Snapshot       ApprovalSnapshot
	PayloadSHA256  string
	IdempotencyKey string
}

// ClaimApproval 原子领取指定版本，并在任何网络写入前返回冻结请求和幂等键。
func (s *Store) ClaimApproval(ctx context.Context, targetID, approvalID, worker string) (ApprovalClaim, error) {
	if strings.TrimSpace(worker) == "" || approvalID == "" {
		return ApprovalClaim{}, ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ApprovalClaim{}, err
	}
	defer tx.Rollback()
	now := time.Now().UnixMilli()
	var claim ApprovalClaim
	var payload, config string
	err = tx.QueryRowContext(ctx, `UPDATE publish_targets SET status='publishing',claimed_by=?,claimed_at=?,updated_at=?,idempotency_key=COALESCE(idempotency_key,?)
		WHERE id=? AND approval_id=? AND status='approved' AND EXISTS (SELECT 1 FROM publish_channels WHERE id=channel_id AND enabled=1)
		AND EXISTS (SELECT 1 FROM publish_preparations p WHERE p.target_id=publish_targets.id AND p.ready=1 AND p.payload_sha256=publish_targets.approved_payload_sha256)
		AND NOT EXISTS (SELECT 1 FROM publish_targets AS active WHERE active.site_key=publish_targets.site_key AND active.status='publishing')
		RETURNING approved_payload_json,approved_payload_sha256,idempotency_key,(SELECT config_json FROM publish_channels WHERE id=publish_targets.channel_id)`, worker, now, now, newID("pub_"), targetID, approvalID).Scan(&payload, &claim.PayloadSHA256, &claim.IdempotencyKey, &config)
	if errors.Is(err, sql.ErrNoRows) {
		return ApprovalClaim{}, ErrConflict
	}
	if err != nil {
		return ApprovalClaim{}, err
	}
	if digest(payload) != claim.PayloadSHA256 || json.Unmarshal([]byte(payload), &claim.Snapshot) != nil || digest(config) != claim.Snapshot.ChannelConfigSHA256 {
		return ApprovalClaim{}, errors.New("发布快照或渠道配置校验失败")
	}
	if err := tx.Commit(); err != nil {
		return ApprovalClaim{}, err
	}
	return claim, nil
}

// RecoverPublishing 只标记已确认退出的执行者遗留请求，禁止重发。
func (s *Store) RecoverPublishing(ctx context.Context, exitedWorker string) error {
	if strings.TrimSpace(exitedWorker) == "" {
		return ErrConflict
	}
	_, err := s.db.ExecContext(ctx, `UPDATE publish_targets SET status='unknown',updated_at=? WHERE status='publishing' AND claimed_by=?`, time.Now().UnixMilli(), exitedWorker)
	return err
}
