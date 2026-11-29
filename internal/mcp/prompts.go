package mcp

import (
	"fmt"
	"sort"
	"strings"
)

// promptDiscipline 是所有提示词模板必须遵守的纪律：只陈述数字、日期与口径。
const promptDiscipline = "只报数字、日期、口径，不给建议、不猜原因"

// PromptArgument 是提示词模板的一个参数定义。
type PromptArgument struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Required    bool   `json:"required"`
}

// PromptDefinition 是 prompts/list 返回的一个模板定义。
type PromptDefinition struct {
	Name        string           `json:"name"`
	Description string           `json:"description"`
	Arguments   []PromptArgument `json:"arguments"`
}

// PromptMessage 是 prompts/get 返回的一条消息。
type PromptMessage struct {
	Role    string        `json:"role"`
	Content promptContent `json:"content"`
}

type promptContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type getPromptResult struct {
	Description string          `json:"description,omitempty"`
	Messages    []PromptMessage `json:"messages"`
}

// promptSpec 保存模板的工具调用顺序、输出格式与参数定义。
type promptSpec struct {
	name        string
	description string
	arguments   []PromptArgument
	steps       []string
	output      string
}

// promptSpecs 是七个提示词模板，名称沿用竞品原文语义；
// 工具名使用 go_seo 冻结的 15 个标准工具，不做臆造。
var promptSpecs = []promptSpec{
	{
		name:        "site_performance_summary",
		description: "Site performance summary 站点表现总结：按站点汇总点击、展示与对比变化。",
		arguments: []PromptArgument{
			{Name: "site", Description: "站点 URL", Required: true},
			{Name: "start_date", Description: "起始日期 YYYY-MM-DD", Required: true},
			{Name: "end_date", Description: "结束日期 YYYY-MM-DD", Required: true},
		},
		steps: []string{
			"调用 seo_sites 确认 site 在可访问的资源列表中；若不在，停止并说明，不猜测其他站点",
			"调用 seo_report，section=overview，site=site，start_date=start_date，end_date=end_date",
			"如需补充查询词与页面明细，调用 seo_data，dimensions=query,page，site 与日期同上",
		},
		output: "按点击、展示、CTR、排名逐项列出当期值、对比期值与数据日期；写明 GSC 统计口径与最终数据滞后天数",
	},
	{
		name:        "compare_two_date_ranges",
		description: "Compare two date ranges 两个时间段对比：对同一站点两段日期做汇总与明细对比。",
		arguments: []PromptArgument{
			{Name: "site", Description: "站点 URL", Required: true},
			{Name: "start_date", Description: "第一段起始日期 YYYY-MM-DD", Required: true},
			{Name: "end_date", Description: "第一段结束日期 YYYY-MM-DD", Required: true},
			{Name: "compare_start_date", Description: "第二段起始日期 YYYY-MM-DD", Required: true},
			{Name: "compare_end_date", Description: "第二段结束日期 YYYY-MM-DD", Required: true},
		},
		steps: []string{
			"调用 seo_compare，site=site，start_date/end_date 为第一段，compare_start_date/compare_end_date 为第二段",
			"调用 seo_data，dimensions=query,page,country,device，分别读取两段日期的明细行",
		},
		output: "给出两段日期、点击/展示的净变化与变化百分比；上期为 0 时写「—」；明细按变化绝对值排序列出",
	},
	{
		name:        "before_and_after_a_note",
		description: "Before and after a note 笔记前后对比：按笔记日期等长的前后两段做数值对比。",
		arguments: []PromptArgument{
			{Name: "site", Description: "站点 URL", Required: true},
			{Name: "note_date", Description: "笔记日期 YYYY-MM-DD", Required: true},
			{Name: "days", Description: "前后各取的天数", Required: false},
		},
		steps: []string{
			"调用 seo_report，section=notes，site=site，读取笔记及其日期",
			"按 note_date 推算前后两段等长日期（笔记当天不属于任一段），调用 seo_compare 传入两段日期",
			"若需页面级涨跌，调用 seo_data，dimensions=page，分别读取两段日期",
		},
		output: "写明笔记日期、前后两段的起止日期与天数、各指标前值与后值；前值为 0 写「—」，不推断变化归因于笔记",
	},
	{
		name:        "segment_trends",
		description: "Segment trends 分组趋势：按已保存的分组预设读取趋势数据。",
		arguments: []PromptArgument{
			{Name: "site", Description: "站点 URL", Required: true},
			{Name: "segment", Description: "分组预设名称", Required: false},
			{Name: "start_date", Description: "起始日期 YYYY-MM-DD", Required: false},
			{Name: "end_date", Description: "结束日期 YYYY-MM-DD", Required: false},
		},
		steps: []string{
			"调用 seo_report，section=google-updates，site=site，读取分组预设列表（每次最多 10 组）",
			"对选中的分组调用 seo_data，dimensions=page，start_date/end_date 按参数（缺省不传则沿用报告默认）",
		},
		output: "按分组逐行列出日期范围、点击与展示合计；分组缺失时写明未找到该预设，不自行构造分组",
	},
	{
		name:        "page_data_snapshot",
		description: "Page data snapshot 单页数据快照：读取单个 URL 的事实、索引状态与查询证据。",
		arguments: []PromptArgument{
			{Name: "site", Description: "站点 URL", Required: true},
			{Name: "page_url", Description: "页面完整 URL", Required: true},
			{Name: "start_date", Description: "起始日期 YYYY-MM-DD", Required: false},
			{Name: "end_date", Description: "结束日期 YYYY-MM-DD", Required: false},
		},
		steps: []string{
			"调用 seo_page，site=site，page=page_url，读取页面事实与索引状态",
			"调用 seo_data，dimensions=query，page=page_url，start_date/end_date 按参数",
			"如需索引证据，调用 seo_index，site=site，page=page_url",
		},
		output: "列出页面 URL、数据日期、点击/展示/CTR/排名、索引状态与来源；未采集的字段写明未采集，不用其他来源回填",
	},
	{
		name:        "multi_engine_summary",
		description: "Multi-engine summary 三引擎数据汇总：分别读取 Google、Bing、Yandex 的数据，按引擎并列陈述。",
		arguments: []PromptArgument{
			{Name: "site", Description: "站点 URL", Required: true},
			{Name: "start_date", Description: "起始日期 YYYY-MM-DD", Required: true},
			{Name: "end_date", Description: "结束日期 YYYY-MM-DD", Required: true},
		},
		steps: []string{
			"调用 seo_list_providers 与 seo_describe_provider 确认可用引擎与动作 schema",
			"调用 seo_data，source=google，site/日期按参数，读取 Google 行",
			"调用 seo_report，section=bing，site/日期按参数，读取 Bing 数据；未连接则如实写明未连接",
			"调用 seo_run_provider，provider=yandex，action=search_analytics，site/日期按参数；未连接则如实写明未连接",
		},
		output: "按引擎逐节列出数据日期、点击与展示；依赖缺失或未连接写 dependency_missing/未连接，不用其他引擎数字代替",
	},
	{
		name:        "portfolio_briefing",
		description: "Portfolio briefing 多站矩阵巡检简报：对多站或站点标签分组给出全盘数值简报。",
		arguments: []PromptArgument{
			{Name: "tag", Description: "站点标签（可选）", Required: false},
			{Name: "start_date", Description: "起始日期 YYYY-MM-DD", Required: true},
			{Name: "end_date", Description: "结束日期 YYYY-MM-DD", Required: true},
		},
		steps: []string{
			"调用 seo_sites，按 tag 过滤得到站点列表；不自行补充列表外的站点",
			"对每个站点调用 seo_report，section=overview，start_date/end_date 按参数",
			"调用 seo_compare，逐站读取两期对比数值；若需全盘合计，按各站返回值相加并写明加总口径",
		},
		output: "先列全盘合计（点击、展示、对比期与变化），再逐站列出日期与数值；站点缺失数据时标注缺项，不推测原因",
	},
}

