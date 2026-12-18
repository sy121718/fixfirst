package imbot

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"mygo-seo/internal/ai"
	"mygo-seo/internal/aicfg"
	"mygo-seo/internal/airuntime"
	"mygo-seo/internal/automation"
	"mygo-seo/internal/mcp"
)

const pendingActionTTL = 5 * time.Minute

var botReadOnlyMCPTools = map[string]bool{
	"seo_sites": true, "seo_next": true, "seo_report": true, "seo_page": true,
	"seo_compare": true, "seo_index": true, "seo_data": true, "seo_lint": true,
	"seo_crawl": true, "seo_internal_links": true, "seo_list_providers": true,
	"seo_describe_provider": true,
	"seo_portfolio_summary": true, "seo_portfolio_rank_tracking": true,
	"seo_portfolio_notes": true, "seo_portfolio_decay_overview": true,
	"seo_site_sparkline": true, "seo_query_changes": true, "seo_striking_distance": true,
	"seo_cannibalization": true, "seo_core_update_impact": true, "seo_query_detail": true,
}

var botGatedMCPTools = map[string]bool{
	"seo_submit":       true,
	"seo_research":     true,
	"seo_run_provider": true,
}

// RouterDeps 注入机器人路由器所需的业务依赖。
type RouterDeps struct {
	MCP        *mcp.Server
	Automation *automation.Service
	Sites      func(context.Context) ([]SiteOption, error)
	AIClient   func(profileID string) (airuntime.Client, error)
	History    *HistoryStore
	Config     func() Config
	OnBind     func(code string, chat BoundChat) (bool, error)
	OnUnbind   func(Platform, string) error
	Send       func(context.Context, Platform, OutgoingMessage) error
	Now        func() time.Time
}

type pendingAction struct {
	Code      string
	Platform  Platform
	ChatID    string
	SenderID  string
	ToolName  string
	Arguments json.RawMessage
	Summary   string
	ExpiresAt time.Time
}

// Router 把入站消息路由到快捷斜杠指令或 AI + MCP 工具链。
type Router struct {
	deps      RouterDeps
	pendingMu sync.Mutex
	pending   map[string]pendingAction
}

// NewRouter 创建机器人消息路由器。
func NewRouter(deps RouterDeps) *Router {
	if deps.AIClient == nil {
		deps.AIClient = defaultAIClientFactory
	}
	if deps.Now == nil {
		deps.Now = func() time.Time { return time.Now().UTC() }
	}
	return &Router{
		deps:    deps,
		pending: make(map[string]pendingAction),
	}
}

func defaultAIClientFactory(profileID string) (airuntime.Client, error) {
	profileID = strings.TrimSpace(profileID)
	if profileID == "" {
		profileID = aicfg.DefaultProfileID
	}
	return aicfg.ChatClient(profileID)
}

// HandleMessage 处理已通过策略层的单条消息并发送响应。
func (r *Router) HandleMessage(ctx context.Context, msg IncomingMessage) {
	if r == nil || r.deps.Send == nil {
		return
	}
	text := strings.TrimSpace(msg.Text)
	if text == "" {
		return
	}
	if strings.HasPrefix(text, "/") {
		reply := r.handleCommand(ctx, msg, text)
		reply.ChatID = msg.ChatID
		reply.ChatType = msg.ChatType
		reply.ReplyToID = msg.MessageID
		_ = r.deps.Send(ctx, msg.Platform, reply)
		return
	}

	reply := r.handleAI(ctx, msg, text)
	reply.ChatID = msg.ChatID
	reply.ChatType = msg.ChatType
	reply.ReplyToID = msg.MessageID
	_ = r.deps.Send(ctx, msg.Platform, reply)
}

