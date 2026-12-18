package ui

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"mygo-seo/internal/ai"
	"mygo-seo/internal/airuntime"
	"mygo-seo/internal/articlelib"
	"mygo-seo/internal/contracts"
	"mygo-seo/internal/docbase"
	"mygo-seo/internal/mcp"
	"mygo-seo/internal/seoteam"
	"mygo-seo/internal/skills"
)

const (
	toolUseSkill        = "use_skill"
	toolListSkills      = "list_skills"
	toolGetEvidence     = "get_evidence"
	toolListReports     = "list_reports"
	toolRunReport       = "run_report"
	toolListMCP         = "list_mcp_tools"
	toolRunMCP          = "run_mcp_tool"
	toolBrowserStatus   = "browser_status"
	toolRunBrowser      = "run_browser_tool"
	toolSearchKnowledge = "search_knowledge"
	toolGetKnowledge    = "get_knowledge"
	toolSaveKnowledge   = "save_knowledge"
	toolSaveArticle     = "save_article_draft"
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
	Package                 skills.SkillPackage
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
		entry := skillEntry{Name: pkg.Name, Description: pkg.Description, Body: pkg.SKILL, Package: pkg.Package}
		if i, ok := index[pkg.Name]; ok {
			catalog[i] = entry
			continue
		}
		index[pkg.Name] = len(catalog)
		catalog = append(catalog, entry)
	}
	return catalog
}

type roleTool = airuntime.Tool

// roleToolDeps 是构造工具时注入的只读数据源；模型不能覆盖站点。
type roleToolDeps struct {
	Evidence        map[string]string
	Reports         ReportRunner
	Scope           contracts.Scope
	SiteKey         string
	GA4Property     string
	AllowReports    bool
	Role            string
	PermissionMode  string // "review" | "default" | "auto" | "turbo"
	OpenReadDB      func() (*sql.DB, error)
	OpenWriteDB     func() (*sql.DB, error)
	Articles        *articlelib.Store
	RequestApproval func(ctx context.Context, tool, params string) (bool, error)
}

