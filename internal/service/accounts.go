// Package service 实现可选的常驻服务：机器账号、同步、计划调度、周审计、通知与配额。
// 所有持久化均经 store 的作用域事务；任何外部投递或报告执行都通过注入函数完成。
package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/store"
)

// 服务层错误码；只增不改，与 contracts 冻结集合兼容。
const (
	// CodeMachineRevoked 表示机器已撤销，任何任务领取、同步与认证都必须失败。
	CodeMachineRevoked = "machine_revoked"
	// CodeCredentialInvalid 表示机器 ID 与凭据不匹配或凭据已轮换。
	CodeCredentialInvalid = "credential_invalid"
	// CodeMachineNotFound 表示工作区内不存在该机器。
	CodeMachineNotFound = "machine_not_found"
	// CodeScheduleInvalid 表示计划参数非法。
	CodeScheduleInvalid = "schedule_invalid"
	// CodeQuotaExceeded 表示 URL Inspection 当日额度不足。
	CodeQuotaExceeded = "quota_exceeded"
	// CodeNotificationNotDue 表示通知仍在退避窗口内，不应重发。
	CodeNotificationNotDue = "notification_not_due"
	// CodeNotificationNotFound 表示 outbox 中不存在该通知。
	CodeNotificationNotFound = "notification_not_found"
	// CodeNotificationUndeliverable 表示没有注入投递函数，通知保持未发送。
	CodeNotificationUndeliverable = "notification_undeliverable"
	// CodeSyncConflict 表示同步批次包含版本或时间戳冲突。
	CodeSyncConflict = "sync_conflict"
	// CodeServicePaused 表示没有运行中的服务/执行器，计划任务暂停。
	CodeServicePaused = "service_paused"
	// CodeNotificationDeliveryFailed 表示本次投递失败，已按退避策略安排重试。
	CodeNotificationDeliveryFailed = "notification_delivery_failed"
)

// MachineCredential 是绑定或轮换后返回给调用方的凭据。
// Token 只在返回值中出现一次，数据库仅保存摘要。
type MachineCredential struct {
	MachineID string
	Name      string
	Token     string
	Version   int
}

// Machine 是机器的可读状态，不含凭据摘要。
type Machine struct {
	ID                string
	Name              string
	Status            string
	CredentialVersion int
	CreatedAt         time.Time
	RevokedAt         *time.Time
}

// MachineVerifier 校验机器凭据；调度与同步通过该接口拒绝已撤销机器。
type MachineVerifier interface {
	Authenticate(ctx context.Context, workspaceID int64, machineID, token string) (MachineCredential, error)
}

// Accounts 管理机器绑定、凭据轮换与撤销。
type Accounts struct {
	store *store.Store
}

// NewAccounts 创建账号/机器服务。
func NewAccounts(st *store.Store) *Accounts {
	return &Accounts{store: st}
}

// mustJSON 把证据对象序列化为错误详情；序列化失败时返回空对象。
func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		return []byte(`{}`)
	}
	return b
}

// hashToken 返回凭据的 SHA-256 十六进制摘要。
func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// newToken 生成 32 字节随机凭据；随机源失败时显式返回错误。
func newToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("生成机器凭据失败: %w", err)
	}
	return "mch_" + base64.RawURLEncoding.EncodeToString(buf), nil
}

func workspaceScope(workspaceID int64) contracts.Scope {
	return contracts.Scope{Level: contracts.ScopeWorkspace, WorkspaceID: workspaceID}
}

