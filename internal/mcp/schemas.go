package mcp

import (
	"encoding/json"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/reports"
)

// toolInputSchema 生成单个工具的 inputSchema：
// 优先取 contracts 冻结清单里对应 CLI 帮助的参数定义；报告型工具取报告的冻结 schema。
func toolInputSchema(tool string) json.RawMessage {
	if schema, ok := mappedReportSchema(tool); ok {
		return schema
	}
	if schema, ok := contracts.ToolSchemaFromHelp(tool); ok {
		return schema
	}
	for _, ext := range contracts.ExtensionTools() {
		if ext.Operation == tool {
			return ext.InputSchema
		}
	}
	return json.RawMessage(`{"type":"object","additionalProperties":true}`)
}

// mappedReportSchema 把报告型工具映射到其冻结报告输入 schema；
// 统一注入 site 作用域字段由 prepareToolCall 剥离，不暴露给调用方。
func mappedReportSchema(tool string) (json.RawMessage, bool) {
	reportID := map[string]string{
		"seo_next":               "search-performance-overview",
		"seo_compare":            "segment-impact",
		"seo_index":              "index-coverage",
		"seo_crawl":              "site-crawl",
		"seo_internal_links":     "internal-links",
		"seo_page":               "audit-page",
		"seo_striking_distance":  "striking-distance",
		"seo_cannibalization":    "cannibalisation",
		"seo_core_update_impact": "update-correlation",
	}[tool]
	if reportID == "" {
		return nil, false
	}
	spec, ok := reports.Get(reportID)
	if !ok {
		return nil, false
	}
	return spec.InputSchema, true
}
