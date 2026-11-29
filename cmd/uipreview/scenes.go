package main

import (
	"fmt"
	"os"

	"github.com/egoist/mygo/ui"

	appui "mygo-seo/internal/ui"
)

func renderPreviews(dir string, deps appui.Deps, runID string) error {
	scenes := []struct {
		name string
		run  func(*preview)
	}{
		{"知识库", knowledgePreviews}, {"站点选择", sitePreviews}, {"主题", themePreviews},
		{"工作台", workspacePreviews}, {"设置", settingsPreviews}, {"单站工作区", singleSitePreviews},
		{"波动拆解", contributionPreviews}, {"改动回看", changeReviewPreviews},
		{"AI 工作台", func(p *preview) { teamPreviews(p, runID) }},
		{"研究数据", researchPreviews},
	}
	// 指定单个场景时跳过其余场景与失败态，便于复核单个页面而不覆盖已有截图。
	only := os.Getenv("MYGO_SEO_PREVIEW_SCENE")
	for _, scene := range scenes {
		if only != "" && only != scene.name {
			continue
		}
		p := newPreview(dir, appui.NewShell(deps).Render)
		p.wait("点击次数") // 等待首次站点读取与概览加载，而不是直接设置当前页或数据。
		scene.run(p)
		if p.err != nil {
			return fmt.Errorf("%s：%w", scene.name, p.err)
		}
	}
	if only != "" {
		return nil
	}
	p := newPreview(dir, appui.NewShell(appui.Deps{Sites: failingSites{}, Overview: overviewFake{}}).Render)
	p.shot("error", "无法连接 Google")
	return p.err
}

func knowledgePreviews(p *preview) {
	p.nav("知识库")
	p.shot("knowledge", "品牌词规范")
	p.shotSize("knowledge-900x560", "品牌词规范", 900, 560)
	p.shotSize("knowledge-narrow", "品牌词规范", 520, 680)
	p.click("新建知识库")
	p.layer("knowledge-new", "新建知识库", "创建知识库", false)
	p.size(900, 560)
	p.layer("knowledge-new-900x560", "新建知识库", "创建知识库", false)
	p.fill("知识库名称", "品牌资料")
	p.click("创建知识库")
	p.wait("已创建知识库：品牌资料")
	p.size(desktopW, desktopH)
	p.shot("knowledge-empty", "添加第一篇文档")
	p.size(520, 680)
	p.reveal("添加第一篇文档")
	p.shot("knowledge-empty-narrow", "添加第一篇文档")
	p.click("添加第一篇文档")
	p.size(desktopW, desktopH)
	p.fill("文档标题", "品牌词备忘")
	p.click("保存文档")
	p.wait("文档内容不能为空")
	p.fill("文档内容", "产品页与品牌页应统一品牌全称。")
	p.click("保存文档")
	p.wait("已保存：品牌词备忘（v1，1 个分块）")
	p.wait("1 篇")
	p.shot("knowledge-saved", "品牌词备忘")
	p.click("导入目录")
	p.click("开始导入")
	p.wait("已导入 1，更新 0，跳过 0")
	p.wait("2 篇")
	p.shot("knowledge-import-result", "产品发布清单")
	p.click("当前知识库")
	p.click("默认知识库")
	p.wait("品牌词规范")

	p.size(900, 560)
	p.click("添加文档")
	p.size(desktopW, desktopH)
	p.fill("文档标题", "产品页标题审核要点")
	p.fill("文档内容", "标题优先使用完整品牌名，再写出页面的主要用途。\n\n发布前核对页面主标题与搜索摘要，避免把同义词堆叠成关键词列表。")
	p.layer("knowledge-add", "添加文档 · 默认知识库", "保存文档", true)
	p.size(900, 560)
	p.layer("knowledge-add-900x560", "添加文档 · 默认知识库", "保存文档", true)
	p.size(520, 680)
	p.layer("knowledge-add-narrow", "添加文档 · 默认知识库", "保存文档", true)
	p.click("取消")
	p.close("放弃修改")
	p.wait("2 篇") // 默认库仍为原来的两篇，未保存的草稿没有偷偷入库。
	p.click("导入目录")
	p.layer("knowledge-import-narrow", "导入目录 · 默认知识库", "开始导入", false)
	p.size(desktopW, desktopH)
	p.layer("knowledge-import", "导入目录 · 默认知识库", "开始导入", false)
	p.close("取消")

	p.click("知识问答")
	p.fill("问题", "品牌词应该怎样写进标题？")
	p.click("提问")
	p.shot("knowledge-qa", "引用")
	p.click("知识 Wiki")
	p.shot("knowledge-wiki", "本地共现关系索引，不调用模型")
}

