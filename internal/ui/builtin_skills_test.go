package ui

import (
	"os"
	"path/filepath"
	"testing"

	"mygo-seo/internal/skills/native"
)

// 新机器没有旧仓库的 Skills 目录时，内置清单仍应完整可用。
func TestBuiltinSkillsDoNotDependOnLocalDirectory(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("MYGO_SEO_SKILLS_ROOT", filepath.Join(t.TempDir(), "missing"))

	skills, status, err := LiveSkillSource{}.ListSkills(t.Context())
	if err != nil || status != StatusReady {
		t.Fatalf("内置 Skills 读取失败：%v %v", status, err)
	}
	if len(skills) != len(native.SkillPackages) {
		t.Fatalf("内置条目数 %d，期望 %d", len(skills), len(native.SkillPackages))
	}
	enabled := 0
	for _, skill := range skills {
		if skill.Scope != "内置" || skill.Path != "" {
			t.Errorf("不应指向本机目录：%+v", skill)
		}
		if skill.Description == "" {
			t.Errorf("内置条目缺少说明：%s", skill.Name)
		}
		if skill.Enabled {
			enabled++
		} else if !deferredSkills[skill.Name] {
			t.Errorf("可用的原生 Skill 不应停用：%s", skill.Name)
		}
	}
	if enabled != 15 || enabled+len(deferredSkills) != len(native.SkillPackages) {
		t.Fatalf("启用数 %d 与冻结清单不一致", enabled)
	}
}

// 本机目录只做开发覆盖：同名覆盖内置条目，额外包保留，不重复计数。
func TestLocalSkillsOverrideWithoutDuplicates(t *testing.T) {
	root := t.TempDir()
	writeSkill := func(name, body string) {
		t.Helper()
		dir := filepath.Join(root, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: "+name+"\n---\n"+body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeSkill("seo", "本机覆盖说明")
	writeSkill("custom-local", "本机额外说明")
	t.Setenv("MYGO_SEO_SKILLS_ROOT", root)

	skills, status, err := LiveSkillSource{}.ListSkills(t.Context())
	if err != nil || status != StatusReady {
		t.Fatalf("读取失败：%v %v", status, err)
	}
	if len(skills) != len(native.SkillPackages)+1 {
		t.Fatalf("本机覆盖或额外包计数错误：%d", len(skills))
	}
	seen := map[string]bool{}
	for _, skill := range skills {
		if seen[skill.Name] {
			t.Fatalf("重复条目：%s", skill.Name)
		}
		seen[skill.Name] = true
		switch skill.Name {
		case "seo":
			if skill.Scope != "本机" || skill.Description != "本机覆盖说明" || len(skill.Version) != 8 {
				t.Errorf("同名条目未被本机覆盖：%+v", skill)
			}
		case "custom-local":
			if skill.Scope != "本机" || !skill.Enabled {
				t.Errorf("额外本机条目状态错误：%+v", skill)
			}
		case "pagespeed-audit":
			if skill.Scope != "内置" {
				t.Errorf("未覆盖的内置条目被改动：%+v", skill)
			}
		}
	}
}