// ListPrompts 返回七个提示词模板定义的副本，顺序与竞品原文一致。
func ListPrompts() []PromptDefinition {
	definitions := make([]PromptDefinition, 0, len(promptSpecs))
	for _, spec := range promptSpecs {
		arguments := make([]PromptArgument, len(spec.arguments))
		copy(arguments, spec.arguments)
		definitions = append(definitions, PromptDefinition{
			Name: spec.name, Description: spec.description, Arguments: arguments,
		})
	}
	return definitions
}

// GetPrompt 按模板名与参数生成消息正文；必填参数缺失或未知模板显式失败。
func GetPrompt(name string, arguments map[string]string) (getPromptResult, error) {
	var found *promptSpec
	for i := range promptSpecs {
		if promptSpecs[i].name == name {
			found = &promptSpecs[i]
			break
		}
	}
	if found == nil {
		return getPromptResult{}, fmt.Errorf("未知提示词模板: %s", name)
	}
	for _, arg := range found.arguments {
		if arg.Required && strings.TrimSpace(arguments[arg.Name]) == "" {
			return getPromptResult{}, fmt.Errorf("提示词 %s 缺少必填参数 %s", name, arg.Name)
		}
	}

	var builder strings.Builder
	builder.WriteString(found.description)
	builder.WriteString("\n\n纪律：" + promptDiscipline + "。不得给出建议、不得猜测原因、不得编造未从工具读到的数字或日期。\n")
	builder.WriteString("\n参数：\n")
	names := make([]string, 0, len(found.arguments))
	for _, arg := range found.arguments {
		names = append(names, arg.Name)
	}
	sort.Strings(names)
	for _, key := range names {
		value := strings.TrimSpace(arguments[key])
		if value == "" {
			value = "（未提供）"
		}
		builder.WriteString("- " + key + ": " + value + "\n")
	}
	builder.WriteString("\n工具调用顺序：\n")
	for i, step := range found.steps {
		fmt.Fprintf(&builder, "%d. %s\n", i+1, step)
	}
	builder.WriteString("\n输出格式：" + found.output + "。\n")
	builder.WriteString("若任一工具返回 dependency_missing 或错误，照实写明缺失项与口径，不补数字。\n")

	return getPromptResult{
		Description: found.description,
		Messages: []PromptMessage{{
			Role:    "user",
			Content: promptContent{Type: "text", Text: builder.String()},
		}},
	}, nil
}