func (r *Router) handleCommand(ctx context.Context, msg IncomingMessage, text string) OutgoingMessage {
	fields := strings.Fields(text)
	cmd := strings.ToLower(fields[0])
	// 兼容 Telegram `/cmd@botname` 形式。
	if at := strings.Index(cmd, "@"); at > 0 {
		cmd = cmd[:at]
	}
	args := fields[1:]
	sessKey := SessionKey(msg.Platform, msg.ChatID)

	switch cmd {
	case "/bind":
		if len(args) == 0 {
			return OutgoingMessage{Text: "用法：`/bind <绑定码>`（在桌面端「设置 → 机器人接入」生成）。"}
		}
		if r.deps.OnBind == nil {
			return OutgoingMessage{Text: "绑定服务未就绪。"}
		}
		label := strings.TrimSpace(msg.SenderName)
		if label == "" {
			label = fmt.Sprintf("%s · %s", PlatformLabel(msg.Platform), clipRunes(msg.ChatID, 20))
		} else {
			label = fmt.Sprintf("%s · %s", PlatformLabel(msg.Platform), label)
		}
		chat := BoundChat{
			Platform:       msg.Platform,
			ChatID:         msg.ChatID,
			ChatType:       msg.ChatType,
			UserID:         msg.SenderID,
			Label:          label,
			ReceiveReports: true,
			BoundAt:        r.deps.Now(),
		}
		ok, err := r.deps.OnBind(args[0], chat)
		if err != nil {
			return OutgoingMessage{Text: "保存绑定失败：" + err.Error()}
		}
		if !ok {
			return OutgoingMessage{Text: "绑定码无效或已过期，请在 FixFirst 桌面端重新生成。"}
		}
		return OutgoingMessage{
			Title:    "FixFirst 绑定成功",
			Markdown: "当前会话已成功绑定到 FixFirst SEO 工作台，默认已开启每日汇报推送。\n\n发送 `/help` 查看全部指令，或直接用自然语言提问（如：`总结今天全盘流量情况`）。",
			Text:     "当前会话已成功绑定到 FixFirst SEO 工作台，默认已开启每日汇报推送。发送 /help 查看指令。",
			UseCard:  true,
		}

	case "/unbind":
		if r.deps.OnUnbind == nil {
			return OutgoingMessage{Text: "解绑服务未就绪。"}
		}
		if err := r.deps.OnUnbind(msg.Platform, msg.ChatID); err != nil {
			return OutgoingMessage{Text: "解除绑定失败：" + err.Error()}
		}
		return OutgoingMessage{Text: "已解除当前会话与 FixFirst 的绑定。"}

	case "/help", "/start":
		activeSite := r.resolveActiveSite(sessKey)
		if activeSite == "" {
			activeSite = "未指定（使用全盘或自动识别）"
		}
		md := strings.Join([]string{
			"**可用快捷指令**",
			"- `/sites` — 列出已连接的站点",
			"- `/site <域名>` — 切换当前会话默认站点（当前：`" + activeSite + "`）",
			"- `/daily [站点]` — 立即生成并推送今日 SEO 简报",
			"- `/report <报告ID> [站点]` — 运行指定报告（如 `quick-wins`、`index-coverage`）",
			"- `/tasks` — 查看最近自动化任务与定时计划",
			"- `/run <工作流ID> [站点]` — 触发自动化工作流（如 `daily-opportunities`、`content-decay`）",
			"- `/confirm <确认码>` / `/cancel <确认码>` — 批准或取消写/付费动作",
			"- `/clear` — 清空当前 AI 对话上下文",
			"- `/unbind` — 解绑当前会话",
			"",
			"也可以直接发自然语言（例如：`example.com 哪些词排在 3-20 名机会最大？`）。",
		}, "\n")
		return OutgoingMessage{Title: "FixFirst SEO 机器人指南", Markdown: md, Text: md, UseCard: true}

	case "/sites":
		sites := r.listSites(ctx)
		if len(sites) == 0 {
			return OutgoingMessage{Text: "暂无可用站点（请先在 FixFirst 中登录 Google Search Console）。"}
		}
		active := r.resolveActiveSite(sessKey)
		var b strings.Builder
		b.WriteString("**已连接站点**\n")
		for _, s := range sites {
			mark := ""
			if s.Key == active {
				mark = "（当前）"
			}
			fmt.Fprintf(&b, "- `%s`%s\n", s.Key, mark)
		}
		b.WriteString("\n使用 `/site <域名>` 切换当前默认站点。")
		return OutgoingMessage{Title: "站点列表", Markdown: b.String(), Text: b.String(), UseCard: true}

	case "/site":
		if len(args) == 0 {
			cur := r.resolveActiveSite(sessKey)
			if cur == "" {
				return OutgoingMessage{Text: "当前未设置默认站点。用法：`/site <域名>`。"}
			}
			return OutgoingMessage{Text: "当前默认站点：`" + cur + "`"}
		}
		target := r.matchSite(ctx, args[0])
		if err := r.deps.History.SetActiveSite(sessKey, target); err != nil {
			return OutgoingMessage{Text: "切换站点失败：" + err.Error()}
		}
		return OutgoingMessage{Text: "已将当前会话默认站点切换为：`" + target + "`"}

	case "/daily":
		site := r.resolveActiveSite(sessKey)
		if len(args) > 0 {
			site = r.matchSite(ctx, args[0])
		}
		title, md := BuildDailyBrief(ctx, r.deps, site)
		return OutgoingMessage{Title: title, Markdown: md, Text: md, UseCard: true}

	case "/report":
		if len(args) == 0 {
			return OutgoingMessage{Text: "用法：`/report <报告ID> [站点]`，例如 `/report quick-wins`。"}
		}
		if r.deps.MCP == nil {
			return OutgoingMessage{Text: "MCP 执行器未接入。"}
		}
		reportID := strings.TrimSpace(args[0])
		site := r.resolveActiveSite(sessKey)
		if len(args) > 1 {
			site = r.matchSite(ctx, args[1])
		}
		if site == "" {
			return OutgoingMessage{Text: "请先用 `/site <域名>` 指定站点，或在指令后带上站点。"}
		}
		sites := r.listSites(ctx)
		payload, _ := json.Marshal(map[string]any{
			"workspaceId": 1,
			"siteId":      resolveSiteID(sites, site),
			"site":        site,
			"section":     reportID,
		})
		res, err := r.deps.MCP.CallTool(ctx, "seo_report", payload)
		if err != nil {
			return OutgoingMessage{Text: "运行报告失败：" + err.Error()}
		}
		md := fmt.Sprintf("- **站点**：`%s`\n- **报告**：`%s`\n- **状态**：%s\n\n%s",
			site, reportID, res.Status, summarizeResultData(res.Data))
		return OutgoingMessage{Title: "SEO 报告 · " + reportID, Markdown: md, Text: md, UseCard: true}

	case "/tasks":
		if r.deps.Automation == nil {
			return OutgoingMessage{Text: "自动化任务服务未接入（常驻调度器或桌面任务中心未启用）。"}
		}
		tasks := r.deps.Automation.List()
		schedules := r.deps.Automation.ListSchedules()
		var b strings.Builder
		b.WriteString("**最近自动化任务**\n")
		if len(tasks) == 0 {
			b.WriteString("- 暂无执行记录\n")
		} else {
			limit := len(tasks)
			if limit > 8 {
				limit = 8
			}
			for _, t := range tasks[:limit] {
				fmt.Fprintf(&b, "- `%s` | %s · %s | **%s**（%s）\n",
					t.ID, orFallback(t.SiteLabel, t.SiteKey), orFallback(t.WorkflowTitle, t.Workflow),
					t.Status, t.UpdatedAt.Local().Format("01-02 15:04"))
			}
		}
		if len(schedules) > 0 {
			b.WriteString("\n**已配置定时计划**\n")
			for _, sc := range schedules {
				state := "停用"
				if sc.Enabled {
					state = "启用"
				}
				fmt.Fprintf(&b, "- %s · %s（%s %02d:%02d，%s）\n",
					orFallback(sc.SiteLabel, sc.SiteKey), sc.WorkflowTitle, sc.Frequency, sc.Hour, sc.Minute, state)
			}
		}
		return OutgoingMessage{Title: "FixFirst 任务与计划", Markdown: b.String(), Text: b.String(), UseCard: true}

	case "/run":
		if r.deps.Automation == nil {
			return OutgoingMessage{Text: "自动化任务服务未接入。"}
		}
		if len(args) == 0 {
			presets := r.deps.Automation.Presets()
			var b strings.Builder
			b.WriteString("用法：`/run <工作流ID> [站点]`\n\n**可用工作流**\n")
			for _, wf := range presets {
				fmt.Fprintf(&b, "- `%s`：%s\n", wf.ID, wf.Title)
			}
			return OutgoingMessage{Title: "自动化工作流", Markdown: b.String(), Text: b.String(), UseCard: true}
		}
		workflowID := strings.TrimSpace(args[0])
		siteKey := r.resolveActiveSite(sessKey)
		if len(args) > 1 {
			siteKey = r.matchSite(ctx, args[1])
		}
		if siteKey == "" {
			sites := r.listSites(ctx)
			if len(sites) > 0 {
				siteKey = sites[0].Key
			}
		}
		if siteKey == "" {
			return OutgoingMessage{Text: "未找到可用站点，请用 `/run <工作流ID> <站点>` 指定。"}
		}
		sites := r.listSites(ctx)
		siteObj := automation.Site{
			Key:    siteKey,
			Domain: siteKey,
			Label:  siteKey,
		}
		siteObj.Scope.Level = "site"
		siteObj.Scope.WorkspaceID = 1
		siteObj.Scope.SiteID = resolveSiteID(sites, siteKey)
		task, err := r.deps.Automation.Start(ctx, siteObj, workflowID)
		if err != nil {
			return OutgoingMessage{Text: "启动任务失败：" + err.Error()}
		}
		return OutgoingMessage{
			Title:    "任务已入队",
			Markdown: fmt.Sprintf("已触发 `%s`（站点：`%s`），任务 ID：`%s`。\n完成后会自动把结果摘要推送到这里。", workflowID, siteKey, task.ID),
			Text:     fmt.Sprintf("已触发 %s（%s），任务 ID：%s。", workflowID, siteKey, task.ID),
			UseCard:  true,
		}

	case "/clear":
		_ = r.deps.History.Clear(sessKey)
		return OutgoingMessage{Text: "已清空当前会话的 AI 对话上下文。"}

	case "/confirm":
		if len(args) == 0 {
			return OutgoingMessage{Text: "用法：`/confirm <确认码>`"}
		}
		return r.confirmPending(ctx, msg, args[0])

	case "/cancel":
		if len(args) == 0 {
			return OutgoingMessage{Text: "用法：`/cancel <确认码>`"}
		}
		return r.cancelPending(msg, args[0])

	default:
		return OutgoingMessage{Text: "未知指令 `" + cmd + "`，发送 `/help` 查看支持的指令。"}
	}
}

