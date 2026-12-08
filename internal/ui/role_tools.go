package ui

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"mygo-seo/internal/ai"
	"mygo-seo/internal/contracts"
	"mygo-seo/internal/mcp"
	"mygo-seo/internal/seoteam"
	"mygo-seo/internal/skills"
)

const (
	toolUseSkill    = "use_skill"
	toolListSkills  = "list_skills"
	toolGetEvidence = "get_evidence"
	toolListReports = "list_reports"
	toolRunReport   = "run_report"
	toolListMCP     = "list_mcp_tools"
	toolRunMCP      = "run_mcp_tool"
)

// MCP 读取白名单；提交、研究与付费提供方动作必须经人工审批后才能执行。
var mcpReadOnlyTools = map[string]bool{
	"seo_sites": true, "seo_next": true, "seo_report": true, "seo_page": true,
	"seo_compare": true, "seo_index": true, "seo_data": true, "seo_lint": true,
	"seo_crawl": true, "seo_internal_links": true, "seo_list_providers": true,
	"seo_describe_provider": true,
	"seo_portfolio_summary": true, "seo_portfolio_rank_tracking": true,
	"seo_portfolio_notes": true, "seo_portfolio_decay_overview": true,
	"seo_site_sparkline": true, "seo_query_changes": true, "seo_striking_distance": true,
	"seo_cannibalization": true, "seo_core_update_impact": true, "seo_query_detail": true,
}

var mcpGatedTools = map[string]bool{"seo_submit": true, "seo_research": true, "seo_run_provider": true}

// mcpCrossSiteTools 是明确允许跨站汇总或与站点无关的工具；其余单站工具强制绑定当前站点。
var mcpCrossSiteTools = map[string]bool{
	"seo_sites": true, "seo_list_providers": true, "seo_describe_provider": true,
	"seo_portfolio_summary": true, "seo_portfolio_rank_tracking": true,
	"seo_portfolio_notes": true, "seo_portfolio_decay_overview": true,
}

// pinSiteParams 把模型提供的站点参数覆盖为当前分析站点；GA4 属性优先使用本机绑定。
func pinSiteParams(params map[string]json.RawMessage, siteKey, ga4Property string) {
	if siteKey == "" {
		return
	}
	set := func(key, value string) {
		data, _ := json.Marshal(value)
		params[key] = data
	}
	set("site", siteKey)
	set("siteUrl", siteKey)
	set("target", siteKey)
	kind := ""
	if raw, ok := params["kind"]; ok {
		_ = json.Unmarshal(raw, &kind)
	}
	if kind == "ga4" && ga4Property != "" {
		set("property", ga4Property)
	} else {
		set("property", siteKey)
	}
	delete(params, "siteUrls")
}

// skillEntry 是角色可选择的技能说明；本地包优先于同名内置说明。
type skillEntry struct {
	Name, Description, Body string
}

// skillRoot 与 Skills 面板使用同一个本机目录入口。
func skillRoot() string {
	if root := os.Getenv("MYGO_SEO_SKILLS_ROOT"); root != "" {
		return root
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "project", "seo", ".agents", "skills")
}

// loadSkillCatalog 只列出可用技能；停用或未实现的内置项不进入角色选择。
func loadSkillCatalog() []skillEntry {
	catalog := make([]skillEntry, 0)
	index := make(map[string]int)
	for _, skill := range builtinSkills() {
		if !skill.Enabled {
			continue
		}
		body := skill.Description
		if flow := skillWorkflowNotes[skill.Name]; flow != "" {
			body += "\n流程：" + flow
		}
		index[skill.Name] = len(catalog)
		catalog = append(catalog, skillEntry{Name: skill.Name, Description: skill.Description, Body: body})
	}
	packages, _ := skills.ListLocalPackages(skillRoot())
	for _, pkg := range packages {
		if deferredSkills[pkg.Name] {
			continue // 缺少凭据的延后 Skill 不作为角色提示或工具。
		}
		entry := skillEntry{Name: pkg.Name, Description: pkg.Description, Body: pkg.SKILL}
		if i, ok := index[pkg.Name]; ok {
			catalog[i] = entry
			continue
		}
		index[pkg.Name] = len(catalog)
		catalog = append(catalog, entry)
	}
	return catalog
}

