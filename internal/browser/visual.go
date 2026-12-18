package browser

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"mygo-seo/internal/contracts"
)

//go:embed visual.js
var visualAuditScript string

// LayoutShiftEntry 记录一次导致 CLS 的非用户交互布局偏移及其来源节点。
type LayoutShiftEntry struct {
	Value       float64  `json:"value"`
	StartTimeMS int      `json:"startTimeMs"`
	Sources     []string `json:"sources,omitempty"`
}

// ResourceAnomaly 记录资源加载失败（HTTP >= 400）或超慢（> 3000ms）异常。
type ResourceAnomaly struct {
	URL           string `json:"url"`
	InitiatorType string `json:"initiatorType,omitempty"`
	Status        int    `json:"status,omitempty"`
	DurationMS    int    `json:"durationMs"`
	Reason        string `json:"reason"`
}

// VisualReport 是真实渲染页面的视觉、对比度、排版与加载异常诊断结果。
// Errors 为可复现硬错；Advice 为 M3 字号/行高/尺寸建议；Review 为复杂背景待人工或视觉模型复核项。
type VisualReport struct {
	URL               string             `json:"url,omitempty"`
	ViewportWidth     int                `json:"viewportWidth"`
	ScrollWidth       int                `json:"scrollWidth"`
	Measured          int                `json:"measured"`
	CLS               float64            `json:"cls"`
	Errors            []string           `json:"errors,omitempty"`
	Advice            []string           `json:"advice,omitempty"`
	Review            []string           `json:"review,omitempty"`
	LayoutShifts      []LayoutShiftEntry `json:"layoutShifts,omitempty"`
	BrokenImages      []string           `json:"brokenImages,omitempty"`
	ResourceAnomalies []ResourceAnomaly  `json:"resourceAnomalies,omitempty"`
	ObservedAt        string             `json:"observedAt,omitempty"`
}

// validVisualRoles 是 M3 五大排版角色白名单；空串表示按标签自动推断。
var validVisualRoles = map[string]bool{
	"": true, "body": true, "label": true, "title": true, "headline": true, "display": true,
}

// buildVisualAuditExpression 用固定内嵌只读脚本与 JSON 转义参数构造安全表达式。
func buildVisualAuditExpression(selector, role string, checkInteractive bool) (string, error) {
	role = strings.ToLower(strings.TrimSpace(role))
	if !validVisualRoles[role] {
		return "", fmt.Errorf("未知的 M3 排版角色: %q（可选 body/label/title/headline/display）", role)
	}
	selJSON, err := json.Marshal(strings.TrimSpace(selector))
	if err != nil {
		return "", err
	}
	roleJSON, err := json.Marshal(role)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("(%s)(%s,%s,%t)", visualAuditScript, selJSON, roleJSON, checkInteractive), nil
}

// CDPVisualAudit 在共享标签上执行固定只读视觉/对比度/加载异常探针。
func CDPVisualAudit(ctx context.Context, conn *Connection, tab CDPTab, selector, role string, checkInteractive bool) (VisualReport, error) {
	if conn == nil {
		return VisualReport{}, ErrBrowserUnavailable
	}
	expr, err := buildVisualAuditExpression(selector, role, checkInteractive)
	if err != nil {
		return VisualReport{}, err
	}
	params, err := json.Marshal(map[string]any{
		"expression": expr, "returnByValue": true, "awaitPromise": false,
	})
	if err != nil {
		return VisualReport{}, err
	}
	out, err := cdpCall(ctx, conn, tab, "Runtime.evaluate", params)
	if err != nil {
		return VisualReport{}, err
	}
	var evaluated CDPResult
	if err := json.Unmarshal(out, &evaluated); err != nil {
		return VisualReport{}, fmt.Errorf("解析视觉审计结果失败: %w", err)
	}
	if len(evaluated.ExceptionDetails) > 0 {
		return VisualReport{}, errors.New("视觉审计脚本执行异常")
	}
	rawVal, err := json.Marshal(evaluated.Result.Value)
	if err != nil {
		return VisualReport{}, fmt.Errorf("序列化视觉审计结果失败: %w", err)
	}
	var report VisualReport
	if err := json.Unmarshal(rawVal, &report); err != nil {
		return VisualReport{}, fmt.Errorf("解码视觉审计报告失败: %w", err)
	}
	report.ObservedAt = time.Now().UTC().Format(time.RFC3339)
	return report, nil
}

func (t *Tools) visualAudit(ctx context.Context, request contracts.Request) (contracts.Result, error) {
	var params struct {
		SiteID           int64  `json:"siteId"`
		TabID            int64  `json:"tabId"`
		Domain           string `json:"domain"`
		Selector         string `json:"selector"`
		Role             string `json:"role"`
		CheckInteractive bool   `json:"checkInteractive"`
	}
	if err := parseParams(request, &params); err != nil {
		return failed(contracts.CodeInvalidParams, err.Error())
	}
	if params.SiteID <= 0 || params.TabID <= 0 || strings.TrimSpace(params.Domain) == "" {
		return failed(contracts.CodeInvalidParams, "visual.audit 需要 siteId、tabId 与 domain")
	}
	conn, err := t.conn()
	if err != nil {
		return dependencyMissing(err.Error())
	}
	tab := CDPTab{ID: params.TabID}
	urlVal, err := CDPEval(ctx, conn, tab, "location.href")
	if err != nil {
		return failed("browser_eval_failed", err.Error())
	}
	currentURL, _ := urlVal.(string)
	if t.Policy == nil {
		return failed("policy_missing", "浏览器策略未配置")
	}
	if err := t.Policy.CheckTab(params.TabID, currentURL, params.Domain); err != nil {
		return failed("tab_not_allowed", err.Error())
	}
	report, err := CDPVisualAudit(ctx, conn, tab, params.Selector, params.Role, params.CheckInteractive)
	if err != nil {
		return failed("visual_audit_failed", err.Error())
	}
	report.URL = currentURL
	data, err := json.Marshal(report)
	if err != nil {
		return failed("encode_failed", err.Error())
	}
	status := contracts.StatusComplete
	if len(report.Errors) > 0 {
		status = contracts.StatusPartial
	}
	return contracts.Result{Status: status, Data: data, Warnings: report.Errors}, nil
}
