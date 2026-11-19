// Package indexing 实现 IndexNow 与 Index My Site 的六个提交动作。
//
// 硬口径：发送成功只代表已上报（submitted），不代表已收录（indexed）；
// 二者分开记录。Index My Site 的付费动作先报价、确认后才写入，
// 写前读取余额，写后读回任务。外部写入结果未知时只允许核对，不盲重试。
package indexing

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/policy"
	"mygo-seo/internal/store"
)

// 动作名与冻结契约 submitActions 一致。
const (
	// ActionIndexNowKey 生成或复用某 hostname 的 IndexNow key，并检查 key 文件是否上线。
	ActionIndexNowKey = "indexnow_key"
	// ActionIndexNow 上报一个 hostname 下的 URL 到 IndexNow。
	ActionIndexNow = "indexnow"
	// ActionIndexMySite 为 Index My Site 报价或确认创建任务。
	ActionIndexMySite = "indexmysite"
	// ActionIndexMySiteStatus 读取 Index My Site 余额与任务状态。
	ActionIndexMySiteStatus = "indexmysite_status"
	// ActionIndexMySiteApprove 报价或确认批准待审 URL。
	ActionIndexMySiteApprove = "indexmysite_approve"
	// ActionIndexMySiteConnect 生成 Index My Site 的浏览器授权地址。
	ActionIndexMySiteConnect = "indexmysite_connect"
)

// Actions 是六个提交动作的冻结顺序。
var Actions = []string{
	ActionIndexNowKey,
	ActionIndexNow,
	ActionIndexMySite,
	ActionIndexMySiteStatus,
	ActionIndexMySiteApprove,
	ActionIndexMySiteConnect,
}

// 提交模块补充的结构化错误码；映射旧 CLI 的 NOT_CONNECTED/RATE_LIMITED/PROVIDER_ERROR。
const (
	// CodeNotConnected 表示 Index My Site 未连接或授权失效。
	CodeNotConnected = "not_connected"
	// CodeRateLimited 表示远端限流，可稍后重试。
	CodeRateLimited = "rate_limited"
	// CodeProviderError 表示远端返回未归类的失败。
	CodeProviderError = "provider_error"
)

// Request 是一次提交动作请求。作用域必须为 site。
type Request struct {
	// Scope 是操作作用域。
	Scope contracts.Scope `json:"scope"`
	// Action 是六个动作之一。
	Action string `json:"action"`
	// Params 是动作参数（JSON 对象）。
	Params json.RawMessage `json:"params,omitempty"`
}

// Result 是提交动作的统一返回；Status 只描述本次操作的数据完整性。
type Result struct {
	// Data 是机器可读结果。
	Data json.RawMessage `json:"data,omitempty"`
	// Text 是面向用户的说明。
	Text string `json:"text,omitempty"`
	// Status 为 complete/partial/empty/dependency_missing/failed。
	Status string `json:"status"`
	// Evidence 指向可追溯证据。
	Evidence []contracts.EvidenceRef `json:"evidence,omitempty"`
	// Warnings 是不阻断执行的提示。
	Warnings []string `json:"warnings,omitempty"`
}

// HTTPDoer 抽象出站 HTTP 调用，便于测试替换为 httptest 转发器。
type HTTPDoer interface {
	Do(*http.Request) (*http.Response, error)
}

// Submitter 执行六个提交动作；Store 为 nil 时拒绝所有需要持久化的动作。
type Submitter struct {
	// Store 是共享存储，用于 tool_calls 与 artifacts 持久化。
	Store *store.Store
	// Fetcher 是出站 HTTP 客户端，默认不跟随重定向。
	Fetcher HTTPDoer
	// IndexNowEndpoint 是 IndexNow 共享端点。
	IndexNowEndpoint string
	// IMSBaseURL 是 Index My Site 的基地址。
	IMSBaseURL string
	// IMSToken 是 Index My Site 的访问令牌；为空表示未连接。
	IMSToken string
}

// NewSubmitter 使用默认端点与安全 HTTP 客户端创建提交器。
func NewSubmitter(st *store.Store) *Submitter {
	return &Submitter{
		Store: st,
		Fetcher: &http.Client{
			Timeout: 20 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				// key 文件与 IndexNow 都不应跟随重定向：搜索引擎在原 URL 读取 key。
				return http.ErrUseLastResponse
			},
		},
		IndexNowEndpoint: defaultIndexNowEndpoint,
		IMSBaseURL:       defaultIMSBaseURL,
	}
}

// params 汇总六个动作的输入字段；按动作取用相关字段。
type params struct {
	Site        string   `json:"site"`
	Key         string   `json:"key"`
	URLs        []string `json:"urls"`
	Fast        bool     `json:"fast"`
	Bing        bool     `json:"bing"`
	Name        string   `json:"name"`
	JobID       string   `json:"job_id"`
	URLIDs      []string `json:"url_ids"`
	All         bool     `json:"all"`
	Confirm     bool     `json:"confirm"`
	ClientID    string   `json:"client_id"`
	RedirectURI string   `json:"redirect_uri"`
	State       string   `json:"state"`
	Challenge   string   `json:"challenge"`
}

