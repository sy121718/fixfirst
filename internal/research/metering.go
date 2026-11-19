package research

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/policy"
	"mygo-seo/internal/store"
)

// 费用来源标记，用于区分端点报告的实际值和本地估算值。
const (
	CostSourceEndpoint = "endpoint"
	CostSourceCached   = "cached"
	CostSourceUnknown  = "unknown"
)

// LedgerEntry 是一次计量在账本中的可读快照。
type LedgerEntry struct {
	Provider      string
	Action        string
	Currency      string
	Estimated     string // 空表示 unknown
	ReservationID string // 预算预留 ID，可为空
	Reserved      string // 预留金额，可为空
	Actual        string // 空表示实际费用 unknown
	CostSource    string
	CacheHit      bool
}

// Metering 封装预留、结算、账本与缓存，全部经 store 的 site 作用域。
type Metering struct {
	store *store.Store
}

// NewMetering 创建计量器。
func NewMetering(st *store.Store) *Metering {
	return &Metering{store: st}
}

// reserveMarginPercent 是预留时对端点费用的安全余量百分比。
const reserveMarginPercent = 20

// ReserveAmount 由估值计算预留金额；估值缺失时返回空串表示无法预留。
func ReserveAmount(estimate string) (string, error) {
	if estimate == "" {
		return "", nil
	}
	if err := policy.ValidateAmount(estimate); err != nil {
		return "", err
	}
	value, ok := new(big.Rat).SetString(estimate)
	if !ok {
		return "", fmt.Errorf("估值格式非法: %q", estimate)
	}
	value.Mul(value, big.NewRat(100+reserveMarginPercent, 100))
	return formatAmount(value), nil
}

// compareAmount 比较两个合法小数，返回 -1、0、1。
func compareAmount(a, b string) (int, error) {
	left, ok := new(big.Rat).SetString(a)
	if !ok {
		return 0, fmt.Errorf("金额格式非法: %q", a)
	}
	right, ok := new(big.Rat).SetString(b)
	if !ok {
		return 0, fmt.Errorf("金额格式非法: %q", b)
	}
	return left.Cmp(right), nil
}

// diffAmount 返回 a-b 的非负差，保留 6 位小数。
func diffAmount(a, b string) (string, error) {
	left, ok := new(big.Rat).SetString(a)
	if !ok {
		return "", fmt.Errorf("金额格式非法: %q", a)
	}
	right, ok := new(big.Rat).SetString(b)
	if !ok {
		return "", fmt.Errorf("金额格式非法: %q", b)
	}
	left.Sub(left, right)
	return formatAmount(left), nil
}

// AddAmount 返回两笔合法金额之和，保留 6 位小数。
func AddAmount(a, b string) (string, error) {
	left, ok := new(big.Rat).SetString(a)
	if !ok {
		return "", fmt.Errorf("金额格式非法: %q", a)
	}
	right, ok := new(big.Rat).SetString(b)
	if !ok {
		return "", fmt.Errorf("金额格式非法: %q", b)
	}
	return formatAmount(left.Add(left, right)), nil
}

// formatAmount 把有理数格式化为最多 6 位小数的十进制字符串。
func formatAmount(value *big.Rat) string {
	text := value.FloatString(6)
	text = strings.TrimRight(text, "0")
	text = strings.TrimRight(text, ".")
	if text == "" || text == "-" {
		return "0"
	}
	return text
}

