package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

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
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: seoapp reports list|describe|run")
		return 2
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
	params, ok := flagValue(args, "--params")
	if !ok {
		params = "{}"
	}
	if err := reports.ValidateParams(spec, json.RawMessage(params)); err != nil {
		return writeCLIError(args, stdout, stderr, "INVALID_INPUT", err.Error(), 2)
	}
	// 报告处理器与站点解析尚未接入；显式失败，不返回模拟结果。
	return writeCLIError(args, stdout, stderr,
		"NOT_IMPLEMENTED", "报告执行尚未接入统一 Dispatcher: "+id, 3)
}

func runMainReport(args []string, stdout, stderr io.Writer) int {
	return writeCLIError(args, stdout, stderr,
		"NOT_IMPLEMENTED", "主报告尚未接入统一 Dispatcher", 3)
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
