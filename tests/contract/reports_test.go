package contract_test

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/reports"
)

// TestReportSchemaCatalog 校验 28 个报告的说明、schema 与参数校验子集。
func TestReportSchemaCatalog(t *testing.T) {
	root := filepath.Clean(filepath.Join("..", ".."))
	baseline := readJSON[baselineFile](t, filepath.Join(root, "docs", "reference", "baseline.json"))

	specs := reports.Catalog()
	if len(specs) != 28 {
		t.Fatalf("报告目录 = %d，期望 28", len(specs))
	}
	if !equalStringSets(reportSpecIDs(specs), baseline.ReportIDs) {
		t.Fatalf("报告目录与 baseline 不一致")
	}
	categories := reports.Categories()
	if len(categories) != 8 {
		t.Fatalf("报告分类 = %d，期望 8", len(categories))
	}
	for _, spec := range specs {
		if len(spec.DescribeSHA256) != 64 {
			t.Errorf("%s 缺少 describe 哈希", spec.ID)
		}
		if !strings.HasPrefix(spec.SourceLocator, "docs/reference/report-") {
			t.Errorf("%s 的来源定位不符: %s", spec.ID, spec.SourceLocator)
		}
		var schema map[string]any
		if err := json.Unmarshal(spec.InputSchema, &schema); err != nil {
			t.Errorf("%s 的输入 schema 不是合法 JSON: %v", spec.ID, err)
			continue
		}
		if schema["type"] != "object" {
			t.Errorf("%s 的输入 schema 必须是 object", spec.ID)
		}
	}

	quickWins, ok := reports.Get("quick-wins")
	if !ok {
		t.Fatalf("缺少 quick-wins 报告")
	}
	if err := reports.ValidateParams(quickWins, json.RawMessage(`{"site":"example.com","days":28}`)); err != nil {
		t.Fatalf("合法参数被拒绝: %v", err)
	}
	for name, params := range map[string]string{
		"缺少 site":  `{}`,
		"未知字段":     `{"site":"example.com","bogus":1}`,
		"days 超上限": `{"site":"example.com","days":549}`,
		"类型错误":     `{"site":123}`,
	} {
		if err := reports.ValidateParams(quickWins, json.RawMessage(params)); err == nil {
			t.Errorf("%s 应被拒绝", name)
		}
	}

	aiReferrals, ok := reports.Get("ai-referrals")
	if !ok {
		t.Fatalf("缺少 ai-referrals 报告")
	}
	if err := reports.ValidateParams(aiReferrals,
		json.RawMessage(`{"property":"properties/123","startDate":"2026-11-01"}`)); err != nil {
		t.Fatalf("AI 报告日期参数被拒绝: %v", err)
	}
	if err := reports.ValidateParams(aiReferrals,
		json.RawMessage(`{"property":"properties/123","startDate":"today"}`)); err != nil {
		t.Fatalf("AI 报告相对日期被拒绝: %v", err)
	}
	if err := reports.ValidateParams(aiReferrals,
		json.RawMessage(`{"property":"properties/123","startDate":"not-a-date"}`)); err == nil {
		t.Fatalf("非法日期应被拒绝")
	}

	runner := reports.NewRunner()
	scope := contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 2}
	if _, err := runner.Run(t.Context(), scope, "no-such-report", nil); err == nil {
		t.Fatalf("未知报告应失败")
	}
	if _, err := runner.Run(t.Context(), scope, "quick-wins", json.RawMessage(`{"site":"x"}`)); err == nil {
		t.Fatalf("未实现的报告应显式返回 not_implemented")
	}
}

func reportSpecIDs(specs []reports.ReportSpec) []string {
	out := make([]string, 0, len(specs))
	for _, spec := range specs {
		out = append(out, spec.ID)
	}
	return out
}