// roleTool 是角色可调用的一次只读工具。
type roleTool struct {
	Name, Description string
	Parameters        json.RawMessage
	Run               func(ctx context.Context, args json.RawMessage) (string, error)
}

// roleToolDeps 是构造工具时注入的只读数据源；模型不能覆盖站点。
type roleToolDeps struct {
	Evidence        map[string]string
	Reports         ReportRunner
	Scope           contracts.Scope
	SiteKey         string
	GA4Property     string
	AllowReports    bool
	Role            string
	RequestApproval func(ctx context.Context, tool, params string) (bool, error)
}

func clipToolText(text string, max int) string {
	if len(text) <= max {
		return text
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut] + "…"
}

// roleToolEvidence 只把本角色已获准看到的证据交给 get_evidence；复核员不扩大白名单。
func roleToolEvidence(role string, all []seoteam.Evidence) map[string]string {
	out := make(map[string]string)
	if role == "review" {
		return out
	}
	for _, evidence := range all {
		search := evidence.Kind == "gsc" || evidence.Kind == "ga4" || evidence.Kind == "rank"
		if role == "search" && !search || role == "technical" && search {
			continue
		}
		out[evidence.ID] = evidence.Kind + "：" + evidence.Summary
	}
	return out
}

// buildRoleTools 只构造角色显式勾选的白名单工具；没有技能时 use_skill 会被拒绝。
func buildRoleTools(skillNames, toolNames []string, deps roleToolDeps) ([]roleTool, error) {
	if len(toolNames) == 0 {
		return nil, nil
	}
	catalog := loadSkillCatalog()
	byName := make(map[string]skillEntry, len(catalog))
	for _, entry := range catalog {
		byName[entry.Name] = entry
	}
	allowed := make(map[string]bool, len(skillNames))
	for _, name := range skillNames {
		allowed[name] = true
	}
	var tools []roleTool
	for _, name := range toolNames {
		switch name {
		case toolUseSkill:
			if len(allowed) == 0 {
				return nil, errors.New("启用 use_skill 需要至少选择一个技能")
			}
			tools = append(tools, roleTool{
				Name: toolUseSkill, Description: "加载本角色已选技能的说明；只读，不执行外部操作。",
				Parameters: json.RawMessage(`{"type":"object","properties":{"name":{"type":"string","description":"已选技能名"}},"required":["name"],"additionalProperties":false}`),
				Run: func(_ context.Context, args json.RawMessage) (string, error) {
					var input struct {
						Name string `json:"name"`
					}
					if err := json.Unmarshal(args, &input); err != nil {
						return "", errors.New("参数格式无效")
					}
					name := strings.TrimSpace(input.Name)
					if !allowed[name] {
						return "", errors.New("该技能未授权给当前角色")
					}
					entry, ok := byName[name]
					if !ok {
						return "", errors.New("技能不存在或未安装")
					}
					return clipToolText(entry.Body, 8<<10), nil
				},
			})
		case toolListSkills:
			tools = append(tools, roleTool{
				Name: toolListSkills, Description: "列出本角色已选技能及其说明；只读。",
				Parameters: json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
				Run: func(context.Context, json.RawMessage) (string, error) {
					var b strings.Builder
					for _, name := range skillNames {
						if entry, ok := byName[name]; ok {
							b.WriteString("- " + name + "：" + entry.Description + "\n")
						} else {
							b.WriteString("- " + name + "：技能不存在或未安装\n")
						}
					}
					if b.Len() == 0 {
						return "本角色没有已选技能。", nil
					}
					return clipToolText(strings.TrimSpace(b.String()), 8<<10), nil
				},
			})
		case toolGetEvidence:
			tools = append(tools, roleTool{
				Name: toolGetEvidence, Description: "读取本角色已获准看到的证据摘要；只读，不访问新数据。",
				Parameters: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string","description":"证据编号，如 E1"}},"required":["id"],"additionalProperties":false}`),
				Run: func(_ context.Context, args json.RawMessage) (string, error) {
					var input struct {
						ID string `json:"id"`
					}
					if err := json.Unmarshal(args, &input); err != nil {
						return "", errors.New("参数格式无效")
					}
					summary, ok := deps.Evidence[strings.TrimSpace(input.ID)]
					if !ok {
						return "", errors.New("证据不在本角色授权范围")
					}
					return clipToolText(summary, 2000), nil
				},
			})
		case toolListReports:
			if !deps.AllowReports {
				break
			}
			tools = append(tools, roleTool{
				Name: toolListReports, Description: "列出本机已注册的只读报告 ID；只读。",
				Parameters: json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
				Run: func(context.Context, json.RawMessage) (string, error) {
					return clipToolText(strings.Join(readOnlyReportIDs(), "\n"), 8<<10), nil
				},
			})
		case toolRunReport:
			if !deps.AllowReports {
				break
			}
			tools = append(tools, roleTool{
				Name: toolRunReport, Description: "运行一个只读报告；站点固定为当前分析站点，参数必须符合该报告。",
				Parameters: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string","description":"报告 ID，如 quick-wins"},"params":{"type":"object","description":"报告可选参数"}},"required":["id"],"additionalProperties":false}`),
				Run: func(ctx context.Context, args json.RawMessage) (string, error) {
					var input struct {
						ID     string          `json:"id"`
						Params json.RawMessage `json:"params"`
					}
					if err := json.Unmarshal(args, &input); err != nil {
						return "", errors.New("参数格式无效")
					}
					id := strings.TrimSpace(input.ID)
					if !slices.Contains(readOnlyReportIDs(), id) {
						return "", errors.New("报告不在只读白名单")
					}
					if deps.Reports == nil {
						return "", errors.New("报告服务未接入")
					}
					params := map[string]json.RawMessage{}
					if len(input.Params) > 0 && string(input.Params) != "null" {
						if err := json.Unmarshal(input.Params, &params); err != nil {
							return "", errors.New("params 必须是 JSON 对象")
						}
					}
					pinSiteParams(params, deps.SiteKey, deps.GA4Property)
					payload, _ := json.Marshal(params)
					result, err := deps.Reports.RunReport(ctx, contracts.Request{Scope: deps.Scope, Operation: "report." + id, Params: payload})
					if err != nil {
						return "", errors.New("报告执行失败")
					}
					data, _ := json.Marshal(result)
					return clipToolText(string(data), 8<<10), nil
				},
			})
		case toolListMCP:
			if !deps.AllowReports {
				break
			}
			tools = append(tools, roleTool{
				Name: toolListMCP, Description: "列出只读 MCP 工具与需要审批的提交/研究工具；只读。",
				Parameters: json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
				Run: func(context.Context, json.RawMessage) (string, error) {
					catalog := mcp.New(nil, nil).ListTools()
					var b strings.Builder
					for _, tool := range catalog {
						if mcpReadOnlyTools[tool.Name] {
							b.WriteString("- " + tool.Name + "：" + tool.Description + "\n")
						}
					}
					for _, tool := range catalog {
						if mcpGatedTools[tool.Name] {
							b.WriteString("- " + tool.Name + "（需人工审批后执行）：" + tool.Description + "\n")
						}
					}
					return clipToolText(strings.TrimSpace(b.String()), 8<<10), nil
				},
			})
		case toolRunMCP:
			if !deps.AllowReports {
				break
			}
			tools = append(tools, roleTool{
				Name: toolRunMCP, Description: "运行一个 MCP 工具；写/付费动作会暂停等待人工审批，批准后按原参数执行。",
				Parameters: json.RawMessage(`{"type":"object","properties":{"name":{"type":"string","description":"MCP 工具名"},"params":{"type":"object","description":"工具参数"}},"required":["name"],"additionalProperties":false}`),
				Run: func(ctx context.Context, args json.RawMessage) (string, error) {
					var input struct {
						Name   string          `json:"name"`
						Params json.RawMessage `json:"params"`
					}
					if err := json.Unmarshal(args, &input); err != nil {
						return "", errors.New("参数格式无效")
					}
					name := strings.TrimSpace(input.Name)
					gated := mcpGatedTools[name]
					if !mcpReadOnlyTools[name] && !gated {
						return "", errors.New("MCP 工具不在白名单")
					}
					if deps.Reports == nil {
						return "", errors.New("MCP 执行器未接入")
					}
					params := map[string]json.RawMessage{}
					if len(input.Params) > 0 && string(input.Params) != "null" {
						if err := json.Unmarshal(input.Params, &params); err != nil {
							return "", errors.New("params 必须是 JSON 对象")
						}
					}
					if !mcpCrossSiteTools[name] {
						pinSiteParams(params, deps.SiteKey, deps.GA4Property)
					}
					if gated {
						if deps.RequestApproval == nil {
							return "", errors.New("写操作或付费调用需要人工审批，但审批通道未接入，未执行")
						}
						prefix, _ := json.Marshal(params)
						if len(prefix) > 2000 {
							return "", errors.New("写操作参数过长，请缩小范围后重试")
						}
						approved, err := deps.RequestApproval(ctx, name, string(prefix))
						if err != nil {
							return "", err
						}
						if !approved {
							return "用户拒绝，未执行。", nil
						}
						params["confirm"] = json.RawMessage("true")
					}
					payload, _ := json.Marshal(params)
					result, err := deps.Reports.RunReport(ctx, contracts.Request{Scope: deps.Scope, Operation: "mcp." + name, Params: payload})
					if err != nil {
						return "", errors.New("MCP 工具执行失败")
					}
					data, _ := json.Marshal(result)
					return clipToolText(string(data), 8<<10), nil
				},
			})
		default:
			return nil, errors.New("未知角色工具: " + name)
		}
	}
	return tools, nil
}

