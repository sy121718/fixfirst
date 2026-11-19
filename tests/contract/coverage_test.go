package contract_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type coverageManifest struct {
	CLI struct {
		Commands    []string `json:"commands"`
		HelpEntries []struct {
			Path string `json:"path"`
		} `json:"helpEntries"`
	} `json:"cli"`
	Reports []struct {
		ID string `json:"id"`
	} `json:"reports"`
	MCPTools             []string `json:"mcpTools"`
	ReportSections       []string `json:"reportSections"`
	HostedReportSections []string `json:"hostedReportSections"`
	ResearchActions      []string `json:"researchActions"`
	SubmitActions        []string `json:"submitActions"`
	SkillPackages        []string `json:"skillPackages"`
}

type verificationRecord struct {
	ID          string `json:"id"`
	Surface     string `json:"surface"`
	Status      string `json:"status"`
	TestCommand string `json:"testCommand"`
	Evidence    string `json:"evidence"`
	Dependency  string `json:"dependency"`
	LiveResult  string `json:"liveResult"`
}

type verificationFile struct {
	Schema  string               `json:"schema"`
	Commit  string               `json:"commit"`
	Summary map[string]int       `json:"summary"`
	Records []verificationRecord `json:"records"`
}

// TestMatrixCoverage 验证能力矩阵无静默遗漏，且通过声明必须有测试与证据。
// 默认检查结构完整性并报告 planned 数量；设置 MYGO_SEO_REQUIRE_FULL_COVERAGE=1
// 后存在任何 planned 即失败，作为正式发行门禁。
func TestMatrixCoverage(t *testing.T) {
	root := filepath.Clean(filepath.Join("..", ".."))
	manifest := readJSON[coverageManifest](t, filepath.Join(root, "docs", "reference", "contract-manifest.json"))
	verification := readJSON[verificationFile](t, filepath.Join(root, "docs", "reference", "verification.json"))
	if verification.Schema != "mygo-seo/verification/v1" {
		t.Fatalf("验证记录 schema 不符: %q", verification.Schema)
	}

	expected := make(map[string]string)
	for _, entry := range manifest.CLI.HelpEntries {
		expected["cli."+strings.ReplaceAll(entry.Path, " ", ".")] = "cli"
	}
	for _, report := range manifest.Reports {
		expected["report."+report.ID] = "report"
	}
	for _, tool := range manifest.MCPTools {
		expected["mcp."+tool] = "mcp"
	}
	for _, section := range append(append([]string{}, manifest.ReportSections...), manifest.HostedReportSections...) {
		expected["section."+section] = "section"
	}
	for _, action := range manifest.ResearchActions {
		expected["research."+action] = "research"
	}
	for _, action := range manifest.SubmitActions {
		expected["submit."+action] = "submit"
	}
	for _, pkg := range manifest.SkillPackages {
		expected["skill."+pkg] = "skill"
	}
	if len(expected) != 225 {
		t.Fatalf("能力矩阵条目 = %d，期望 225", len(expected))
	}
	if len(verification.Records) != len(expected) {
		t.Fatalf("验证记录 = %d，期望 %d", len(verification.Records), len(expected))
	}

	allowed := map[string]bool{
		"planned": true, "implemented": true, "contract_pass": true,
		"live_pass": true, "live_pending": true, "dependency_missing": true, "failed": true,
	}
	seen := make(map[string]bool, len(verification.Records))
	counts := make(map[string]int)
	for _, record := range verification.Records {
		if seen[record.ID] {
			t.Fatalf("重复验证记录: %s", record.ID)
		}
		seen[record.ID] = true
		wantSurface, ok := expected[record.ID]
		if !ok {
			t.Fatalf("验证记录含未冻结能力: %s", record.ID)
		}
		if record.Surface != wantSurface {
			t.Fatalf("%s 的 surface = %s，期望 %s", record.ID, record.Surface, wantSurface)
		}
		if !allowed[record.Status] {
			t.Fatalf("%s 的状态非法: %q", record.ID, record.Status)
		}
		counts[record.Status]++
		switch record.Status {
		case "implemented", "contract_pass", "live_pass":
			if !strings.Contains(record.TestCommand, "go test") || record.Evidence == "" {
				t.Fatalf("%s 声明 %s 但缺少测试命令或证据", record.ID, record.Status)
			}
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(record.Evidence))); err != nil {
				t.Fatalf("%s 的证据文件不存在: %s", record.ID, record.Evidence)
			}
		}
		if record.Status == "live_pass" && record.LiveResult == "" {
			t.Fatalf("%s 声明 live_pass 但缺少 live 证据", record.ID)
		}
	}
	for id := range expected {
		if !seen[id] {
			t.Fatalf("能力未登记验证记录: %s", id)
		}
	}
	for command := range stringSet(manifest.CLI.Commands) {
		if !seen["cli."+command] {
			t.Fatalf("顶层命令缺少验证记录: %s", command)
		}
	}
	if len(manifest.CLI.Commands) != 59 {
		t.Fatalf("顶层命令 = %d，期望 59", len(manifest.CLI.Commands))
	}

	for status, count := range counts {
		if verification.Summary[status] != count {
			t.Fatalf("状态 %s 汇总 = %d，实际 %d", status, verification.Summary[status], count)
		}
	}
	t.Logf("覆盖汇总: implemented=%d planned=%d dependency_missing=%d live_pending=%d contract_pass=%d live_pass=%d",
		counts["implemented"], counts["planned"], counts["dependency_missing"],
		counts["live_pending"], counts["contract_pass"], counts["live_pass"])

	if os.Getenv("MYGO_SEO_REQUIRE_FULL_COVERAGE") == "1" && counts["planned"] > 0 {
		var planned []string
		for _, record := range verification.Records {
			if record.Status == "planned" {
				planned = append(planned, record.ID)
			}
		}
		preview := planned
		if len(preview) > 20 {
			preview = preview[:20]
		}
		t.Fatalf("严格全量覆盖失败：仍有 %d 项 planned（示例: %s）",
			len(planned), strings.Join(preview, ", "))
	}
}

var _ = json.Marshal
var _ = fmt.Sprintf
