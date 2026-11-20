// Package researchdata 保存桌面端的 DataForSEO 研究快照、对比与操作回溯。
// 它是本机 SQLite 存储，不依赖 PostgreSQL；凭据与原始 GSC/GA4 行不进入这里。
package researchdata

import (
	"strings"
	"time"

	"mygo-seo/internal/research"
)

// 运行状态；terminal 状态不会自动重放提供方调用。
const (
	StatusRunning     = "running"
	StatusPending     = "pending"
	StatusSucceeded   = "succeeded"
	StatusPartial     = "partial"
	StatusFailed      = "failed"
	StatusUnknown     = "unknown"
	StatusInterrupted = "interrupted"
)

// 知识库归档状态。
const (
	KBStatusIndexed   = "indexed"
	KBStatusLocalOnly = "local_only"
	KBStatusFailed    = "failed"
	KBStatusSkipped   = "skipped"
)

// 异步任务状态；pending/unknown 可在“继续获取”中免费轮询。
const (
	TaskPending = "pending"
	TaskDone    = "done"
	TaskUnknown = "unknown"
	TaskFailed  = "failed"
)

// MaxStoredRows 是单次运行最多保存的结果行；超出时截断并标记 partial。
const MaxStoredRows = 1000

// MaxMarkdownRows 是归档 Markdown 中最多展示的行数。
const MaxMarkdownRows = 50

// Scope 是研究数据的站点归属；与 GSC 属性完整键绑定。
type Scope struct {
	WorkspaceID int64
	SiteKey     string
}

// Valid 报告作用域是否可用。
func (s Scope) Valid() bool {
	return s.WorkspaceID > 0 && strings.TrimSpace(s.SiteKey) != ""
}

// Input 是界面提交的一次研究草稿；未规范化。
type Input struct {
	Action        string
	View          string
	Keywords      []string
	Target        string
	ScopeMode     string
	Country       string
	Language      string
	Device        string
	Depth         int
	Limit         int
	Competitors   []string
	AllowExternal bool
}

// Preview 是费用确认界面可展示的已规范化参数；不包含凭据。
type Preview struct {
	Action        string
	View          string
	Target        string
	ScopeMode     string
	Country       string
	Language      string
	Device        string
	Keywords      []string
	Competitors   []string
	Depth         int
	Limit         int
	Estimate      string
	Notes         []string
	AllowExternal bool
}

// Run 是一次不可变研究运行的摘要；历史按开始时间倒序。
type Run struct {
	WorkspaceID   int64
	SiteKey       string
	ID            string
	BatchID       string
	View          string
	Provider      string
	Action        string
	Target        string
	TargetDomain  string
	ScopeMode     string
	Country       string
	Language      string
	Device        string
	Depth         int
	Limit         int
	ParamsJSON    string
	RequestHash   string
	Status        string
	Partial       bool
	RowsCount     int
	CostEstimated string
	CostActual    string
	CostCurrency  string
	CostSource    string
	Missing       []string
	Warnings      []string
	Note          string
	KBStatus      string
	KBDocID       string
	KBVersionNo   int
	KBError       string
	TaskID        string
	StartedAt     time.Time
	FinishedAt    *time.Time
}

// Terminal 报告该运行是否已经结束（pending/running 可继续）。
func (r Run) Terminal() bool {
	return r.Status != StatusRunning && r.Status != StatusPending
}

// Row 是一条已规范化的结果行；Data 保留提供方字段，位置与搜索量为可空整数。
type Row struct {
	RowNo     int
	Action    string
	EntityKey string
	Keyword   string
	URL       string
	Domain    string
	Position  *int64
	Volume    *int64
	Data      map[string]any
}

// Task 是异步提供方任务，用于重启后续取；轮询不计费。
type Task struct {
	TaskID    string
	Question  string
	PollPath  string
	Status    string
	Cost      string
	Error     string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// FinishInput 是一次运行快照的完整写入；会替换该运行的结果行与任务。
type FinishInput struct {
	Status   string
	Result   research.Result
	Tasks    []Task
	Note     string
	Terminal bool
}

// Filter 是运行历史筛选。
type Filter struct {
	Action string
	Since  time.Time
	Limit  int
}

// Diff 是两次运行之间的对比结果。
type Diff struct {
	Action      string
	BeforeID    string
	AfterID     string
	BeforeTime  time.Time
	AfterTime   time.Time
	SameParams  bool
	New         int
	Removed     int
	Changed     int
	Same        int
	Rows        []DiffRow
	Notes       []string
	TargetMoves []TargetMove
}

// DiffRow 是一条实体在两次运行之间的变化。
type DiffRow struct {
	Entity  string
	Label   string
	Status  string // new | removed | changed | same
	Before  map[string]any
	After   map[string]any
	Changes []Change
}

// Change 是一个数值指标的变化。
type Change struct {
	Key         string
	Label       string
	Before      float64
	After       float64
	BeforeKnown bool
	AfterKnown  bool
	Delta       float64
}

// TargetMove 是 SERP 对比中目标域名在某关键词下的最佳位置变化。
type TargetMove struct {
	Keyword string
	Before  *int64
	After   *int64
}

// 对比行状态。
const (
	DiffNew     = "new"
	DiffRemoved = "removed"
	DiffChanged = "changed"
	DiffSame    = "same"
)