// Settle 结算预留并返回账本快照；没有预留时仍写入账本（例如缓存或免费轮询）。
func (m *Metering) Settle(ctx context.Context, scope contracts.Scope, provider, action, requestHash, currency string,
	entry LedgerEntry) (LedgerEntry, error) {
	if entry.ReservationID != "" && entry.Actual != "" {
		cmp, err := compareAmount(entry.Reserved, entry.Actual)
		if err != nil {
			return LedgerEntry{}, err
		}
		actual := entry.Actual
		if cmp < 0 {
			// 实际费用高于预留：补足预留差额并立即以 0 结算该补足预留，避免额度悬挂。
			extra, err := diffAmount(entry.Actual, entry.Reserved)
			if err != nil {
				return LedgerEntry{}, err
			}
			topUpID, err := m.store.ReserveBudget(ctx, scope, currency, extra)
			if err != nil {
				return LedgerEntry{}, err
			}
			if err := m.store.SettleBudget(ctx, scope, topUpID, "0"); err != nil {
				return LedgerEntry{}, err
			}
		}
		if err := m.store.SettleBudget(ctx, scope, entry.ReservationID, actual); err != nil {
			return LedgerEntry{}, err
		}
	} else if entry.ReservationID != "" {
		// 实际费用 unknown：以预留额结算为已支出，避免额度被永久占用；
		// 账本的 actual 仍保持 unknown。
		amount := entry.Reserved
		if amount == "" {
			amount = entry.Estimated
		}
		if amount == "" {
			amount = "0.000001"
		}
		if err := m.store.SettleBudget(ctx, scope, entry.ReservationID, amount); err != nil {
			return LedgerEntry{}, err
		}
	}
	if err := m.writeLedger(ctx, scope, provider, action, requestHash, currency, entry); err != nil {
		return LedgerEntry{}, err
	}
	return entry, nil
}

func (m *Metering) writeLedger(ctx context.Context, scope contracts.Scope, provider, action, requestHash, currency string, entry LedgerEntry) error {
	var reservationID any
	if entry.ReservationID != "" {
		reservationID = entry.ReservationID
	}
	return m.store.WithScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO usage_ledger(workspace_id, site_id, provider, action, request_hash,
			  reservation_id, currency, estimated, reserved, actual, cost_source, cache_hit)
			VALUES ($1, $2, $3, $4, $5, $6::uuid, $7, $8::numeric, $9::numeric, $10::numeric, $11, $12)
		`, scope.WorkspaceID, scope.SiteID, provider, action, requestHash, reservationID, currency,
			nullNumeric(entry.Estimated), nullNumeric(entry.Reserved), nullNumeric(entry.Actual),
			entry.CostSource, entry.CacheHit)
		if err != nil {
			return fmt.Errorf("写入用量账本失败: %w", err)
		}
		return nil
	})
}

func nullNumeric(value string) any {
	if value == "" {
		return nil
	}
	return value
}

// CachedPayload 是缓存中的研究结果。
type CachedPayload struct {
	Rows     []map[string]any `json:"rows"`
	Cost     string           `json:"cost,omitempty"`
	Currency string           `json:"currency,omitempty"`
	Partial  bool             `json:"partial"`
	Missed   []string         `json:"missed,omitempty"`
	NoData   []string         `json:"noData,omitempty"`
	Extra    map[string]any   `json:"extra,omitempty"`
}

// ReadCache 读取未过期的缓存结果；refresh 时不读，强制重新计费。
func (m *Metering) ReadCache(ctx context.Context, scope contracts.Scope, key string) (*CachedPayload, time.Time, error) {
	var payload []byte
	var savedAt time.Time
	err := m.store.WithScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT payload::text, created_at FROM research_cache
			WHERE workspace_id = $1 AND site_id = $2 AND cache_key = $3 AND expires_at > now()
		`, scope.WorkspaceID, scope.SiteID, key).Scan(&payload, &savedAt)
	})
	if err != nil {
		if isNoRows(err) {
			return nil, time.Time{}, nil
		}
		return nil, time.Time{}, err
	}
	var cached CachedPayload
	if err := json.Unmarshal(payload, &cached); err != nil {
		return nil, time.Time{}, fmt.Errorf("解析研究缓存失败: %w", err)
	}
	return &cached, savedAt, nil
}

