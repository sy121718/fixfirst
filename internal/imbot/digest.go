package imbot

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"mygo-seo/internal/airuntime"
	"mygo-seo/internal/automation"
	"mygo-seo/internal/contracts"
	"mygo-seo/internal/mcp"
)

// FormatTaskDigest 把自动化任务结果格式化成结构化汇报消息，而非只输出三行状态。
func FormatTaskDigest(task automation.Task) (string, string) {
	statusLabel := "完成"
	if task.Status == automation.StatusFailed {
		statusLabel = "失败"
	} else if task.Status == automation.StatusWaitingApproval {
		statusLabel = "待审批"
	}
	title := fmt.Sprintf("FixFirst · %s（%s）", orFallback(task.WorkflowTitle, task.Workflow), statusLabel)

	var b strings.Builder
	fmt.Fprintf(&b, "- **站点**：%s\n", orFallback(task.SiteLabel, task.SiteKey))
	fmt.Fprintf(&b, "- **触发方式**：%s\n", triggerLabel(task.Trigger))
	fmt.Fprintf(&b, "- **时间**：%s\n", task.UpdatedAt.Local().Format("2006-01-02 15:04"))
	if task.Result != nil {
		fmt.Fprintf(&b, "- **数据完整性**：%s\n", task.Result.Status)
		if text := strings.TrimSpace(task.Result.Text); text != "" {
			b.WriteString("\n**执行摘要**\n")
			b.WriteString(clipRunes(text, 1200))
			b.WriteByte('\n')
		}
		if summary := summarizeResultData(task.Result.Data); summary != "" {
			b.WriteString("\n**核心指标与发现**\n")
			b.WriteString(summary)
			b.WriteByte('\n')
		}
		if len(task.Result.Warnings) > 0 {
			b.WriteString("\n**限制与提醒**\n")
			for _, w := range task.Result.Warnings {
				if len(w) > 0 {
					fmt.Fprintf(&b, "- %s\n", w)
				}
			}
		}
	}
	if len(task.Evidence) > 0 {
		b.WriteString("\n**证据摘录**\n")
		limit := len(task.Evidence)
		if limit > 5 {
			limit = 5
		}
		for _, ev := range task.Evidence[:limit] {
			if ev.Detail != "" {
				fmt.Fprintf(&b, "- %s：%s\n", ev.Label, clipRunes(ev.Detail, 140))
			} else {
				fmt.Fprintf(&b, "- %s\n", ev.Label)
			}
		}
	}
	if task.Error != "" {
		fmt.Fprintf(&b, "\n**错误原因**：%s\n", task.Error)
	}
	b.WriteString("\n可直接回复追问异常原因，或发送 `/tasks` 查看全部任务。")
	return title, strings.TrimSpace(b.String())
}

