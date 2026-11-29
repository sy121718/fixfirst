package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/reports"
)

type reportSummary struct {
	ID          string `json:"id"`
	Category    string `json:"category"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

type reportListEnvelope struct {
	Categories []string        `json:"categories"`
	Reports    []reportSummary `json:"reports"`
}

type publicReport struct {
	ID            string                  `json:"id"`
	Category      string                  `json:"category"`
	Name          string                  `json:"name"`
	Description   string                  `json:"description"`
	UseWhen       []string                `json:"useWhen"`
	AvoidWhen     []string                `json:"avoidWhen"`
	Outcome       string                  `json:"outcome"`
	ReadOrder     []string                `json:"readOrder"`
	DoNotClaim    []string                `json:"doNotClaim"`
	Verify        string                  `json:"verify"`
	Related       []reports.RelatedReport `json:"related"`
	AgentWorkflow json.RawMessage         `json:"agentWorkflow,omitempty"`
	InputSchema   json.RawMessage         `json:"inputSchema"`
}

type errorBody struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable"`
}

type errorEnvelope struct {
	OK    bool      `json:"ok"`
	Error errorBody `json:"error"`
}

// runReports 实现 reports list|describe|run 的兼容表面。
func runReports(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		if hasFlag(args, "--json") {
			return managedResult(args, stdout, stderr, contracts.StatusComplete,
				map[string]any{"group": "reports", "commands": []string{"list", "describe", "run"}}, nil)
		}
		fmt.Fprintln(stdout, "reports 子命令: list, describe, run")
		return 0
	}
	switch args[0] {
	case "list":
		return runReportsList(args[1:], stdout, stderr)
	case "describe":
		return runReportsDescribe(args[1:], stdout, stderr)
	case "run":
		return runReportsRun(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown_command: reports %s\n", args[0])
		return 2
	}
}

func runReportsList(args []string, stdout, stderr io.Writer) int {
	category, filtered := flagValue(args, "--category")
	if filtered {
		valid := false
		for _, item := range reports.Categories() {
			if item == category {
				valid = true
				break
			}
		}
		if !valid {
			return writeCLIError(args, stdout, stderr, "INVALID_INPUT", "未知报告分类: "+category, 2)
		}
	}
	envelope := reportListEnvelope{Categories: reports.Categories()}
	for _, spec := range reports.Catalog() {
		if filtered && spec.Category != category {
			continue
		}
		envelope.Reports = append(envelope.Reports, reportSummary{
			ID:          spec.ID,
			Category:    spec.Category,
			Name:        spec.Name,
			Description: spec.Description,
		})
	}
	if hasFlag(args, "--json") {
		if err := encodeJSON(stdout, envelope); err != nil {
			fmt.Fprintf(stderr, "json_encode_failed: %v\n", err)
			return 1
		}
		return 0
	}
	for _, report := range envelope.Reports {
		fmt.Fprintf(stdout, "%s\t%s\t%s\n", report.ID, report.Category, report.Name)
	}
	return 0
}

func runReportsDescribe(args []string, stdout, stderr io.Writer) int {
	id := firstPositional(args)
	if id == "" {
		return writeCLIError(args, stdout, stderr, "MISSING_ARGUMENT", "缺少报告 ID", 2)
	}
	spec, err := reports.Describe(id)
	if err != nil {
		return writeCLIError(args, stdout, stderr, "UNKNOWN_REPORT", err.Error(), 2)
	}
	public := publicReport{
		ID:            spec.ID,
		Category:      spec.Category,
		Name:          spec.Name,
		Description:   spec.Description,
		UseWhen:       spec.UseWhen,
		AvoidWhen:     spec.AvoidWhen,
		Outcome:       spec.Outcome,
		ReadOrder:     spec.ReadOrder,
		DoNotClaim:    spec.DoNotClaim,
		Verify:        spec.Verify,
		Related:       spec.Related,
		AgentWorkflow: spec.AgentWorkflow,
		InputSchema:   spec.InputSchema,
	}
	if hasFlag(args, "--json") {
		if err := encodeJSON(stdout, struct {
			Report publicReport `json:"report"`
		}{Report: public}); err != nil {
			fmt.Fprintf(stderr, "json_encode_failed: %v\n", err)
			return 1
		}
		return 0
	}
	fmt.Fprintf(stdout, "%s [%s]\n%s\n\n", public.Name, public.ID, public.Description)
	fmt.Fprintf(stdout, "适用:\n")
	for _, line := range public.UseWhen {
		fmt.Fprintf(stdout, "  - %s\n", line)
	}
	fmt.Fprintf(stdout, "结论: %s\n验证: %s\n", public.Outcome, public.Verify)
	return 0
}

