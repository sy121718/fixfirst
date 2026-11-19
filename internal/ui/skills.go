package ui

import (
	"context"

	"github.com/egoist/mygo/ui"
)

// Skill 是一个 Skill 包的状态。Skills 与知识库是两个独立概念：
// Skill 是可执行的工具绑定包，知识库是可检索的资料。
type Skill struct {
	Name         string
	Version      string
	Enabled      bool
	Scope        string
	Dependencies []string
	IndexState   string
}

// renderSkillsCenter 绘制 Skills 面板：版本、启用范围、依赖与索引状态。
func renderSkillsCenter(c *ui.Context, s *Shell) {
	t := c.Theme()
	ui.Text(c, "Skills").FontSize(17).Bold()
	ui.Text(c, "Skills 是可执行工具绑定包，与知识库资料分开管理。").
		FontSize(12).TextColor(t.TextMuted)
	if s.dep.Skills == nil {
		renderStatus(c, t, StatusDependencyMissing, "Skills 数据源未接入")
		return
	}
	skills, status, err := s.dep.Skills.ListSkills(context.Background())
	status = normalizeStatus(status, err, len(skills))
	switch status {
	case StatusError:
		renderStatus(c, t, status, "Skills 加载失败："+errText(err))
		return
	case StatusEmpty:
		renderStatus(c, t, status, "没有已安装的 Skills")
		return
	case StatusDependencyMissing:
		renderStatus(c, t, status, "Skills 依赖缺失")
		return
	}
	for _, skill := range skills {
		renderSkillRow(c, t, skill)
	}
}

func renderSkillRow(c *ui.Context, t *ui.Theme, skill Skill) {
	ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).
		Padding(8, 10).Radius(6).Background(t.Surface).Children(func() {
		ui.Text(c, skill.Name).Bold()
		ui.Badge(c, "v"+orUnknown(skill.Version))
		if skill.Enabled {
			ui.Badge(c, "已启用").TextColor(t.Success)
		} else {
			ui.Badge(c, "已停用").TextColor(t.TextMuted)
		}
		ui.Text(c, "范围："+orUnknown(skill.Scope)).TextColor(t.TextMuted)
		if len(skill.Dependencies) > 0 {
			ui.Text(c, "依赖："+joinStrings(skill.Dependencies, ", ")).TextColor(t.TextMuted)
		}
		ui.Spacer(c)
		ui.Text(c, "索引："+orUnknown(skill.IndexState)).TextColor(t.TextMuted)
	})
}
