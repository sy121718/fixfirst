package contract_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"mygo-seo/internal/cli"
)

func runCLI(args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := cli.Run(args, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

// TestCLIJSON 冻结 reports list/describe/run 的 JSON 形状与错误信封。
func TestCLIJSON(t *testing.T) {
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	t.Setenv("MYGO_SEO_DSN", "")
	t.Setenv("SEO_GSC_ACCESS_TOKEN", "")
	t.Setenv("SEO_GA4_ACCESS_TOKEN", "")
	t.Setenv("SEO_GSC_PROPERTY", "")
	t.Setenv("SEO_GA4_PROPERTY", "")
	code, stdout, stderr := runCLI("reports", "list", "--json")
	if code != 0 {
		t.Fatalf("reports list 退出码 = %d，stderr=%s", code, stderr)
	}
	var list struct {
		Categories []string `json:"categories"`
		Reports    []struct {
			ID          string `json:"id"`
			Category    string `json:"category"`
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"reports"`
	}
	if err := json.Unmarshal([]byte(stdout), &list); err != nil {
		t.Fatalf("reports list JSON 非法: %v\n%s", err, stdout)
	}
	if len(list.Categories) != 8 {
		t.Fatalf("categories = %d，期望 8", len(list.Categories))
	}
	if len(list.Reports) != 28 {
		t.Fatalf("reports = %d，期望 28", len(list.Reports))
	}
	if list.Reports[0].ID != "ai-referrals" {
		t.Fatalf("首个报告 = %s，期望 ai-referrals", list.Reports[0].ID)
	}
	var rawList map[string]any
	if err := json.Unmarshal([]byte(stdout), &rawList); err != nil {
		t.Fatalf("解析 list 失败: %v", err)
	}
	first := rawList["reports"].([]any)[0].(map[string]any)
	if _, exists := first["useWhen"]; exists {
		t.Fatalf("list 不应包含完整 guidance")
	}

	code, stdout, stderr = runCLI("reports", "describe", "quick-wins", "--json")
	if code != 0 {
		t.Fatalf("reports describe 退出码 = %d，stderr=%s", code, stderr)
	}
	var describe struct {
		Report map[string]any `json:"report"`
	}
	if err := json.Unmarshal([]byte(stdout), &describe); err != nil {
		t.Fatalf("reports describe JSON 非法: %v", err)
	}
	if describe.Report["id"] != "quick-wins" {
		t.Fatalf("describe ID = %v", describe.Report["id"])
	}
	for _, key := range []string{"useWhen", "avoidWhen", "outcome", "readOrder", "doNotClaim", "verify", "related", "inputSchema"} {
		if _, exists := describe.Report[key]; !exists {
			t.Errorf("describe 缺少字段 %s", key)
		}
	}
	for _, internal := range []string{"describeSha256", "sourceLocator"} {
		if _, exists := describe.Report[internal]; exists {
			t.Errorf("describe 不应输出内部字段 %s", internal)
		}
	}

	code, stdout, _ = runCLI("reports", "run", "quick-wins",
		"--params", `{"site":"example.com"}`, "--json")
	if code != 2 {
		t.Fatalf("缺少站点作用域应退出 2，得到 %d", code)
	}
	var failure struct {
		OK    bool `json:"ok"`
		Error struct {
			Code      string `json:"code"`
			Message   string `json:"message"`
			Retryable bool   `json:"retryable"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(stdout), &failure); err != nil {
		t.Fatalf("错误信封不是合法 JSON: %v\n%s", err, stdout)
	}
	if failure.OK || failure.Error.Code != "SCOPE_REQUIRED" {
		t.Fatalf("作用域错误信封不符: %+v", failure)
	}

	code, stdout, stderr = runCLI("reports", "run", "quick-wins",
		"--params", `{"site":"example.com"}`,
		"--workspace-id", "1", "--site-id", "2", "--json")
	if code != 0 {
		t.Fatalf("报告执行应成功返回依赖状态，得到 %d（stderr=%s）", code, stderr)
	}
	var result struct {
		Status   string   `json:"status"`
		Warnings []string `json:"warnings"`
	}
	if err := json.Unmarshal([]byte(stdout), &result); err != nil {
		t.Fatalf("报告结果不是合法 JSON: %v\n%s", err, stdout)
	}
	if result.Status != "dependency_missing" || len(result.Warnings) == 0 {
		t.Fatalf("未注入数据依赖时应显式 dependency_missing: %+v", result)
	}

	code, stdout, stderr = runCLI("report", "--section", "quick-wins", "--site", "example.com",
		"--workspace-id", "1", "--site-id", "2", "--json")
	if code != 0 {
		t.Fatalf("主报告 section 应成功返回依赖状态，得到 %d（stderr=%s）", code, stderr)
	}
	if err := json.Unmarshal([]byte(stdout), &result); err != nil {
		t.Fatalf("主报告结果不是合法 JSON: %v\n%s", err, stdout)
	}
	if result.Status != "dependency_missing" {
		t.Fatalf("主报告无依赖时应 dependency_missing: %+v", result)
	}

	code, stdout, _ = runCLI("reports", "run", "quick-wins",
		"--params", `{"site":123}`, "--json")
	if code != 2 {
		t.Fatalf("非法参数应退出 2，得到 %d", code)
	}
	if err := json.Unmarshal([]byte(stdout), &failure); err != nil || failure.Error.Code != "INVALID_INPUT" {
		t.Fatalf("非法参数错误信封不符: %v / %+v", err, failure)
	}

	code, stdout, stderr = runCLI("quick-wins", "--site", "example.com",
		"--workspace-id", "1", "--site-id", "2", "--json")
	if code != 0 {
		t.Fatalf("报告快捷命令应路由成功，得到 %d（stderr=%s）", code, stderr)
	}
	if err := json.Unmarshal([]byte(stdout), &result); err != nil || result.Status != "dependency_missing" {
		t.Fatalf("快捷命令缺数据依赖时应 dependency_missing: %v / %+v", err, result)
	}
	code, stdout, stderr = runCLI("rules",
		"--workspace-id", "1", "--site-id", "2", "--json")
	if code != 0 {
		t.Fatalf("静态规则报告应成功，得到 %d（stderr=%s）", code, stderr)
	}
	var staticResult struct {
		Status string          `json:"status"`
		Data   json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal([]byte(stdout), &staticResult); err != nil ||
		staticResult.Status != "complete" || len(staticResult.Data) == 0 {
		t.Fatalf("静态规则报告结果不符: %v / %+v", err, staticResult)
	}

	code, _, stderr = runCLI("no-such-command")
	if code != 2 || !strings.Contains(stderr, "unknown_command") {
		t.Fatalf("未知命令行为不符: code=%d stderr=%s", code, stderr)
	}

	code, stdout, stderr = runCLI("version", "--json")
	if code != 0 || !strings.Contains(stdout, `"product": "mygo-seo"`) {
		t.Fatalf("version 输出不符: code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
}
