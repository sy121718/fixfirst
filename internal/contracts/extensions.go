package contracts

import (
	"encoding/json"
	"strings"
)

// ExtensionTool 描述阶段 3 新增的 MCP 工具；不修改冻结清单，
// 只在运行时追加，保持原 15 个工具名与契约不变。
type ExtensionTool struct {
	Operation      string          `json:"operation"`
	RequiredScope  ScopeLevel      `json:"requiredScope"`
	Permissions    []string        `json:"permissions"`
	InputSchema    json.RawMessage `json:"inputSchema"`
	Description    string          `json:"description"`
	OutputContract string          `json:"outputContract"`
	SourceLocator  string          `json:"sourceLocator"`
}

// ExtensionTools 返回新增的 10 个工具；schema 复用已有参数定义生成。
// 输入参数与报告 schema 同口径：site、days、limit 等空值走冻结默认值。
func ExtensionTools() []ExtensionTool {
	base := []string{"remote_client"}
	sitePerms := append(append([]string{}, base...), "site_read")
	workspacePerms := append(append([]string{}, base...), "workspace_member")
	return []ExtensionTool{
		newExtension("seo_portfolio_summary", ScopeWorkspace, workspacePerms,
			extensionSchema([]extensionParam{
				sitesParam(), tagsParam(), daysParam(28, 548), compareStartParam(), compareEndParam(),
			}),
			"汇总全部可用站点的点击与展示变化；按站点/标签过滤，返回全盘与各站两套数字。"),
		newExtension("seo_portfolio_rank_tracking", ScopeWorkspace, workspacePerms,
			extensionSchema([]extensionParam{sitesParam(), tagsParam(), limitParam(50)}),
			"汇总已配置追踪词的站点排名分档、涨跌 Top 与换页告警；跳过无词站点。"),
		newExtension("seo_portfolio_notes", ScopeWorkspace, workspacePerms,
			extensionSchema([]extensionParam{sitesParam(), tagsParam(),
				{Name: "onlyDue", Type: "boolean", Description: "只看到期提醒"},
				{Name: "includeMetrics", Type: "boolean", Description: "附带前后 14 天数字（需 GSC）"}}),
			"汇总全盘变更笔记与到期提醒；默认只读本机，不触发 GSC 配额。"),
		newExtension("seo_portfolio_decay_overview", ScopeWorkspace, workspacePerms,
			extensionSchema([]extensionParam{sitesParam(), tagsParam(),
				{Name: "maxSites", Type: "integer", Minimum: 1, Maximum: 50, Default: 20, Description: "扫描站点上限（≤50）"}}),
			"扫描多站首/尾完整月的页面衰退、损失点击与跨站 Top 页面。"),
		newExtension("seo_site_sparkline", ScopeSite, sitePerms,
			extensionSchema([]extensionParam{siteParam(), daysParam(91, 480),
				compareStartParam(), compareEndParam()}),
			"每日点击/展示与上一周期对应日；默认 91 天，上限 480 天。"),
		newExtension("seo_query_changes", ScopeSite, sitePerms,
			extensionSchema([]extensionParam{siteParam(), daysParam(28, 548), limitParam(100)}),
			"查询词按点击分类为 gained/lost/rising/falling/stable，五类互斥。"),
		newExtension("seo_striking_distance", ScopeSite, sitePerms,
			extensionSchema([]extensionParam{siteParam(), daysParam(28, 548), limitParam(100)}),
			"平均排名 3–20 的查询词，按展示排序并返回真实总数。"),
		newExtension("seo_cannibalization", ScopeSite, sitePerms,
			extensionSchema([]extensionParam{siteParam(), daysParam(28, 548), limitParam(100)}),
			"≥2 页获得展示的查询词，返回真实总数与证据。"),
		newExtension("seo_core_update_impact", ScopeSite, sitePerms,
			extensionSchema([]extensionParam{siteParam(), daysParam(28, 548),
				{Name: "updateStart", Type: "string", Format: "date", Description: "Google 更新开始日期"},
				{Name: "updateEnd", Type: "string", Format: "date", Description: "Google 更新结束日期"}}),
			"Google 更新前后各 14 天的页面涨跌，口径来自 update-correlation 报告。"),
		newExtension("seo_query_detail", ScopeSite, sitePerms,
			extensionSchema([]extensionParam{siteParam(),
				{Name: "query", Type: "string", Required: true, Description: "精确匹配的查询词"},
				daysParam(28, 548), limitParam(100)}),
			"按精确查询词过滤排名页面与每日点击/展示；仅 equals 匹配。"),
	}
}

func newExtension(operation string, scope ScopeLevel, perms []string, schema json.RawMessage, description string) ExtensionTool {
	return ExtensionTool{
		Operation: operation, RequiredScope: scope, Permissions: perms,
		InputSchema: schema, Description: description,
		OutputContract: "mcp.tool_result.v1", SourceLocator: "阶段3：基于现有报告实现",
	}
}

// extensionParam 是生成 JSON Schema 的最小参数定义。
type extensionParam struct {
	Name        string
	Type        string
	Format      string
	Description string
	Required    bool
	Minimum     int
	Maximum     int
	Default     any
}

func siteParam() extensionParam {
	return extensionParam{Name: "site", Type: "string", Required: true, Description: "站点 URL 或 GSC 属性"}
}

