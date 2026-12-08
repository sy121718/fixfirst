package ui

import (
	"context"
	"sort"
	"time"

	"github.com/egoist/mygo/ui"
)

// Skill 是一个 Skill 包的状态。Skills 与知识库是两个独立概念：
// Skill 是可执行的工具绑定包，知识库是可检索的资料。
type Skill struct {
	Name         string
	Version      string
	Enabled      bool
	Scope        string
	Description  string
	Path         string
	Dependencies []string
	IndexState   string
}

// skillWorkflowNotes 是文档中冻结的原生流程链，只作说明，不代表本机一定能执行。
var skillWorkflowNotes = map[string]string{
	"seo":                   "skill.seo",
	"seo-daily-monitoring":  "quick-wins → index-coverage → search-performance-overview → refresh-priorities",
	"seo-site-onboarding":   "setup-check → index-coverage → search-performance-overview",
	"wp-gsc-seo":            "content-optimization → skill.wp-gsc-seo",
	"content-writer":        "run 初始化 → 写作 → 确定性校验",
	"content-auditor":       "独立审计 → editorial-review.json",
	"keyword-research":      "keyword_metrics / 关键词建议 → 关键词竞品（基于 SERP） → skill.keyword-research",
	"serp-analysis":         "serp → skill.serp-analysis",
	"competitor-analysis":   "competitors → skill.competitor-analysis",
	"content-gap-analysis":  "serp_overlap → skill.content-gap-analysis",
	"on-page-seo-checker":   "audit-page → page-opportunities → skill.on-page-seo-checker",
	"geo":                   "ai_answers → mentions → 周汇总与跨周趋势",
	"geo-content-optimizer": "content-optimization → ai_answers → skill.geo-content-optimizer",
	"pagespeed-audit":       "performance-audit → skill.pagespeed-audit",
	"avoid-ai-writing":      "本地模式检测与评分",
}

// renderSkillsCenter 绘制 Skills 面板：启用数、版本、范围与索引状态。
func renderSkillsCenter(c *ui.Context, s *Shell) {
	t := c.Theme()
	if s.dep.Skills == nil {
		emptyState(c, t, StatusDependencyMissing, "Skills 来源未接入",
			"无法读取本机安装的 Skill 包。", nil)
		return
	}
	// 读取放到后台：首帧只做有界等待，慢磁盘不会冻结窗口；
	// 无快照时显示加载态，有旧值先展示旧值并提示正在刷新。
	snapshot := s.skillsCache.load(time.Now(), func() ([]Skill, LoadStatus, error) {
		return s.dep.Skills.ListSkills(context.Background())
	}, c.Invalidate)
	if !snapshot.HasValue {
		if snapshot.Status == StatusError && snapshot.Err != nil {
			emptyState(c, t, StatusError, "Skills 加载失败", errText(snapshot.Err), nil)
			return
		}
		emptyState(c, t, StatusLoading, "正在读取本机 Skills",
			"首次读取需要扫描本机 Skill 目录，完成后自动刷新。", nil)
		return
	}
	if snapshot.Stale {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Badge(c, "刷新中").TextColor(t.TextMuted)
			ui.Text(c, "以下为上次读取的 Skills 快照，正在后台刷新。").FontSize(12).TextColor(t.TextMuted)
		})
	}
	skills, status, err := snapshot.Value, snapshot.Status, snapshot.Err
	status = normalizeStatus(status, err, len(skills))
	switch status {
	case StatusError:
		emptyState(c, t, status, "Skills 加载失败", errText(err), nil)
		return
	case StatusEmpty:
		emptyState(c, t, status, "没有已安装的 Skills",
			"本机 Skills 目录为空，或尚未同步。", nil)
		return
	case StatusDependencyMissing:
		emptyState(c, t, status, "Skills 依赖缺失",
			"未找到本机 Skills 目录。", nil)
		return
	}

	enabled := 0
	for _, skill := range skills {
		if skill.Enabled {
			enabled++
		}
	}
	// 已启用的包排在前面，停用的集中放在末尾，便于快速判断可用能力。
	sorted := append([]Skill(nil), skills...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Enabled != sorted[j].Enabled {
			return sorted[i].Enabled
		}
		return sorted[i].Name < sorted[j].Name
	})
	ui.Textf(c, "%d 个包 · %d 已启用 · %d 停用", len(skills), enabled, len(skills)-enabled).
		FontSize(12).TextColor(t.TextMuted)
	ui.Grid(c).Columns(gridColumns(c, 2)).Gap(10).Children(func() {
		for _, skill := range sorted {
			renderSkillCard(c, t, skill)
		}
	})
}

func renderSkillCard(c *ui.Context, t *ui.Theme, skill Skill) {
	ui.Column(c).FillWidth().Gap(6).Padding(14, 16).Radius(12).
		Background(cardColor(t)).Border(1, hairlineColor(t).Alpha(0.55)).
		Shadow(0, 1, 3, 0, cardShadow(t)).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, skill.Name).FontSize(14).FontWeight(600).Grow(1).MinWidth(0).SingleLine()
			if skill.Enabled {
				tintedBadge(c, "启用", t.Success)
			} else {
				tintedBadge(c, "停用", t.TextMuted)
			}
		})
		ui.Text(c, orUnknown(skill.Version)+" · "+orUnknown(skill.Scope)).
			FontSize(11).TextColor(t.TextMuted)
		if skill.Description != "" {
			ui.Text(c, skill.Description).FontSize(12).TextColor(t.TextMuted).MaxLines(3)
		}
		if flow := skillWorkflowNotes[skill.Name]; flow != "" {
			ui.Text(c, "流程："+flow).FontSize(10).TextColor(t.TextMuted).MaxLines(2)
		}
		ui.Text(c, "索引："+orUnknown(skill.IndexState)).FontSize(11).TextColor(t.TextMuted)
		if len(skill.Dependencies) > 0 {
			ui.Text(c, "依赖："+joinStrings(skill.Dependencies, ", ")).
				FontSize(11).TextColor(t.Warning)
		}
	})
}
