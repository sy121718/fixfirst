package skills

import (
	"os"
	"path/filepath"
	"strings"
)

// LocalPackage 是本地 Skill 包经校验后的展示信息。
// Package 保留经 Loader 校验的包引用，供角色按需读文件。
type LocalPackage struct {
	Package SkillPackage
	// Name 是经 manifest 校验的包名（与目录名一致）。
	Name string
	// Version 是 manifest 版本号；为空时回退为包 hash 前 8 位。
	Version string
	// Description 是 manifest 说明，缺省取正文首行。
	Description string
	// Hash 是 Load + Snapshot 计算出的包内容 hash。
	Hash string
	// SKILL 是去掉前置元数据后的正文。
	SKILL string
	// Path 是包根目录绝对路径。
	Path string
}

// ListLocalPackages 通过 Loader 逐个加载本地 Skill 包，并生成 Snapshot。
//
// 这是 UI 技能展示的安全接点：ui.LiveSkillSource.localSkills 原本直接用
// os.ReadFile(SKILL.md)，绕过路径防护、manifest 校验与 hash；阶段 4 处理 UI 主题时
// 应把该调用替换为本函数，不得再自建读取路径。非法包被跳过，不以原始内容展示。
func ListLocalPackages(root string) ([]LocalPackage, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	loader := NewLoader()
	var out []LocalPackage
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		pkg, loadErr := loader.Load(filepath.Join(root, entry.Name()))
		if loadErr != nil {
			continue
		}
		snapshot := TakeSnapshot(pkg)
		version := snapshot.Version
		if version == "" {
			version = snapshot.Hash[:8]
		}
		description := pkg.Manifest.Description
		if description == "" {
			description = firstLine(pkg.SKILL)
		}
		out = append(out, LocalPackage{
			Package:     pkg,
			Name:        snapshot.Name,
			Version:     version,
			Description: description,
			Hash:        snapshot.Hash,
			SKILL:       pkg.SKILL,
			Path:        pkg.Root,
		})
	}
	return out, nil
}

// firstLine 取正文首个非空非标题行，作为缺省说明。
func firstLine(body string) string {
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "```") {
			continue
		}
		runes := []rune(line)
		if len(runes) > 160 {
			return string(runes[:160]) + "…"
		}
		return line
	}
	return ""
}