func needsApproval(mode string, isLocalWrite, isRemoteGated bool) bool {
	switch mode {
	case "turbo":
		return false
	case "auto":
		return isRemoteGated
	case "review":
		return true
	default: // "default"
		return isLocalWrite || isRemoteGated
	}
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
	readBudget := 96 << 10
	var readMu sync.Mutex
	for _, name := range toolNames {
		switch name {
		case toolUseSkill:
			if len(allowed) == 0 {
				return nil, errors.New("启用 use_skill 需要至少选择一个技能")
			}
			tools = append(tools, roleTool{
				Name: toolUseSkill, Protected: true, Description: "加载本角色已选技能的说明；只读，不执行外部操作。",
				Parameters: json.RawMessage(`{"type":"object","properties":{"name":{"type":"string","description":"已选技能名"},"file":{"type":"string","description":"参考文件相对路径"},"section":{"type":"string","description":"Markdown 章节标题"}},"required":["name"],"additionalProperties":false}`),
				Run: func(_ context.Context, args json.RawMessage) (string, error) {
					var input struct {
						Name    string `json:"name"`
						File    string `json:"file"`
						Section string `json:"section"`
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
					if entry.Package.Root == "" {
						if input.File != "" || input.Section != "" {
							return "", errors.New("内置说明没有参考文件")
						}
						return entry.Body, nil
					}
					readMu.Lock()
					defer readMu.Unlock()
					if readBudget <= 0 {
						return "", errors.New("技能读取总预算已用尽")
					}
					if name == "avoid-ai-writing" && (input.File == "" || input.File == "SKILL.md") && input.Section == "" {
						return "", errors.New("请分别指定 Workspace Integration Rule 与 What to remove or fix 章节")
					}
					read, err := entry.Package.ReadText(input.File, input.Section, readBudget)
					if err != nil {
						return "", err
					}
					readBudget -= len(read.Content)
					if read.Truncated {
						return read.Content + "\n（已达技能读取上限，请按章节继续读取）", nil
					}
					return read.Content, nil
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
					return airuntime.ClipText(strings.TrimSpace(b.String()), 8<<10), nil
				},
			})
		case toolGetEvidence:
			tools = append(tools, roleTool{
				Name: toolGetEvidence, Protected: true, Description: "读取本角色已获准看到的证据摘要；只读，不访问新数据。",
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
					return airuntime.ClipText(summary, 2000), nil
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
					return airuntime.ClipText(strings.Join(readOnlyReportIDs(), "\n"), 8<<10), nil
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
					return airuntime.ClipText(string(data), 8<<10), nil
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
					return airuntime.ClipText(strings.TrimSpace(b.String()), 8<<10), nil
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
						if needsApproval(deps.PermissionMode, false, true) {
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
						}
						params["confirm"] = json.RawMessage("true")
					}
					payload, _ := json.Marshal(params)
					result, err := deps.Reports.RunReport(ctx, contracts.Request{Scope: deps.Scope, Operation: "mcp." + name, Params: payload})
					if err != nil {
						return "", errors.New("MCP 工具执行失败")
					}
					data, _ := json.Marshal(result)
					return airuntime.ClipText(string(data), 8<<10), nil
				},
			})
		case toolBrowserStatus:
			if !deps.AllowReports {
				break
			}
			tools = append(tools, roleTool{
				Name: toolBrowserStatus, Description: "检测本机浏览器扩展与桌面端浏览器桥的连接和安装状态；只读。",
				Parameters: json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
				Run: func(ctx context.Context, _ json.RawMessage) (string, error) {
					if deps.Reports == nil {
						return "", errors.New("浏览器桥服务未接入")
					}
					deviceScope := contracts.Scope{Level: contracts.ScopeDevice}
					result, err := deps.Reports.RunReport(ctx, contracts.Request{Scope: deviceScope, Operation: "browser.status", Params: json.RawMessage(`{}`)})
					if err != nil {
						return "", errors.New("检测浏览器扩展状态失败：" + err.Error())
					}
					data, _ := json.Marshal(result)
					return airuntime.ClipText(string(data), 8<<10), nil
				},
			})
		case toolRunBrowser:
			if !deps.AllowReports {
				break
			}
			tools = append(tools, roleTool{
				Name: toolRunBrowser, Description: "调用浏览器扩展工具（支持 tabs.list、dom.read、dom.snapshot、render，以及需审批的 install）。",
				Parameters: json.RawMessage(`{"type":"object","properties":{"name":{"type":"string","description":"子操作名：tabs.list / dom.read / dom.snapshot / render / install"},"params":{"type":"object","description":"操作参数"}},"required":["name"],"additionalProperties":false}`),
				Run: func(ctx context.Context, args json.RawMessage) (string, error) {
					var input struct {
						Name   string          `json:"name"`
						Params json.RawMessage `json:"params"`
					}
					if err := json.Unmarshal(args, &input); err != nil {
						return "", errors.New("参数格式无效")
					}
					op := strings.TrimPrefix(strings.TrimSpace(input.Name), "browser.")
					readOps := map[string]bool{"status": true, "tabs.list": true, "dom.read": true, "dom.snapshot": true, "render": true}
					if !readOps[op] && op != "install" {
						return "", errors.New("不支持的浏览器操作: " + op)
					}
					if deps.Reports == nil {
						return "", errors.New("浏览器桥服务未接入")
					}
					params := map[string]json.RawMessage{}
					if len(input.Params) > 0 && string(input.Params) != "null" {
						if err := json.Unmarshal(input.Params, &params); err != nil {
							return "", errors.New("params 必须是 JSON 对象")
						}
					}
					if op != "status" && op != "install" && deps.Scope.SiteID > 0 {
						if _, ok := params["siteId"]; !ok {
							rawID, _ := json.Marshal(deps.Scope.SiteID)
							params["siteId"] = rawID
						}
					}
					if op == "install" && needsApproval(deps.PermissionMode, false, true) {
						if deps.RequestApproval == nil {
							return "", errors.New("安装浏览器桥需要人工审批，但审批通道未接入")
						}
						prefix, _ := json.Marshal(params)
						approved, err := deps.RequestApproval(ctx, "browser.install", string(prefix))
						if err != nil {
							return "", err
						}
						if !approved {
							return "用户拒绝，未执行。", nil
						}
					}
					payload, _ := json.Marshal(params)
					opScope := deps.Scope
					if op == "status" || op == "install" {
						opScope = contracts.Scope{Level: contracts.ScopeDevice}
					}
					result, err := deps.Reports.RunReport(ctx, contracts.Request{Scope: opScope, Operation: "browser." + op, Params: payload})
					if err != nil {
						return "", errors.New("浏览器操作执行失败：" + err.Error())
					}
					data, _ := json.Marshal(result)
					return airuntime.ClipText(string(data), 8<<10), nil
				},
			})
		case toolSearchKnowledge, toolGetKnowledge:
			if !deps.AllowReports || deps.OpenReadDB == nil || deps.SiteKey == "" {
				break
			}
			db, err := deps.OpenReadDB()
			if err != nil {
				break
			}
			kbStore, err := docbase.OpenReadOnly(db)
			if err != nil {
				break
			}
			kTools, err := articlelib.KnowledgeTools(kbStore, deps.SiteKey, "")
			if err != nil {
				break
			}
			for _, kt := range kTools {
				if kt.Name == name {
					tools = append(tools, kt)
				}
			}
		case toolSaveKnowledge:
			if !deps.AllowReports || deps.OpenWriteDB == nil || deps.SiteKey == "" {
				break
			}
			tools = append(tools, roleTool{
				Name: toolSaveKnowledge, Description: "将整理好的笔记、结论或资料写入当前站点的本地知识库（docbase）。",
				Parameters: json.RawMessage(`{"type":"object","properties":{"title":{"type":"string","description":"文档标题"},"category":{"type":"string","description":"分类：brand/product/content/technical/market/experience/reference"},"content":{"type":"string","description":"正文内容（Markdown 或纯文本）"},"source":{"type":"string","description":"来源标识，如 ai-chat/2026-12-10-summary"}},"required":["title","content"],"additionalProperties":false}`),
				Run: func(ctx context.Context, args json.RawMessage) (string, error) {
					var input struct {
						Title    string `json:"title"`
						Category string `json:"category"`
						Content  string `json:"content"`
						Source   string `json:"source"`
					}
					if err := json.Unmarshal(args, &input); err != nil {
						return "", errors.New("参数格式无效")
					}
					if strings.TrimSpace(input.Title) == "" || strings.TrimSpace(input.Content) == "" {
						return "", errors.New("标题与正文不能为空")
					}
					if needsApproval(deps.PermissionMode, true, false) {
						if deps.RequestApproval == nil {
							return "", errors.New("写入知识库需要人工审批")
						}
						approved, err := deps.RequestApproval(ctx, toolSaveKnowledge, "标题："+input.Title)
						if err != nil {
							return "", err
						}
						if !approved {
							return "用户拒绝，未写入知识库。", nil
						}
					}
					db, err := deps.OpenWriteDB()
					if err != nil {
						return "", errors.New("无法打开本地知识库写连接")
					}
					store, err := docbase.Open(db)
					if err != nil {
						return "", errors.New("初始化知识库失败：" + err.Error())
					}
					source := strings.TrimSpace(input.Source)
					if source == "" {
						source = "ai-chat/" + time.Now().Format("20060102-150405")
					}
					cat := strings.TrimSpace(input.Category)
					if cat == "" {
						cat = "experience"
					}
					doc, updated, err := store.Ingest(ctx, deps.SiteKey, docbase.DocumentInput{
						Title:    strings.TrimSpace(input.Title),
						Source:   source,
						Kind:     "markdown",
						Category: cat,
						Content:  input.Content,
					})
					if err != nil {
						return "", errors.New("写入知识库失败：" + err.Error())
					}
					action := "已新增"
					if updated {
						action = "已更新"
					}
					return action + "知识库文档（ID=" + doc.ID + "，分类=" + doc.Category + "，标题=" + doc.Title + "）。", nil
				},
			})
		case toolSaveArticle:
			if !deps.AllowReports || deps.Articles == nil {
				break
			}
			tools = append(tools, roleTool{
				Name: toolSaveArticle, Description: "将整理好的文章保存为本地文章库草稿（不直接发布到外部网站）。",
				Parameters: json.RawMessage(`{"type":"object","properties":{"title":{"type":"string","description":"文章标题"},"slug":{"type":"string","description":"URL slug"},"format":{"type":"string","description":"文章类型：comparison/buying_guide/product_guide/flavour_guide/troubleshooting/regulatory_guide/technical_explainer"},"body_html":{"type":"string","description":"正文 HTML"}},"required":["title","body_html"],"additionalProperties":false}`),
				Run: func(ctx context.Context, args json.RawMessage) (string, error) {
					var input struct {
						Title    string `json:"title"`
						Slug     string `json:"slug"`
						Format   string `json:"format"`
						BodyHTML string `json:"body_html"`
					}
					if err := json.Unmarshal(args, &input); err != nil {
						return "", errors.New("参数格式无效")
					}
					if strings.TrimSpace(input.Title) == "" || strings.TrimSpace(input.BodyHTML) == "" {
						return "", errors.New("标题与正文不能为空")
					}
					if needsApproval(deps.PermissionMode, true, false) {
						if deps.RequestApproval == nil {
							return "", errors.New("保存文章草稿需要人工审批")
						}
						approved, err := deps.RequestApproval(ctx, toolSaveArticle, "标题："+input.Title)
						if err != nil {
							return "", err
						}
						if !approved {
							return "用户拒绝，未保存文章草稿。", nil
						}
					}
					format := strings.TrimSpace(input.Format)
					if format == "" {
						format = "technical_explainer"
					}
					ws := deps.Scope.WorkspaceID
					if ws <= 0 {
						ws = 1
					}
					a, err := deps.Articles.CreateArticle(ctx, articlelib.Article{
						WorkspaceID: ws,
						Title:       strings.TrimSpace(input.Title),
						Slug:        strings.TrimSpace(input.Slug),
						Format:      format,
						BodyHTML:    input.BodyHTML,
					})
					if err != nil {
						return "", errors.New("保存文章草稿失败：" + err.Error())
					}
					return "已保存到本地文章库草稿（ID=" + a.ID + "，标题=" + a.Title + "）。", nil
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

func findTool(tools []roleTool, name string) (roleTool, bool) {
	for _, tool := range tools {
		if tool.Name == name {
			return tool, true
		}
	}
	return roleTool{}, false
}

func chatWithRoleTools(ctx context.Context, client *ai.Client, system, user string, tools []roleTool, contextTokens int) (ai.ChatResult, []seoteam.ToolLog, error) {
	return chatWithRoleToolsAndImages(ctx, client, system, user, nil, tools, contextTokens)
}

func chatWithRoleToolsAndImages(ctx context.Context, client *ai.Client, system, user string, images []ai.ChatImage, tools []roleTool, contextTokens int) (ai.ChatResult, []seoteam.ToolLog, error) {
	if client.SupportsTools() && len(tools) > 0 {
		system += "\n\n你可以直接调用已授权的工具获取真实数据或检测状态（如浏览器扩展状态、页面 DOM、报告、MCP、知识库与技能）；写操作或付费调用会自动弹出人工审批。可用工具：" + toolNames(tools)
	}
	result, runtimeLogs, err := airuntime.RunWithImages(ctx, client, system, user, images, tools, airuntime.Budget{RequestTimeout: 90 * time.Second, FinalTimeout: 90 * time.Second, ToolCalls: 8, ContextTokens: contextTokens})
	var logs []seoteam.ToolLog
	for _, log := range runtimeLogs {
		logs = append(logs, seoteam.ToolLog(log))
	}
	return result, logs, err
}

func toolNames(tools []roleTool) string {
	names := make([]string, 0, len(tools))
	for _, tool := range tools {
		names = append(names, tool.Name)
	}
	return strings.Join(names, "、")
}

// roleToolNames 是设置页允许勾选的稳定工具顺序。
var roleToolNames = []string{toolUseSkill, toolListSkills, toolGetEvidence, toolListReports, toolRunReport, toolListMCP, toolRunMCP, toolBrowserStatus, toolRunBrowser, toolSearchKnowledge, toolGetKnowledge, toolSaveKnowledge, toolSaveArticle}

func knownRoleTool(name string) bool {
	for _, known := range roleToolNames {
		if name == known {
			return true
		}
	}
	return false
}
