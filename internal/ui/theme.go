package ui

import (
	"github.com/egoist/mygo/ui"
)

// Apple 风格的浅色与深色主题，尽量贴近 macOS 系统设置：
// 暖灰画布、白色分组卡片、系统蓝强调色与紧凑的 13px 正文。
var (
	appleLight = newAppleTheme(false)
	appleDark  = newAppleTheme(true)
)

func newAppleTheme(dark bool) *ui.Theme {
	var t *ui.Theme
	if dark {
		t = ui.DarkTheme()
	} else {
		t = ui.LightTheme()
	}
	if dark {
		t.Background = ui.Hex("#1C1C1E")
		t.Surface = ui.Hex("#3A3A3C")
		t.SurfaceHover = ui.Hex("#48484A")
		t.SurfacePressed = ui.Hex("#545456")
		t.Border = ui.Hex("#48484A")
		t.Text = ui.Hex("#F5F5F7")
		t.TextMuted = ui.Hex("#98989D")
		t.Danger = ui.Hex("#FF453A")
		t.Warning = ui.Hex("#FF9F0A")
		t.Success = ui.Hex("#30D158")
		t.Scrollbar = ui.RGBA(255, 255, 255, 0.24)
		t = t.WithAccent(ui.Hex("#0A84FF"))
	} else {
		t.Background = ui.Hex("#F5F5F7")
		t.Surface = ui.Hex("#E9E9EB")
		t.SurfaceHover = ui.Hex("#E1E1E4")
		t.SurfacePressed = ui.Hex("#D6D6DA")
		t.Border = ui.Hex("#D1D1D6")
		t.Text = ui.Hex("#1D1D1F")
		t.TextMuted = ui.Hex("#6E6E73")
		t.Danger = ui.Hex("#FF3B30")
		t.Warning = ui.Hex("#FF9500")
		t.Success = ui.Hex("#34C759")
		t.Scrollbar = ui.RGBA(0, 0, 0, 0.22)
		t = t.WithAccent(ui.Hex("#007AFF"))
	}
	t.Radius = 8
	t.Spacing = 4
	t.FontSize = 13
	t.ScrollbarWidth = 8
	t.FocusRingWidth = 3
	t.FocusRingOffset = 2
	return t
}

// themeForMode 按用户选择套用主题；system 使用启动时捕获的系统外观。
func themeForMode(c *ui.Context, mode string, systemDark bool) *ui.Theme {
	var want *ui.Theme
	switch mode {
	case "light":
		want = appleLight
	case "dark":
		want = appleDark
	default:
		if systemDark {
			want = appleDark
		} else {
			want = appleLight
		}
	}
	if c.Theme() != want {
		c.SetTheme(want)
	}
	return c.Theme()
}

// cardColor 是白色分组卡片；画布保持暖灰以形成层次。
func cardColor(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.Hex("#2C2C2E")
	}
	return ui.Hex("#FFFFFF")
}

// sidebarColor 是侧栏材质色。
func sidebarColor(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.Hex("#232325")
	}
	return ui.Hex("#ECECEE")
}

// subtleColor 用于表头、输入框等次级表面。
func subtleColor(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.Hex("#3A3A3C")
	}
	return ui.Hex("#F2F2F7")
}

// hairlineColor 是分组之间的细分割线。
func hairlineColor(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.Hex("#3A3A3C")
	}
	return ui.Hex("#E5E5EA")
}

// cardShadow 让卡片从画布上轻轻浮起。
func cardShadow(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.RGBA(0, 0, 0, 0.45)
	}
	return ui.RGBA(0, 0, 0, 0.07)
}

// tintedBadge 是 Apple 风格的状态胶囊：淡色底、同色文字。
func tintedBadge(c *ui.Context, text string, color ui.Color) ui.Element {
	return ui.Row(c).Padding(2, 8).Radius(999).Shrink(0).
		Background(color.Alpha(0.13)).AlignItems(ui.Center).Children(func() {
		ui.Text(c, text).FontSize(11).FontWeight(600).TextColor(color)
	})
}

// iconTile 是空状态和品牌标识使用的圆角图标块。
func iconTile(c *ui.Context, icon *ui.SVG, color ui.Color, size float32) ui.Element {
	return ui.Row(c).Size(size, size).Radius(size * 0.26).Shrink(0).
		Background(color.Alpha(0.12)).AlignItems(ui.Center).Justify(ui.Center).
		Children(func() {
			ui.Icon(c, icon).FontSize(size * 0.52).TextColor(color)
		})
}
