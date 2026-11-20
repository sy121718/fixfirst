package ui

import (
	"sync"

	"mygo-seo/internal/skills/native"
)

// builtinSkillVersion 是内置 Skill 条目的展示版本；本机目录中的包会用内容 hash 覆盖。
const builtinSkillVersion = "1.0"

// builtinSkillDescriptions 是随程序发行的 Skill 摘要，内容只描述能力；
// 是否可执行仍以原生工作流是否注册为准，不把说明当完成状态。
var builtinSkillDescriptions = map[string]string{
	"seo":                    "站点 SEO 总览与诊断入口，汇总搜索表现、索引和页面问题。",
	"seo-daily-monitoring":   "日常监控：快速收益、索引覆盖、搜索表现与内容刷新优先级。",
	"seo-site-onboarding":    "新站接入检查，建立首轮搜索表现与索引基线。",
	"wp-gsc-seo":             "WordPress 与 Search Console 联动检查及内容优化。",
	"content-writer":         "按规范快照写作，并做本地确定性校验。",
	"content-auditor":        "独立审核内容，输出可回看的审核记录。",
	"keyword-research":       "关键词指标、机会与优先级研究。",
	"serp-analysis":          "SERP 结果与竞品占位分析。",
	"competitor-analysis":    "竞品自然搜索表现对比。",
	"content-gap-analysis":   "基于 SERP 重叠识别内容缺口。",
	"on-page-seo-checker":    "页面 SEO 检查与改进机会。",
	"geo":                    "生成式引擎可见性：AI 回答提及与跨周趋势。",
	"geo-content-optimizer":  "面向 AI 回答的内容优化与复核。",
	"pagespeed-audit":        "PageSpeed / Lighthouse 性能体检。",
	"avoid-ai-writing":       "AI 写作模式检测与评分。",
	"semrush":                "Semrush 数据接入；需要账号或 API 凭据，本版本未接入原生工作流。",
	"relay-image-generation": "通过图片中继生成配图；需要端点凭据，本版本未接入原生工作流。",
	"namecheap-dns":          "Namecheap DNS 操作；需要凭据，本版本未接入原生工作流。",
	"alidns-dns":             "阿里云 DNS 操作；需要凭据，本版本未接入原生工作流。",
}

// builtinImplemented 返回本版本已注册原生工作流的 Skill 集合。
// 只读取冻结的工厂登记，不执行任何工作流，也不读取本机目录。
var builtinImplemented = sync.OnceValue(func() map[string]bool {
	implemented := make(map[string]bool)
	for _, workflow := range native.NewRegistry(native.Deps{}).Workflows() {
		implemented[workflow.Skill] = true
	}
	return implemented
})

// builtinSkills 返回随程序内置的 Skill 条目，任何机器上都应可用。
func builtinSkills() []Skill {
	implemented := builtinImplemented()
	skills := make([]Skill, 0, len(native.SkillPackages))
	for _, name := range native.SkillPackages {
		skill := Skill{
			Name:        name,
			Version:     builtinSkillVersion,
			Scope:       "内置",
			Description: builtinSkillDescriptions[name],
			IndexState:  "native",
		}
		switch {
		case deferredSkills[name]:
			skill.Enabled = false
			skill.Dependencies = deferredDependency(name)
			skill.IndexState = "未接入"
		case !implemented[name]:
			skill.Enabled = false
			skill.Dependencies = []string{"原生工作流未接入"}
			skill.IndexState = "未接入"
		default:
			skill.Enabled = true
		}
		skills = append(skills, skill)
	}
	return skills
}
