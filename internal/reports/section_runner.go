package reports

import (
	"context"
	"encoding/json"
	"fmt"

	"mygo-seo/internal/contracts"
)

// SectionRegistrar 注册主报告 section 处理器。
type SectionRegistrar func(*SectionRunner, DataDeps)

var sectionRegistrars []SectionRegistrar

// AddSectionRegistrar 添加 section 注册器。
func AddSectionRegistrar(registrar SectionRegistrar) {
	sectionRegistrars = append(sectionRegistrars, registrar)
}

// SectionRunner 运行主报告 section；映射到报告的 section 复用报告处理器。
type SectionRunner struct {
	main     *Runner
	deps     DataDeps
	handlers map[string]Handler
}

// NewSectionRunner 创建 section 执行器。
func NewSectionRunner(main *Runner, deps DataDeps) *SectionRunner {
	runner := &SectionRunner{
		main:     main,
		deps:     deps,
		handlers: make(map[string]Handler),
	}
	for _, registrar := range sectionRegistrars {
		registrar(runner, deps)
	}
	return runner
}

// Register 注册自定义 section 处理器；ID 必须属于冻结 section 集合。
func (s *SectionRunner) Register(section string, handler Handler) {
	if _, ok := GetSection(section); !ok {
		panic("未知主报告 section: " + section)
	}
	if _, exists := s.handlers[section]; exists {
		panic("重复注册主报告 section: " + section)
	}
	s.handlers[section] = handler
}

// RunSection 运行一个 section：先找自定义处理器，再回落到映射报告。
func (s *SectionRunner) RunSection(ctx context.Context, scope contracts.Scope, section string, params json.RawMessage) (contracts.Result, error) {
	spec, ok := GetSection(section)
	if !ok {
		return contracts.Result{Status: contracts.StatusFailed}, &contracts.Error{
			Code:    contracts.CodeInvalidParams,
			Message: "未知主报告 section: " + section,
		}
	}
	if err := scope.Validate(); err != nil {
		return contracts.Result{Status: contracts.StatusFailed}, err
	}
	if scope.Level != contracts.ScopeSite {
		return contracts.Result{Status: contracts.StatusFailed}, &contracts.Error{
			Code:    contracts.CodeScopeMismatch,
			Message: "主报告 section 需要 site 作用域",
		}
	}
	if handler, ok := s.handlers[section]; ok {
		return handler(ctx, scope, params)
	}
	if spec.ReportID != "" && s.main != nil {
		// 主报告参数包含 section/detail 等外层字段；映射到报告前按报告 schema 过滤。
		return s.main.Run(ctx, scope, spec.ReportID, reportParams(spec.ReportID, params))
	}
	return MissingDependency("section " + section + " 的原生实现")
}

// mainSectionOutput 是主报告中的一个 section 结果。
type mainSectionOutput struct {
	Section  string          `json:"section"`
	Status   string          `json:"status"`
	Data     json.RawMessage `json:"data,omitempty"`
	Warnings []string        `json:"warnings,omitempty"`
	Error    string          `json:"error,omitempty"`
}

// RunMain 运行单 section 或全部 section 的主报告。
// 无站点时上游依赖常驻周审计；本实现显式依赖缺失，不伪造汇总。
func (s *SectionRunner) RunMain(ctx context.Context, scope contracts.Scope, params json.RawMessage) (contracts.Result, error) {
	parsed, err := ParseParams(params)
	if err != nil {
		return contracts.Result{Status: contracts.StatusFailed}, &contracts.Error{
			Code:    contracts.CodeInvalidParams,
			Message: err.Error(),
		}
	}
	if _, ok := parsed.String("site"); !ok {
		return MissingDependency("无站点周审计（需要常驻服务与账号）")
	}
	if section, ok := parsed.String("section"); ok && section != "" {
		return s.RunSection(ctx, scope, section, params)
	}

	outputs := make([]mainSectionOutput, 0, len(sections))
	overall := contracts.StatusComplete
	var warnings []string
	for _, spec := range sections {
		result, runErr := s.RunSection(ctx, scope, spec.ID, params)
		output := mainSectionOutput{Section: spec.ID, Status: result.Status, Data: result.Data}
		if runErr != nil {
			output.Status = contracts.StatusFailed
			output.Error = runErr.Error()
		}
		output.Warnings = result.Warnings
		if output.Status != contracts.StatusComplete {
			overall = contracts.StatusPartial
			warnings = append(warnings, fmt.Sprintf("section %s: %s", spec.ID, output.Status))
		}
		outputs = append(outputs, output)
	}
	payload := struct {
		Site     string              `json:"site"`
		Sections []mainSectionOutput `json:"sections"`
	}{Site: mustSite(parsed), Sections: outputs}
	return JSONResult(overall, payload, warnings)
}

func mustSite(params Params) string {
	site, _ := params.String("site")
	return site
}

// reportParams 只保留目标报告 schema 允许的字段，避免外层 section/detail 被拒绝。
func reportParams(reportID string, raw json.RawMessage) json.RawMessage {
	spec, ok := Get(reportID)
	if !ok || len(raw) == 0 {
		return raw
	}
	var schema struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(spec.InputSchema, &schema); err != nil || len(schema.Properties) == 0 {
		return raw
	}
	var params map[string]json.RawMessage
	if err := json.Unmarshal(raw, &params); err != nil || params == nil {
		return raw
	}
	filtered := make(map[string]json.RawMessage, len(params))
	for key, value := range params {
		if _, allowed := schema.Properties[key]; allowed {
			filtered[key] = value
		}
	}
	out, err := json.Marshal(filtered)
	if err != nil {
		return raw
	}
	return out
}
