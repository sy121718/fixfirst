package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/research"
	"mygo-seo/internal/store"
)

// 同步冲突原因。
const (
	// SyncConflictVersion 表示同版本不同内容或本地版本更高，拒绝覆盖。
	SyncConflictVersion = "version_conflict"
	// SyncConflictTimestamp 表示来源时间戳早于本地，拒绝回退。
	SyncConflictTimestamp = "timestamp_conflict"
)

// SyncRecord 是机器上报的一条实体变更。
type SyncRecord struct {
	Entity    string
	EntityID  string
	Version   int64
	UpdatedAt time.Time
	Payload   json.RawMessage
}

// SyncBatch 是一次同步批次；凭据校验失败时整批拒绝。
type SyncBatch struct {
	Scope     contracts.Scope
	MachineID string
	Token     string
	Records   []SyncRecord
}

// SyncConflict 是被拒绝的记录及原因，调用方必须显式处理。
type SyncConflict struct {
	Entity   string
	EntityID string
	Reason   string
}

// SyncResult 汇总一批同步的写入、幂等与冲突。
type SyncResult struct {
	Applied   int
	Unchanged int
	Conflicts []SyncConflict
}

// Sync 处理机器上报的变更；冲突不静默覆盖，幂等批次不重复写入。
type Sync struct {
	store    *store.Store
	machines MachineVerifier
}

// NewSync 创建同步服务；machines 用于拒绝已撤销或凭据失效的机器。
func NewSync(st *store.Store, machines MachineVerifier) *Sync {
	return &Sync{store: st, machines: machines}
}

// Apply 校验机器后逐条裁决版本/时间戳。冲突记录写入 sync_conflicts 审计表，
// 本地内容保持不变；同版本同内容视为幂等成功。
func (s *Sync) Apply(ctx context.Context, batch SyncBatch) (SyncResult, error) {
	if err := batch.Scope.Validate(); err != nil {
		return SyncResult{}, err
	}
	if batch.Scope.Level != contracts.ScopeSite {
		return SyncResult{}, &contracts.Error{Code: contracts.CodeScopeMismatch, Message: "同步需要 site 作用域"}
	}
	if s.machines == nil {
		return SyncResult{}, &contracts.Error{Code: CodeCredentialInvalid, Message: "缺少机器校验器"}
	}
	if _, err := s.machines.Authenticate(ctx, batch.Scope.WorkspaceID, batch.MachineID, batch.Token); err != nil {
		return SyncResult{}, err
	}
	result := SyncResult{Conflicts: []SyncConflict{}}
	for _, record := range batch.Records {
		if err := s.applyRecord(ctx, batch.Scope, record, &result); err != nil {
			return result, err
		}
	}
	return result, nil
}

type localRecord struct {
	Version   int64
	Payload   []byte
	UpdatedAt time.Time
	Exists    bool
}

func (s *Sync) applyRecord(ctx context.Context, scope contracts.Scope, record SyncRecord, result *SyncResult) error {
	if record.Entity == "" || record.EntityID == "" {
		return &contracts.Error{Code: contracts.CodeInvalidParams, Message: "同步记录缺少实体或实体 ID"}
	}
	payload := record.Payload
	if len(payload) == 0 {
		payload = json.RawMessage(`{}`)
	}
	var normalized json.RawMessage
	if err := json.Unmarshal(payload, &normalized); err != nil {
		return &contracts.Error{
			Code:    contracts.CodeInvalidParams,
			Message: "同步内容不是合法 JSON: " + record.EntityID,
		}
	}
	return s.store.WithScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		local, err := loadLocal(ctx, tx, scope, record)
		if err != nil {
			return err
		}
		if !local.Exists {
			if err := insertRecord(ctx, tx, scope, record, normalized); err != nil {
				return err
			}
			result.Applied++
			return nil
		}
		if record.Version == local.Version {
			if payloadEqual(local.Payload, normalized) {
				result.Unchanged++
				return nil
			}
			return recordConflict(ctx, tx, scope, record, local, SyncConflictVersion, result)
		}
		if record.Version < local.Version {
			return recordConflict(ctx, tx, scope, record, local, SyncConflictVersion, result)
		}
		if record.UpdatedAt.Before(local.UpdatedAt) {
			return recordConflict(ctx, tx, scope, record, local, SyncConflictTimestamp, result)
		}
		if _, err := tx.Exec(ctx, `
			UPDATE sync_records
			SET version = $4, payload = $5::jsonb, source_updated_at = $6, applied_at = now()
			WHERE workspace_id = $1 AND site_id = $2 AND entity = $3 AND entity_id = $7
		`, scope.WorkspaceID, scope.SiteID, record.Entity, record.Version, string(normalized),
			record.UpdatedAt, record.EntityID); err != nil {
			return fmt.Errorf("更新同步记录失败: %w", err)
		}
		result.Applied++
		return nil
	})
}

