package ui

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/reports"
)

const reportParamsAction = "report-params"

type reportInputSchema struct {
	Required   []string                   `json:"required"`
	Properties map[string]json.RawMessage `json:"properties"`
}

func loadReportSchema(id string) (reportInputSchema, error) {
	spec, ok := reports.Get(id)
	if !ok {
		return reportInputSchema{}, fmt.Errorf("未知报告: %s", id)
	}
	var schema reportInputSchema
	if err := json.Unmarshal(spec.InputSchema, &schema); err != nil {
		return reportInputSchema{}, fmt.Errorf("解析报告参数失败: %w", err)
	}
	return schema, nil
}

func reportHasField(schema reportInputSchema, key string) bool {
	_, ok := schema.Properties[key]
	return ok
}

// reportMissingFields 返回缺少的必填字段；site 由报告通道自动带入。
func reportMissingFields(id string, site Site) []string {
	schema, err := loadReportSchema(id)
	if err != nil {
		return []string{"__schema__"}
	}
	var missing []string
	for _, field := range schema.Required {
		switch field {
		case "site":
			continue
		case "property":
			if strings.TrimSpace(site.GA4Property) == "" {
				missing = append(missing, field)
			}
		default:
			missing = append(missing, field)
		}
	}
	// 全站抓取的 url 在 schema 中是可选的，但报告本身要求 url 或 sitemapUrl。
	if id == "site-crawl" && !slices.Contains(missing, "url") {
		missing = append(missing, "url")
	}
	return missing
}

// fillReportParams 在分发前补齐站点上下文中的 GA4 属性，并明确拒绝缺少必填参数的请求。
func fillReportParams(site Site, id string, values map[string]json.RawMessage) error {
	schema, err := loadReportSchema(id)
	if err != nil {
		return err
	}
	if reportHasField(schema, "property") && !paramPresent(values, "property") && strings.TrimSpace(site.GA4Property) != "" {
		values["property"] = mustJSON(site.GA4Property)
	}
	if reportHasField(schema, "googleAnalyticsPropertyId") && !paramPresent(values, "googleAnalyticsPropertyId") && strings.TrimSpace(site.GA4Property) != "" {
		values["googleAnalyticsPropertyId"] = mustJSON(site.GA4Property)
	}
	for _, field := range schema.Required {
		if field == "site" {
			continue
		}
		if !paramPresent(values, field) {
			return reportMissingParamError(field)
		}
	}
	return nil
}

func paramPresent(values map[string]json.RawMessage, field string) bool {
	raw, ok := values[field]
	if !ok || len(raw) == 0 {
		return false
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return false
	}
	switch typed := value.(type) {
	case nil:
		return false
	case string:
		return strings.TrimSpace(typed) != ""
	case []any:
		return len(typed) > 0
	default:
		return true
	}
}

func reportMissingParamError(field string) error {
	hint := "请在运行窗口补齐报告参数后再试。"
	switch field {
	case "property":
		hint = "该报告需要 GA4 属性；请在运行窗口填写，或到站点组合绑定 GA4 后再试。"
	case "url", "urls":
		hint = "该报告需要页面 URL；请从报告目录重新打开并填写。"
	case "ruleId":
		hint = "该报告需要规则 ID；请从报告目录重新打开并填写。"
	}
	return &contracts.Error{
		Code:    contracts.CodeInvalidParams,
		Message: hint,
	}
}

// reportParamDraft 是报告运行前的最小参数草稿。
type reportParamDraft struct {
	ID       string
	Site     Site
	Fields   []string
	URL      string
	Property string
	RuleID   string

	initialURL      string
	initialProperty string
	initialRuleID   string
	Err             string
}

func (d *reportParamDraft) dirty() bool {
	if d == nil {
		return false
	}
	return d.URL != d.initialURL || d.Property != d.initialProperty || d.RuleID != d.initialRuleID
}

func (d *reportParamDraft) has(field string) bool {
	for _, item := range d.Fields {
		if item == field {
			return true
		}
	}
	return false
}

func (d *reportParamDraft) validate() string {
	if d == nil {
		return "报告参数未初始化"
	}
	for _, field := range d.Fields {
		switch field {
		case "url":
			value := strings.TrimSpace(d.URL)
			if !validHTTPURL(value) {
				return "请输入不含凭据的 http(s) 页面 URL"
			}
			if _, ok := auditTarget(d.Site, value); !ok {
				return "页面 URL 必须属于当前站点属性"
			}
		case "property":
			if strings.TrimSpace(d.Property) == "" {
				return "请填写 GA4 属性 ID"
			}
		case "ruleId":
			if strings.TrimSpace(d.RuleID) == "" {
				return "请填写规则 ID"
			}
		case "urls":
			return "该报告需要页面清单，请使用「批量页面体检」入口"
		default:
			return "该报告需要暂未支持的参数：" + field
		}
	}
	return ""
}

