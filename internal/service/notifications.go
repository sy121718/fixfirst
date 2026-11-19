package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/store"
)

// Webhook 签名头名称。
const (
	// HeaderSignature 携带 HMAC-SHA256 十六进制摘要。
	HeaderSignature = "X-Mygo-Signature"
	// HeaderSecretVersion 携带签名所用密钥版本，便于轮换期间核对。
	HeaderSecretVersion = "X-Mygo-Secret-Version"
	// HeaderTimestamp 携带签名时间戳（Unix 秒），参与签名正文。
	HeaderTimestamp = "X-Mygo-Timestamp"
)

// WebhookRequest 是注入投递函数收到的完整请求。
type WebhookRequest struct {
	URL     string
	Headers map[string]string
	Body    []byte
}

// secretKey 是带版本密钥；String 不输出密钥内容。
type secretKey struct {
	version int
	secret  []byte
}

// SecretRing 保存当前签名密钥及历史版本，支持轮换期间按版本核对旧签名。
// 秘密只保存在内存中，序列化输出不包含密钥。
type SecretRing struct {
	current  secretKey
	previous []secretKey
}

// NewSecretRing 以初始版本与密钥创建密钥环。
func NewSecretRing(version int, secret []byte) *SecretRing {
	if version <= 0 {
		version = 1
	}
	return &SecretRing{current: secretKey{version: version, secret: append([]byte(nil), secret...)}}
}

// Rotate 轮换密钥并返回新版本号；旧密钥转为历史版本，仍可核对已签名事件。
func (r *SecretRing) Rotate(secret []byte) int {
	if r.current.secret != nil {
		r.previous = append(r.previous, r.current)
	}
	version := r.current.version + 1
	r.current = secretKey{version: version, secret: append([]byte(nil), secret...)}
	return version
}

// String 只暴露当前版本，不输出任何密钥。
func (r *SecretRing) String() string {
	if r == nil {
		return "SecretRing(空)"
	}
	return "SecretRing(版本 " + strconv.Itoa(r.current.version) + "，密钥已隐藏)"
}

// signPayload 计算签名正文：密钥版本 + 时间戳 + 原始请求体。
// 版本参与签名，轮换后旧密钥无法冒充新版本。
func signPayload(secret []byte, version int, timestamp int64, body []byte) string {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(strconv.Itoa(version) + "." + strconv.FormatInt(timestamp, 10) + "."))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

// VerifyWebhookSignature 以常量时间比较核对签名，防止时序侧信道。
func VerifyWebhookSignature(secret []byte, timestamp int64, body []byte, signature string) bool {
	return VerifyWebhookVersioned(secret, 1, timestamp, body, signature)
}

// VerifyWebhookVersioned 按显式版本核对签名；版本由 X-Mygo-Secret-Version 头提供。
func VerifyWebhookVersioned(secret []byte, version int, timestamp int64, body []byte, signature string) bool {
	if len(secret) == 0 || signature == "" {
		return false
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(strconv.Itoa(version) + "." + strconv.FormatInt(timestamp, 10) + "."))
	mac.Write(body)
	expected := hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(expected), []byte(strings.ToLower(signature)))
}

// Event 是一条待通知事件；Key 用于 outbox 去重。
type Event struct {
	Key      string
	Type     string
	Endpoint string
	Payload  map[string]any
}

// DeliverFunc 注入投递实现；测试使用 httptest 或直接记录，绝不在库内发真实邮件。
type DeliverFunc func(ctx context.Context, req WebhookRequest) error

// Notify 管理通知 outbox：追加、去重、指数退避重试与签名投递。
type Notify struct {
	store    *store.Store
	deliver  DeliverFunc
	ring     *SecretRing
	now      func() time.Time
	maxTries int
	baseWait time.Duration
}

// NotifyOption 配置通知服务。
type NotifyOption func(*Notify)

