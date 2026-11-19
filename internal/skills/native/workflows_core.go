package native

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/reports"
	"mygo-seo/internal/research"
)

func init() {
	AddFactory(newCoreWorkflows)
}

func newCoreWorkflows(deps Deps) []Workflow {
	return []Workflow{
		{Skill: "seo", Steps: []string{"skill.seo"}, Run: runSEO},
		{Skill: "seo-daily-monitoring", Steps: []string{
			"report.quick-wins", "report.index-coverage",
			"report.search-performance-overview", "report.refresh-priorities", "skill.seo-daily-monitoring",
		}, Run: func(ctx context.Context, in Input) (contracts.Result, error) {
			return runDailyMonitoring(ctx, deps, in)
		}},
		{Skill: "seo-site-onboarding", Steps: []string{
			"report.setup-check", "report.index-coverage", "report.search-performance-overview", "skill.seo-site-onboarding",
		}, Run: func(ctx context.Context, in Input) (contracts.Result, error) {
			return runSiteOnboarding(ctx, deps, in)
		}},
		{Skill: "wp-gsc-seo", Steps: []string{
			"report.content-optimization", "skill.wp-gsc-seo",
		}, Run: func(ctx context.Context, in Input) (contracts.Result, error) {
			return runWPGSC(ctx, deps, in)
		}},
		{Skill: "keyword-research", Steps: []string{"research.keyword_metrics", "skill.keyword-research"}, Run: researchWorkflow(deps, "keyword_metrics")},
		{Skill: "serp-analysis", Steps: []string{"research.serp", "skill.serp-analysis"}, Run: researchWorkflow(deps, "serp")},
		{Skill: "competitor-analysis", Steps: []string{"research.competitors", "skill.competitor-analysis"}, Run: researchWorkflow(deps, "competitors")},
		{Skill: "content-gap-analysis", Steps: []string{"research.serp_overlap", "skill.content-gap-analysis"}, Run: researchWorkflow(deps, "serp_overlap")},
		{Skill: "on-page-seo-checker", Steps: []string{
			"report.audit-page", "report.page-opportunities", "skill.on-page-seo-checker",
		}, Run: func(ctx context.Context, in Input) (contracts.Result, error) {
			return runOnPage(ctx, deps, in)
		}},
		{Skill: "geo-content-optimizer", Steps: []string{
			"report.content-optimization", "research.ai_answers", "skill.geo-content-optimizer",
		}, Run: func(ctx context.Context, in Input) (contracts.Result, error) {
			return runGeoContentOptimizer(ctx, deps, in)
		}},
		{Skill: "pagespeed-audit", Steps: []string{"report.performance-audit", "skill.pagespeed-audit"}, Run: func(ctx context.Context, in Input) (contracts.Result, error) {
			return runPagespeed(ctx, deps, in)
		}},
	}
}

func runSEO(context.Context, Input) (contracts.Result, error) {
	registry := contracts.NewRegistry()
	baseline := contracts.FrozenBaseline()
	counts := registry.Counts()
	return JSON(contracts.StatusComplete, map[string]any{
		"skill":      "seo",
		"baseline":   baseline,
		"counts":     counts,
		"operations": len(registry.Catalog()),
		"packages":   SkillPackages,
		"note":       "工具发现、版本漂移适配与证据口径均由统一契约目录提供；不调用上游 CLI。",
	}, nil)
}