func (r *Router) handleAI(ctx context.Context, msg IncomingMessage, text string) OutgoingMessage {
	cfg := r.currentConfig()
	client, err := r.deps.AIClient(cfg.AIProfileID)
	if err != nil || client == nil {
		tip := "尚未配置可用的 AI 对话模型，暂无法回答自然语言问题。\n请在 FixFirst 桌面端「设置 → 模型供应商」完成配置。\n\n你仍然可以直接使用 `/daily`、`/sites`、`/report`、`/tasks`、`/run` 等快捷指令。"
		if err != nil && !errors.Is(err, ai.ErrNotConfigured) {
			tip = "加载 AI 模型连接失败，请检查「设置 → 模型供应商」配置。\n\n你仍然可以使用 `/daily`、`/sites`、`/tasks` 等快捷指令。"
		}
		return OutgoingMessage{Text: tip}
	}

	sessKey := SessionKey(msg.Platform, msg.ChatID)
	activeSite := r.resolveActiveSite(sessKey)
	sites := r.listSites(ctx)
	tools := r.buildTools(ctx, msg, cfg, activeSite, sites)

	var promptBuilder strings.Builder
	recent := r.deps.History.Recent(sessKey, 12)
	if len(recent) > 0 {
		promptBuilder.WriteString("【最近对话上下文】\n")
		for _, h := range recent {
			fmt.Fprintf(&promptBuilder, "%s: %s\n", h.Role, h.Content)
		}
		promptBuilder.WriteString("\n【当前用户问题】\n")
	}
	promptBuilder.WriteString(text)

	siteHint := activeSite
	if siteHint == "" && len(sites) > 0 {
		names := make([]string, 0, len(sites))
		for _, s := range sites {
			names = append(names, s.Key)
		}
		siteHint = "未固定默认站点，可用站点有：" + strings.Join(names, ", ")
	}
	systemPrompt := fmt.Sprintf(
		"你是 FixFirst（go_seo）内置的 SEO 助手，正在通过聊天软件协助用户查看数据、排查问题并控制工作台任务。\n"+
			"当前日期：%s\n当前站点上下文：%s\n"+
			"要求：\n1. 严格只陈述工具实际返回的真实数字、状态与事实，缺依赖时如实说明，不得猜测或编造。\n"+
			"2. 回复尽量适合手机聊天阅读（简洁重点列表 + 关键数字）。\n"+
			"3. 如果写入或付费工具返回了待确认码，必须把确认码和动作参数原样告诉用户，让用户回复 `/confirm <确认码>`。",
		r.deps.Now().Local().Format("2006-01-02"),
		orFallback(siteHint, "暂无站点"),
	)

	res, _, runErr := airuntime.Run(ctx, client, systemPrompt, promptBuilder.String(), tools, airuntime.Budget{
		TaskTimeout:    90 * time.Second,
		RequestTimeout: 45 * time.Second,
		FinalTimeout:   30 * time.Second,
		ToolCalls:      6,
		ContextTokens:  24000,
	})
	if runErr != nil {
		return OutgoingMessage{Text: "AI 处理失败：" + clipRunes(runErr.Error(), 240)}
	}
	answer := strings.TrimSpace(res.Text)
	if answer == "" {
		answer = "已完成查询，但模型未生成回复正文。"
	}
	_ = r.deps.History.Append(sessKey, "user", text)
	_ = r.deps.History.Append(sessKey, "assistant", answer)
	return OutgoingMessage{
		Title:    "FixFirst SEO 助手",
		Markdown: answer,
		Text:     answer,
		UseCard:  true,
	}
}

