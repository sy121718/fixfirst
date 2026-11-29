package skills_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mygo-seo/internal/skills"
)

// ListLocalPackages 必须走 Loader 的路径防护与 manifest 校验，
// 拒绝符号链接越界、缺 SKILL.md 与包名不一致的包，且 hash 反映内容变化。
func TestListLocalPackagesUsesLoaderGuards(t *testing.T) {
	root := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		dir := filepath.Join(root, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("good-a", "---\nname: good-a\ndescription: 正常包\nversion: 1.2.3\n---\n正文说明\n")
	write("bad-name", "---\nname: mismatch\n---\n正文\n")
	if err := os.MkdirAll(filepath.Join(root, "no-manifest"), 0o755); err != nil {
		t.Fatal(err)
	}
	// 外部文件通过符号链接进入包内，必须被路径防护拒绝。
	outside := filepath.Join(t.TempDir(), "SKILL.md")
	if err := os.WriteFile(outside, []byte("---\nname: escape\n---\n外部内容\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	escapeDir := filepath.Join(root, "escape")
	if err := os.MkdirAll(escapeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(escapeDir, "SKILL.md")); err != nil {
		t.Fatal(err)
	}

	entries, err := skills.ListLocalPackages(root)
	if err != nil {
		t.Fatalf("列出本地包失败: %v", err)
	}
	if len(entries) != 1 || entries[0].Name != "good-a" {
		t.Fatalf("非法包未被过滤: %+v", entries)
	}
	if entries[0].Version != "1.2.3" || entries[0].Description != "正常包" {
		t.Fatalf("manifest 未生效: %+v", entries[0])
	}
	if len(entries[0].Hash) != 64 || !strings.HasPrefix(entries[0].SKILL, "正文说明") {
		t.Fatalf("快照信息不完整: %+v", entries[0])
	}

	// 内容变化必须反映到包 hash。
	write("good-a", "---\nname: good-a\ndescription: 正常包\nversion: 1.2.3\n---\n正文变化\n")
	changed, err := skills.ListLocalPackages(root)
	if err != nil || len(changed) != 1 || changed[0].Hash == entries[0].Hash {
		t.Fatalf("内容变化未反映到 hash: %+v (%v)", changed, err)
	}
}