func runDailyMonitoring(ctx context.Context, deps Deps, in Input) (contracts.Result, error) {
	if deps.Reports == nil {
		return Missing("报告服务")
	}
	params, err := in.ParamsMap()
	if err != nil {
		return contracts.Result{}, err
	}
	site, err := params.RequiredString("site")
	if err != nil {
		return contracts.Result{}, &contracts.Error{Code: contracts.CodeInvalidParams, Message: err.Error()}
	}
	outputDir, _ := params.String("outputDir")
	if outputDir == "" {
		outputDir = "daily-" + deps.NowOr().Format("2006-01-02")
	}
	if deps.WorkDir != "" {
		resolved, resolveErr := ensureDailyDir(deps.WorkDir, outputDir)
		if resolveErr != nil {
			return contracts.Result{}, &contracts.Error{Code: contracts.CodeInvalidParams, Message: resolveErr.Error()}
		}
		outputDir = resolved
	}
	reportsToRun := []string{"quick-wins", "index-coverage", "search-performance-overview", "refresh-priorities"}
	resultByReport := make(map[string]contracts.Result, len(reportsToRun))
	var warnings []string
	overall := contracts.StatusComplete
	for _, id := range reportsToRun {
		result, runErr := wfRunReport(ctx, deps, in.Scope, id, map[string]any{"site": site})
		if runErr != nil {
			return contracts.Result{}, runErr
		}
		resultByReport[id] = result
		warnings = append(warnings, result.Warnings...)
		if result.Status != contracts.StatusComplete {
			overall = contracts.StatusPartial
		}
	}
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return contracts.Result{Status: contracts.StatusFailed}, &contracts.Error{Code: "io_error", Message: err.Error()}
	}
	files := make([]string, 0, len(reportsToRun)+2)
	for _, id := range reportsToRun {
		path := filepath.Join(outputDir, id+".md")
		result := resultByReport[id]
		body := fmt.Sprintf("# %s\n\n状态: %s\n\n", id, result.Status)
		if len(result.Data) > 0 {
			body += "```json\n" + string(result.Data) + "\n```\n"
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			return contracts.Result{Status: contracts.StatusFailed}, &contracts.Error{Code: "io_error", Message: err.Error()}
		}
		files = append(files, path)
	}
	gate := map[string]any{"site": site, "status": overall, "reports": statusMap(resultByReport), "warnings": warnings}
	gatePath := filepath.Join(outputDir, "gate.json")
	gateBytes, _ := json.MarshalIndent(gate, "", "  ")
	if err := os.WriteFile(gatePath, gateBytes, 0o644); err != nil {
		return contracts.Result{Status: contracts.StatusFailed}, &contracts.Error{Code: "io_error", Message: err.Error()}
	}
	files = append(files, gatePath)
	dailyPath := filepath.Join(outputDir, "daily.md")
	daily := fmt.Sprintf("# SEO 日检 %s\n\n站点: %s\n\n门禁: %s\n\n", deps.NowOr().Format("2006-01-02"), site, overall)
	for _, id := range reportsToRun {
		daily += fmt.Sprintf("- %s: %s\n", id, resultByReport[id].Status)
	}
	if err := os.WriteFile(dailyPath, []byte(daily), 0o644); err != nil {
		return contracts.Result{Status: contracts.StatusFailed}, &contracts.Error{Code: "io_error", Message: err.Error()}
	}
	files = append(files, dailyPath)
	return JSON(overall, map[string]any{
		"site": site, "outputDir": outputDir, "files": files,
		"reports": statusMap(resultByReport), "gate": gate,
	}, warnings)
}

func runSiteOnboarding(ctx context.Context, deps Deps, in Input) (contracts.Result, error) {
	if deps.Reports == nil {
		return Missing("报告服务")
	}
	params, err := in.ParamsMap()
	if err != nil {
		return contracts.Result{}, err
	}
	site, err := params.RequiredString("site")
	if err != nil {
		return contracts.Result{}, &contracts.Error{Code: contracts.CodeInvalidParams, Message: err.Error()}
	}
	ids := []string{"setup-check", "index-coverage", "search-performance-overview"}
	output := make(map[string]contracts.Result, len(ids))
	overall := contracts.StatusComplete
	var warnings []string
	for _, id := range ids {
		result, runErr := wfRunReport(ctx, deps, in.Scope, id, map[string]any{"site": site})
		if runErr != nil {
			return contracts.Result{}, runErr
		}
		output[id] = result
		warnings = append(warnings, result.Warnings...)
		if result.Status != contracts.StatusComplete {
			overall = contracts.StatusPartial
		}
	}
	return JSON(overall, map[string]any{"site": site, "baseline": output}, warnings)
}

func runWPGSC(ctx context.Context, deps Deps, in Input) (contracts.Result, error) {
	params, err := in.ParamsMap()
	if err != nil {
		return contracts.Result{}, err
	}
	site, url, err := siteAndURL(params)
	if err != nil {
		return contracts.Result{}, err
	}
	if publish, _ := params.Bool("publish", false); publish {
		return contracts.Result{Status: contracts.StatusFailed}, ApprovalError("WordPress 发布")
	}
	result, runErr := wfRunReport(ctx, deps, in.Scope, "content-optimization",
		map[string]any{"site": site, "url": url})
	if runErr != nil {
		return contracts.Result{}, runErr
	}
	return JSON(result.Status, map[string]any{"site": site, "url": url, "brief": result.Data}, result.Warnings)
}

