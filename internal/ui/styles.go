package ui

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// uiCard 绘制统一的内容卡片：白底、细边框与轻微阴影。
func uiCard(c *ui.Context, t *ui.Theme, fn func()) ui.Element {
	return ui.Column(c).FillWidth().Gap(12).Padding(18).Radius(10).
		Background(t.Background).Border(1, t.Border).
		Shadow(0, 1, 4, 0, ui.RGBA(0, 0, 0, 0.05)).Children(fn)
}

// sectionHeading 绘制分区标题与右侧元信息。
func sectionHeading(c *ui.Context, t *ui.Theme, title, meta string) {
	ui.Row(c).AlignItems(ui.Baseline).Gap(8).Children(func() {
		ui.Text(c, title).FontSize(15).Bold()
		if meta != "" {
			ui.Text(c, meta).FontSize(12).TextColor(t.TextMuted)
		}
	})
}

// metaRow 绘制一行标签与值，用于连接状态等只读信息。
func metaRow(c *ui.Context, t *ui.Theme, label, value string, color ui.Color) {
	ui.Row(c).AlignItems(ui.Center).Gap(12).Children(func() {
		ui.Text(c, label).FontSize(12).TextColor(t.TextMuted).Width(84)
		if color == (ui.Color{}) {
			ui.Text(c, value).FontSize(13)
		} else {
			ui.Text(c, value).FontSize(13).TextColor(color)
		}
	})
}

// emptyState 绘制带标题、说明与操作的空白状态卡片。
func emptyState(c *ui.Context, t *ui.Theme, status LoadStatus, title, detail string, actions func()) {
	uiCard(c, t, func() {
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Badge(c, StatusLabel(status)).TextColor(statusColor(t, status))
			if status == StatusError {
				ui.Text(c, "需要处理后才能继续").FontSize(12).TextColor(t.TextMuted)
			}
		})
		ui.Text(c, title).FontSize(19).Bold()
		ui.Text(c, detail).FontSize(13).TextColor(t.TextMuted)
		if actions != nil {
			ui.Row(c).Gap(8).Children(actions)
		}
	})
}

// friendlyError 把上游错误翻译为可操作的标题与说明。
// 原始错误仍保留在折叠详情中，便于排查。
func friendlyError(raw string) (title, detail string) {
	low := strings.ToLower(raw)
	switch {
	case strings.Contains(low, "invalid_grant"),
		strings.Contains(low, "401"),
		strings.Contains(low, "unauthorized"),
		strings.Contains(low, "缺少 search console 访问令牌"):
		return "Google 授权已失效", "请到「设置 / 审计」重新登录 Google 后再试。"
	case strings.Contains(low, "eof"),
		strings.Contains(low, "tls"),
		strings.Contains(low, "connection"),
		strings.Contains(low, "network"),
		strings.Contains(low, "dial"),
		strings.Contains(low, "timeout"),
		strings.Contains(low, "no such host"):
		return "无法连接 Google", "网络或代理不可用。检查网络后点「重试」。"
	case strings.Contains(low, "scope"):
		return "授权范围不足", "当前 Google 授权缺少 Search Console 只读权限，请重新登录。"
	default:
		return "操作失败", "请查看技术详情，或稍后重试。"
	}
}

// shortError 截断过长的错误文本，避免撑破标题栏或列表。
func shortError(raw string, limit int) string {
	if limit <= 0 || len(raw) <= limit {
		return raw
	}
	var b strings.Builder
	used := 0
	for _, r := range raw {
		if used+len(string(r)) > limit {
			break
		}
		b.WriteRune(r)
		used += len(string(r))
	}
	return b.String() + "…"
}
