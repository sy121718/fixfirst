// Package ui 实现 MyGo 桌面完整操作面。
// 所有领域逻辑与 MyGo 控件分离：视图只读取状态并调用注入的接口，
// 测试使用假实现，不连接 PostgreSQL，也不访问网络。
package ui

import (
	"context"
	"errors"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/store"
)

// ErrDependencyMissing 表示当前功能依赖的数据源未注入。
var ErrDependencyMissing = errors.New("依赖未接入")

// LoadStatus 描述一个面板的加载状态。
// 取值与数据完整性状态分开：loading 属于界面生命周期，
// partial/dependency_missing 属于数据完整性，不能互相折算。
type LoadStatus string

const (
	// StatusLoading 表示正在加载。
	StatusLoading LoadStatus = "loading"
	// StatusReady 表示加载完成且数据可用。
	StatusReady LoadStatus = "ready"
	// StatusEmpty 表示加载完成但没有数据（不是 0）。
	StatusEmpty LoadStatus = "empty"
	// StatusPartial 表示只拿到部分数据。
	StatusPartial LoadStatus = "partial"
	// StatusError 表示加载失败。
	StatusError LoadStatus = "error"
	// StatusOffline 表示断网，数据可能陈旧。
	StatusOffline LoadStatus = "offline"
	// StatusDependencyMissing 表示所需依赖（凭据、提供方、连接）缺失。
	StatusDependencyMissing LoadStatus = "dependency_missing"
	// StatusWaitingApproval 表示正在等待人工审批。
	StatusWaitingApproval LoadStatus = "waiting_approval"
)

// StatusLabel 返回状态的中文标签；未知状态明确标注，不猜测为成功。
func StatusLabel(status LoadStatus) string {
	switch status {
	case StatusLoading:
		return "加载中"
	case StatusReady:
		return "就绪"
	case StatusEmpty:
		return "无数据"
	case StatusPartial:
		return "部分数据"
	case StatusError:
		return "加载失败"
	case StatusOffline:
		return "离线"
	case StatusDependencyMissing:
		return "依赖缺失"
	case StatusWaitingApproval:
		return "等待审批"
	default:
		return "状态未知"
	}
}

// SiteSource 提供站点列表。返回的展示名必须来自真实工作区，
// 演示夹具需要调用方自行标记。
type SiteSource interface {
	ListSites(ctx context.Context) ([]Site, LoadStatus, error)
}

// TaskSource 按站点作用域提供任务列表。
type TaskSource interface {
	ListTasks(ctx context.Context, scope contracts.Scope) ([]Task, LoadStatus, error)
}

// TaskController 提供暂停、取消与恢复能力；实现可选的。
type TaskController interface {
	PauseTask(ctx context.Context, scope contracts.Scope, jobID string) error
	CancelTask(ctx context.Context, scope contracts.Scope, jobID string) error
	ResumeTask(ctx context.Context, scope contracts.Scope, jobID string) error
}

// EventSource 从 after 游标之后读取任务事件。
// 该签名与 T02 存储读取一致，store.Store 通过 StoreEventSource 适配。
type EventSource interface {
	ReadEvents(ctx context.Context, scope contracts.Scope, jobID string, after int64) ([]JobEvent, error)
}

// ReportRunner 通过统一 Dispatcher 执行报告，不复制分析算法。
type ReportRunner interface {
	RunReport(ctx context.Context, req contracts.Request) (contracts.Result, error)
}

// ApprovalSource 提供待审记录并支持移除已处理审批。
type ApprovalSource interface {
	ListApprovals(ctx context.Context, scope contracts.Scope) ([]Approval, error)
	RemoveApproval(ctx context.Context, scope contracts.Scope, id string) error
}

// ContentSource 提供内容/GEO 工作项。
type ContentSource interface {
	ListContent(ctx context.Context, scope contracts.Scope) ([]ContentItem, LoadStatus, error)
}

// SkillSource 提供 Skills 包状态（与知识库严格区分）。
type SkillSource interface {
	ListSkills(ctx context.Context) ([]Skill, LoadStatus, error)
}

// KnowledgeSource 提供资料知识库条目与引用。
type KnowledgeSource interface {
	ListKnowledge(ctx context.Context, scope contracts.Scope) ([]KnowledgeEntry, LoadStatus, error)
}

// SettingsSource 提供设置与连接状态。
type SettingsSource interface {
	LoadSettings(ctx context.Context) (Settings, LoadStatus, error)
}

// LoginSession 是一次已启动的浏览器授权会话。
type LoginSession interface {
	AuthURLText() string
	Wait(ctx context.Context) error
}

// AuthLoginSource 启动本机回调 OAuth 登录；桌面设置页通过它登录 Google。
type AuthLoginSource interface {
	BeginLogin(ctx context.Context) (LoginSession, error)
}

// AuditSource 提供操作审计记录。
type AuditSource interface {
	ListAudit(ctx context.Context, scope contracts.Scope) ([]AuditEntry, LoadStatus, error)
}

// StoreEventSource 把 T02 的 *store.Store 适配为桌面 EventSource。
// 只转换数据结构，不复制作用域逻辑。
type StoreEventSource struct {
	Store *store.Store
}

// ReadEvents 读取 after 之后的事件并转为界面事件。
func (s StoreEventSource) ReadEvents(ctx context.Context, scope contracts.Scope, jobID string, after int64) ([]JobEvent, error) {
	if s.Store == nil {
		return nil, ErrDependencyMissing
	}
	events, err := s.Store.ReadEvents(ctx, scope, jobID, after)
	if err != nil {
		return nil, err
	}
	out := make([]JobEvent, 0, len(events))
	for _, ev := range events {
		out = append(out, JobEvent{
			JobID:     ev.JobID,
			Seq:       ev.Seq,
			Kind:      ev.Kind,
			Payload:   ev.Payload,
			CreatedAt: ev.CreatedAt,
		})
	}
	return out, nil
}

// DispatcherRunner 把统一 Dispatcher 适配为 ReportRunner。
// 桌面与 CLI/MCP 因此使用同一条执行通路。
type DispatcherRunner struct {
	Dispatcher contracts.Dispatcher
}

// RunReport 通过 Dispatcher 执行请求。
func (r DispatcherRunner) RunReport(ctx context.Context, req contracts.Request) (contracts.Result, error) {
	if r.Dispatcher == nil {
		return contracts.Result{Status: contracts.StatusFailed}, ErrDependencyMissing
	}
	return r.Dispatcher.Execute(ctx, req)
}

// normalizeStatus 把数据源返回补全为明确状态；错误优先于空数据。
func normalizeStatus(status LoadStatus, err error, n int) LoadStatus {
	if err != nil {
		if status == StatusOffline || status == StatusDependencyMissing || status == StatusPartial {
			return status
		}
		return StatusError
	}
	if status != "" {
		return status
	}
	if n == 0 {
		return StatusEmpty
	}
	return StatusReady
}
