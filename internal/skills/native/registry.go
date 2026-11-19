// Package native 承载 19 个本地 SEO Skills 的 Go 原生工作流。
// 旧 Python/Node/shell 脚本仅作只读参考，运行链不得调用旧运行时。
package native

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/crawl"
	"mygo-seo/internal/performance"
	"mygo-seo/internal/reports"
	"mygo-seo/internal/research"
)

// SkillPackages 是冻结的 19 个本地 Skill 包。
var SkillPackages = []string{
	"seo", "seo-daily-monitoring", "seo-site-onboarding", "wp-gsc-seo",
	"content-writer", "content-auditor", "keyword-research", "serp-analysis",
	"competitor-analysis", "content-gap-analysis", "on-page-seo-checker",
	"geo", "geo-content-optimizer", "semrush", "pagespeed-audit",
	"avoid-ai-writing", "relay-image-generation", "namecheap-dns", "alidns-dns",
}

// Browser 是受控浏览器桥的最小接口，用于 SEMrush 等需要登录会话的工作流。
// 未注入时相关步骤必须返回 dependency_missing，不得回退到旧 Node 脚本。
type Browser interface {
	Navigate(ctx context.Context, url string) error
	CurrentURL(ctx context.Context) (string, error)
	Content(ctx context.Context) (string, error)
	Evaluate(ctx context.Context, script string) (json.RawMessage, error)
}

// ResearchRunner 是研究服务的最小接口；*research.Service 实现该接口。
type ResearchRunner interface {
	Execute(context.Context, research.Request) (research.Result, error)
	Poll(context.Context, contracts.Scope, string) (research.Result, error)
}

// Deps 是原生工作流的全部外部依赖；nil 依赖必须显式降级。
type Deps struct {
	Reports     *reports.Service
	Research    ResearchRunner
	Crawl       func(context.Context, contracts.Scope, crawl.CrawlOptions) (crawl.CrawlResult, error)
	FetchPage   func(context.Context, string, crawl.CrawlOptions) (crawl.PageEvidence, error)
	Performance func(context.Context, string) (performance.PerformanceResult, error)
	Browser     Browser
	HTTPClient  *http.Client
	WorkDir     string
	Now         func() time.Time
}

// NowOr 返回注入时钟。
func (d Deps) NowOr() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

// HTTP 返回注入的 HTTP 客户端，未注入时使用带超时的默认客户端。
func (d Deps) HTTP() *http.Client {
	if d.HTTPClient != nil {
		return d.HTTPClient
	}
	return &http.Client{Timeout: 30 * time.Second}
}

// Input 是一次 Skill 工作流输入。
type Input struct {
	Scope  contracts.Scope
	Params json.RawMessage
}

// Workflow 是一个 Skill 的原生工作流；Steps 必须指向已注册的原生操作。
type Workflow struct {
	Skill string
	Steps []string
	Run   func(context.Context, Input) (contracts.Result, error)
}

// Factory 按依赖构造一组工作流。
type Factory func(Deps) []Workflow

var factories []Factory

// AddFactory 登记工作流域；各领域文件在 init 中调用。
func AddFactory(factory Factory) {
	factories = append(factories, factory)
}

// Registry 是冻结的 Skill 原生工作流目录。
type Registry struct {
	deps      Deps
	workflows map[string]Workflow
}

// NewRegistry 构造全部工作流；重复 Skill 直接失败。
func NewRegistry(deps Deps) *Registry {
	registry := &Registry{deps: deps, workflows: make(map[string]Workflow)}
	for _, factory := range factories {
		for _, workflow := range factory(deps) {
			registry.Register(workflow)
		}
	}
	return registry
}

// Register 注册工作流并校验 Skill 名与步骤。
func (r *Registry) Register(workflow Workflow) {
	if !isKnownSkill(workflow.Skill) {
		panic("未知 Skill 包: " + workflow.Skill)
	}
	if _, exists := r.workflows[workflow.Skill]; exists {
		panic("重复注册 Skill 工作流: " + workflow.Skill)
	}
	if workflow.Run == nil {
		panic("Skill 工作流缺少 Run: " + workflow.Skill)
	}
	r.workflows[workflow.Skill] = workflow
}

// Run 执行一个 Skill 工作流；未知 Skill 显式失败。
func (r *Registry) Run(ctx context.Context, skill string, input Input) (contracts.Result, error) {
	workflow, ok := r.workflows[skill]
	if !ok {
		return contracts.Result{Status: contracts.StatusFailed}, &contracts.Error{
			Code:    contracts.CodeNotImplemented,
			Message: "Skill 尚未接入原生工作流: " + skill,
		}
	}
	return workflow.Run(ctx, input)
}

// Workflows 返回全部工作流，按 Skill 名排序。
func (r *Registry) Workflows() []Workflow {
	out := make([]Workflow, 0, len(r.workflows))
	for _, pkg := range SkillPackages {
		if workflow, ok := r.workflows[pkg]; ok {
			out = append(out, workflow)
		}
	}
	return out
}

// Missing 返回 dependency_missing 结果。
func Missing(what string) (contracts.Result, error) {
	return contracts.Result{
		Status:   contracts.StatusDependencyMissing,
		Warnings: []string{what + " 未配置；该 Skill 能力保持 dependency_missing"},
	}, nil
}

// Params 读取工作流参数。
func (in Input) ParamsMap() (reports.Params, error) {
	params, err := reports.ParseParams(in.Params)
	if err != nil {
		return nil, &contracts.Error{Code: contracts.CodeInvalidParams, Message: err.Error()}
	}
	return params, nil
}

// JSON 包装结构化结果。
func JSON(status string, value any, warnings []string) (contracts.Result, error) {
	return reports.JSONResult(status, value, warnings)
}

func isKnownSkill(skill string) bool {
	for _, pkg := range SkillPackages {
		if pkg == skill {
			return true
		}
	}
	return false
}

// RequireSite 校验工作流必须具备 site 作用域。
func RequireSite(scope contracts.Scope) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if scope.Level != contracts.ScopeSite {
		return &contracts.Error{
			Code:    contracts.CodeScopeMismatch,
			Message: "Skill 工作流需要 site 作用域",
		}
	}
	return nil
}

// Confirm 判断高风险写入是否带显式确认。
func Confirm(params reports.Params) bool {
	value, err := params.Bool("confirm", false)
	return err == nil && value
}

// ApprovalError 返回高风险写入的审批错误。
func ApprovalError(action string) error {
	return &contracts.Error{
		Code:    contracts.CodeApprovalRequired,
		Message: action + " 需要显式确认或审批",
		Details: json.RawMessage(fmt.Sprintf(`{"action":%q}`, action)),
	}
}
