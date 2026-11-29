package contract_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestCLIManagementSurface 逐一验证剩余 CLI 入口都已路由，不再落回 unknown/not_implemented。
func TestCLIManagementSurface(t *testing.T) {
	root := filepath.Clean(filepath.Join("..", ".."))
	verification := readJSON[verificationFile](t, filepath.Join(root, "docs", "reference", "verification.json"))
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	t.Setenv("MYGO_SEO_DSN", "")
	skillsRoot := filepath.Join(root, "..", "..", "seo", ".agents", "skills")
	t.Setenv("MYGO_SEO_SKILLS_ROOT", skillsRoot)

	checked := 0
	for _, record := range verification.Records {
		if record.Surface != "cli" {
			continue
		}
		checked++
		path := strings.TrimPrefix(record.ID, "cli.")
		args := append(strings.Split(path, "."), "--json")
		code, stdout, stderr := runCLI(args...)
		if strings.Contains(stderr, "unknown_command") || strings.Contains(stderr, "not_implemented") {
			t.Fatalf("%s 未路由: code=%d stderr=%s", record.ID, code, stderr)
		}
		if code != 0 && code != 2 && code != 3 {
			t.Fatalf("%s 退出码异常: %d", record.ID, code)
		}
		if strings.TrimSpace(stdout) != "" {
			var payload any
			if err := json.Unmarshal([]byte(stdout), &payload); err != nil {
				t.Fatalf("%s 的 --json 输出不是合法 JSON: %v\n%s", record.ID, err, stdout)
			}
		}
	}
	if checked != 128 {
		t.Fatalf("CLI 帮助入口 = %d，期望 128（说明验证记录已变化，请同步测试）", checked)
	}
}

// TestCLIManagementLocal 验证本地管理命令的真实副作用与 JSON 契约。
func TestCLIManagementLocal(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MYGO_SEO_HOME", home)
	t.Setenv("MYGO_SEO_DSN", "")
	t.Setenv("MYGO_SEO_SKILLS_ROOT", filepath.Join(filepath.Clean(filepath.Join("..", "..")), "..", "..", "seo", ".agents", "skills"))

	code, stdout, stderr := runCLI("telemetry", "enable", "--json")
	if code != 0 {
		t.Fatalf("telemetry enable 失败: %d %s", code, stderr)
	}
	code, stdout, _ = runCLI("telemetry", "status", "--json")
	if code != 0 || !strings.Contains(stdout, `"telemetry": true`) {
		t.Fatalf("telemetry 状态未持久化: %s", stdout)
	}

	code, stdout, _ = runCLI("providers", "connect", "dataforseo",
		"--credential-ref", "env:DFS", "--json")
	if code != 0 || !strings.Contains(stdout, `"connected": true`) {
		t.Fatalf("provider connect 未保存: %s", stdout)
	}
	code, stdout, _ = runCLI("providers", "status", "dataforseo", "--json")
	if !strings.Contains(stdout, `"credentialRef": "env:DFS"`) {
		t.Fatalf("provider 引用未保存: %s", stdout)
	}
	code, stdout, _ = runCLI("providers", "disconnect", "dataforseo", "--json")
	if code != 0 || !strings.Contains(stdout, `"connected": false`) {
		t.Fatalf("provider disconnect 失败: %s", stdout)
	}

	code, stdout, _ = runCLI("site", "new", "example.com", "--json")
	if code != 0 {
		t.Fatalf("site new 失败: %s", stdout)
	}
	if _, err := os.Stat(filepath.Join(home, "sites", "example.com.json")); err != nil {
		t.Fatalf("站点清单未落盘: %v", err)
	}
	code, stdout, _ = runCLI("site", "check", "example.com", "--json")
	if code != 0 || !strings.Contains(stdout, `"onDisk": true`) {
		t.Fatalf("site check 失败: %s", stdout)
	}

	code, stdout, _ = runCLI("feedback", "--message", "local note", "--json")
	if code != 0 {
		t.Fatalf("feedback 失败: %s", stdout)
	}
	if _, err := os.Stat(filepath.Join(home, "feedback.jsonl")); err != nil {
		t.Fatalf("反馈未落盘: %v", err)
	}

	code, stdout, _ = runCLI("lint", "--text", "We delve into this comprehensive tapestry.", "--json")
	if code != 3 || !strings.Contains(stdout, `"hits"`) {
		t.Fatalf("lint 命中应为 partial 并退出 3: %s", stdout)
	}

	code, stdout, _ = runCLI("skill", "list", "--json")
	if code != 0 || !strings.Contains(stdout, "avoid-ai-writing") {
		t.Fatalf("skill list 未列出本地包: %s", stdout)
	}

	if code, _, _ = runCLI("cache", "stats", "--json"); code != 0 {
		t.Fatalf("cache stats 失败")
	}
	if code, _, _ = runCLI("logs", "prune", "--json"); code != 0 {
		t.Fatalf("logs prune 失败")
	}
	if code, _, _ = runCLI("reset", "--json"); code != 2 {
		t.Fatalf("reset 无 --confirm 应拒绝，得到 %d", code)
	}
}