func loadLocal(ctx context.Context, tx pgx.Tx, scope contracts.Scope, record SyncRecord) (localRecord, error) {
	var local localRecord
	var payload []byte
	err := tx.QueryRow(ctx, `
		SELECT version, payload::text, source_updated_at
		FROM sync_records
		WHERE workspace_id = $1 AND site_id = $2 AND entity = $3 AND entity_id = $4
	`, scope.WorkspaceID, scope.SiteID, record.Entity, record.EntityID).Scan(
		&local.Version, &payload, &local.UpdatedAt,
	)
	if err == pgx.ErrNoRows {
		return localRecord{}, nil
	}
	if err != nil {
		return localRecord{}, fmt.Errorf("读取本地同步记录失败: %w", err)
	}
	local.Exists = true
	local.Payload = payload
	return local, nil
}

func insertRecord(ctx context.Context, tx pgx.Tx, scope contracts.Scope, record SyncRecord, payload json.RawMessage) error {
	if _, err := tx.Exec(ctx, `
		INSERT INTO sync_records(workspace_id, site_id, entity, entity_id, version, payload, source_updated_at)
		VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7)
	`, scope.WorkspaceID, scope.SiteID, record.Entity, record.EntityID, record.Version,
		string(payload), record.UpdatedAt); err != nil {
		return fmt.Errorf("写入同步记录失败: %w", err)
	}
	return nil
}

// recordConflict 保留冲突审计且不修改本地内容。
func recordConflict(ctx context.Context, tx pgx.Tx, scope contracts.Scope, record SyncRecord, local localRecord,
	reason string, result *SyncResult) error {
	if _, err := tx.Exec(ctx, `
		INSERT INTO sync_conflicts(workspace_id, site_id, entity, entity_id, reason,
		  incoming_version, local_version, incoming_at, local_at, payload)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10::jsonb)
	`, scope.WorkspaceID, scope.SiteID, record.Entity, record.EntityID, reason,
		record.Version, local.Version, record.UpdatedAt, local.UpdatedAt, string(record.Payload)); err != nil {
		return fmt.Errorf("记录同步冲突失败: %w", err)
	}
	result.Conflicts = append(result.Conflicts, SyncConflict{
		Entity: record.Entity, EntityID: record.EntityID, Reason: reason,
	})
	return nil
}

// payloadEqual 比较两份 JSON 的规范形式，键顺序与空白不影响结果。
func payloadEqual(a, b []byte) bool {
	var left, right any
	if err := json.Unmarshal(a, &left); err != nil {
		return false
	}
	if err := json.Unmarshal(b, &right); err != nil {
		return false
	}
	leftRaw, err := json.Marshal(left)
	if err != nil {
		return false
	}
	rightRaw, err := json.Marshal(right)
	if err != nil {
		return false
	}
	return bytes.Equal(leftRaw, rightRaw)
}

// QuotaKindURLInspection 是 URL Inspection 配额类型。
const QuotaURLInspection = "url_inspection"

// QuotaUsage 是配额用量快照，作为超额证据返回。
type QuotaUsage struct {
	Kind  string
	Day   string
	Used  int
	Limit int
}

// Quota 按站点/日期计数 URL Inspection 调用；超额显式失败且不推进计数。
type Quota struct {
	store *store.Store
}

// NewQuota 创建配额服务。
func NewQuota(st *store.Store) *Quota {
	return &Quota{store: st}
}