// Bind 在工作区内绑定一台机器并返回一次性凭据。
// 同一工作区同名机器重复绑定直接失败，避免静默替换已有凭据。
func (a *Accounts) Bind(ctx context.Context, workspaceID int64, name string) (MachineCredential, error) {
	if workspaceID <= 0 {
		return MachineCredential{}, &contracts.Error{Code: contracts.CodeScopeRequired, Message: "绑定机器需要工作区 ID"}
	}
	if name == "" {
		return MachineCredential{}, &contracts.Error{Code: contracts.CodeInvalidParams, Message: "机器名不能为空"}
	}
	token, err := newToken()
	if err != nil {
		return MachineCredential{}, err
	}
	var machineID string
	err = a.store.WithScope(ctx, workspaceScope(workspaceID), func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			INSERT INTO machines(workspace_id, name, token_hash)
			VALUES ($1, $2, $3)
			RETURNING id::text
		`, workspaceID, name, hashToken(token)).Scan(&machineID)
	})
	if err != nil {
		return MachineCredential{}, fmt.Errorf("绑定机器失败: %w", err)
	}
	return MachineCredential{MachineID: machineID, Name: name, Token: token, Version: 1}, nil
}

// Authenticate 校验机器凭据；撤销状态优先于凭据匹配返回。
func (a *Accounts) Authenticate(ctx context.Context, workspaceID int64, machineID, token string) (MachineCredential, error) {
	if workspaceID <= 0 || machineID == "" || token == "" {
		return MachineCredential{}, &contracts.Error{Code: CodeCredentialInvalid, Message: "机器凭据不完整"}
	}
	var name, status, tokenHash string
	var version int
	err := a.store.WithScope(ctx, workspaceScope(workspaceID), func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT name, status, token_hash, credential_version
			FROM machines
			WHERE workspace_id = $1 AND id = $2::uuid
		`, workspaceID, machineID).Scan(&name, &status, &tokenHash, &version)
	})
	if err != nil {
		if err == pgx.ErrNoRows {
			return MachineCredential{}, &contracts.Error{
				Code: CodeMachineNotFound, Message: "机器不存在",
				Details: mustJSON(map[string]string{"machineId": machineID}),
			}
		}
		return MachineCredential{}, err
	}
	if status == "revoked" {
		return MachineCredential{}, &contracts.Error{
			Code: CodeMachineRevoked, Message: "机器已撤销，不能认证、同步或领取任务",
			Details: mustJSON(map[string]string{"machineId": machineID}),
		}
	}
	if subtle.ConstantTimeCompare([]byte(tokenHash), []byte(hashToken(token))) != 1 {
		return MachineCredential{}, &contracts.Error{
			Code: CodeCredentialInvalid, Message: "机器凭据无效或已轮换",
			Details: mustJSON(map[string]string{"machineId": machineID}),
		}
	}
	return MachineCredential{MachineID: machineID, Name: name, Token: token, Version: version}, nil
}

// Rotate 轮换凭据并提升版本；旧凭据立即失效。已撤销机器不允许轮换。
func (a *Accounts) Rotate(ctx context.Context, workspaceID int64, machineID, currentToken string) (MachineCredential, error) {
	if _, err := a.Authenticate(ctx, workspaceID, machineID, currentToken); err != nil {
		return MachineCredential{}, err
	}
	token, err := newToken()
	if err != nil {
		return MachineCredential{}, err
	}
	var name string
	var version int
	err = a.store.WithScope(ctx, workspaceScope(workspaceID), func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			UPDATE machines
			SET token_hash = $3, credential_version = credential_version + 1, updated_at = now()
			WHERE workspace_id = $1 AND id = $2::uuid AND status = 'active'
			RETURNING name, credential_version
		`, workspaceID, machineID, hashToken(token)).Scan(&name, &version)
	})
	if err != nil {
		if err == pgx.ErrNoRows {
			return MachineCredential{}, &contracts.Error{Code: CodeMachineRevoked, Message: "机器已撤销，不能轮换凭据"}
		}
		return MachineCredential{}, fmt.Errorf("轮换凭据失败: %w", err)
	}
	return MachineCredential{MachineID: machineID, Name: name, Token: token, Version: version}, nil
}

// Revoke 撤销机器；重复撤销保持幂等。
func (a *Accounts) Revoke(ctx context.Context, workspaceID int64, machineID string) error {
	var affected int64
	err := a.store.WithScope(ctx, workspaceScope(workspaceID), func(ctx context.Context, tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			UPDATE machines
			SET status = 'revoked', revoked_at = now(), updated_at = now(),
			    token_hash = ''
			WHERE workspace_id = $1 AND id = $2::uuid AND status = 'active'
		`, workspaceID, machineID)
		if err != nil {
			return err
		}
		affected = tag.RowsAffected()
		return nil
	})
	if err != nil {
		return fmt.Errorf("撤销机器失败: %w", err)
	}
	if affected == 0 {
		machine, err := a.Lookup(ctx, workspaceID, machineID)
		if err != nil {
			return err
		}
		if machine.Status != "revoked" {
			return &contracts.Error{Code: CodeMachineNotFound, Message: "机器不存在"}
		}
	}
	return nil
}

// Lookup 读取机器状态；不存在时显式失败。
func (a *Accounts) Lookup(ctx context.Context, workspaceID int64, machineID string) (Machine, error) {
	var machine Machine
	err := a.store.WithScope(ctx, workspaceScope(workspaceID), func(ctx context.Context, tx pgx.Tx) error {
		var revokedAt *time.Time
		err := tx.QueryRow(ctx, `
			SELECT id::text, name, status, credential_version, created_at, revoked_at
			FROM machines
			WHERE workspace_id = $1 AND id = $2::uuid
		`, workspaceID, machineID).Scan(
			&machine.ID, &machine.Name, &machine.Status, &machine.CredentialVersion,
			&machine.CreatedAt, &revokedAt,
		)
		machine.RevokedAt = revokedAt
		return err
	})
	if err != nil {
		if err == pgx.ErrNoRows {
			return Machine{}, &contracts.Error{Code: CodeMachineNotFound, Message: "机器不存在"}
		}
		return Machine{}, err
	}
	return machine, nil
}