// Submit 校验作用域与参数后执行一个提交动作。
func (s *Submitter) Submit(ctx context.Context, request Request) (Result, error) {
	if err := requireSiteScope(request.Scope); err != nil {
		return Result{Status: contracts.StatusFailed}, err
	}
	if s.Store == nil {
		return Result{Status: contracts.StatusDependencyMissing}, &contracts.Error{
			Code:    contracts.CodeNotImplemented,
			Message: "提交动作需要数据库连接",
		}
	}
	p := params{}
	if len(request.Params) > 0 {
		if err := json.Unmarshal(request.Params, &p); err != nil {
			return Result{Status: contracts.StatusFailed}, &contracts.Error{
				Code:    contracts.CodeInvalidParams,
				Message: "提交参数必须是 JSON 对象",
				Details: mustJSON(map[string]string{"error": err.Error()}),
			}
		}
	}

	switch request.Action {
	case ActionIndexNowKey:
		return s.indexNowKey(ctx, request.Scope, p)
	case ActionIndexNow:
		return s.indexNow(ctx, request.Scope, p, request.Params)
	case ActionIndexMySite:
		return s.indexMySite(ctx, request.Scope, p)
	case ActionIndexMySiteStatus:
		return s.indexMySiteStatus(ctx, request.Scope, p)
	case ActionIndexMySiteApprove:
		return s.indexMySiteApprove(ctx, request.Scope, p)
	case ActionIndexMySiteConnect:
		return s.indexMySiteConnect(p)
	default:
		return Result{Status: contracts.StatusFailed}, &contracts.Error{
			Code:    contracts.CodeUnknownOperation,
			Message: "未知提交动作: " + request.Action,
		}
	}
}

func requireSiteScope(scope contracts.Scope) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if scope.Level != contracts.ScopeSite {
		return &contracts.Error{
			Code:    contracts.CodeScopeMismatch,
			Message: "提交动作需要 site 作用域",
		}
	}
	return nil
}

// openCall 查找同一操作与对象上未结束的外部调用。
func (s *Submitter) openCall(ctx context.Context, scope contracts.Scope, operation, target string) (string, string, error) {
	var id, status string
	err := s.Store.WithScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT id::text, status
			FROM tool_calls
			WHERE operation = $1 AND target = $2 AND status IN ('started', 'unknown')
			ORDER BY created_at DESC
			LIMIT 1
		`, operation, target).Scan(&id, &status)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", nil
	}
	if err != nil {
		return "", "", fmt.Errorf("读取外部调用状态失败: %w", err)
	}
	return id, status, nil
}

// guardOpenCall 在确认允许重试前拦截未知或进行中的外部调用。
func (s *Submitter) guardOpenCall(ctx context.Context, scope contracts.Scope, operation, target string) error {
	id, status, err := s.openCall(ctx, scope, operation, target)
	if err != nil {
		return err
	}
	switch status {
	case "unknown":
		return &contracts.Error{
			Code:    contracts.CodeUnknownOutcome,
			Message: "上次外部写入结果未知，必须先核对远端状态，不得盲重试",
			Details: mustJSON(map[string]string{"callId": id}),
		}
	case "started":
		return &contracts.Error{
			Code:    contracts.CodeCallInProgress,
			Message: "外部调用仍在进行中，不能重试",
			Details: mustJSON(map[string]string{"callId": id}),
		}
	}
	return nil
}

// startCall 在写入前记录一次外部调用，崩溃后可据此核对。
func (s *Submitter) startCall(ctx context.Context, scope contracts.Scope, operation, target string, rawParams json.RawMessage) (string, error) {
	hash, err := policy.HashParams(rawParams)
	if err != nil {
		return "", &contracts.Error{Code: contracts.CodeInvalidParams, Message: err.Error()}
	}
	var callID string
	err = s.Store.WithScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			INSERT INTO tool_calls(workspace_id, site_id, operation, target, params_hash, status)
			VALUES ($1, $2, $3, $4, $5, 'started')
			RETURNING id::text
		`, scope.WorkspaceID, scope.SiteID, operation, target, hash).Scan(&callID)
	})
	if err != nil {
		return "", fmt.Errorf("记录外部调用失败: %w", err)
	}
	return callID, nil
}

// finishCall 写回外部调用终态与读回值。
func (s *Submitter) finishCall(ctx context.Context, scope contracts.Scope, callID, status, remoteID string, readback any) error {
	var raw []byte
	if readback != nil {
		var err error
		raw, err = json.Marshal(readback)
		if err != nil {
			return fmt.Errorf("序列化读回值失败: %w", err)
		}
	}
	return s.Store.WithScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			UPDATE tool_calls
			SET status = $2, remote_id = NULLIF($3, ''), readback = $4::jsonb, updated_at = now()
			WHERE id = $1::uuid
		`, callID, status, remoteID, raw)
		return err
	})
}

func invalidParams(message string, details any) *contracts.Error {
	return &contracts.Error{
		Code:    contracts.CodeInvalidParams,
		Message: message,
		Details: mustJSON(details),
	}
}

func mustJSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return b
}

func resultFrom(status string, data any, text string) (Result, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return Result{Status: contracts.StatusFailed}, fmt.Errorf("序列化提交结果失败: %w", err)
	}
	return Result{Data: raw, Text: text, Status: status}, nil
}

func sha256Hex(value []byte) string {
	sum := sha256.Sum256(value)
	return hex.EncodeToString(sum[:])
}