// BuildDailyBrief 生成每日 SEO 汇总简报；先做确定性数据拉取，再按配置决定是否附加 AI 重点总结。
func BuildDailyBrief(ctx context.Context, deps RouterDeps, site string) (string, string) {
	site = strings.TrimSpace(site)
	now := time.Now().Local()
	title := fmt.Sprintf("FixFirst 每日 SEO 简报 · %s", now.Format("01-02"))
	if site != "" {
		title = fmt.Sprintf("FixFirst 站点日报 · %s（%s）", site, now.Format("01-02"))
	}

	var b strings.Builder
	if deps.MCP == nil {
		b.WriteString("MCP 工具服务尚未接入，无法读取最新 SEO 数据。\n")
		return title, strings.TrimSpace(b.String())
	}

	var siteList []SiteOption
	if deps.Sites != nil {
		siteList, _ = deps.Sites(ctx)
	}
	if len(siteList) == 0 {
		siteList = fetchSitesViaMCP(ctx, deps.MCP)
	}

	if site == "" {
		siteKeys := make([]string, 0, len(siteList))
		for _, s := range siteList {
			if s.Key != "" {
				siteKeys = append(siteKeys, s.Key)
			}
		}
		summaryArgs, _ := json.Marshal(map[string]any{
			"workspaceId": 1,
			"days":        28,
			"sites":       siteKeys,
		})
		sumRes, sumErr := deps.MCP.CallTool(ctx, "seo_portfolio_summary", summaryArgs)
		b.WriteString("### 全盘搜索表现（近 28 天）\n")
		if sumErr != nil {
			fmt.Fprintf(&b, "- 汇总读取失败：%v\n", sumErr)
		} else {
			b.WriteString(formatPortfolioSummary(sumRes))
		}

		decayArgs, _ := json.Marshal(map[string]any{
			"workspaceId": 1,
			"sites":       siteKeys,
		})
		decayRes, decayErr := deps.MCP.CallTool(ctx, "seo_portfolio_decay_overview", decayArgs)
		b.WriteString("\n### 内容衰退预警\n")
		if decayErr != nil {
			fmt.Fprintf(&b, "- 衰退扫描失败：%v\n", decayErr)
		} else {
			b.WriteString(formatDecayOverview(decayRes))
		}
	} else {
		siteID := resolveSiteID(siteList, site)
		args, _ := json.Marshal(map[string]any{
			"workspaceId": 1,
			"siteId":      siteID,
			"site":        site,
		})
		repRes, repErr := deps.MCP.CallTool(ctx, "seo_report", args)
		b.WriteString("### 站点主报告摘要\n")
		if repErr != nil {
			fmt.Fprintf(&b, "- 主报告读取失败：%v\n", repErr)
		} else {
			fmt.Fprintf(&b, "- 状态：%s\n", repRes.Status)
			if summary := summarizeResultData(repRes.Data); summary != "" {
				b.WriteString(summary)
				b.WriteByte('\n')
			}
			for _, w := range repRes.Warnings {
				fmt.Fprintf(&b, "- 提示：%s\n", w)
			}
		}

		qwRes, qwErr := deps.MCP.CallTool(ctx, "seo_query_changes", args)
		if qwErr == nil && len(qwRes.Data) > 0 {
			b.WriteString("\n### 搜索机会词变化\n")
			if summary := summarizeResultData(qwRes.Data); summary != "" {
				b.WriteString(summary)
				b.WriteByte('\n')
			}
		}
	}

	if deps.Automation != nil {
		tasks := deps.Automation.List()
		if len(tasks) > 0 {
			b.WriteString("\n### 最近自动化任务\n")
			limit := len(tasks)
			if limit > 3 {
				limit = 3
			}
			for _, t := range tasks[:limit] {
				fmt.Fprintf(&b, "- %s（%s）：%s\n", orFallback(t.SiteLabel, t.SiteKey), orFallback(t.WorkflowTitle, t.Workflow), t.Status)
			}
		}
	}

	baseReport := strings.TrimSpace(b.String())
	if deps.Config != nil && deps.Config().AIDigest && deps.AIClient != nil {
		cfg := deps.Config()
		if client, err := deps.AIClient(cfg.AIProfileID); err == nil && client != nil {
			aiCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
			defer cancel()
			prompt := "请基于下面这份真实的 FixFirst SEO 数据简报，提炼 3 条以内的核心结论与今天最优先的 1-2 个行动项（严格只引用简报中已出现的数字和站点，禁止编造）：\n\n" + baseReport
			res, _, runErr := airuntime.Run(aiCtx, client, "你是 FixFirst SEO 分析助手。输出简洁、中文、带重点列表。", prompt, nil, airuntime.Budget{
				TaskTimeout:    25 * time.Second,
				RequestTimeout: 20 * time.Second,
				FinalTimeout:   15 * time.Second,
				ContextTokens:  12000,
			})
			if runErr == nil && strings.TrimSpace(res.Text) != "" {
				baseReport += "\n\n### AI 重点解读\n" + strings.TrimSpace(res.Text)
			}
		}
	}

	baseReport += "\n\n---\n回复任意问题即可继续深挖（例如：`哪个页面掉流量最严重` 或 `/run daily-opportunities`）。"
	return title, baseReport
}

// BroadcastReports 把消息推送给所有已勾选接收日报的绑定会话。
func BroadcastReports(
	ctx context.Context,
	cfg Config,
	send func(context.Context, Platform, OutgoingMessage) error,
	title, markdown string,
) error {
	if send == nil {
		return fmt.Errorf("未提供消息发送通道")
	}
	var errs []string
	sent := 0
	for _, b := range cfg.Bindings {
		if !b.ReceiveReports {
			continue
		}
		if !platformEnabled(cfg, b.Platform) {
			continue
		}
		sent++
		if err := send(ctx, b.Platform, OutgoingMessage{
			ChatID:   b.ChatID,
			ChatType: b.ChatType,
			Title:    title,
			Text:     markdown,
			Markdown: markdown,
			UseCard:  true,
		}); err != nil {
			errs = append(errs, fmt.Sprintf("%s(%s): %v", PlatformLabel(b.Platform), b.ChatID, err))
		}
	}
	if sent == 0 {
		return fmt.Errorf("没有可推送的绑定会话（需先绑定会话并开启接收每日汇报）")
	}
	if len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "；"))
	}
	return nil
}

