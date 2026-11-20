package ui

import "mygo-seo/internal/reports"

// reportLabel 是报告在桌面界面的中文名称与说明。
// 冻结契约中的英文名称、描述和 ID 保持不变，CLI/MCP 不受影响。
type reportLabel struct {
	Name        string
	Description string
}

var reportLabels = map[string]reportLabel{
	"ai-referrals": {
		Name:        "AI 引荐流量",
		Description: "从 GA4 识别 ChatGPT、Perplexity 等 AI 产品的引荐会话和落地页。",
	},
	"audit-page": {
		Name:        "单页 SEO 体检",
		Description: "检查单个 URL 的响应、可索引性、标题、内链与正文证据。",
	},
	"audit-urls": {
		Name:        "批量页面体检",
		Description: "对一批 URL 执行页面体检，汇总问题与证据。",
	},
	"cannibalisation": {
		Name:        "关键词内耗",
		Description: "找出同一站点内互相争抢同一批搜索词的内耗页面。",
	},
	"content-optimization": {
		Name:        "内容优化",
		Description: "结合搜索表现和页面体检，给出具体内容优化项。",
	},
	"crawler-rules": {
		Name:        "抓取规则说明",
		Description: "解释抓取规则、问题分类和对应的证据口径。",
	},
	"ctr-underperformers": {
		Name:        "低点击率页面",
		Description: "找出有展示但点击率偏低、值得改标题和描述的页面。",
	},
	"decaying-pages": {
		Name:        "流量衰退页面",
		Description: "比较周期内点击下降的页面，定位内容或竞争变化。",
	},
	"explain-crawl-issue": {
		Name:        "抓取问题解释",
		Description: "按规则 ID 解释一条抓取问题及其证据。",
	},
	"index-coverage": {
		Name:        "索引覆盖",
		Description: "对比 Sitemap、抓取结果与 GSC 索引证据，标出覆盖缺口。",
	},
	"internal-links": {
		Name:        "内链结构",
		Description: "分析站内链接结构，找孤岛页面和内链机会。",
	},
	"link-recovery": {
		Name:        "流量恢复",
		Description: "找出外链或流量下降的页面，给出恢复优先级。",
	},
	"page-opportunities": {
		Name:        "页面机会",
		Description: "按页面汇总关键词、点击和可执行机会。",
	},
	"performance-audit": {
		Name:        "性能体检",
		Description: "读取 PageSpeed / Lighthouse 性能结论和 CWV 风险。",
	},
	"query-clusters": {
		Name:        "查询聚类",
		Description: "把搜索查询聚类成主题，发现内容覆盖缺口。",
	},
	"quick-wins": {
		Name:        "快速收益",
		Description: "找近期容易提升的页面和关键词组合。",
	},
	"redirect-trace": {
		Name:        "重定向追踪",
		Description: "追踪重定向链，检查跳转目标、循环和丢失的页面。",
	},
	"refresh-priorities": {
		Name:        "刷新优先级",
		Description: "按流量、衰减和内容更新信号排出刷新顺序。",
	},
	"search-performance-overview": {
		Name:        "搜索表现总览",
		Description: "GSC 搜索表现总览，保留周期、来源和缺失说明。",
	},
	"second-page": {
		Name:        "第二页机会",
		Description: "找排名在第二页、差一点进入前十的关键词。",
	},
	"segment-impact": {
		Name:        "分群影响",
		Description: "按维度比较不同分群的搜索表现变化。",
	},
	"setup-check": {
		Name:        "接入检查",
		Description: "检查站点接入、数据源和运行环境是否齐全。",
	},
	"site-crawl": {
		Name:        "全站抓取",
		Description: "对站点做有界抓取，汇总页面事实与问题。",
	},
	"striking-distance": {
		Name:        "临门一脚",
		Description: "找排名靠前但点击不足的关键词机会。",
	},
	"top-fixes": {
		Name:        "优先修复",
		Description: "按严重度和影响列出最优先修复项。",
	},
	"traffic-anomaly": {
		Name:        "流量异常",
		Description: "检测近期流量异常，并标出可能原因和缺失。",
	},
	"update-correlation": {
		Name:        "更新关联",
		Description: "分析内容更新与搜索表现变化的时间相关性。",
	},
	"update-postmortem": {
		Name:        "更新复盘",
		Description: "复盘一次内容更新后的表现，记录结论和下一步。",
	},
}

// reportDisplayName 返回中文报告名；没有映射时保留契约原文。
func reportDisplayName(id, fallback string) string {
	if label, ok := reportLabels[id]; ok {
		return label.Name
	}
	return fallback
}

// reportDisplayDescription 返回中文说明；没有映射时保留契约原文。
func reportDisplayDescription(id, fallback string) string {
	if label, ok := reportLabels[id]; ok {
		return label.Description
	}
	return fallback
}

// reportDisplayNameByID 供没有 ReportSpec 的入口使用。
func reportDisplayNameByID(id string) string {
	if label, ok := reportLabels[id]; ok {
		return label.Name
	}
	if spec, ok := reports.Get(id); ok {
		return spec.Name
	}
	return id
}
