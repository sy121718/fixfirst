package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/contracts"
)

// ParamField 是由 OperationSpec 的 CLI flags 生成的单个参数字段。
type ParamField struct {
	Name        string // 去掉 -- 前缀的字段名
	Flag        string // 原始 flag，如 --site
	Kind        string // string 或 boolean
	Default     string // 契约中的默认值文本，空表示无默认
	Value       string // 当前值
	Description string
}

// ParamForm 是报告参数表单，字段顺序与契约 flags 完全一致。
type ParamForm struct {
	Operation string
	Fields    []ParamField
}

// NewParamForm 从 OperationSpec 生成参数表单。
// 字段名、类型与默认值直接来自 InputSchema 的 flags，不另建 schema。
func NewParamForm(spec contracts.OperationSpec) (*ParamForm, error) {
	var schema struct {
		Flags []struct {
			Name        string `json:"name"`
			Type        string `json:"type"`
			Default     string `json:"default"`
			Description string `json:"description"`
		} `json:"flags"`
	}
	if len(spec.InputSchema) == 0 {
		return nil, fmt.Errorf("操作 %s 缺少输入 schema", spec.ID)
	}
	if err := json.Unmarshal(spec.InputSchema, &schema); err != nil {
		return nil, fmt.Errorf("解析操作 %s 的 schema 失败: %w", spec.ID, err)
	}
	form := &ParamForm{Operation: spec.Operation}
	for _, flag := range schema.Flags {
		form.Fields = append(form.Fields, ParamField{
			Name:        trimFlagName(flag.Name),
			Flag:        flag.Name,
			Kind:        flag.Type,
			Default:     flag.Default,
			Value:       flag.Default,
			Description: flag.Description,
		})
	}
	return form, nil
}

// Params 把当前表单值序列化为 JSON 对象。布尔字段按 bool 输出，
// 字符串字段保留文本；未填写的无默认字段会被省略。
func (f *ParamForm) Params() (json.RawMessage, error) {
	out := make(map[string]any, len(f.Fields))
	for _, field := range f.Fields {
		switch field.Kind {
		case "boolean":
			out[field.Name] = field.Value == "true"
		case "string":
			// 表单逐字段显式提交，空字符串代表“未设置”，不静默省略。
			out[field.Name] = field.Value
		default:
			out[field.Name] = field.Value
		}
	}
	return json.Marshal(out)
}

// Submit 通过注入的 ReportRunner 执行报告；不复制分析算法。
func (f *ParamForm) Submit(ctx context.Context, runner ReportRunner, scope contracts.Scope) error {
	if runner == nil {
		return ErrDependencyMissing
	}
	params, err := f.Params()
	if err != nil {
		return err
	}
	_, err = runner.RunReport(ctx, contracts.Request{
		Scope:     scope,
		Operation: f.Operation,
		Params:    params,
	})
	return err
}

// Render 绘制参数表单。
func (f *ParamForm) Render(c *ui.Context) {
	t := c.Theme()
	ui.Text(c, "报告参数（来自契约 flags）").FontSize(13).Bold()
	ui.Column(c).Gap(6).Children(func() {
		for i := range f.Fields {
			f.renderField(c, t, i)
		}
	})
}

func (f *ParamForm) renderField(c *ui.Context, t *ui.Theme, index int) {
	field := f.Fields[index]
	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Text(c, field.Name).Width(120).TextColor(t.TextMuted)
		switch field.Kind {
		case "boolean":
			ui.Text(c, boolText(field.Value)).Width(60)
		default:
			ui.Text(c, orEmpty(field.Value)).Width(160)
		}
		ui.Text(c, field.Description).TextColor(t.TextMuted)
	})
}

// ReportView 是报告结果的只读视图。
// 关键约束：partial 不显示为 0，也不显示为全通过。
type ReportView struct {
	Status         string
	Badge          string
	CompletionHint string
	Rows           []ReportRow
	Warnings       []string
	Raw            string
}

// ReportRow 是报告中的一行动态数据，Missing 表示未采集而不是 0。
type ReportRow struct {
	Key     string
	Value   string
	Missing bool
}