func runReportsRun(args []string, stdout, stderr io.Writer) int {
	id := firstPositional(args)
	if id == "" {
		return writeCLIError(args, stdout, stderr, "MISSING_ARGUMENT", "缺少报告 ID", 2)
	}
	spec, err := reports.Describe(id)
	if err != nil {
		return writeCLIError(args, stdout, stderr, "UNKNOWN_REPORT", err.Error(), 2)
	}
	rawParams, ok := flagValue(args, "--params")
	if !ok {
		rawParams = "{}"
	}
	params, err := mergeSiteParam(rawParams, args)
	if err != nil {
		return writeCLIError(args, stdout, stderr, "INVALID_INPUT", err.Error(), 2)
	}
	if err := reports.ValidateParams(spec, params); err != nil {
		return writeCLIError(args, stdout, stderr, "INVALID_INPUT", err.Error(), 2)
	}
	scope, err := scopeFromArgs(args)
	if err != nil {
		return writeCLIError(args, stdout, stderr, "SCOPE_REQUIRED", err.Error(), 2)
	}
	service := reports.NewService(reports.ProductionDepsFromEnv())
	result, runErr := service.RunReport(context.Background(), scope, id, params)
	if runErr != nil {
		return writeResultError(args, stdout, stderr, runErr)
	}
	return writeResult(args, stdout, stderr, result)
}

// reportCommandIDs 把报告型 CLI 命令接到同一报告服务。
var reportCommandIDs = map[string]string{
	"ai-referrals":        "ai-referrals",
	"audit-page":          "audit-page",
	"cannibal":            "cannibalisation",
	"compare":             "segment-impact",
	"crawl":               "site-crawl",
	"ctr-underperformers": "ctr-underperformers",
	"decaying":            "decaying-pages",
	"explain":             "explain-crawl-issue",
	"index":               "index-coverage",
	"index-coverage":      "index-coverage",
	"internal-links":      "internal-links",
	"link-recover":        "link-recovery",
	"next":                "search-performance-overview",
	"page":                "page-opportunities",
	"page-opportunities":  "page-opportunities",
	"perf":                "performance-audit",
	"query-cluster":       "query-clusters",
	"quick-wins":          "quick-wins",
	"redirect-trace":      "redirect-trace",
	"refresh-priorities":  "refresh-priorities",
	"rules":               "crawler-rules",
	"second-page":         "second-page",
	"segment-impact":      "segment-impact",
	"striking-distance":   "striking-distance",
	"traffic-anomaly":     "traffic-anomaly",
	"update-correlate":    "update-correlation",
	"update-postmortem":   "update-postmortem",
	"url-inspect":         "audit-page",
}

func runReportCommand(reportID string, args []string, stdout, stderr io.Writer) int {
	rawParams, ok := flagValue(args, "--params")
	if !ok {
		rawParams = "{}"
	}
	params, err := mergeReportFlags(rawParams, args)
	if err != nil {
		return writeCLIError(args, stdout, stderr, "INVALID_INPUT", err.Error(), 2)
	}
	spec, err := reports.Describe(reportID)
	if err != nil {
		return writeCLIError(args, stdout, stderr, "UNKNOWN_REPORT", err.Error(), 2)
	}
	if err := reports.ValidateParams(spec, params); err != nil {
		return writeCLIError(args, stdout, stderr, "INVALID_INPUT", err.Error(), 2)
	}
	scope, err := scopeFromArgs(args)
	if err != nil {
		return writeCLIError(args, stdout, stderr, "SCOPE_REQUIRED", err.Error(), 2)
	}
	service := reports.NewService(reports.ProductionDepsFromEnv())
	result, runErr := service.RunReport(context.Background(), scope, reportID, params)
	if runErr != nil {
		return writeResultError(args, stdout, stderr, runErr)
	}
	return writeResult(args, stdout, stderr, result)
}

func mergeReportFlags(raw string, args []string) (json.RawMessage, error) {
	if raw == "" {
		raw = "{}"
	}
	var params map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &params); err != nil {
		return nil, fmt.Errorf("--params 必须是 JSON 对象: %w", err)
	}
	if params == nil {
		params = map[string]json.RawMessage{}
	}
	for flag, key := range map[string]string{"--site": "site", "--url": "url"} {
		if value, ok := flagValue(args, flag); ok {
			if _, exists := params[key]; !exists {
				params[key] = json.RawMessage(strconv.Quote(value))
			}
		}
	}
	for flag, key := range map[string]string{
		"--days": "days", "--limit": "limit",
		"--min-impressions": "minImpressions", "--max-rows": "maxRows",
	} {
		if value, ok := flagValue(args, flag); ok {
			if parsed, err := strconv.Atoi(value); err == nil {
				if _, exists := params[key]; !exists {
					params[key] = json.RawMessage(strconv.Itoa(parsed))
				}
			}
		}
	}
	if hasFlag(args, "--refresh") {
		if _, exists := params["refresh"]; !exists {
			params["refresh"] = json.RawMessage("true")
		}
	}
	return json.Marshal(params)
}