func runOnPage(ctx context.Context, deps Deps, in Input) (contracts.Result, error) {
	params, err := in.ParamsMap()
	if err != nil {
		return contracts.Result{}, err
	}
	site, url, err := siteAndURL(params)
	if err != nil {
		return contracts.Result{}, err
	}
	audit, err := wfRunReport(ctx, deps, in.Scope, "audit-page", map[string]any{"url": url})
	if err != nil {
		return contracts.Result{}, err
	}
	opportunities, err := wfRunReport(ctx, deps, in.Scope, "page-opportunities",
		map[string]any{"site": site, "url": url})
	if err != nil {
		return contracts.Result{}, err
	}
	status := worstStatus(audit.Status, opportunities.Status)
	return JSON(status, map[string]any{
		"site": site, "url": url, "audit": audit.Data, "opportunities": opportunities.Data,
	}, append(audit.Warnings, opportunities.Warnings...))
}

func runGeoContentOptimizer(ctx context.Context, deps Deps, in Input) (contracts.Result, error) {
	params, err := in.ParamsMap()
	if err != nil {
		return contracts.Result{}, err
	}
	site, url, err := siteAndURL(params)
	if err != nil {
		return contracts.Result{}, err
	}
	brief, err := wfRunReport(ctx, deps, in.Scope, "content-optimization",
		map[string]any{"site": site, "url": url})
	if err != nil {
		return contracts.Result{}, err
	}
	payload := map[string]any{"site": site, "url": url, "brief": brief.Data}
	warnings := append([]string{}, brief.Warnings...)
	status := brief.Status
	if question, _ := params.String("question"); question != "" {
		if deps.Research == nil {
			warnings = append(warnings, "研究提供方未配置；AI 回答缺口保持 dependency_missing")
			status = worstStatus(status, contracts.StatusDependencyMissing)
		} else {
			outcome, researchErr := wfResearch(ctx, deps, in, "ai_answers", question)
			if researchErr != nil {
				return contracts.Result{}, researchErr
			}
			payload["aiAnswers"] = outcome.Data
			status = worstStatus(status, outcome.Status)
			warnings = append(warnings, outcome.Warnings...)
		}
	}
	return JSON(status, payload, warnings)
}

func runPagespeed(ctx context.Context, deps Deps, in Input) (contracts.Result, error) {
	if deps.Performance == nil {
		return Missing("Lighthouse/CrUX 运行时")
	}
	params, err := in.ParamsMap()
	if err != nil {
		return contracts.Result{}, err
	}
	url, err := params.RequiredString("url")
	if err != nil {
		return contracts.Result{}, &contracts.Error{Code: contracts.CodeInvalidParams, Message: err.Error()}
	}
	result, perfErr := deps.Performance(ctx, url)
	if perfErr != nil {
		return contracts.Result{}, perfErr
	}
	return JSON(result.Status, result, result.Caveats)
}

func researchWorkflow(deps Deps, action string) func(context.Context, Input) (contracts.Result, error) {
	return func(ctx context.Context, in Input) (contracts.Result, error) {
		return wfResearch(ctx, deps, in, action, "")
	}
}

