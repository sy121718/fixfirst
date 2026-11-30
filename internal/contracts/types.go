// Package contracts 定义桌面、CLI、MCP 与 Agent 共用的版本化契约。
// 所有入口必须通过同一份 OperationSpec 目录与 Dispatcher 执行，禁止另开绕过审批的通路。
package contracts

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// ScopeLevel 表示操作作用域层级。空值非法，零值不代表全部站点。
type ScopeLevel string

const (
	// ScopeDevice 仅用于本机诊断、连接配置与首次 bootstrap。
	ScopeDevice ScopeLevel = "device"
	// ScopeWorkspace 用于站点列表/创建、工作区认证与提供方安装。
	ScopeWorkspace ScopeLevel = "workspace"
	// ScopeSite 用于 SEO 数据读取和站点级写入。
	ScopeSite ScopeLevel = "site"
)

// Scope 是一次操作的作用域。各层级的 ID 约束由 Validate 强制执行。
type Scope struct {
	Level       ScopeLevel `json:"level"`
	WorkspaceID int64      `json:"workspaceId"`
	SiteID      int64      `json:"siteId"`
}

// Request 是统一分发入口的唯一请求形态。
type Request struct {
	Scope          Scope           `json:"scope"`
	Operation      string          `json:"operation"`
	Params         json.RawMessage `json:"params,omitempty"`
	IdempotencyKey string          `json:"idempotencyKey,omitempty"`
	ApprovalID     string          `json:"approvalId,omitempty"`
}

// Result 是统一返回形态。Status 只描述数据完整性，任务生命周期使用 JobState。
type Result struct {
	Data     json.RawMessage `json:"data,omitempty"`
	Text     string          `json:"text,omitempty"`
	Status   string          `json:"status"`
	Evidence []EvidenceRef   `json:"evidence,omitempty"`
	Warnings []string        `json:"warnings,omitempty"`
}

// EvidenceRef 指向可追溯的证据位置。
type EvidenceRef struct {
	ArtifactID int64     `json:"artifactId"`
	Source     string    `json:"source"`
	ObservedAt time.Time `json:"observedAt"`
	Location   string    `json:"location"`
}

// Dispatcher 是桌面、CLI、MCP 与模型工具共用的执行接口。
type Dispatcher interface {
	Execute(context.Context, Request) (Result, error)
}

// 数据完整性状态；缺失不等于 0，partial 不得显示为全通过。
const (
	StatusComplete          = "complete"
	StatusPartial           = "partial"
	StatusEmpty             = "empty"
	StatusDependencyMissing = "dependency_missing"
	StatusFailed            = "failed"
)

// JobState 是任务生命周期状态，与数据完整性状态分开记录。
type JobState string

const (
	JobDraft           JobState = "draft"
	JobReady           JobState = "ready"
	JobRunning         JobState = "running"
	JobWaitingApproval JobState = "waiting_approval"
	JobWaitingInput    JobState = "waiting_input"
	JobPaused          JobState = "paused"
	JobSucceeded       JobState = "succeeded"
	JobFailed          JobState = "failed"
	JobCancelled       JobState = "cancelled"
)

// Surface 标识契约条目所属的对外表面。
type Surface string

const (
	SurfaceCLI      Surface = "cli"
	SurfaceReport   Surface = "report"
	SurfaceMCP      Surface = "mcp"
	SurfaceSection  Surface = "section"
	SurfaceResearch Surface = "research"
	SurfaceSubmit   Surface = "submit"
	SurfaceSkill    Surface = "skill"
	SurfaceRemoved  Surface = "removed"
	// SurfaceBrowser 仅用于本机浏览器桥的只读操作；不进入 MCP 的 tools/list。
	SurfaceBrowser Surface = "browser"
)

// OperationSpec 冻结一个对外操作的输入、作用域、权限与来源。
type OperationSpec struct {
	ID             string          `json:"id"`
	Surface        Surface         `json:"surface"`
	Operation      string          `json:"operation"`
	InputSchema    json.RawMessage `json:"inputSchema"`
	OutputContract string          `json:"outputContract"`
	RequiredScope  ScopeLevel      `json:"requiredScope"`
	RequiresDB     bool            `json:"requiresDB"`
	Permissions    []string        `json:"permissions"`
	SourceCommit   string          `json:"sourceCommit"`
	SourceLocator  string          `json:"sourceLocator"`
	MappingStatus  string          `json:"mappingStatus"`
	Group          bool            `json:"group,omitempty"`
	Deprecated     bool            `json:"deprecated,omitempty"`
	Removed        bool            `json:"removed,omitempty"`
	Migration      string          `json:"migration,omitempty"`
}

// 统一错误码。详细上游错误映射在后续任务冻结。
const (
	CodeScopeRequired       = "scope_required"
	CodeScopeMismatch       = "scope_mismatch"
	CodeUnknownOperation    = "unknown_operation"
	CodeInvalidParams       = "invalid_params"
	CodeNotImplemented      = "not_implemented"
	CodeRemovedOperation    = "removed_operation"
	CodeGroupNotExecutable  = "group_not_executable"
	CodeApprovalRequired    = "approval_required"
	CodeApprovalMismatch    = "approval_mismatch"
	CodeApprovalExpired     = "approval_expired"
	CodeBudgetMissing       = "budget_missing"
	CodeBudgetExceeded      = "budget_exceeded"
	CodeUnknownOutcome      = "unknown_outcome_requires_reconcile"
	CodeAlreadyBootstrapped = "already_bootstrapped"
	CodeJobNotFound         = "job_not_found"
	CodeToolCallNotFound    = "tool_call_not_found"
	CodeCallInProgress      = "call_in_progress"
	CodeVersionConflict     = "version_conflict"
	CodeInvalidAmount       = "invalid_amount"
	CodeReservationNotFound = "reservation_not_found"
)

// Error 是所有入口共用的结构化错误。
type Error struct {
	Code      string          `json:"code"`
	Message   string          `json:"message"`
	Retryable bool            `json:"retryable"`
	Details   json.RawMessage `json:"details,omitempty"`
}

// Error 实现 error 接口。
func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// Baseline 是冻结的上游基线信息。
type Baseline struct {
	Product            string `json:"product"`
	UpstreamRepository string `json:"upstreamRepository"`
	Tag                string `json:"tag"`
	Commit             string `json:"commit"`
	PackageVersion     string `json:"packageVersion"`
	CapturedAt         string `json:"capturedAt"`
	Method             string `json:"method"`
}