// readOnlyReportIDs 只返回冻结目录中可执行的报告表面，不包含研究、提交或写操作。
func readOnlyReportIDs() []string {
	registry := contracts.NewRegistry()
	ids := make([]string, 0)
	for _, spec := range registry.Catalog() {
		if spec.Surface == contracts.SurfaceReport && !spec.Removed && !spec.Group {
			ids = append(ids, spec.Operation)
		}
	}
	sort.Strings(ids)
	return ids
}

func toolSpecs(tools []roleTool) []ai.ChatToolSpec {
	out := make([]ai.ChatToolSpec, 0, len(tools))
	for _, tool := range tools {
		out = append(out, ai.ChatToolSpec{Name: tool.Name, Description: tool.Description, Parameters: tool.Parameters})
	}
	return out
}

func findTool(tools []roleTool, name string) (roleTool, bool) {
	for _, tool := range tools {
		if tool.Name == name {
			return tool, true
		}
	}
	return roleTool{}, false
}

func argsSummary(args json.RawMessage) string {
	return clipToolText(strings.TrimSpace(string(args)), 300)
}

func usageAdd(dst **int, value *int) {
	if value == nil {
		return
	}
	if *dst == nil {
		n := *value
		*dst = &n
		return
	}
	**dst += *value
}

// chatWithRoleTools 在只读工具白名单内循环，最终文本仍交给引擎做 JSON 校验。
func estimateTokens(text string) int {
	ascii, other := 0, 0
	for _, r := range text {
		if r < 128 {
			ascii++
		} else {
			other++
		}
	}
	return (ascii+3)/4 + other + 1
}

