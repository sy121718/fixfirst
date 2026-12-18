package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/reports"
)

// ReportView 是报告结果的只读视图。
// 关键约束：partial 不显示为 0，也不显示为全通过。
type ReportView struct {
	Status         string
	Badge          string
	CompletionHint string
	Rows           []ReportRow
	Tables         []ReportTable
	Warnings       []string
	Raw            string
	ShowRaw        bool
}

// ReportRow 是报告中的一行动态数据，Missing 表示未采集而不是 0。
type ReportRow struct {
	Key     string
	Value   string
	Missing bool
}

// ReportTable 是报告中的二维数据，按表格展示而不是倾倒 map 字符串。
type ReportTable struct {
	Key          string
	Columns      []string
	ColumnsTotal int
	Rows         [][]string
	Total        int
}

// 表格最多展示的列与行；超出部分明确标注，不静默截断。
const (
	reportTableMaxColumns = 8
	reportTableMaxRows    = 50
)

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
	// 外层契约已标记部分或失败时，不能被正文中的成功状态覆盖。
	if status, ok := body["status"].(string); ok && status != "" && (view.Status == "" || view.Status == contracts.StatusComplete) {
		view.Status = status
		view.Badge, view.CompletionHint = statusBadge(status)
	}
	if view.Status == contracts.StatusDependencyMissing {
		if len(view.Warnings) > 0 && strings.TrimSpace(view.Warnings[0]) != "" {
			view.CompletionHint = strings.TrimSpace(view.Warnings[0])
		} else if hint := extractDependencyHint(body); hint != "" {
			view.CompletionHint = hint
		}
	}
	keys := make([]string, 0, len(body))
	for key := range body {
		if key == "status" {
			continue
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		value := body[key]
		switch typed := value.(type) {
		case nil:
			view.Rows = append(view.Rows, ReportRow{Key: key, Value: "未采集", Missing: true})
		case []any:
			if table, ok := reportTableFromArray(key, typed); ok {
				view.Tables = append(view.Tables, table)
			} else {
				view.Rows = append(view.Rows, ReportRow{Key: key, Value: reportValueText(typed)})
			}
		case map[string]any:
			view.Tables = append(view.Tables, reportTableFromMap(key, typed))
		default:
			view.Rows = append(view.Rows, ReportRow{Key: key, Value: reportValueText(typed)})
		}
	}
	return view
}

// reportTableFromArray 把对象数组转为列一致的表格；混合数组回退为单列。
func reportTableFromArray(key string, items []any) (ReportTable, bool) {
	if len(items) == 0 {
		return ReportTable{Key: key, Columns: []string{"值"}, ColumnsTotal: 1, Total: 0}, true
	}
	allColumns := make([]string, 0, reportTableMaxColumns)
	seen := map[string]bool{}
	objects := make([]map[string]any, 0, len(items))
	for _, item := range items {
		object, ok := item.(map[string]any)
		if !ok {
			return ReportTable{
				Key: key, Columns: []string{"值"}, ColumnsTotal: 1, Total: len(items),
				Rows: [][]string{{reportValueText(items)}},
			}, true
		}
		objects = append(objects, object)
		for column := range object {
			if !seen[column] {
				seen[column] = true
				allColumns = append(allColumns, column)
			}
		}
	}
	sortReportColumns(allColumns)
	columns := allColumns
	if len(columns) > reportTableMaxColumns {
		columns = columns[:reportTableMaxColumns]
	}
	limit := len(objects)
	if limit > reportTableMaxRows {
		limit = reportTableMaxRows
	}
	rows := make([][]string, 0, limit)
	for _, object := range objects[:limit] {
		row := make([]string, len(columns))
		for i, column := range columns {
			row[i] = reportValueText(object[column])
		}
		rows = append(rows, row)
	}
	return ReportTable{
		Key: key, Columns: columns, ColumnsTotal: len(allColumns),
		Rows: rows, Total: len(items),
	}, true
}

// reportColumnPriority 让常见 SEO 字段按阅读顺序排在前面。
var reportColumnPriority = map[string]int{
	"query": 0, "keyword": 1, "page": 2, "url": 3, "path": 4,
	"clicks": 10, "impressions": 11, "ctr": 12, "position": 13,
	"sessions": 20, "conversions": 21, "revenue": 22,
}