// Configure 设置某站点某日某类配额的上限；已存在时更新上限并保留已用量。
func (q *Quota) Configure(ctx context.Context, scope contracts.Scope, kind, day string, limit int) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if scope.Level != contracts.ScopeSite {
		return &contracts.Error{Code: contracts.CodeScopeMismatch, Message: "配额需要 site 作用域"}
	}
	date, err := parseQuotaDay(day)
	if err != nil {
		return err
	}
	if limit < 0 {
		return &contracts.Error{Code: contracts.CodeInvalidParams, Message: "配额上限不能为负"}
	}
	return q.store.WithScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO quota_usage(workspace_id, site_id, quota_kind, quota_day, used, limit_amount)
			VALUES ($1, $2, $3, $4::date, 0, $5)
			ON CONFLICT (workspace_id, site_id, quota_kind, quota_day) DO UPDATE
			SET limit_amount = EXCLUDED.limit_amount, updated_at = now()
		`, scope.WorkspaceID, scope.SiteID, kind, date, limit)
		return err
	})
}

// ConsumeInspection 原子消耗 URL Inspection 配额；超额返回 quota_exceeded 并携带用量证据。
func (q *Quota) ConsumeInspection(ctx context.Context, scope contracts.Scope, day string, n int) (QuotaUsage, error) {
	return q.consume(ctx, scope, QuotaURLInspection, day, n)
}

func (q *Quota) consume(ctx context.Context, scope contracts.Scope, kind, day string, n int) (QuotaUsage, error) {
	if err := scope.Validate(); err != nil {
		return QuotaUsage{}, err
	}
	if scope.Level != contracts.ScopeSite {
		return QuotaUsage{}, &contracts.Error{Code: contracts.CodeScopeMismatch, Message: "配额需要 site 作用域"}
	}
	date, err := parseQuotaDay(day)
	if err != nil {
		return QuotaUsage{}, err
	}
	if n <= 0 {
		return QuotaUsage{}, &contracts.Error{Code: contracts.CodeInvalidParams, Message: "配额消耗必须大于 0"}
	}
	var usage QuotaUsage
	err = q.store.WithScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		row := tx.QueryRow(ctx, `
			UPDATE quota_usage
			SET used = used + $5, updated_at = now()
			WHERE workspace_id = $1 AND site_id = $2 AND quota_kind = $3 AND quota_day = $4::date
			  AND used + $5 <= limit_amount
			RETURNING quota_kind, to_char(quota_day, 'YYYY-MM-DD'), used, limit_amount
		`, scope.WorkspaceID, scope.SiteID, kind, date, n)
		if err := row.Scan(&usage.Kind, &usage.Day, &usage.Used, &usage.Limit); err == nil {
			return nil
		} else if err != pgx.ErrNoRows {
			return fmt.Errorf("消耗配额失败: %w", err)
		}
		current, exists, err := readQuota(ctx, tx, scope, kind, date)
		if err != nil {
			return err
		}
		if !exists {
			return &contracts.Error{
				Code:    CodeQuotaExceeded,
				Message: "站点未配置 URL Inspection 配额，不能消耗额度",
				Details: mustJSON(map[string]any{
					"kind": kind, "day": date, "used": 0, "limit": 0, "requested": n, "configured": false,
				}),
			}
		}
		usage = current
		return &contracts.Error{
			Code:    CodeQuotaExceeded,
			Message: "URL Inspection 当日额度不足",
			Details: mustJSON(map[string]any{
				"kind": usage.Kind, "day": usage.Day, "used": usage.Used,
				"limit": usage.Limit, "requested": n, "configured": true,
			}),
		}
	})
	if err != nil {
		return usage, err
	}
	return usage, nil
}

func readQuota(ctx context.Context, tx pgx.Tx, scope contracts.Scope, kind, date string) (QuotaUsage, bool, error) {
	var usage QuotaUsage
	err := tx.QueryRow(ctx, `
		SELECT quota_kind, to_char(quota_day, 'YYYY-MM-DD'), used, limit_amount
		FROM quota_usage
		WHERE workspace_id = $1 AND site_id = $2 AND quota_kind = $3 AND quota_day = $4::date
	`, scope.WorkspaceID, scope.SiteID, kind, date).Scan(&usage.Kind, &usage.Day, &usage.Used, &usage.Limit)
	if err == pgx.ErrNoRows {
		return QuotaUsage{}, false, nil
	}
	if err != nil {
		return QuotaUsage{}, false, err
	}
	return usage, true, nil
}

func parseQuotaDay(day string) (string, error) {
	parsed, err := time.Parse("2006-01-02", day)
	if err != nil {
		return "", &contracts.Error{
			Code: contracts.CodeInvalidParams, Message: "配额日期必须是 YYYY-MM-DD",
			Details: mustJSON(map[string]string{"day": day}),
		}
	}
	return parsed.Format("2006-01-02"), nil
}

// LongTasks 续取已付费的长期任务；复用研究服务的免费轮询，不重复发起付费请求。
type LongTasks struct {
	research *research.Service
}

// NewLongTasks 创建长期任务恢复器。
func NewLongTasks(svc *research.Service) *LongTasks {
	return &LongTasks{research: svc}
}

// ResumePaidTask 按任务 ID 免费轮询；任务已付费，续取不再预留或计费。
func (l *LongTasks) ResumePaidTask(ctx context.Context, scope contracts.Scope, taskID string) (research.Result, error) {
	if l == nil || l.research == nil {
		return research.Result{}, &contracts.Error{
			Code: contracts.CodeNotImplemented, Message: "研究服务不可用，无法续取付费任务",
		}
	}
	return l.research.Poll(ctx, scope, taskID)
}
