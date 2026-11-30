package ui

import (
	"math"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestThemePacks 固定持久化键、画廊顺序以及纸白主题的关键标尺。
func TestThemePacks(t *testing.T) {
	want := []struct{ id, name, accent string }{
		{"ink-gold", "石墨", "#333B46"}, {"celadon", "冷杉", "#17604E"},
		{"deep-sea", "群青", "#254C8A"}, {"vermilion", "朱砂", "#B34A32"},
		{"nb-brutal", "新粗野主义", "#FFD60A"},
		{"teal-amber", "青橙", "#B45309"},
		{"indigo-gold", "靛金", "#8A6414"},
	}
	options := ThemeOptions()
	if len(options) != len(want) {
		t.Fatalf("主题数 = %d，期望 %d", len(options), len(want))
	}
	for i, option := range options {
		w := want[i]
		if option.ID != w.id || option.Name != w.name || option.Accent != ui.Hex(w.accent) {
			t.Errorf("第 %d 套主题应为 %s / %s / %s，实际为 %+v", i+1, w.id, w.name, w.accent, option)
		}
		if i < 3 && (option.Canvas != ui.Hex("#FAFBFC") || option.Text != ui.Hex("#23272C") || themePacks[i].Light.TextMuted != ui.Hex("#59636D")) {
			t.Errorf("%s 的浅色画布、正文或辅助文字偏离标尺", option.Name)
		}
	}
}

// TestVermilionAppearance 使用改版前的明暗基准，而非用当前色板生成期望值。
func TestVermilionAppearance(t *testing.T) {
	pack := themePackByID["vermilion"]
	if pack.Name != "朱砂" || pack.Description != "宣纸底色与朱砂强调，东方但不复古。" {
		t.Fatal("朱砂名称或说明发生变化")
	}
	for _, tc := range []struct {
		theme *ui.Theme
		base  *ui.Theme
		gold  string
	}{
		{pack.Light, ui.LightTheme(), "FAF7F1 FFFDF9 F1ECE2 EBE4D7 F5F0E7 E7DFD2 321E0F12 211C17 7B6E60 B34A32 FFF9F5 7C6A55 4B7F5D B07A2B A93C32 EDE6DA E3DACB D7CBB9 E2D8C9"},
		{pack.Dark, ui.DarkTheme(), "171310 201B17 1B1713 17130F 29221C 382F27 00000080 F2E9DF B0A292 E38463 1C110C C9A98A 7DB08E DCAA60 E58B78 2E2822 383129 433A30 3C332B"},
	} {
		th := tc.theme
		p := PaletteFor(th)
		colors := []ui.Color{p.Canvas, p.Card, p.Sidebar, p.SidebarDeep, p.Subtle, p.Hairline, p.Shadow, p.Text, p.Muted, p.Accent, p.AccentText, p.Secondary, p.Success, p.Warning, p.Danger, p.Control, p.ControlHover, p.ControlPressed, p.Border}
		for i, hex := range strings.Fields(tc.gold) {
			if colors[i] != ui.Hex(hex) {
				t.Errorf("朱砂 dark=%t 色板项 %d 应为 #%s，实际为 %+v", th.Dark, i, hex, colors[i])
			}
		}
		base := tc.base.WithAccent(p.Accent)
		base.Background, base.Surface, base.SurfaceHover, base.SurfacePressed = p.Canvas, p.Control, p.ControlHover, p.ControlPressed
		base.Border, base.Text, base.TextMuted, base.AccentText = p.Border, p.Text, p.Muted, p.AccentText
		base.Success, base.Warning, base.Danger = p.Success, p.Warning, p.Danger
		base.Radius, base.Spacing, base.FontSize, base.Font = 10, 4, 13, uiBodyFont
		base.Scrollbar, base.ScrollbarWidth, base.FocusRingWidth, base.FocusRingOffset = p.Muted.Alpha(0.35), 8, 3, 2
		if p.Dark != base.Dark || *th != *base {
			t.Errorf("朱砂 dark=%t 原生控件外观发生变化", th.Dark)
		}
	}
}

// themeContrast 按 WCAG 的线性 sRGB 相对亮度计算；透明前景先由 MyGo 合成。
func themeContrast(fg, bg ui.Color) float64 {
	linear := func(v uint8) float64 {
		x := float64(v) / 255
		if x <= 0.04045 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	luminance := func(c ui.Color) float64 { return 0.2126*linear(c.R) + 0.7152*linear(c.G) + 0.0722*linear(c.B) }
	a, b := luminance(fg.Over(bg)), luminance(bg)
	return (max(a, b) + 0.05) / (min(a, b) + 0.05)
}

// TestThemeContrast 检查实际控件主题；标签在原生渲染图里取底色，覆盖选中行上的二次混色。
func TestThemeContrast(t *testing.T) {
	for _, pack := range themePacks[:3] {
		for _, th := range []*ui.Theme{pack.Light, pack.Dark} {
			mode := "浅色"
			if th.Dark {
				mode = "深色"
			}
			t.Run(pack.Name+"/"+mode, func(t *testing.T) {
				p := PaletteFor(th)
				mins := map[string]float64{}
				check := func(role string, target float64, fg ui.Color, backgrounds ...ui.Color) {
					t.Helper()
					for _, bg := range backgrounds {
						r := themeContrast(fg, bg)
						if mins[role] == 0 || r < mins[role] {
							mins[role] = r
						}
						if r < target {
							t.Errorf("%s %.3f:1 < %.1f:1，前景 %v，背景 %v", role, r, target, fg, bg)
						}
					}
				}
				surfaces := []ui.Color{th.Background, p.Card, p.Sidebar, p.SidebarDeep, p.Subtle, th.Surface, th.SurfaceHover, th.SurfacePressed,
					th.Accent.Alpha(0.07).Over(th.Background), th.Accent.Alpha(0.12).Over(p.Card), th.Warning.Alpha(0.10).Over(p.Card)}
				check("正文", 4.5, th.Text, surfaces...)
				check("辅助", 4.5, th.TextMuted, surfaces...)
				check("主按钮", 4.5, th.AccentText, th.Accent, th.AccentHover, th.AccentPressed)
				check("控件", 3, th.Border, surfaces...)
				check("控件", 3, th.Scrollbar, surfaces...)
				check("焦点", 3, th.Focus, surfaces...)
				check("选区文字", 4.5, th.Text, th.Selection.Over(th.Surface))
				check("选区", 3, th.Selection, th.Surface)
				for _, ink := range []ui.Color{th.Accent, p.Secondary, th.Success, th.Warning, th.Danger} {
					check("状态文字", 4.5, ink, surfaces...)
				}
				badges := []struct {
					name string
					ink  ui.Color
				}{{"当前", th.Accent}, {"停用", th.TextMuted}, {"完成", th.Success}, {"待审", th.Warning}, {"失败", th.Danger}}
				tt := ui.NewTester(func(c *ui.Context) {
					c.SetTheme(th)
					ui.Column(c).Padding(8).Gap(4).Background(th.Accent.Alpha(0.07)).Children(func() {
						for _, b := range badges {
							tintedBadge(c, b.name, b.ink).Label("标签" + b.name)
						}
					})
					ui.Column(c).Padding(8).Gap(4).Background(p.Card).Children(func() {
						for _, b := range badges {
							ui.Badge(c, b.name).TextColor(b.ink).Label("原生" + b.name)
						}
					})
					ui.Row(c).Padding(8).Background(th.Warning.Alpha(0.08)).Children(func() {
						ui.Badge(c, "刷新失败").TextColor(th.Warning).Label("警告横幅内的标签")
					})
				}, 180, 420)
				img := tt.Image()
				checkBadge := func(label string, ink ui.Color) {
					t.Helper()
					r, ok := tt.Find(label)
					if !ok || r.H <= 0 || r.Y+r.H > 420 {
						t.Fatalf("未绘制%s：%v", label, r)
					}
					// 取左侧内边距的实色像素，避开字形与圆角边缘。
					pixel := img.RGBAAt(int(r.X+4), int(r.Y+r.H/2))
					check("标签", 4.5, ink, ui.RGB(pixel.R, pixel.G, pixel.B))
				}
				for _, b := range badges {
					checkBadge("标签"+b.name, b.ink)
					checkBadge("原生"+b.name, b.ink)
				}
				checkBadge("警告横幅内的标签", th.Warning)
				t.Logf("最低对比度（:1）：正文 %.2f，辅助 %.2f，状态文字 %.2f，标签 %.2f，主按钮三态 %.2f，控件 %.2f，焦点 %.2f，选区文字 %.2f，选区标记 %.2f", mins["正文"], mins["辅助"], mins["状态文字"], mins["标签"], mins["主按钮"], mins["控件"], mins["焦点"], mins["选区文字"], mins["选区"])
			})
		}
	}
}
