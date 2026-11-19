// Package seoteam 在已确认的站点摘要上执行有限的原生 SEO 分析，并在本机回放结果。
package seoteam

import (
	"context"
	"time"
)

// 原生引擎模式；空值与 EngineNative 相同，绝不代跑第三方协议。
const (
	EngineNative = "native"
	EngineSingle = "native-single"
	EngineTeam   = "native-team"
)

// Scope 指定工作区和完整 GSC 属性；URL 前缀属性与域属性不能互换。
type Scope struct {
	WorkspaceID int64
	SiteKey     string
}

// Evidence 是调用方已获准外发的聚合摘要及本地引用，不是查询行、文档或凭据。
// Scope 必须来自证据源并与 Request.Scope 完全一致，不得给不明来源的资料补贴标签。
// Kind 为 gsc/ga4/audit/task/rank；Summary 是各自允许的 key=数字 合计，以分号分隔，例如
// clicks=18; impressions=120。Target 只在本机保留，可为空、同一完整属性或短引用标识，绝不外发。
type Evidence struct {
	Scope                     Scope
	ID, Kind, Target, Summary string
}

// Request 只接受用户本次明确确认的配置、问题和证据快照。MaxCalls 为零时使用本模式的固定调用数。
// Analyst、Technical、Reviewer 均是授权配置标识，不是 URL、密钥或模型输出指定的路由。
type Request struct {
	Scope                        Scope
	Template, Question, Engine   string
	Analyst, Technical, Reviewer string
	Evidence                     []Evidence
	MaxCalls                     int
	Confirmed                    bool
}

// Runner 仅按本次选定配置进行无工具的文本调用，必须响应 ctx；不得保存或返回私有推理。
type Runner interface {
	Chat(ctx context.Context, profile, system, user string) (Reply, error)
}

// Reply 只包含最终结构化答复和适配器取得的真实元数据；用量未知为 nil，不估算。
type Reply struct {
	Text, Model               string
	InputTokens, OutputTokens *int
}

// Run 是 SQLite 记录的运行头；Status 可为 running/completed/partial/failed/canceled/timeout/interrupted。
// 其他进程未确认的运行只读显示为 unconfirmed，不会改变执行进程的账本状态。
// Report 是本地用校验后的发现生成的报告，不是原始模型输出。
type Run struct {
	ID                                         string
	Scope                                      Scope
	Template, Question, Engine, Status, Report string
	StartedAt                                  time.Time
	EndedAt                                    *time.Time
	MaxCalls, CallCount                        int
}

// Event 是流程或模型调用事件；调用的 System、User 是实际交给 Runner 的最小上下文。
// 父事件通过 ParentID 关联；未结束的事件没有 EndedAt，未知的用量保持 nil。
type Event struct {
	ID, ParentID, Kind, Role, Status string
	Profile, Model, System, User     string
	Summary, Output                  string // Output 仅含验证后的封闭结构，不是原始模型答复。
	StartedAt                        time.Time
	EndedAt                          *time.Time
	DurationMS                       int64
	InputTokens, OutputTokens        *int
}

// Finding 是校验后的结构化发现；Kind 区分 fact/hypothesis/recommendation，EvidenceIDs 仅引用本次输入。
// State 是用户跟进状态 open/accepted/dismissed，与运行或模型调用状态无关。
type Finding struct {
	ID, Role, Kind, Title, Summary, State string
	EvidenceIDs                           []string
}

// Detail 是同一工作区及属性的离线回放快照，读取时不会调用任何模型。
type Detail struct {
	Run      Run
	Evidence []Evidence
	Events   []Event
	Findings []Finding
}