// WithNotifyClock 覆盖时钟，便于测试退避。
func WithNotifyClock(now func() time.Time) NotifyOption {
	return func(n *Notify) {
		if now != nil {
			n.now = now
		}
	}
}

// WithRetryPolicy 设置最大尝试次数与首次退避间隔；退避按 2 的幂增长。
func WithRetryPolicy(maxTries int, base time.Duration) NotifyOption {
	return func(n *Notify) {
		if maxTries > 0 {
			n.maxTries = maxTries
		}
		if base > 0 {
			n.baseWait = base
		}
	}
}

// NewNotify 创建通知服务；缺少密钥环时签名能力不可用，投递显式失败。
func NewNotify(st *store.Store, deliver DeliverFunc, ring *SecretRing, opts ...NotifyOption) *Notify {
	n := &Notify{
		store:    st,
		deliver:  deliver,
		ring:     ring,
		now:      func() time.Time { return time.Now().UTC() },
		maxTries: 5,
		baseWait: time.Second,
	}
	for _, opt := range opts {
		opt(n)
	}
	return n
}

// String 不输出投递函数与密钥内容。
func (n *Notify) String() string {
	if n == nil {
		return "Notify(空)"
	}
	return fmt.Sprintf("Notify(最大尝试 %d，退避 %s，%s)", n.maxTries, n.baseWait, n.ring)
}

// Enqueue 追加通知；同一站点同一 dedupe_key 只保留一行，重复入队返回原事件 ID。
func (n *Notify) Enqueue(ctx context.Context, scope contracts.Scope, event Event) (string, error) {
	if err := scope.Validate(); err != nil {
		return "", err
	}
	if scope.Level != contracts.ScopeSite {
		return "", &contracts.Error{Code: contracts.CodeScopeMismatch, Message: "通知需要 site 作用域"}
	}
	if event.Key == "" {
		return "", &contracts.Error{Code: contracts.CodeInvalidParams, Message: "通知需要去重键"}
	}
	if event.Type == "" {
		event.Type = event.Key
	}
	if event.Endpoint == "" {
		return "", &contracts.Error{Code: contracts.CodeInvalidParams, Message: "通知需要端点"}
	}
	payload, err := json.Marshal(event.Payload)
	if err != nil {
		return "", fmt.Errorf("序列化通知内容失败: %w", err)
	}
	var id string
	err = n.store.WithScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			INSERT INTO notification_outbox(workspace_id, site_id, dedupe_key, event_type, endpoint, payload)
			VALUES ($1, $2, $3, $4, $5, $6::jsonb)
			ON CONFLICT (workspace_id, site_id, dedupe_key) DO UPDATE
			SET dedupe_key = EXCLUDED.dedupe_key
			RETURNING id::text
		`, scope.WorkspaceID, scope.SiteID, event.Key, event.Type, event.Endpoint, string(payload)).Scan(&id)
	})
	if err != nil {
		return "", fmt.Errorf("入队通知失败: %w", err)
	}
	return id, nil
}

// deliveryRow 是投递所需的 outbox 快照。
type deliveryRow struct {
	Endpoint string
	Payload  []byte
	Status   string
	Attempts int
	NextAt   *time.Time
}

// Deliver 投递一条通知；未到退避时间返回 notification_not_due，
// 失败时写入指数退避并在达到上限后标记 failed。签名使用当前密钥版本。
func (n *Notify) Deliver(ctx context.Context, eventID string) error {
	scope, ok := store.ScopeFromContext(ctx)
	if !ok {
		return &contracts.Error{Code: contracts.CodeScopeRequired, Message: "投递通知需要作用域上下文"}
	}
	if n.ring == nil || n.ring.current.secret == nil {
		return &contracts.Error{Code: CodeNotificationUndeliverable, Message: "未配置 webhook 签名密钥"}
	}
	if n.deliver == nil {
		return &contracts.Error{Code: CodeNotificationUndeliverable, Message: "没有注入投递实现，通知保持未发送"}
	}
	var row deliveryRow
	err := n.store.WithScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT endpoint, payload::text, status, attempts, next_attempt_at
			FROM notification_outbox
			WHERE id = $1::uuid AND workspace_id = $2 AND site_id = $3
		`, eventID, scope.WorkspaceID, scope.SiteID).Scan(
			&row.Endpoint, &row.Payload, &row.Status, &row.Attempts, &row.NextAt,
		)
	})
	if err != nil {
		if err == pgx.ErrNoRows {
			return &contracts.Error{
				Code: CodeNotificationNotFound, Message: "通知不存在",
				Details: mustJSON(map[string]string{"eventId": eventID}),
			}
		}
		return fmt.Errorf("读取通知失败: %w", err)
	}
	if row.Status == "delivered" {
		return nil
	}
	if row.Status == "failed" {
		return &contracts.Error{
			Code: CodeNotificationDeliveryFailed, Message: "通知已达最大尝试次数，不再自动重发",
			Details: mustJSON(map[string]string{"eventId": eventID}),
		}
	}
	now := n.now()
	if row.NextAt != nil && now.Before(*row.NextAt) {
		return &contracts.Error{
			Code: CodeNotificationNotDue, Message: "通知仍在退避窗口内",
			Details: mustJSON(map[string]any{"eventId": eventID, "nextAttemptAt": row.NextAt.UTC().Format(time.RFC3339)}),
		}
	}

	body := append([]byte(nil), row.Payload...)
	timestamp := now.Unix()
	req := WebhookRequest{
		URL: row.Endpoint,
		Headers: map[string]string{
			HeaderSecretVersion: strconv.Itoa(n.ring.current.version),
			HeaderTimestamp:     strconv.FormatInt(timestamp, 10),
			HeaderSignature:     signPayload(n.ring.current.secret, n.ring.current.version, timestamp, body),
			"Content-Type":      "application/json",
		},
		Body: body,
	}
	if err := n.deliver(ctx, req); err != nil {
		return n.recordFailure(ctx, scope, eventID, row.Attempts+1, err)
	}
	return n.recordDelivery(ctx, scope, eventID, now)
}