// sortReportColumns 按业务含义排序，未列出的字段按字母序放在后面。
func sortReportColumns(columns []string) {
	sort.SliceStable(columns, func(i, j int) bool {
		left, leftOK := reportColumnPriority[columns[i]]
		right, rightOK := reportColumnPriority[columns[j]]
		switch {
		case leftOK && rightOK:
			return left < right
		case leftOK != rightOK:
			return leftOK
		default:
			return columns[i] < columns[j]
		}
	})
}

// reportTableFromMap 把对象转为字段/值两列表格。
func reportTableFromMap(key string, object map[string]any) ReportTable {
	keys := make([]string, 0, len(object))
	for field := range object {
		keys = append(keys, field)
	}
	sort.Strings(keys)
	limit := len(keys)
	if limit > reportTableMaxRows {
		limit = reportTableMaxRows
	}
	rows := make([][]string, 0, limit)
	for _, field := range keys[:limit] {
		rows = append(rows, []string{field, reportValueText(object[field])})
	}
	return ReportTable{
		Key: key, Columns: []string{"字段", "值"}, ColumnsTotal: 2,
		Rows: rows, Total: len(keys),
	}
}

// reportValueText 把 JSON 值转为可读文本；嵌套结构只在单元格内保留摘要。
func reportValueText(value any) string {
	switch typed := value.(type) {
	case nil:
		return "未采集"
	case string:
		if typed == "" {
			return "—"
		}
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case bool:
		if typed {
			return "是"
		}
		return "否"
	case map[string]any, []any:
		raw, err := json.Marshal(typed)
		if err != nil {
			return fmt.Sprint(typed)
		}
		return truncateText(string(raw), 80)
	default:
		return fmt.Sprint(typed)
	}
}

// truncateText 按字符截断并加省略号，保留 UTF-8 完整字符。
func truncateText(text string, limit int) string {
	if limit <= 0 {
		return text
	}
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) + "…"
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

func extractDependencyHint(body map[string]any) string {
	raw, ok := body["caveats"].([]any)
	if !ok {
		return ""
	}
	fallback := ""
	for _, item := range raw {
		text, ok := item.(string)
		if !ok {
			continue
		}
		trimmed := strings.TrimSpace(text)
		if trimmed == "" {
			continue
		}
		if fallback == "" {
			fallback = trimmed
		}
		if strings.Contains(trimmed, "缺少") || strings.Contains(trimmed, "未配置") ||
			strings.Contains(trimmed, "未接入") || strings.Contains(trimmed, "未采集") ||
			strings.Contains(trimmed, "需要") {
			return trimmed
		}
	}
	return fallback
}

// Render 绘制报告结果；partial 必须可见且不得伪装成成功。
func (v *ReportView) Render(c *ui.Context) {
	v.render(c, v.Status, v.Badge, v.CompletionHint)
}

func (v *ReportView) render(c *ui.Context, status, badge, hint string) {
	t := c.Theme()
	ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
		tintedBadge(c, badge, reportBadgeColor(t, status))
		ui.Text(c, hint).TextColor(t.TextMuted)
	})
	if len(v.Warnings) > 0 {
		ui.Column(c).FillWidth().Gap(4).Padding(10, 12).Radius(8).
			Background(t.Warning.Alpha(0.08)).Children(func() {
			for _, warning := range v.Warnings {
				ui.Text(c, "警告："+warning).FontSize(12).TextColor(t.Warning)
			}
		})
	}
	if len(v.Rows) > 0 {
		ui.Column(c).FillWidth().Gap(6).Children(func() {
			for _, row := range v.Rows {
				ui.Row(c).AlignItems(ui.Start).Gap(12).Children(func() {
					ui.Text(c, row.Key).FontSize(12).TextColor(t.TextMuted).Width(170)
					if row.Missing {
						ui.Text(c, row.Value).FontSize(13).TextColor(t.TextMuted)
					} else {
						ui.Text(c, row.Value).FontSize(13).Grow(1).MinWidth(0)
					}
				})
			}
		})
	}
	for _, table := range v.Tables {
		renderReportTable(c, t, table)
	}
	if len(v.Rows) == 0 && len(v.Tables) == 0 {
		ui.Text(c, "报告没有可展示的数据行").TextColor(t.TextMuted)
	}
	if v.Raw != "" {
		ui.Collapsible(c, "原始数据（JSON）", &v.ShowRaw, func() {
			// 原始响应可能很大；界面只保留有界预览，避免展开时卡死。
			raw := truncateText(v.Raw, 20000)
			if raw != v.Raw {
				raw += fmt.Sprintf("\n…（预览截断，共 %d 字节）", len(v.Raw))
			}
			ui.Text(c, raw).FontSize(11).TextColor(t.TextMuted)
		})
	}
}