func sitesParam() extensionParam {
	return extensionParam{Name: "sites", Type: "array", Description: "显式站点 URL 列表；为空表示全部可用站点"}
}

func tagsParam() extensionParam {
	return extensionParam{Name: "tags", Type: "array", Description: "站点标签过滤"}
}

func daysParam(def, max int) extensionParam {
	return extensionParam{Name: "days", Type: "integer", Minimum: 1, Maximum: max, Default: def, Description: "报告窗口天数；空值走默认"}
}

func limitParam(max int) extensionParam {
	return extensionParam{Name: "limit", Type: "integer", Minimum: 1, Maximum: max, Default: 50, Description: "返回条目上限"}
}

func compareStartParam() extensionParam {
	return extensionParam{Name: "compareStart", Type: "string", Format: "date", Description: "对比开始日期（可选）"}
}

func compareEndParam() extensionParam {
	return extensionParam{Name: "compareEnd", Type: "string", Format: "date", Description: "对比结束日期（可选）"}
}

// extensionSchema 由参数定义生成 JSON Schema，避免手写重复定义。
func extensionSchema(params []extensionParam) json.RawMessage {
	properties := map[string]any{}
	required := []string{}
	for _, p := range params {
		prop := map[string]any{"type": p.Type, "description": p.Description}
		if p.Format != "" {
			prop["format"] = p.Format
		}
		if p.Minimum > 0 {
			prop["minimum"] = p.Minimum
		}
		if p.Maximum > 0 {
			prop["maximum"] = p.Maximum
		}
		if p.Default != nil {
			prop["default"] = p.Default
		}
		if p.Type == "array" {
			prop["items"] = map[string]any{"type": "string"}
		}
		properties[p.Name] = prop
		if p.Required {
			required = append(required, p.Name)
		}
	}
	schema := map[string]any{
		"type": "object", "properties": properties, "additionalProperties": true,
	}
	if len(required) > 0 {
		schema["required"] = required
	}
	raw, _ := json.Marshal(schema)
	return raw
}

// ToolSchemaFromHelp 用冻结 CLI 帮助条目生成 MCP 工具的 inputSchema。
// 参数定义只来自已有契约，不重复手写；找不到返回 false。
func ToolSchemaFromHelp(tool string) (json.RawMessage, bool) {
	path := map[string]string{
		"seo_sites":             "sites",
		"seo_report":            "report",
		"seo_submit":            "submit",
		"seo_research":          "research",
		"seo_data":              "gsc-query",
		"seo_lint":              "lint",
		"seo_list_providers":    "providers list",
		"seo_describe_provider": "providers describe",
		"seo_run_provider":      "providers run",
	}[tool]
	if path == "" {
		return nil, false
	}
	spec, ok := NewRegistry().Lookup("cli." + strings.ReplaceAll(path, " ", "."))
	if !ok {
		return nil, false
	}
	var help struct {
		Arguments []helpArgument `json:"arguments"`
		Flags     []helpFlag     `json:"flags"`
	}
	if err := json.Unmarshal(spec.InputSchema, &help); err != nil {
		return nil, false
	}
	properties := map[string]any{}
	for _, flag := range help.Flags {
		name := strings.TrimPrefix(flag.Name, "--")
		if name == "" || name == "json" {
			continue
		}
		prop := map[string]any{"description": flag.Description}
		switch flag.Type {
		case "boolean":
			prop["type"] = "boolean"
			if flag.Default != "" {
				prop["default"] = flag.Default == "true"
			}
		case "number":
			prop["type"] = "number"
		default:
			prop["type"] = "string"
			if flag.Default != "" {
				prop["default"] = flag.Default
			}
		}
		properties[name] = prop
	}
	// 作用域字段是 MCP tools/call 的通用入参；从 Scope 定义生成，不重复手写。
	for _, field := range []struct{ name, description string }{
		{"workspaceId", "工作区 ID（workspace 作用域必需）"},
		{"siteId", "站点 ID（site 作用域必需）"},
	} {
		if _, exists := properties[field.name]; !exists {
			properties[field.name] = map[string]any{
				"type": "integer", "minimum": 1, "description": field.description,
			}
		}
	}
	schema, _ := json.Marshal(map[string]any{
		"type": "object", "properties": properties, "additionalProperties": true,
	})
	return schema, true
}

// NewRegistryWithExtensions 在冻结目录之上追加扩展工具，不修改冻结清单。
func NewRegistryWithExtensions() *ManifestRegistry {
	r := NewRegistry()
	for _, tool := range ExtensionTools() {
		r.add(OperationSpec{
			ID: "mcp." + tool.Operation, Surface: SurfaceMCP, Operation: tool.Operation,
			InputSchema: tool.InputSchema, OutputContract: tool.OutputContract,
			RequiredScope: tool.RequiredScope, RequiresDB: true, Permissions: tool.Permissions,
			SourceCommit: FrozenBaseline().Commit, SourceLocator: tool.SourceLocator,
			MappingStatus: "extended",
		})
	}
	return r
}

// AddBrowserSpecs 在现有目录上追加浏览器桥操作；ID 冲突直接 panic。
// 冻结清单与 NewRegistry() 不受影响，仅桌面装配的目录实例调用。
func (r *ManifestRegistry) AddBrowserSpecs(specs []OperationSpec) {
	for _, spec := range specs {
		r.add(spec)
	}
}