func (r *Router) buildTools(ctx context.Context, msg IncomingMessage, cfg Config, activeSite string, sites []SiteOption) []airuntime.Tool {
	var tools []airuntime.Tool
	if r.deps.MCP != nil {
		for _, spec := range r.deps.MCP.ListTools() {
			toolSpec := spec
			isRead := botReadOnlyMCPTools[toolSpec.Name]
			isGated := botGatedMCPTools[toolSpec.Name]
			if !isRead && !isGated {
				continue
			}
			desc := toolSpec.Description
			if isGated {
				desc += "（写/付费操作：调用后会生成确认码等待用户在聊天中发送 /confirm 批准）"
			}
			tools = append(tools, airuntime.Tool{
				Name:        toolSpec.Name,
				Description: desc,
				Parameters:  normalizeToolSchema(toolSpec.InputSchema),
				Run: func(toolCtx context.Context, rawArgs json.RawMessage) (string, error) {
					argsMap := map[string]json.RawMessage{}
					if len(rawArgs) > 0 && string(rawArgs) != "null" {
						if err := json.Unmarshal(rawArgs, &argsMap); err != nil {
							return "", errors.New("参数必须是 JSON 对象")
						}
					}
					if activeSite != "" {
						if _, has := argsMap["site"]; !has {
							if _, hasURL := argsMap["siteUrl"]; !hasURL {
								b, _ := json.Marshal(activeSite)
								argsMap["site"] = b
							}
						}
					}
					targetSite := activeSite
					if rawSite, ok := argsMap["site"]; ok {
						var s string
						if json.Unmarshal(rawSite, &s) == nil && strings.TrimSpace(s) != "" {
							targetSite = strings.TrimSpace(s)
						}
					}
					if _, hasWS := argsMap["workspaceId"]; !hasWS {
						argsMap["workspaceId"] = json.RawMessage("1")
					}
					if _, hasSiteID := argsMap["siteId"]; !hasSiteID {
						sid := resolveSiteID(sites, targetSite)
						argsMap["siteId"] = json.RawMessage(fmt.Sprintf("%d", sid))
					}
					payload, _ := json.Marshal(argsMap)

					if isGated && cfg.AllowWriteConfirm {
						act := r.registerPending(msg, toolSpec.Name, payload)
						return fmt.Sprintf("该操作属于写入或付费动作，尚未执行。请向用户展示动作摘要并提示回复 `/confirm %s`（5 分钟内有效）或 `/cancel %s`。\n动作：%s\n参数：%s",
							act.Code, act.Code, toolSpec.Name, clipRunes(string(payload), 400)), nil
					}
					if isGated {
						argsMap["confirm"] = json.RawMessage("true")
						payload, _ = json.Marshal(argsMap)
					}
					result, err := r.deps.MCP.CallTool(toolCtx, toolSpec.Name, payload)
					if err != nil {
						return "", err
					}
					encoded, _ := json.Marshal(result)
					return airuntime.ClipText(string(encoded), 8<<10), nil
				},
			})
		}
	}

	if r.deps.Automation != nil {
		tools = append(tools,
			airuntime.Tool{
				Name:        "bot_list_tasks",
				Description: "查看 FixFirst 本机自动化任务列表与可用预设工作流。",
				Parameters:  json.RawMessage(`{"type":"object","properties":{}}`),
				Run: func(context.Context, json.RawMessage) (string, error) {
					out := map[string]any{
						"presets": r.deps.Automation.Presets(),
						"tasks":   r.deps.Automation.List(),
					}
					b, _ := json.Marshal(out)
					return airuntime.ClipText(string(b), 6<<10), nil
				},
			},
			airuntime.Tool{
				Name:        "bot_run_workflow",
				Description: "立即在后台启动一个 FixFirst 只读自动化工作流（如 daily-opportunities、index-health、content-decay、technical-queue、daily-monitoring-skill）。",
				Parameters:  json.RawMessage(`{"type":"object","properties":{"workflowId":{"type":"string"},"site":{"type":"string"}},"required":["workflowId"]}`),
				Run: func(toolCtx context.Context, rawArgs json.RawMessage) (string, error) {
					var in struct {
						WorkflowID string `json:"workflowId"`
						Site       string `json:"site"`
					}
					if err := json.Unmarshal(rawArgs, &in); err != nil {
						return "", errors.New("参数格式无效")
					}
					siteKey := strings.TrimSpace(in.Site)
					if siteKey == "" {
						siteKey = activeSite
					}
					if siteKey == "" && len(sites) > 0 {
						siteKey = sites[0].Key
					}
					if siteKey == "" {
						return "", errors.New("未指定站点")
					}
					siteObj := automation.Site{Key: siteKey, Domain: siteKey, Label: siteKey}
					siteObj.Scope.Level = "site"
					siteObj.Scope.WorkspaceID = 1
					siteObj.Scope.SiteID = resolveSiteID(sites, siteKey)
					task, err := r.deps.Automation.Start(toolCtx, siteObj, strings.TrimSpace(in.WorkflowID))
					if err != nil {
						return "", err
					}
					b, _ := json.Marshal(map[string]any{"taskId": task.ID, "status": task.Status, "site": siteKey})
					return string(b), nil
				},
			},
		)
	}
	return tools
}