// renderReportTable 绘制一张只读数据表。
func renderReportTable(c *ui.Context, t *ui.Theme, table ReportTable) {
	meta := fmt.Sprintf("%d 行", table.Total)
	if table.Total > len(table.Rows) {
		meta = fmt.Sprintf("%d 行 · 仅显示前 %d 行", table.Total, len(table.Rows))
	}
	if table.ColumnsTotal > len(table.Columns) {
		meta += fmt.Sprintf(" · 仅显示前 %d 列", len(table.Columns))
	}
	sectionHeading(c, t, table.Key, meta)
	if len(table.Columns) == 0 {
		ui.Text(c, "无可用列").FontSize(12).TextColor(t.TextMuted)
		return
	}
	ui.Column(c).FillWidth().Clip().Radius(10).Border(1, hairlineColor(t).Alpha(0.7)).Children(func() {
		ui.Row(c).FillWidth().Padding(8, 12).Gap(12).Background(subtleColor(t)).Children(func() {
			for _, column := range table.Columns {
				ui.Text(c, column).FontSize(11).Bold().TextColor(t.TextMuted).
					Grow(1).MinWidth(0).MaxLines(1)
			}
		})
		for _, row := range table.Rows {
			ui.Divider(c)
			ui.Row(c).FillWidth().Padding(8, 12).Gap(12).AlignItems(ui.Start).Children(func() {
				for _, cell := range row {
					ui.Text(c, cell).FontSize(12).Grow(1).MinWidth(0).MaxLines(3)
				}
			})
		}
	})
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

// reportCategoryLabels 是报告分类的中文名称。
var reportCategoryLabels = map[string]string{
	"ai-search":     "搜索与内容",
	"crawl":         "抓取与技术",
	"diagnosis":     "诊断",
	"monitoring":    "监控",
	"opportunities": "增长机会",
	"reporting":     "报告",
	"setup":         "设置检查",
	"workflows":     "工作流",
}

// renderReportCenter 绘制分析中心：默认浏览目录，参数只出现在主动打开的操作层。
func renderReportCenter(c *ui.Context, s *Shell) {
	t := c.Theme()
	if segmented(c, &s.research.tab, "报告目录", "研究历史", "研究项目").Label("分析中心类型").Changed() {
		s.expireAction()
	}
	if s.research.tab == 2 {
		s.renderResearchProjects(c, t)
		return
	}
	if s.currentSite == nil {
		emptyState(c, t, StatusDependencyMissing, "先选择一个站点",
			"报告和历史按站点作用域执行；研究项目不需要 GSC，可以直接从「研究项目」进入。", func() {
				if primaryButton(c, "去站点组合").Clicked() {
					s.NavTo(PanelSites)
				}
				if ui.Button(c, "打开研究项目").Clicked() {
					s.research.tab = 2
				}
			})
		return
	}
	if s.research.tab == 1 {
		s.renderResearchHistory(c, t, *s.currentSite)
		return
	}
	s.renderArchiveWarning(c, t)
	s.reportMu.Lock()
	req, view, reportErr, running, inList := s.lastReport, s.reportView, s.reportErr, s.reportRunning, s.reportInList
	s.reportMu.Unlock()
	hasReport := sameAuditSite(req.site, s.currentSite) && (running || view != nil || reportErr != "")
	if hasReport && !inList {
		s.renderReportResult(c, t, req, view, reportErr, running)
		return
	}

	ui.Row(c).FillWidth().AlignItems(ui.Center).Wrap().Gap(8).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
			ui.Text(c, "报告目录").FontSize(18).FontWeight(600)
			ui.Text(c, "当前站点："+s.currentSite.Label).FontSize(13).TextColor(t.TextMuted)
		})
		if ui.Button(c, "查 URL").Clicked() {
			s.openAudit(urlAuditAction)
		}
		if primaryButton(c, "全站体检").Clicked() {
			s.openAudit(fullAuditAction)
		}
	})
	if s.dep.Reports == nil {
		renderStatus(c, t, StatusDependencyMissing, "报告执行通道未接入，可浏览目录但不能运行报告。")
	}
	if hasReport && inList {
		ui.Row(c).AlignItems(ui.Center).Wrap().Gap(8).Children(func() {
			text, button := "报告已返回：", "查看结果"
			if running {
				text, button = "后台正在执行：", "查看进度"
			}
			ui.Text(c, text+req.title).FontSize(14)
			if ui.Button(c, button).Clicked() {
				s.reportMu.Lock()
				s.reportInList = false
				s.reportMu.Unlock()
			}
		})
	}

	catalog := reports.Catalog()
	for _, category := range reports.Categories() {
		specs := make([]reports.ReportSpec, 0)
		for _, spec := range catalog {
			if spec.Category == category {
				specs = append(specs, spec)
			}
		}
		if len(specs) == 0 {
			continue
		}
		label := reportCategoryLabels[category]
		if label == "" {
			label = category
		}
		sectionHeading(c, t, label, fmt.Sprintf("%d 份", len(specs)))
		ui.Grid(c).Columns(gridColumns(c, 2)).Gap(12).Children(func() {
			for _, spec := range specs {
				spec := spec
				name := reportDisplayName(spec.ID, spec.Name)
				ui.Column(c).FillWidth().Gap(8).Padding(16).Radius(12).
					Background(cardColor(t)).Border(1, hairlineColor(t).Alpha(0.55)).
					Shadow(0, 1, 3, 0, cardShadow(t)).Children(func() {
					ui.Text(c, name).FontSize(14).FontWeight(600).MaxLines(2)
					ui.Text(c, spec.ID).FontSize(11).TextColor(t.TextMuted).SingleLine()
					ui.Text(c, reportDisplayDescription(spec.ID, spec.Description)).FontSize(12).TextColor(t.TextMuted).MaxLines(3)
					ui.Row(c).Children(func() {
						// 这两份报告需要 URL 参数，不能从目录用空参数直接执行。
						if spec.ID == "audit-page" || spec.ID == "audit-urls" {
							if ui.Button(c, "设置检查范围").Label("设置 " + name).Clicked() {
								if spec.ID == "audit-page" {
									s.openAudit(urlAuditAction)
								} else {
									s.openAudit(fullAuditAction)
								}
							}
							return
						}
						run := ui.Button(c, "运行").Label("运行 "+name).Disabled(running || s.dep.Reports == nil).
							Padding(4, 12).Radius(7).TextColor(t.Accent).
							Background(t.Accent.Alpha(0.12))
						if run.Clicked() {
							s.startReportFromCatalog(c, spec)
						}
					})
				})
			}
		})
	}
	s.renderReportParams(c, t)
	s.renderAuditForm(c, t, running)
	s.renderIndexSnapshotImport(c, t)
}

