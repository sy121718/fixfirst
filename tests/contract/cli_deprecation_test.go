package contract_test

import (
	"strings"
	"testing"

	"mygo-seo/internal/contracts"
)

// TestCLIDeprecationWarning 验证弃用命令在执行时打印冻结提示，但不改变执行行为与 stdout 结果。
func TestCLIDeprecationWarning(t *testing.T) {
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	t.Setenv("MYGO_SEO_DSN", "")
	registry := contracts.NewRegistry()
	spec, ok := registry.Lookup("cli.quick-wins")
	if !ok || !spec.Deprecated || spec.Migration == "" {
		t.Fatal("quick-wins 应为带迁移说明的弃用命令")
	}

	code, stdout, stderr := runCLI("quick-wins", "--site", "example.com",
		"--workspace-id", "1", "--site-id", "2", "--json")
	if code != 3 {
		t.Fatalf("弃用命令的依赖缺失应按状态退出 3，退出码 = %d，stderr=%s", code, stderr)
	}
	if !strings.Contains(stderr, spec.Migration) {
		t.Fatalf("stderr 缺少弃用提示 %q，得到 %q", spec.Migration, stderr)
	}
	if !strings.Contains(stdout, `"status"`) {
		t.Fatalf("stdout 应保留结果 JSON: %s", stdout)
	}
}

// TestCLIDeprecationNoFalsePositive 验证报告 ID 中不存在的弃用命令名不触发警告。
func TestCLIDeprecationNoFalsePositive(t *testing.T) {
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	_, _, stderr := runCLI("version", "--json")
	if strings.Contains(stderr, "stops working in 1.0.0") {
		t.Fatalf("非弃用命令不应有警告: %s", stderr)
	}
}