func runMainReport(args []string, stdout, stderr io.Writer) int {
	site, _ := flagValue(args, "--site")
	section, _ := flagValue(args, "--section")
	scope, err := scopeFromArgs(args)
	if err != nil {
		return writeCLIError(args, stdout, stderr, "SCOPE_REQUIRED", err.Error(), 2)
	}
	params := map[string]any{}
	if site != "" {
		params["site"] = site
	}
	if section != "" {
		params["section"] = section
	}
	for _, name := range []string{"start-date", "end-date", "detail", "offset", "account"} {
		if value, ok := flagValue(args, "--"+name); ok {
			params[name] = value
		}
	}
	if hasFlag(args, "--refresh") {
		params["refresh"] = true
	}
	raw, err := json.Marshal(params)
	if err != nil {
		return writeCLIError(args, stdout, stderr, "INVALID_INPUT", err.Error(), 2)
	}
	service := reports.NewService(reports.ProductionDepsFromEnv())
	result, runErr := service.RunMain(context.Background(), scope, raw)
	if runErr != nil {
		return writeResultError(args, stdout, stderr, runErr)
	}
	return writeResult(args, stdout, stderr, result)
}

func mergeSiteParam(raw string, args []string) (json.RawMessage, error) {
	if raw == "" {
		raw = "{}"
	}
	var params map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &params); err != nil {
		return nil, fmt.Errorf("--params 必须是 JSON 对象: %w", err)
	}
	if params == nil {
		params = map[string]json.RawMessage{}
	}
	if site, ok := flagValue(args, "--site"); ok {
		if _, exists := params["site"]; !exists {
			params["site"] = json.RawMessage(strconv.Quote(site))
		}
	}
	return json.Marshal(params)
}

func scopeFromArgs(args []string) (contracts.Scope, error) {
	workspaceID := intFlagEnv(args, "--workspace-id", "MYGO_SEO_WORKSPACE_ID")
	siteID := intFlagEnv(args, "--site-id", "MYGO_SEO_SITE_ID")
	scope := contracts.Scope{
		Level:       contracts.ScopeSite,
		WorkspaceID: workspaceID,
		SiteID:      siteID,
	}
	if err := scope.Validate(); err != nil {
		return contracts.Scope{}, fmt.Errorf("需要 --workspace-id 与 --site-id（或对应环境变量）")
	}
	return scope, nil
}

func intFlagEnv(args []string, flag, env string) int64 {
	value, ok := flagValue(args, flag)
	if !ok {
		value = os.Getenv(env)
	}
	if value == "" {
		return 0
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return -1
	}
	return parsed
}

type resultEnvelope struct {
	Status   string          `json:"status"`
	Data     json.RawMessage `json:"data,omitempty"`
	Text     string          `json:"text,omitempty"`
	Warnings []string        `json:"warnings,omitempty"`
}

// statusExitCode 固定数据完整性状态到退出码的映射：
// complete=0，partial/empty/dependency_missing=3，failed=2。
// 未知状态按 failed 处理，不静默放行。
func statusExitCode(status string) int {
	switch status {
	case contracts.StatusComplete:
		return 0
	case contracts.StatusPartial, contracts.StatusEmpty, contracts.StatusDependencyMissing:
		return 3
	default:
		return 2
	}
}

// failOnTargets 是 --fail-on 允许的取值；命中目标状态时将退出码收紧为 1。
var failOnTargets = map[string]bool{
	"partial":            true,
	"empty":              true,
	"dependency_missing": true,
	"failed":             true,
}

// failOnValue 读取 --fail-on 的值；显式空值视为未设置。
func failOnValue(args []string) (string, bool) {
	if value, ok := flagValue(args, "--fail-on"); ok {
		return strings.TrimSpace(value), true
	}
	return "", false
}