func (r *Router) registerPending(msg IncomingMessage, toolName string, args json.RawMessage) pendingAction {
	code := generateActionCode()
	act := pendingAction{
		Code:      code,
		Platform:  msg.Platform,
		ChatID:    msg.ChatID,
		SenderID:  msg.SenderID,
		ToolName:  toolName,
		Arguments: append(json.RawMessage(nil), args...),
		Summary:   fmt.Sprintf("%s %s", toolName, clipRunes(string(args), 240)),
		ExpiresAt: r.deps.Now().Add(pendingActionTTL),
	}
	r.pendingMu.Lock()
	defer r.pendingMu.Unlock()
	now := r.deps.Now()
	for k, existing := range r.pending {
		if !now.Before(existing.ExpiresAt) {
			delete(r.pending, k)
		}
	}
	r.pending[code] = act
	return act
}

func (r *Router) confirmPending(ctx context.Context, msg IncomingMessage, code string) OutgoingMessage {
	code = strings.ToUpper(strings.TrimSpace(code))
	r.pendingMu.Lock()
	act, ok := r.pending[code]
	if ok {
		if !r.deps.Now().Before(act.ExpiresAt) {
			delete(r.pending, code)
			r.pendingMu.Unlock()
			return OutgoingMessage{Text: "确认码已过期，请重新发起请求。"}
		}
		if act.Platform != msg.Platform || act.ChatID != msg.ChatID || act.SenderID != msg.SenderID {
			r.pendingMu.Unlock()
			return OutgoingMessage{Text: "无权确认其他会话或他人发起的操作。"}
		}
		delete(r.pending, code)
	}
	r.pendingMu.Unlock()

	if !ok {
		return OutgoingMessage{Text: "未找到待确认的操作码 `" + code + "`。"}
	}
	if r.deps.MCP == nil {
		return OutgoingMessage{Text: "MCP 执行器未接入。"}
	}

	argsMap := map[string]json.RawMessage{}
	_ = json.Unmarshal(act.Arguments, &argsMap)
	argsMap["confirm"] = json.RawMessage("true")
	payload, _ := json.Marshal(argsMap)

	res, err := r.deps.MCP.CallTool(ctx, act.ToolName, payload)
	if err != nil {
		return OutgoingMessage{Text: fmt.Sprintf("执行 `%s` 失败：%v", act.ToolName, err)}
	}
	md := fmt.Sprintf("已批准并执行 `%s`（状态：%s）：\n\n%s", act.ToolName, res.Status, summarizeResultData(res.Data))
	return OutgoingMessage{Title: "操作已执行 · " + act.ToolName, Markdown: md, Text: md, UseCard: true}
}