// wfResearch 把 Skill 参数映射为研究请求；缺提供方显式 dependency_missing。
func wfResearch(ctx context.Context, deps Deps, in Input, action, question string) (contracts.Result, error) {
	if deps.Research == nil {
		return Missing("研究提供方")
	}
	params, err := in.ParamsMap()
	if err != nil {
		return contracts.Result{}, err
	}
	target, _ := params.String("target")
	if target == "" {
		target, _ = params.String("site")
	}
	keywords, err := stringList(params, "keywords")
	if err != nil {
		return contracts.Result{}, &contracts.Error{Code: contracts.CodeInvalidParams, Message: err.Error()}
	}
	if question != "" {
		keywords = append(keywords, question)
	}
	competitors, err := stringList(params, "competitors")
	if err != nil {
		return contracts.Result{}, &contracts.Error{Code: contracts.CodeInvalidParams, Message: err.Error()}
	}
	brand, _ := stringList(params, "brand")
	provider, _ := params.String("provider")
	if provider == "" {
		provider = "dataforseo"
	}
	scopeMode, _ := params.String("scope")
	country, _ := params.String("country")
	language, _ := params.String("language")
	device, _ := params.String("device")
	currency, _ := params.String("currency")
	depth, _ := params.Int("depth", 0)
	limit, _ := params.Int("limit", 0)
	refresh, _ := params.Bool("refresh", false)
	request := research.Request{
		Scope: in.Scope, Provider: provider, Action: action, Keywords: keywords,
		Target: target, ScopeMode: scopeMode, Country: country, Language: language,
		Device: device, Depth: depth, Limit: limit, Competitors: competitors,
		Brand: brand, Currency: currency, Refresh: refresh,
	}
	result, runErr := deps.Research.Execute(ctx, request)
	if runErr != nil {
		return contracts.Result{}, runErr
	}
	status := contracts.StatusComplete
	warnings := append([]string{}, result.Notes...)
	if result.Partial {
		status = contracts.StatusPartial
	}
	if result.Pending {
		status = worstStatus(status, contracts.StatusPartial)
		warnings = append(warnings, "提供方任务已付费但结果未就绪；请按 taskId 免费续取")
	}
	return JSON(status, result, warnings)
}

func stringList(params reports.Params, key string) ([]string, error) {
	values, err := params.Strings(key)
	if err == nil {
		return values, nil
	}
	raw, ok := params.String(key)
	if !ok {
		return nil, nil
	}
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out, nil
}

// ---- 共享辅助 ----

func wfRunReport(ctx context.Context, deps Deps, scope contracts.Scope, id string, values map[string]any) (contracts.Result, error) {
	if deps.Reports == nil {
		return Missing("报告服务")
	}
	params := reportParamsFor(id, values)
	return deps.Reports.RunReport(ctx, scope, id, params)
}

func reportParamsFor(id string, values map[string]any) json.RawMessage {
	spec, ok := reports.Get(id)
	if !ok {
		raw, _ := json.Marshal(values)
		return raw
	}
	var schema struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(spec.InputSchema, &schema); err != nil {
		raw, _ := json.Marshal(values)
		return raw
	}
	filtered := make(map[string]any, len(values))
	for key, value := range values {
		if _, allowed := schema.Properties[key]; allowed {
			filtered[key] = value
		}
	}
	raw, _ := json.Marshal(filtered)
	return raw
}

func siteAndURL(params reports.Params) (string, string, error) {
	site, err := params.RequiredString("site")
	if err != nil {
		return "", "", &contracts.Error{Code: contracts.CodeInvalidParams, Message: err.Error()}
	}
	url, err := params.RequiredString("url")
	if err != nil {
		return "", "", &contracts.Error{Code: contracts.CodeInvalidParams, Message: err.Error()}
	}
	return site, url, nil
}

func worstStatus(statuses ...string) string {
	rank := map[string]int{
		contracts.StatusComplete: 0, contracts.StatusPartial: 1, contracts.StatusEmpty: 2,
		contracts.StatusDependencyMissing: 3, contracts.StatusFailed: 4,
	}
	worst := contracts.StatusComplete
	for _, status := range statuses {
		if rank[status] > rank[worst] {
			worst = status
		}
	}
	return worst
}

func statusMap(results map[string]contracts.Result) map[string]string {
	out := make(map[string]string, len(results))
	for id, result := range results {
		out[id] = result.Status
	}
	return out
}

func ensureDailyDir(root, dir string) (string, error) {
	path := dir
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, dir)
	}
	clean := filepath.Clean(path)
	if root != "" {
		absRoot, err := filepath.Abs(root)
		if err != nil {
			return "", err
		}
		absPath, err := filepath.Abs(clean)
		if err != nil {
			return "", err
		}
		if absPath != absRoot && !strings.HasPrefix(absPath, absRoot+string(os.PathSeparator)) {
			return "", fmt.Errorf("输出目录越界: %s", dir)
		}
	}
	return clean, nil
}