// renderReportResult 始终展示发起时的站点、范围与完成状态。
func (s *Shell) renderReportResult(c *ui.Context, t *ui.Theme, req auditReportRequest, view *ReportView, reportErr string, running bool) {
	back := false
	ui.Row(c).AlignItems(ui.Center).Wrap().Gap(10).Children(func() {
		if ui.Button(c, "返回报告列表").Clicked() {
			back = true
		}
		ui.Text(c, req.title).FontSize(20).FontWeight(600)
		ui.Text(c, req.id).FontSize(12).TextColor(t.TextMuted)
	})
	if back {
		if running {
			// 收起不取消后台；完成也不抢占正在浏览的目录或另一个操作层。
			s.reportMu.Lock()
			s.reportInList = true
			s.reportMu.Unlock()
		} else {
			s.CloseReport()
		}
		return
	}
	ui.Text(c, "目标站点："+req.site.Label+" · "+req.site.Domain).FontSize(13).TextColor(t.TextMuted)
	if req.limit > 0 {
		ui.Text(c, fmt.Sprintf("Sitemap：%s · 最多体检 %d 页", req.target, req.limit)).FontSize(14)
	} else if req.target != "" {
		ui.Text(c, "页面 URL："+req.target).FontSize(14)
	}
	if req.discoveryNote != "" {
		ui.Text(c, req.discoveryNote).FontSize(14)
	}
	if running {
		emptyState(c, t, StatusLoading, "正在执行 "+req.title,
			"可以返回报告列表。已提交的请求仍在后台执行，返回不会取消请求。", nil)
		return
	}
	retry := func() {
		if primaryButton(c, "重试").Clicked() {
			s.startBoundReport(c, req)
		}
	}
	if reportErr != "" {
		title, detail := friendlyError(reportErr)
		emptyState(c, t, StatusError, title, detail, retry)
		ui.Collapsible(c, "技术详情", &s.showErrorDetail, func() {
			ui.Text(c, reportErr).FontSize(12).TextColor(t.TextMuted)
		})
		return
	}
	if view == nil {
		return
	}
	uiCard(c, t, func() {
		status, badge, hint := view.Status, view.Badge, view.CompletionHint
		if req.limit > 0 && status == contracts.StatusComplete {
			badge, hint = "送检清单已完成", "仅指本次送检页面，不代表全站覆盖。"
			if req.partialScope {
				status, badge = contracts.StatusPartial, "部分范围"
			}
		}
		view.render(c, status, badge, hint)
		if req.id == "index-coverage" && !running {
			ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
				if primaryButton(c, "导入 GSC 快照 (ZIP/CSV/JSON)").Clicked() {
					s.openIndexSnapshotImport(req.site, 0)
				}
				if ui.Button(c, "手动录入收录数").Clicked() {
					s.openIndexSnapshotImport(req.site, 1)
				}
			})
		}
		if status == contracts.StatusFailed || status == contracts.StatusDependencyMissing {
			retry()
		}
	})
	s.renderIndexSnapshotImport(c, t)
}

