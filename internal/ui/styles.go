package ui

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// uiCard 绘制内容卡片。nb 主题走弱风格：2px 墨黑边框与 4px 硬阴影；
// 其余主题保持原有轻阴影样式，避免改造扩散到未选 nb 的用户。
func uiCard(c *ui.Context, t *ui.Theme, fn func()) ui.Element {
	if isBrutal(t) {
		return nbCard(c, t, BrutalWorkbench, fn)
	}
	return ui.Column(c).FillWidth().Gap(12).Padding(20).Radius(12).
		Background(cardColor(t)).Border(1, hairlineColor(t).Alpha(0.55)).
		Shadow(0, 1, 3, 0, cardShadow(t)).Children(fn)
}

// isBrutal 判断当前主题是否为 nb-brutal。用 Palette 指针身份判断，
// 避免在每处渲染都读 Shell.themeID，也不靠颜色值猜测。
func isBrutal(t *ui.Theme) bool {
	if t == nil {
		return false
	}
	pack, ok := themePackByID["nb-brutal"]
	return ok && (t == pack.Light || t == pack.Dark)
}

// sectionHeading 绘制分区标题与右侧元信息。
func sectionHeading(c *ui.Context, t *ui.Theme, title, meta string) {
	ui.Row(c).AlignItems(ui.Baseline).Gap(8).Children(func() {
		ui.Text(c, title).FontSize(15).FontWeight(600)
		if meta != "" {
			ui.Text(c, meta).FontSize(12).TextColor(t.TextMuted)
		}
	})
}

// sectionHeadingAction 绘制分区标题，并把轻量动作（如"查看全部"）放在行尾。
// actionLabel 或 action 为空时行为与 sectionHeading 相同。
func sectionHeadingAction(c *ui.Context, t *ui.Theme, title, meta, actionLabel string, action func()) {
	if actionLabel == "" || action == nil {
		sectionHeading(c, t, title, meta)
		return
	}
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Text(c, title).FontSize(15).FontWeight(600)
		if meta != "" {
			ui.Text(c, meta).FontSize(12).TextColor(t.TextMuted)
		}
		ui.Spacer(c)
		if ui.Button(c, actionLabel).Label(actionLabel+" · "+title).Padding(2, 8).Radius(6).Clicked() {
			action()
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

// emptyState 绘制居中的 Apple 风格空白状态卡片。
func emptyState(c *ui.Context, t *ui.Theme, status LoadStatus, title, detail string, actions func()) {
	color := statusColor(t, status)
	icon := iconSearch
	switch status {
	case StatusError, StatusDependencyMissing:
		icon = iconAlert
	case StatusLoading:
		icon = iconRefresh
	case StatusEmpty:
		icon = iconSearch
	}
	body := func() {
		iconTile(c, icon, color, 52)
		tintedBadge(c, StatusLabel(status), color)
		ui.Text(c, title).FontSize(20).FontWeight(600).TextAlign(ui.Center)
		ui.Text(c, detail).FontSize(13).TextColor(t.TextMuted).TextAlign(ui.Center)
		if actions != nil {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Justify(ui.Center).Children(actions)
		}
	}
	if isBrutal(t) {
		nbCard(c, t, BrutalWorkbench, body)
		return
	}
	ui.Column(c).FillWidth().MaxWidth(560).Margin(0, ui.Auto).
		Gap(14).Padding(36, 32).Radius(16).AlignItems(ui.Center).
		Background(cardColor(t)).Border(1, hairlineColor(t).Alpha(0.55)).
		Shadow(0, 2, 8, 0, cardShadow(t)).Children(body)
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
	case strings.Contains(low, "缺少必填"), strings.Contains(low, "required parameter"), strings.Contains(raw, "该报告需要"), strings.Contains(raw, "报告参数"):
		return "报告参数不完整", "该报告需要页面 URL、GA4 属性或规则 ID；请从报告目录重新打开并补齐。"
	case strings.Contains(low, "ga4"), strings.Contains(low, "google analytics"):
		return "GA4 数据不可用", "请检查站点组合里的 GA4 绑定和 Google 授权，或填写正确的 GA4 属性后重试。"
	case strings.Contains(low, "provider_unavailable"), strings.Contains(low, "数据源暂不可用"):
		return "数据源暂不可用", "请稍后重试，或检查对应连接与授权。"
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

// compactLayout 在窄窗口或网页端启用单列布局。
func compactLayout(c *ui.Context) bool {
	width, _ := c.Size()
	return width < 900
}

// gridColumns 按可用宽度限制网格列数。
func gridColumns(c *ui.Context, wide int) int {
	width, _ := c.Size()
	switch {
	case width < 700:
		return 1
	case width < 1000 && wide > 2:
		return 2
	default:
		return wide
	}
}