func sitePreviews(p *preview) {
	p.shot("overview", "点击次数")
	p.shotSize("overview-tall", "点击次数", 1180, 2000)
	p.shotSize("overview-compact", "点击次数", 760, 1000)
	p.click("选择站点")
	p.layer("site-picker", "选择站点", "完成", true)
	p.size(900, 560)
	p.layer("site-picker-900x560", "选择站点", "完成", true)
	p.size(520, 680)
	p.layer("site-picker-narrow", "选择站点", "完成", true)
	p.click("演示站点 B")
	p.wait("已选 2 个站点参与对比，当前站点始终保留。")
	p.close("完成")
	p.size(desktopW, desktopH)
	p.wait("演示站点 B 尚未绑定 GA4，未显示会话与用户数据。")
	p.shot("site-picker-done", "站点指标对比")
	p.shotSize("overview-compare", "站点指标对比", 1180, 1500)
}

func themePreviews(p *preview) {
	p.nav("设置 / 审计")
	p.shot("theme-gallery", "当前主题：石墨")
	for i, theme := range appui.ThemeOptions() {
		if i != 0 {
			p.click("使用此主题：" + theme.Name)
		}
		p.wait("当前主题：" + theme.Name)
		for _, mode := range []struct{ label, id string }{{"浅色", "light"}, {"深色", "dark"}} {
			p.click(mode.label)
			if p.err != nil {
				return
			}
			// 不通过注入偏好伪造主题；从隔离目录验证画廊按钮确实保存了对应的明暗模式。
			prefs, err := (appui.LivePreferences{}).Load()
			if err != nil || prefs.ThemeID != theme.ID || prefs.Theme != mode.id {
				p.err = fmt.Errorf("画廊没有应用 %s / %s：%+v，%v", theme.Name, mode.label, prefs, err)
				return
			}
			if i == 0 && mode.id == "dark" {
				p.shot("theme-gallery-dark", "当前主题：石墨")
			}
			p.nav("知识库")
			p.shot("knowledge-"+theme.ID+"-"+mode.id, "品牌词规范")
			// 保留改前已有的三张概览图，尤其是朱砂的前后对照。
			var legacy string
			switch {
			case theme.ID == "ink-gold" && mode.id == "dark":
				legacy = "theme-ink-dark"
			case (theme.ID == "celadon" || theme.ID == "vermilion") && mode.id == "light":
				legacy = "theme-" + theme.ID
			}
			if legacy != "" {
				p.nav("概览")
				p.shot(legacy, "点击次数")
			}
			p.nav("设置 / 审计")
		}
	}
	p.click("使用此主题：石墨")
	p.click("浅色")
}

func workspacePreviews(p *preview) {
	p.nav("排名")
	p.shot("rankings", "关键词列表")
	p.size(900, 560)
	p.click("新增关键词")
	p.layer("rankings-add-900x560", "新增关键词", "保存关键词", false)
	p.size(520, 680)
	p.layer("rankings-add-narrow", "新增关键词", "保存关键词", false)
	p.close("取消")
	p.size(desktopW, desktopH)
	p.nav("警报")
	p.shot("alerts", "需要处理")
	p.nav("自动化")
	p.shot("automation", "创建计划")
	p.shotSize("automation-tall", "创建计划", 1180, 1600)
	p.shotSize("automation-compact", "创建计划", 760, 1200)
	p.click("创建计划")
	p.size(900, 560)
	p.layer("automation-plan-900x560", "创建计划", "保存计划", false)
	p.size(520, 680)
	p.layer("automation-plan-narrow", "创建计划", "保存计划", false)
	p.close("取消")
	p.size(desktopW, desktopH)
	p.nav("分析中心")
	p.shot("reports-catalog", "报告目录")
	p.shotSize("reports-catalog-tall", "报告目录", 1180, 1500)
	p.click("运行 内容优化")
	p.wait("页面 URL")
	p.layer("reports-params", "运行报告 · 内容优化", "运行报告", true)
	p.close("取消")
	p.click("全站体检")
	p.size(900, 560)
	p.layer("reports-audit-900x560", "全站体检 · 演示站点 A", "开始体检", true)
	p.close("取消")
	p.size(desktopW, desktopH)
	p.nav("站点组合")
	p.shot("sites", "Search Console 属性")
	p.reveal("运行 快速收益")
	p.click("运行 快速收益")
	p.shot("reports-result", "演示关键词 A")
	p.nav("工具")
	p.shot("tools", "只读")
	p.nav("Skills")
	p.shot("skills", "on-page-seo-checker")
	p.shotSize("skills-wide", "on-page-seo-checker", 1800, 1200)
	p.nav("能力与命令")
	p.shot("capabilities", "能力目录")
	p.shotSize("capabilities-tall", "能力目录", 1180, 1400)
	p.click("打开命令台")
	p.layer("capabilities-console", "兼容命令台", "运行命令", true) // 只检查抽屉，不运行 CLI。
}