func messagesTokens(messages []ai.ChatMessage, specs []ai.ChatToolSpec) int {
	total := 0
	for _, message := range messages {
		total += estimateTokens(message.Content) + estimateTokens(message.ToolCallID) + 8
		for _, call := range message.ToolCalls {
			total += estimateTokens(call.Name) + estimateTokens(string(call.Arguments)) + 8
		}
	}
	data, _ := json.Marshal(specs)
	return total + estimateTokens(string(data))
}

// compressMessages 在本地预算内压缩较早的工具结果；完整保留 system/user 与调用关联。
func compressMessages(messages []ai.ChatMessage, specs []ai.ChatToolSpec, budget int) ([]ai.ChatMessage, bool) {
	if budget <= 0 || messagesTokens(messages, specs) <= budget {
		return messages, true
	}
	compressed := append([]ai.ChatMessage(nil), messages...)
	for _, limit := range []int{1200, 300, 80} {
		for i := range compressed {
			if compressed[i].Role == "tool" && len(compressed[i].Content) > limit {
				compressed[i].Content = clipToolText(compressed[i].Content, limit) + "\n（已按上下文预算压缩）"
			}
		}
		if messagesTokens(compressed, specs) <= budget {
			return compressed, true
		}
	}
	return compressed, false
}

func chatWithRoleTools(ctx context.Context, client *ai.Client, system, user string, tools []roleTool, contextTokens int) (ai.ChatResult, []seoteam.ToolLog, error) {
	if !client.SupportsTools() || len(tools) == 0 {
		result, err := client.ChatDetailed(ctx, system, user)
		return result, nil, err
	}
	note := "你可以调用已授权的只读工具补充说明；工具结果不改变证据边界，最终仍只返回约定 JSON。可用工具：" + toolNames(tools)
	messages := []ai.ChatMessage{
		{Role: "system", Content: system + "\n\n" + note},
		{Role: "user", Content: user},
	}
	specs := toolSpecs(tools)
	var logs []seoteam.ToolLog
	var in, out *int
	var model string
	calls := 0
	for turn := 0; turn < 4; turn++ {
		compressed, ok := compressMessages(messages, specs, contextTokens)
		if !ok {
			return ai.ChatResult{}, logs, errors.New("角色上下文超出预算，已停止工具调用")
		}
		messages = compressed
		step, err := client.ChatStep(ctx, messages, specs)
		if err != nil {
			return ai.ChatResult{}, logs, err
		}
		if step.Model != "" {
			model = step.Model
		}
		usageAdd(&in, step.InputTokens)
		usageAdd(&out, step.OutputTokens)
		if len(step.ToolCalls) == 0 {
			return ai.ChatResult{Text: step.Text, Model: model, InputTokens: in, OutputTokens: out}, logs, nil
		}
		messages = append(messages, ai.ChatMessage{Role: "assistant", Content: step.Text, ToolCalls: step.ToolCalls})
		for _, call := range step.ToolCalls {
			calls++
			if calls > 4 {
				return ai.ChatResult{}, logs, errors.New("工具调用次数超限")
			}
			tool, ok := findTool(tools, call.Name)
			result, toolErr := "", error(nil)
			if !ok {
				toolErr = errors.New("工具不在本次授权范围")
			} else {
				func() {
					defer func() {
						if recover() != nil {
							toolErr = errors.New("工具执行失败")
						}
					}()
					result, toolErr = tool.Run(ctx, call.Arguments)
				}()
			}
			if toolErr != nil {
				result = "工具执行失败：" + toolErr.Error()
			}
			log := seoteam.ToolLog{Name: call.Name, Args: argsSummary(call.Arguments), Result: clipToolText(result, 2000)}
			if toolErr != nil {
				log.Error = toolErr.Error()
			}
			logs = append(logs, log)
			messages = append(messages, ai.ChatMessage{Role: "tool", ToolCallID: call.ID, Content: result})
		}
	}
	return ai.ChatResult{}, logs, errors.New("工具调用轮次超限")
}

func toolNames(tools []roleTool) string {
	names := make([]string, 0, len(tools))
	for _, tool := range tools {
		names = append(names, tool.Name)
	}
	return strings.Join(names, "、")
}

// roleToolNames 是设置页允许勾选的稳定工具顺序。
var roleToolNames = []string{toolUseSkill, toolListSkills, toolGetEvidence, toolListReports, toolRunReport, toolListMCP, toolRunMCP}

func knownRoleTool(name string) bool {
	for _, known := range roleToolNames {
		if name == known {
			return true
		}
	}
	return false
}