// writeResult 统一输出结果，并按状态返回稳定退出码。
// stdout 只放结果，stderr 只放诊断；--json 与文本模式共用同一份判定。
func writeResult(args []string, stdout, stderr io.Writer, result contracts.Result) int {
	envelope := resultEnvelope{
		Status:   result.Status,
		Data:     result.Data,
		Text:     result.Text,
		Warnings: result.Warnings,
	}
	code := statusExitCode(result.Status)

	// --fail-on 只收紧退出码，不改变输出内容；非法取值显式报错。
	if target, ok := failOnValue(args); ok && target != "" {
		if !failOnTargets[target] {
			if hasFlag(args, "--json") {
				writeJSONError(stdout, "INVALID_INPUT", "--fail-on 取值非法: "+target)
			} else {
				fmt.Fprintf(stderr, "invalid_fail_on: --fail-on 取值非法: %s\n", target)
			}
			return 2
		}
		if result.Status == target {
			code = 1
		}
	}

	if hasFlag(args, "--json") {
		if err := encodeJSON(stdout, envelope); err != nil {
			fmt.Fprintf(stderr, "json_encode_failed: %v\n", err)
			return 1
		}
		return code
	}
	fmt.Fprintf(stdout, "status: %s\n", envelope.Status)
	for _, warning := range envelope.Warnings {
		fmt.Fprintf(stdout, "warning: %s\n", warning)
	}
	if envelope.Text != "" {
		fmt.Fprintln(stdout, envelope.Text)
	}
	if len(envelope.Data) > 0 {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		_ = enc.Encode(envelope.Data)
	}
	return code
}

func writeResultError(args []string, stdout, stderr io.Writer, err error) int {
	var apiErr *contracts.Error
	if errors.As(err, &apiErr) {
		return writeCLIError(args, stdout, stderr, strings.ToUpper(apiErr.Code), apiErr.Message, 3)
	}
	return writeCLIError(args, stdout, stderr, "REPORT_FAILED", err.Error(), 3)
}

func firstPositional(args []string) string {
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") {
			continue
		}
		return arg
	}
	return ""
}

func writeCLIError(args []string, stdout, stderr io.Writer, code, message string, exitCode int) int {
	if hasFlag(args, "--json") {
		writeJSONError(stdout, code, message)
		return exitCode
	}
	fmt.Fprintf(stderr, "%s: %s\n", strings.ToLower(code), message)
	return exitCode
}

func writeJSONError(stdout io.Writer, code, message string) {
	_ = encodeJSON(stdout, errorEnvelope{
		OK:    false,
		Error: errorBody{Code: code, Message: message, Retryable: false},
	})
}

// runCrawlQueue 对应上游 crawl-queue：抓取后返回排序后的整改队列。
// 本实现复用 top-fixes 报告与 T04 抓取器，不是持久任务队列。
func runCrawlQueue(args []string, stdout, stderr io.Writer) int {
	rawParams, ok := flagValue(args, "--params")
	if !ok {
		rawParams = "{}"
	}
	params, err := mergeCrawlQueueParams(rawParams, args)
	if err != nil {
		return writeCLIError(args, stdout, stderr, "INVALID_INPUT", err.Error(), 2)
	}
	spec, err := reports.Describe("top-fixes")
	if err != nil {
		return writeCLIError(args, stdout, stderr, "UNKNOWN_REPORT", err.Error(), 2)
	}
	if err := reports.ValidateParams(spec, params); err != nil {
		return writeCLIError(args, stdout, stderr, "INVALID_INPUT", err.Error(), 2)
	}
	scope, err := scopeFromArgs(args)
	if err != nil {
		return writeCLIError(args, stdout, stderr, "SCOPE_REQUIRED", err.Error(), 2)
	}
	service := reports.NewService(reports.ProductionDepsFromEnv())
	result, runErr := service.RunReport(context.Background(), scope, "top-fixes", params)
	if runErr != nil {
		return writeResultError(args, stdout, stderr, runErr)
	}
	return writeResult(args, stdout, stderr, result)
}

func mergeCrawlQueueParams(raw string, args []string) (json.RawMessage, error) {
	if raw == "" {
		raw = "{}"
	}
	var params map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &params); err != nil {
		return nil, fmt.Errorf("--params 必须是 JSON 对象: %w", err)
	}
	if params == nil {
		params = map[string]json.RawMessage{}
	}
	if _, exists := params["url"]; !exists {
		target, _ := flagValue(args, "--url")
		if target == "" {
			target = firstPositional(args)
		}
		if target == "" {
			if site, ok := flagValue(args, "--site"); ok {
				target = crawlSiteURL(site)
			}
		}
		if target == "" {
			return nil, fmt.Errorf("crawl-queue 需要 CRAWLURL、--url 或 --site")
		}
		params["url"] = json.RawMessage(strconv.Quote(target))
	}
	if limit, ok := flagValue(args, "--limit"); ok {
		if parsed, err := strconv.Atoi(limit); err == nil {
			params["limit"] = json.RawMessage(strconv.Itoa(parsed))
		}
	}
	return json.Marshal(params)
}

func crawlSiteURL(site string) string {
	site = strings.TrimSpace(site)
	if strings.HasPrefix(site, "http://") || strings.HasPrefix(site, "https://") {
		return site
	}
	site = strings.TrimPrefix(site, "sc-domain:")
	site = strings.TrimPrefix(site, "domain:")
	return "https://" + site
}