// ParamField 是由 OperationSpec 的 CLI flags 生成的单个参数字段。
type ParamField struct {
	Name        string
	Flag        string
	Kind        string
	Default     string
	Value       string
	Description string
}

// ParamForm 是报告参数表单，字段顺序与契约 flags 完全一致。
type ParamForm struct {
	Operation string
	Fields    []ParamField
}

// NewParamForm 从 OperationSpec 生成参数表单。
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
			Name: trimFlagName(flag.Name), Flag: flag.Name, Kind: flag.Type,
			Default: flag.Default, Value: flag.Default, Description: flag.Description,
		})
	}
	return form, nil
}

// Params 把当前表单值序列化为 JSON 对象。
func (f *ParamForm) Params() (json.RawMessage, error) {
	out := make(map[string]any, len(f.Fields))
	for _, field := range f.Fields {
		if field.Kind == "boolean" {
			out[field.Name] = field.Value == "true"
		} else {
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
	_, err = runner.RunReport(ctx, contracts.Request{Scope: scope, Operation: f.Operation, Params: params})
	return err
}

// Render 绘制参数表单。
func (f *ParamForm) Render(c *ui.Context) {
	t := c.Theme()
	ui.Text(c, "报告参数（来自契约 flags）").FontSize(13).Bold()
	ui.Column(c).Gap(6).Children(func() {
		for i := range f.Fields {
			field := f.Fields[i]
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Text(c, field.Name).Width(120).TextColor(t.TextMuted)
				if field.Kind == "boolean" {
					ui.Text(c, boolText(field.Value)).Width(60)
				} else {
					ui.Text(c, orEmpty(field.Value)).Width(160)
				}
				ui.Text(c, field.Description).TextColor(t.TextMuted)
			})
		}
	})
}

func trimFlagName(name string) string { return strings.TrimLeft(name, "-") }
func boolText(value string) string {
	if value == "true" {
		return "是"
	}
	return "否"
}
func orEmpty(value string) string {
	if value == "" {
		return "—"
	}
	return value
}