func (r *Router) cancelPending(msg IncomingMessage, code string) OutgoingMessage {
	code = strings.ToUpper(strings.TrimSpace(code))
	r.pendingMu.Lock()
	defer r.pendingMu.Unlock()
	act, ok := r.pending[code]
	if !ok {
		return OutgoingMessage{Text: "未找到待确认的操作码 `" + code + "`。"}
	}
	if act.Platform != msg.Platform || act.ChatID != msg.ChatID || act.SenderID != msg.SenderID {
		return OutgoingMessage{Text: "无权取消其他会话或他人发起的操作。"}
	}
	delete(r.pending, code)
	return OutgoingMessage{Text: "已取消待确认操作 `" + code + "`（" + act.ToolName + "）。"}
}

func (r *Router) currentConfig() Config {
	if r.deps.Config != nil {
		return r.deps.Config()
	}
	return DefaultConfig()
}

func (r *Router) resolveActiveSite(sessKey string) string {
	if s := r.deps.History.GetActiveSite(sessKey); s != "" {
		return s
	}
	return strings.TrimSpace(r.currentConfig().DefaultSite)
}

func (r *Router) listSites(ctx context.Context) []SiteOption {
	if r.deps.Sites != nil {
		if sites, err := r.deps.Sites(ctx); err == nil && len(sites) > 0 {
			return sites
		}
	}
	return fetchSitesViaMCP(ctx, r.deps.MCP)
}

func (r *Router) matchSite(ctx context.Context, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	sites := r.listSites(ctx)
	for _, s := range sites {
		if strings.EqualFold(s.Key, raw) || strings.Contains(strings.ToLower(s.Key), strings.ToLower(raw)) {
			return s.Key
		}
	}
	return raw
}

func normalizeToolSchema(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return json.RawMessage(`{"type":"object","additionalProperties":true}`)
	}
	return raw
}

func generateActionCode() string {
	buf := make([]byte, 4)
	_, _ = rand.Read(buf)
	var b strings.Builder
	b.WriteString("OK-")
	for _, v := range buf {
		b.WriteByte(pairingCodeAlphabet[int(v)%len(pairingCodeAlphabet)])
	}
	return b.String()
}
