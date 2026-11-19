package dshteam

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestLocalStatusOnlyReadsInstallerManifest(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("仅核实了 Linux 标准发行包布局")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", t.TempDir())
	t.Setenv("DSH_HOME", t.TempDir())
	pkg := filepath.Join(home, ".dsh/vendor/dsh-cli/node_modules/@deepseek-ai/dsh")
	if err := os.MkdirAll(pkg, 0700); err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		s := LocalStatus()
		if s.Available || s.Version != want || !strings.Contains(s.Description, "契约") || !strings.Contains(s.Description, "隔离") {
			t.Fatalf("状态异常：%+v", s)
		}
	}
	check("")
	manifest := filepath.Join(pkg, "package.json")
	for _, tc := range []struct{ name, version, want string }{
		{"@deepseek-ai/dsh", "0.1.5-rc.2", "0.1.5-rc.2"},
		{"@deepseek-ai/dsh", "0.2.2-rc.4", "0.2.2-rc.4"},
		{"@deepseek-ai/dsh", "9.9.9", "9.9.9"},
		{"@deepseek-ai/dsh-agent-team", "0.2.2-rc.4", ""},
		{"@deepseek-ai/dsh", "untrusted-version", ""},
	} {
		if err := os.WriteFile(manifest, []byte(`{"name":"`+tc.name+`","version":"`+tc.version+`","bin":{"dsh":"lib/bin.js"}}`), 0600); err != nil {
			t.Fatal(err)
		}
		check(tc.want)
	}
	for _, bad := range []string{
		`{"name":"@deepseek-ai/dsh","version":"9.9.9","bin":{"dsh":"../../other"}}`,
		`{"name":"@deepseek-ai/dsh","version":"9.9.9","version":"0.2.2-rc.4","bin":{"dsh":"lib/bin.js"}}`,
		`{"name":"@deepseek-ai/dsh","version":"9.9.9","bin":{"dsh":"lib/bin.js"}}` + strings.Repeat(" ", 1<<16),
	} {
		if err := os.WriteFile(manifest, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		check("")
	}
	// 即使链接目标也是一份貌似正确的清单，也不得跟出发行包目录。
	other := filepath.Join(t.TempDir(), "package.json")
	if err := os.WriteFile(other, []byte(`{"name":"@deepseek-ai/dsh","version":"9.9.9","bin":{"dsh":"lib/bin.js"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(manifest); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, manifest); err != nil {
		t.Fatal(err)
	}
	check("")
}