func researchPreviews(p *preview) {
	p.nav("站点组合")
	p.click("查看档案 " + previewSiteKey + " · 工作区 1")
	p.wait("本站总览")
	p.click("档案研究")
	p.wait("研究动作台")
	p.shot("research-hub", "研究动作台")
	p.size(520, 680)
	p.reveal("研究动作台")
	p.shot("research-hub-narrow", "研究动作台")
	p.size(desktopW, desktopH)
	p.click("让 AI 生成研究方案")
	p.wait("AI 研究方案")
	p.layer("research-ai-plan", "AI 研究方案", "生成研究方案", true)
	p.close("取消")
	p.click("选择方案 关键词机会")
	p.wait("本次确认")
	p.layer("research-batch", "运行方案 · 关键词机会", "确认付费并运行 2 项", true)
	p.size(520, 680)
	p.layer("research-batch-narrow", "运行方案 · 关键词机会", "确认付费并运行 2 项", true)
	p.close("取消")
	p.size(desktopW, 1200)
	p.click("打开高级单项研究")
	p.wait("高级单项研究")
	p.click("打开单项 SERP 结果")
	p.wait("关键词（最多 5 个，每行一个）")
	p.layer("research-run", "运行研究 · SERP 结果", "确认付费并运行", true)
	p.close("取消")
	p.size(desktopW, desktopH)
	p.nav("分析中心")
	p.click("研究历史")
	p.wait("最近研究批次")
	p.shot("research-history", "研究历史")
	p.clickAccess(ui.RoleButton, "查看批次 preview-batch")
	p.wait("动作结果")
	p.layer("research-batch-result", "研究批次 · 关键词机会", "关闭", true)
	p.close("关闭")
	p.clickAccess(ui.RoleButton, "查看研究运行 "+previewResearchComp)
	p.wait("竞品站点")
	p.layer("research-competitors", "研究结果 · SERP 结果", "关闭", true)
	p.close("关闭")
	p.clickAccess(ui.RoleButton, "查看研究运行 "+previewResearchNew)
	p.wait("结果行数")
	p.layer("research-result", "研究结果 · SERP 结果", "关闭", true)
	p.close("关闭")
	p.clickAccess(ui.RoleButton, "单项历史与对比 "+previewResearchNew)
	p.wait("运行记录")
	p.clickAccess(ui.RoleButton, "设为左 "+previewResearchOld)
	p.clickAccess(ui.RoleButton, "设为右 "+previewResearchNew)
	p.click("对比所选")
	p.wait("对比结果")
	p.reveal("对比结果")
	p.shot("research-diff", "对比结果")
	p.close("关闭")
	p.nav("分析中心")
	p.click("研究项目")
	p.wait("研究项目")
	p.shot("research-projects", "研究项目")
	p.click("进入研究项目 competitor.example")
	p.wait("研究动作台")
	p.shot("research-project", "研究动作台")
	p.click("让 AI 生成研究方案")
	p.wait("AI 研究方案")
	p.close("取消")
	p.nav("站点组合")
}

// contributionPreviews 展示站点档案里的波动贡献拆解面板。
func contributionPreviews(p *preview) {
	p.nav("站点组合")
	p.click("查看档案 " + previewSiteKey + " · 工作区 1")
	p.wait("本站总览")
	p.click("档案波动拆解")
	p.wait("主要拉低项")
	p.shot("site-contribution", "主要拉低项")
	p.click("返回站点组合")
}

