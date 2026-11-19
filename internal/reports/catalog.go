// Package reports 保存 28 个冻结报告的说明、输入 schema 与执行入口。
package reports

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"sort"
)

// catalog_data.json 由 docs/reference/report-*.json 生成，保留上游描述与输入 schema。
//
//go:embed catalog_data.json
var catalogData []byte

// RelatedReport 是报告关联信息。
type RelatedReport struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

// ReportSpec 是单个报告的冻结说明与契约。
type ReportSpec struct {
	ID             string          `json:"id"`
	Category       string          `json:"category"`
	Name           string          `json:"name"`
	Description    string          `json:"description"`
	UseWhen        []string        `json:"useWhen"`
	AvoidWhen      []string        `json:"avoidWhen"`
	Outcome        string          `json:"outcome"`
	ReadOrder      []string        `json:"readOrder"`
	DoNotClaim     []string        `json:"doNotClaim"`
	Verify         string          `json:"verify"`
	Related        []RelatedReport `json:"related"`
	AgentWorkflow  json.RawMessage `json:"agentWorkflow,omitempty"`
	InputSchema    json.RawMessage `json:"inputSchema"`
	DescribeSHA256 string          `json:"describeSha256"`
	SourceLocator  string          `json:"sourceLocator"`
}

var frozenCatalog = mustLoadCatalog()

func mustLoadCatalog() []ReportSpec {
	var specs []ReportSpec
	if err := json.Unmarshal(catalogData, &specs); err != nil {
		panic(fmt.Sprintf("报告目录解析失败: %v", err))
	}
	if len(specs) != 28 {
		panic(fmt.Sprintf("报告目录应为 28 项，实际 %d", len(specs)))
	}
	seen := make(map[string]bool, len(specs))
	for _, spec := range specs {
		if spec.ID == "" || spec.Category == "" || len(spec.InputSchema) == 0 {
			panic("报告目录存在不完整条目")
		}
		if seen[spec.ID] {
			panic("报告目录存在重复 ID: " + spec.ID)
		}
		seen[spec.ID] = true
	}
	sort.Slice(specs, func(i, j int) bool { return specs[i].ID < specs[j].ID })
	return specs
}

// Catalog 返回报告目录副本。
func Catalog() []ReportSpec {
	out := make([]ReportSpec, len(frozenCatalog))
	copy(out, frozenCatalog)
	return out
}

// Get 按报告 ID 查找。
func Get(id string) (ReportSpec, bool) {
	for _, spec := range frozenCatalog {
		if spec.ID == id {
			return spec, true
		}
	}
	return ReportSpec{}, false
}

// Describe 按报告 ID 返回说明；未知 ID 显式失败。
func Describe(id string) (ReportSpec, error) {
	spec, ok := Get(id)
	if !ok {
		return ReportSpec{}, fmt.Errorf("未知报告: %s", id)
	}
	return spec, nil
}

// Categories 返回冻结的 8 个分类。
func Categories() []string {
	seen := make(map[string]bool)
	var out []string
	for _, spec := range frozenCatalog {
		if !seen[spec.Category] {
			seen[spec.Category] = true
			out = append(out, spec.Category)
		}
	}
	sort.Strings(out)
	return out
}
