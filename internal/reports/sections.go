package reports

// SectionSpec 是主报告的一个 section；weekly-audit 为托管附加 section。
type SectionSpec struct {
	ID            string `json:"id"`
	Description   string `json:"description"`
	ReportID      string `json:"reportId,omitempty"`
	Hosted        bool   `json:"hosted,omitempty"`
	SourceLocator string `json:"sourceLocator"`
}

// sections 冻结上游 v0.24.0 的 15 个主报告 section。
var sections = []SectionSpec{
	{
		ID:            "overview",
		Description:   "站点总点击、曝光、CTR、平均位置与上一周期对比，按设备拆分，并列出顶部页面与查询。",
		SourceLocator: "packages/core/src/commands/report.ts:78-106",
	},
	{
		ID:            "quick-wins",
		Description:   "平均位置 4–10、CTR 低于站点自身曲线的查询与页面配对。",
		ReportID:      "quick-wins",
		SourceLocator: "packages/core/src/commands/report.ts:78-106",
	},
	{
		ID:            "low-ctr",
		Description:   "平均位置 1–4、CTR 低于站点自身曲线的查询与页面配对。",
		ReportID:      "ctr-underperformers",
		SourceLocator: "packages/core/src/commands/report.ts:78-106",
	},
	{
		ID:            "striking-distance",
		Description:   "已排名页面中接近顶部位置的查询与曝光。",
		ReportID:      "striking-distance",
		SourceLocator: "packages/core/src/commands/report.ts:78-106",
	},
	{
		ID:            "second-page",
		Description:   "平均位置 11–20 的页面及其查询。",
		ReportID:      "second-page",
		SourceLocator: "packages/core/src/commands/report.ts:78-106",
	},
	{
		ID:            "content-decay",
		Description:   "相对上一周期损失点击的查询与页面配对。",
		ReportID:      "decaying-pages",
		SourceLocator: "packages/core/src/commands/report.ts:78-106",
	},
	{
		ID:            "cannibalization",
		Description:   "同一查询被多个页面获得曝光的重叠与页面份额。",
		ReportID:      "cannibalisation",
		SourceLocator: "packages/core/src/commands/report.ts:78-106",
	},
	{
		ID:            "traffic-drop",
		Description:   "每日点击与曝光的持续突变及起始日期；与 Google 更新的时间重叠只表示时序，不是因果。",
		ReportID:      "traffic-anomaly",
		SourceLocator: "packages/core/src/commands/report.ts:78-106",
	},
	{
		ID:            "ai-queries",
		Description:   "具有 AI 对话或代理搜索形态的查询分组与后续轨迹；这是查询文本启发式，Google 自 2026-08-31 提供官方 AI 展示报告（仅展示次数），本产品尚未接入。",
		SourceLocator: "packages/core/src/commands/report.ts:78-106",
	},
	{
		ID:            "image-search",
		Description:   "Google 图片中出现的页面，按图片曝光排序，并对顶部页面做实时图片证据检查。",
		SourceLocator: "packages/core/src/commands/report.ts:78-106",
	},
	{
		ID:            "bing",
		Description:   "Bing Webmaster Tools 顶部查询与页面，并列 Google 同查询的点击、曝光和位置。",
		SourceLocator: "packages/core/src/commands/report.ts:78-106",
	},
	{
		ID:            "issues",
		Description:   "本机保存的站点问题清单，可标记 open/fixed/ignored。",
		SourceLocator: "packages/core/src/commands/issues.ts:30",
	},
	{
		ID:            "google-updates",
		Description:   "把最近一次 Google 排名更新叠加到站点数据上；文档曾误写为 updates。",
		ReportID:      "update-correlation",
		SourceLocator: "packages/core/src/commands/updates.ts:26",
	},
	{
		ID:            "progress",
		Description:   "以上次保存的基线为参照，衡量后续周度的进展。",
		SourceLocator: "packages/core/src/commands/progress.ts:38",
	},
	{
		ID:            "teardown",
		Description:   "为任意域返回站点拆解所需的简报与数据，由 Agent 撰写拆解正文。",
		SourceLocator: "packages/core/src/commands/teardown.ts:44",
	},
}

// hostedSections 是托管环境额外提供的 section。
var hostedSections = []SectionSpec{
	{
		ID:            "weekly-audit",
		Description:   "托管周审计；桌面关闭且没有常驻服务时显示为暂停/无执行器。",
		Hosted:        true,
		SourceLocator: "packages/core/src/commands/audit.ts:113",
	},
}

// Sections 返回 15 个主报告 section 副本。
func Sections() []SectionSpec {
	out := make([]SectionSpec, len(sections))
	copy(out, sections)
	return out
}

// HostedSections 返回托管附加 section 副本。
func HostedSections() []SectionSpec {
	out := make([]SectionSpec, len(hostedSections))
	copy(out, hostedSections)
	return out
}

// GetSection 按 ID 查找 section（含托管附加）。
func GetSection(id string) (SectionSpec, bool) {
	for _, section := range sections {
		if section.ID == id {
			return section, true
		}
	}
	for _, section := range hostedSections {
		if section.ID == id {
			return section, true
		}
	}
	return SectionSpec{}, false
}