func (n *Notify) recordDelivery(ctx context.Context, scope contracts.Scope, eventID string, at time.Time) error {
	return n.store.WithScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			UPDATE notification_outbox
			SET status = 'delivered', attempts = attempts + 1, delivered_at = $3,
			    next_attempt_at = NULL, last_error = NULL, updated_at = $3
			WHERE id = $1::uuid AND workspace_id = $2
		`, eventID, scope.WorkspaceID, at)
		if err != nil {
			return fmt.Errorf("记录通知送达失败: %w", err)
		}
		return nil
	})
}

func (n *Notify) recordFailure(ctx context.Context, scope contracts.Scope, eventID string, attempts int, cause error) error {
	status := "pending"
	var next *time.Time
	if attempts >= n.maxTries {
		status = "failed"
	} else {
		// 指数退避：首次失败 waited=base，随后翻倍。
		wait := n.baseWait << (attempts - 1)
		at := n.now().Add(wait)
		next = &at
	}
	message := cause.Error()
	err := n.store.WithScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			UPDATE notification_outbox
			SET status = $3, attempts = $4, next_attempt_at = $5,
			    last_error = $6, updated_at = $7
			WHERE id = $1::uuid AND workspace_id = $2
		`, eventID, scope.WorkspaceID, status, attempts, next, message, n.now())
		if err != nil {
			return fmt.Errorf("记录通知失败状态失败: %w", err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	return &contracts.Error{
		Code: contracts.CodeNotImplemented, Message: "通知投递失败，已安排重试",
		Retryable: true,
		Details:   mustJSON(map[string]any{"eventId": eventID, "attempts": attempts, "status": status}),
	}
}