// WriteCache 写入研究结果缓存；TTL 由调用方决定。
func (m *Metering) WriteCache(ctx context.Context, scope contracts.Scope, provider, action, key string, payload CachedPayload, currency, cost string, ttl time.Duration) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("序列化研究缓存失败: %w", err)
	}
	if currency == "" {
		currency = "USD"
	}
	return m.store.WithScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO research_cache(workspace_id, site_id, cache_key, provider, action, payload, currency, cost_amount, expires_at)
			VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7, $8::numeric, now() + make_interval(secs => $9))
			ON CONFLICT (workspace_id, site_id, cache_key) DO UPDATE
			SET payload = EXCLUDED.payload, currency = EXCLUDED.currency,
			    cost_amount = EXCLUDED.cost_amount, created_at = now(), expires_at = EXCLUDED.expires_at
		`, scope.WorkspaceID, scope.SiteID, key, provider, action, string(raw), currency,
			nullNumeric(cost), ttl.Seconds())
		if err != nil {
			return fmt.Errorf("写入研究缓存失败: %w", err)
		}
		return nil
	})
}

// SaveTask 在付费发起后立即持久化提供方任务 ID；metadata 只含非密钥信息。
func (m *Metering) SaveTask(ctx context.Context, scope contracts.Scope, provider, action, requestHash, taskID, status, cost, currency string, metadata map[string]any) error {
	raw, err := json.Marshal(metadata)
	if err != nil {
		return fmt.Errorf("序列化任务元数据失败: %w", err)
	}
	if currency == "" {
		currency = "USD"
	}
	if status == "" {
		status = "pending"
	}
	return m.store.WithScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO provider_tasks(workspace_id, site_id, provider, action, request_hash,
			  provider_task_id, status, cost_amount, currency, metadata)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8::numeric, $9, $10::jsonb)
		`, scope.WorkspaceID, scope.SiteID, provider, action, requestHash, taskID, status,
			nullNumeric(cost), currency, string(raw))
		if err != nil {
			return fmt.Errorf("保存提供方任务失败: %w", err)
		}
		return nil
	})
}

// UpdateTask 更新已保存任务的状态与结果元数据。
func (m *Metering) UpdateTask(ctx context.Context, scope contracts.Scope, taskID, status, actual string, metadata map[string]any) error {
	raw, err := json.Marshal(metadata)
	if err != nil {
		return fmt.Errorf("序列化任务元数据失败: %w", err)
	}
	return m.store.WithScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			UPDATE provider_tasks
			SET status = $4, updated_at = now(),
			    cost_amount = COALESCE($5::numeric, cost_amount),
			    metadata = $6::jsonb
			WHERE workspace_id = $1 AND site_id = $2 AND provider_task_id = $3
		`, scope.WorkspaceID, scope.SiteID, taskID, status, nullNumeric(actual), string(raw))
		if err != nil {
			return fmt.Errorf("更新提供方任务失败: %w", err)
		}
		return nil
	})
}

// LoadTask 读取一个已保存的任务，用于断线后的免费续取。
func (m *Metering) LoadTask(ctx context.Context, scope contracts.Scope, taskID string) (PollRef, string, error) {
	var provider, action, status string
	var metadata []byte
	err := m.store.WithScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT provider, action, status, metadata::text FROM provider_tasks
			WHERE workspace_id = $1 AND site_id = $2 AND provider_task_id = $3
			ORDER BY created_at DESC LIMIT 1
		`, scope.WorkspaceID, scope.SiteID, taskID).Scan(&provider, &action, &status, &metadata)
	})
	if err != nil {
		if isNoRows(err) {
			return PollRef{}, "", &contracts.Error{
				Code:    CodeTaskNotFound,
				Message: "提供方任务不存在",
				Details: mustJSON(map[string]string{"taskId": taskID}),
			}
		}
		return PollRef{}, "", err
	}
	ref := PollRef{TaskID: taskID, Action: action}
	if len(metadata) > 0 {
		_ = json.Unmarshal(metadata, &ref.Metadata)
	}
	return ref, status, nil
}

// isNoRows 判断查询无行。
// isNoRows 判断查询无行。
func isNoRows(err error) bool {
	return err == pgx.ErrNoRows
}