func (d *reportParamDraft) params() (json.RawMessage, error) {
	if d == nil {
		return nil, fmt.Errorf("报告参数未初始化")
	}
	if problem := d.validate(); problem != "" {
		return nil, fmt.Errorf("%s", problem)
	}
	values := make(map[string]any)
	for _, field := range d.Fields {
		switch field {
		case "url":
			values["url"] = strings.TrimSpace(d.URL)
		case "property":
			values["property"] = strings.TrimSpace(d.Property)
		case "ruleId":
			values["ruleId"] = strings.TrimSpace(d.RuleID)
		}
	}
	return mustJSON(values), nil
}

func (s *Shell) openReportParams(c *ui.Context, spec reports.ReportSpec, missing []string) {
	if s.currentSite == nil {
		return
	}
	site := *s.currentSite
	draft := &reportParamDraft{ID: spec.ID, Site: site, Fields: missing}
	for _, field := range missing {
		switch field {
		case "url":
			draft.URL = siteBaseURL(&site) + "/"
		case "property":
			draft.Property = site.GA4Property
		}
	}
	draft.initialURL, draft.initialProperty, draft.initialRuleID = draft.URL, draft.Property, draft.RuleID
	s.reportParam = draft
	s.openAction(reportParamsAction)
}

// startReportFromCatalog 只从报告目录发起；带参数的报告先打开最小表单。
func (s *Shell) startReportFromCatalog(c *ui.Context, spec reports.ReportSpec) {
	if s.currentSite == nil || s.dep.Reports == nil {
		return
	}
	missing := reportMissingFields(spec.ID, *s.currentSite)
	if len(missing) == 0 {
		s.startReport(c, spec.ID)
		return
	}
	s.openReportParams(c, spec, missing)
}

func (s *Shell) reportIsRunning() bool {
	s.reportMu.Lock()
	defer s.reportMu.Unlock()
	return s.reportRunning
}

func (s *Shell) renderReportParams(c *ui.Context, t *ui.Theme) {
	if !s.actionOpen(reportParamsAction) {
		s.reportParam = nil
		return
	}
	draft := s.reportParam
	if draft == nil {
		s.closeAction()
		return
	}
	if s.currentSite == nil || s.currentSite.Key != draft.Site.Key || s.currentSite.ID != draft.Site.ID || s.currentSite.WorkspaceID != draft.Site.WorkspaceID {
		s.reportParam = nil
		s.closeAction()
		return
	}
	spec, ok := reports.Get(draft.ID)
	if !ok {
		s.closeAction()
		return
	}
	name := reportDisplayName(spec.ID, spec.Name)
	s.renderAction(c, actionSpec{ID: reportParamsAction, Title: "运行报告 · " + name, Drawer: true, Dirty: draft.dirty()}, func() {
		ui.Text(c, reportDisplayDescription(spec.ID, spec.Description)).FontSize(13).TextColor(t.TextMuted)
		ui.Text(c, "站点："+draft.Site.Key).FontSize(12).TextColor(t.TextMuted)
		if draft.has("url") {
			formField(c, t, "页面 URL", func() {
				ui.TextInput(c, &draft.URL).FillWidth().Label("页面 URL").Placeholder("https://…")
			})
			settingsNote(c, "必须是当前站点属性下的 http(s) 页面。", t.TextMuted)
		}
		if draft.has("property") {
			formField(c, t, "GA4 属性 ID", func() {
				ui.TextInput(c, &draft.Property).FillWidth().Label("GA4 属性 ID").Placeholder("properties/123")
			})
			settingsNote(c, "可以在这里填写本次使用的 GA4 属性，也可以先到站点组合绑定 GA4。", t.TextMuted)
		}
		if draft.has("ruleId") {
			formField(c, t, "规则 ID", func() {
				ui.TextInput(c, &draft.RuleID).FillWidth().Label("规则 ID").Placeholder("例如 image-alt")
			})
		}
		if problem := draft.validate(); problem != "" {
			ui.Text(c, problem).FontSize(12).TextColor(t.Danger)
		}
		if draft.Err != "" {
			ui.Text(c, draft.Err).FontSize(12).TextColor(t.Danger)
		}
	}, func() {
		problem := draft.validate()
		if ui.PrimaryButton(c, "运行报告").Disabled(problem != "" || s.reportIsRunning() || s.dep.Reports == nil).Clicked() {
			params, err := draft.params()
			if err != nil {
				draft.Err = err.Error()
				return
			}
			if !s.startReportWithParams(c, draft.ID, reportTitle(draft.ID), params, 2*time.Minute) {
				draft.Err = "已有报告正在运行，或报告执行通道未接入"
				return
			}
			s.reportParam = nil
			s.closeAction()
		}
	})
}
