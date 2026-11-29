package contract_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"mygo-seo/internal/cli"
)

// TestCLIReportsRunExitCode 验证 CLI 报告 exit 与 status 绑定：
// dependency_missing 应非零，--json=true 应正确识别，--fail-on 能收紧门禁。
func TestCLIReportsRunExitCode(t *testing.T) {
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	t.Setenv("MYGO_SEO_DSN", "")
	t.Setenv("SEO_GSC_ACCESS_TOKEN", "")
	t.Setenv("SEO_GA4_ACCESS_TOKEN", "")
	t.Setenv("SEO_GSC_PROPERTY", "")
	t.Setenv("SEO_GA4_PROPERTY", "")

	base := []string{"reports", "run", "quick-wins", "--params", `{"site":"example.com"}`,
		"--workspace-id", "1", "--site-id", "2"}
	var stdout, stderr bytes.Buffer
	code := cli.Run(append(append([]string{}, base...), "--json=true"), &stdout, &stderr)
	if code == 0 {
		t.Fatalf("dependency_missing 不应 exit 0（stderr=%s）", stderr.String())
	}
	var envelope struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &envelope); err != nil || envelope.Status != "dependency_missing" {
		t.Fatalf("--json=true 未输出 JSON 结果: %v / %s", err, stdout.String())
	}

	// static 报告 complete 必须 exit 0。
	stdout.Reset()
	stderr.Reset()
	code = cli.Run([]string{"rules", "--workspace-id", "1", "--site-id", "2", "--json=true"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("complete 应 exit 0，得到 %d（stderr=%s）", code, stderr.String())
	}

	// --fail-on partial：complete 仍 0，dependency_missing 仍按状态非零。
	stdout.Reset()
	stderr.Reset()
	code = cli.Run(append(append([]string{}, base...), "--json", "--fail-on", "partial"), &stdout, &stderr)
	if code == 0 {
		t.Fatalf("--fail-on partial 下 dependency_missing 仍应非零")
	}
}

// TestCLIStdoutStderrSeparation 验证结果只走 stdout，诊断只走 stderr。
func TestCLIStdoutStderrSeparation(t *testing.T) {
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	var stdout, stderr bytes.Buffer
	code := cli.Run([]string{"reports", "run", "quick-wins", "--params", `{"site":123}`, "--json"}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("非法参数应 exit 2，得到 %d", code)
	}
	if !strings.Contains(stdout.String(), `"error"`) {
		t.Errorf("--json 错误信封应走 stdout: %s", stdout.String())
	}
	if strings.TrimSpace(stderr.String()) != "" {
		t.Errorf("--json 模式不应在 stderr 写诊断: %s", stderr.String())
	}
}