func platformEnabled(cfg Config, p Platform) bool {
	switch p {
	case PlatformFeishu:
		return cfg.Feishu.Enabled
	case PlatformTelegram:
		return cfg.Telegram.Enabled
	case PlatformQQ:
		return cfg.QQ.Enabled
	default:
		return false
	}
}

func triggerLabel(t automation.Trigger) string {
	if t == automation.TriggerScheduled {
		return "定时计划"
	}
	return "手动触发"
}

func orFallback(v, fallback string) string {
	if strings.TrimSpace(v) != "" {
		return v
	}
	return fallback
}

func formatPortfolioSummary(res contracts.Result) string {
	var data struct {
		Portfolio struct {
			Clicks      float64 `json:"clicks"`
			Impressions float64 `json:"impressions"`
			Sites       int     `json:"sites"`
		} `json:"portfolio"`
		Sites []struct {
			Site        string  `json:"site"`
			Clicks      float64 `json:"clicks"`
			Impressions float64 `json:"impressions"`
			Status      string  `json:"status"`
		} `json:"sites"`
		Warning string `json:"warning"`
	}
	if len(res.Data) == 0 || json.Unmarshal(res.Data, &data) != nil {
		return fmt.Sprintf("- 状态：%s\n", res.Status)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "- 覆盖站点数：%d · 总点击：`%.0f` · 总展示：`%.0f`（状态：%s）\n",
		data.Portfolio.Sites, data.Portfolio.Clicks, data.Portfolio.Impressions, res.Status)
	limit := len(data.Sites)
	if limit > 8 {
		limit = 8
	}
	for _, s := range data.Sites[:limit] {
		fmt.Fprintf(&b, "  - `%s`：点击 %.0f / 展示 %.0f（%s）\n", s.Site, s.Clicks, s.Impressions, s.Status)
	}
	if data.Warning != "" {
		fmt.Fprintf(&b, "- 说明：%s\n", data.Warning)
	}
	for _, w := range res.Warnings {
		fmt.Fprintf(&b, "- 提示：%s\n", w)
	}
	return b.String()
}

func formatDecayOverview(res contracts.Result) string {
	if summary := summarizeResultData(res.Data); summary != "" {
		out := summary + "\n"
		for _, w := range res.Warnings {
			out += "- 提示：" + w + "\n"
		}
		return out
	}
	if len(res.Warnings) > 0 {
		return "- " + strings.Join(res.Warnings, "；") + "\n"
	}
	return fmt.Sprintf("- 状态：%s\n", res.Status)
}

func summarizeResultData(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var obj map[string]any
	if json.Unmarshal(raw, &obj) != nil || len(obj) == 0 {
		return clipRunes(string(raw), 600)
	}
	var lines []string
	for _, key := range []string{"summary", "status", "site", "message", "warning"} {
		if val, ok := obj[key]; ok && val != nil {
			lines = append(lines, fmt.Sprintf("- %s：%v", key, val))
		}
	}
	for _, listKey := range []string{"items", "rows", "pages", "findings", "opportunities", "queries", "sites"} {
		rawList, ok := obj[listKey].([]any)
		if !ok || len(rawList) == 0 {
			continue
		}
		lines = append(lines, fmt.Sprintf("- %s：共 %d 条", listKey, len(rawList)))
		limit := len(rawList)
		if limit > 3 {
			limit = 3
		}
		for i := 0; i < limit; i++ {
			b, _ := json.Marshal(rawList[i])
			lines = append(lines, "  - "+clipRunes(string(b), 160))
		}
	}
	if len(lines) == 0 {
		return clipRunes(string(raw), 600)
	}
	return strings.Join(lines, "\n")
}

func fetchSitesViaMCP(ctx context.Context, server *mcp.Server) []SiteOption {
	if server == nil {
		return nil
	}
	res, err := server.CallTool(ctx, "seo_sites", json.RawMessage(`{"workspaceId":1}`))
	if err != nil || len(res.Data) == 0 {
		return nil
	}
	var payload struct {
		Sites []struct {
			SiteURL string `json:"siteUrl"`
		} `json:"sites"`
	}
	if json.Unmarshal(res.Data, &payload) != nil {
		return nil
	}
	out := make([]SiteOption, 0, len(payload.Sites))
	for _, s := range payload.Sites {
		if strings.TrimSpace(s.SiteURL) != "" {
			out = append(out, SiteOption{Key: s.SiteURL, Label: s.SiteURL})
		}
	}
	return out
}

func resolveSiteID(sites []SiteOption, target string) int64 {
	for i, s := range sites {
		if strings.EqualFold(strings.TrimSpace(s.Key), strings.TrimSpace(target)) {
			return int64(i + 1)
		}
	}
	return 1
}