// changeReviewPreviews 展示站点档案里的"改动回看"标签：时间轴、drift 与 7/14/28 天对比。
func changeReviewPreviews(p *preview) {
	p.nav("站点组合")
	p.click("查看档案 " + previewSiteKey + " · 工作区 1")
	p.wait("本站总览")
	p.click("档案改动回看")
	p.wait("7 天后")
	p.shot("site-change-review", "改动回看")
	p.click("登记改动")
	p.wait("保存改动")
	p.shot("site-change-review-form", "保存改动")
	p.close("取消")
	p.click("返回站点组合")
}

func singleSitePreviews(p *preview) {
	p.nav("站点组合")
	p.click("查看档案 " + previewSiteKey + " · 工作区 1")
	p.wait("本站总览")
	p.click("档案页面")
	p.wait("查看 " + previewSiteKey + "blog/a") // 此行只来自 GSC 演示快照，不在体检记录中。
	p.shot("site-pages", "查看 "+previewPageURL)
	p.click("查看 " + previewPageURL)
	p.wait(previewPageTitle) // 不能把只含抽屉标题的空详情当作已回放。
	p.wait("查看 演示关键词 A")
	p.size(desktopW, 960) // 同屏展示页面证据和反查的关键词。
	p.layer("site-page-detail", "页面详情", "返回列表", true)
	p.size(520, 680)
	p.layer("site-page-detail-narrow", "页面详情", "返回列表", true)
	p.close("返回列表")
	p.size(desktopW, desktopH)
	p.click("返回站点组合")
}

func teamPreviews(p *preview, runID string) {
	p.nav("AI 工作台")
	p.click("分析运行")
	p.click("筛选运行站点")
	p.click("https://demo-b.example/ · 工作区 1")
	p.wait("没有已保存的分析运行。旧任务快照不能补建为团队会话。")
	p.click("筛选运行站点")
	p.click(previewSiteKey + " · 工作区 1")
	p.shot("ai-history", "查看分析 "+runID)
	p.click("查看分析 " + runID)
	p.wait("查看任务板")
	p.click("查看任务板")
	p.shotSize("ai-task-board", "输入来自：search", 1180, 1200)
	p.click("查看依赖链")
	p.click("查看链路节点 review")
	p.wait("收到候选交接：S1、T1")
	p.shot("ai-team-chain", "查看链路节点 review")
	p.shotSize("ai-team-chain-narrow", "查看链路节点 review", 520, 820)
	p.click("查看报告")
	p.wait("查看发现 T1")
	p.shotSize("ai-team-report", "成员结果与证据", 1180, 1000)
	// 从报告返回原始体检批次，确认团队记录和单站档案确实来自同一演示库。
	const auditRef = "定位证据 报告 T1 E2"
	p.reveal(auditRef)
	p.click(auditRef)
	p.wait("本次运行页面")
	p.wait("查看 " + previewPageURL)
}

func settingsPreviews(p *preview) {
	p.nav("设置 / 审计")
	p.shot("settings", "当前主题：石墨")
	p.click("账号与授权")
	p.shot("settings-account", "Google 账号")
	p.click("数据源")
	p.shot("settings-sources", "当前属性")
	p.click("AI 与向量")
	p.shot("settings-ai", "配置 AI 提供方")
	p.click("配置 AI 提供方")
	p.size(900, 560)
	p.layer("settings-ai-900x560", "AI 提供方配置", "保存 AI 配置", true)
	p.close("取消")
	p.size(desktopW, desktopH)
	p.click("数据与存储")
	p.shot("settings-data", "本机存储")
	p.click("通知")
	p.shot("settings-notify", "配置通知渠道")
	p.shotSize("settings-compact", "配置通知渠道", 760, 1000)
	p.click("配置通知渠道")
	p.size(520, 680)
	p.layer("settings-notify-narrow", "通知渠道配置", "保存通知设置", true)
	p.close("取消")
	p.size(desktopW, desktopH)
	p.click("高级与审计")
	p.click("本地任务")
	p.shot("tasks", "刷新任务")
	p.click("打开")
	p.shotSize("task-detail", "任务详情", 1180, 900)
}