// BuildReportView 把 contracts.Result 转为界面视图。
// 缺失值（null）显示为“未采集”，partial 显示为“部分数据/未达全通过”。
func BuildReportView(result contracts.Result) *ReportView {
	view := &ReportView{
		Status:   result.Status,
		Warnings: append([]string(nil), result.Warnings...),
		Raw:      string(result.Data),
	}
	view.Badge, view.CompletionHint = statusBadge(result.Status)

	var body map[string]any
	if len(result.Data) > 0 {
		_ = json.Unmarshal(result.Data, &body)
	}
	if status, ok := body["status"].(string); ok && status != "" {
		view.Status = status
		view.Badge, view.CompletionHint = statusBadge(status)
	}
	keys := make([]string, 0, len(body))
	for key := range body {
		if key == "status" || key == "sources" {
			continue
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		row := ReportRow{Key: key}
		if body[key] == nil {
			row.Value = "未采集"
			row.Missing = true
		} else {
			row.Value = fmt.Sprint(body[key])
		}
		view.Rows = append(view.Rows, row)
	}
	return view
}

func statusBadge(status string) (badge, hint string) {
	switch status {
	case contracts.StatusComplete:
		return "完整数据", "已完成"
	case contracts.StatusPartial:
		return "部分数据", "未达全通过"
	case contracts.StatusEmpty:
		return "无数据", "无可用数据"
	case contracts.StatusDependencyMissing:
		return "依赖缺失", "依赖未接入"
	case contracts.StatusFailed:
		return "失败", "执行失败"
	default:
		return "状态未知", "未知状态"
	}
}

// Render 绘制报告结果；partial 必须可见且不得伪装成成功。
func (v *ReportView) Render(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Badge(c, v.Badge).TextColor(reportBadgeColor(t, v.Status))
		ui.Text(c, v.CompletionHint).TextColor(t.TextMuted)
	})
	for _, warning := range v.Warnings {
		ui.Text(c, "警告："+warning).TextColor(t.Warning)
	}
	for _, row := range v.Rows {
		if row.Missing {
			ui.Textf(c, "%s：%s", row.Key, row.Value).TextColor(t.TextMuted)
		} else {
			ui.Textf(c, "%s：%s", row.Key, row.Value)
		}
	}
	if len(v.Rows) == 0 {
		ui.Text(c, "报告无可用行").TextColor(t.TextMuted)
	}
}

func reportBadgeColor(t *ui.Theme, status string) ui.Color {
	switch status {
	case contracts.StatusComplete:
		return t.Success
	case contracts.StatusPartial, contracts.StatusDependencyMissing:
		return t.Warning
	case contracts.StatusFailed:
		return t.Danger
	default:
		return t.TextMuted
	}
}

// renderReportCenter 绘制分析中心：报告目录、参数表单、结果。
func renderReportCenter(c *ui.Context, s *Shell) {
	t := c.Theme()
	ui.Text(c, "分析中心").FontSize(17).Bold()
	if s.dep.Reports == nil {
		renderStatus(c, t, StatusDependencyMissing, "报告执行通道未接入")
		return
	}
	reg := contracts.NewRegistry()
	spec, ok := reg.Lookup("cli.report")
	if !ok {
		renderStatus(c, t, StatusDependencyMissing, "契约缺少 report 操作")
		return
	}
	form, err := NewParamForm(spec)
	if err != nil {
		renderStatus(c, t, StatusError, err.Error())
		return
	}
	ui.Textf(c, "操作：%s · 作用域：%s", spec.Operation, spec.RequiredScope).
		TextColor(t.TextMuted)
	form.Render(c)
	reports := reg.Catalog()
	count := 0
	for _, item := range reports {
		if item.Surface == contracts.SurfaceReport {
			count++
		}
	}
	ui.Textf(c, "冻结报告目录：%d 项", count).TextColor(t.TextMuted)
}

func trimFlagName(name string) string {
	if len(name) > 2 && name[0] == '-' && name[1] == '-' {
		return name[2:]
	}
	return name
}

func boolText(value string) string {
	if value == "" {
		return "false"
	}
	return value
}

func orEmpty(value string) string {
	if value == "" {
		return "未设置"
	}
	return value
}
