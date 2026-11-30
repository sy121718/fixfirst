package ui

import (
	"sync"

	"github.com/egoist/mygo/ui"
)

// Palette 是一套主题的全部界面色。
type Palette struct {
	Dark           bool
	Canvas         ui.Color
	Card           ui.Color
	Sidebar        ui.Color
	SidebarDeep    ui.Color
	Subtle         ui.Color
	Hairline       ui.Color
	Shadow         ui.Color
	Text           ui.Color
	Muted          ui.Color
	Accent         ui.Color
	AccentText     ui.Color
	Secondary      ui.Color
	Success        ui.Color
	Warning        ui.Color
	Danger         ui.Color
	Control        ui.Color
	ControlHover   ui.Color
	ControlPressed ui.Color
	Border         ui.Color
}

// ThemePack 是可选的高质量主题包。
type ThemePack struct {
	ID          string
	Name        string
	Description string
	Light       *ui.Theme
	Dark        *ui.Theme
	LightColor  Palette
	DarkColor   Palette
}

// ThemeOption 是设置页展示的主题摘要。
type ThemeOption struct {
	ID          string
	Name        string
	Description string
	Canvas      ui.Color
	Card        ui.Color
	Accent      ui.Color
	Text        ui.Color
	DarkCanvas  ui.Color
	DarkCard    ui.Color
	DarkAccent  ui.Color
	DarkText    ui.Color
}

var (
	themePacks     []ThemePack
	themePackByID  = map[string]ThemePack{}
	paletteByTheme = map[*ui.Theme]Palette{}
	defaultPalette Palette
	fontOnce       sync.Once
	uiBodyFont     string
	uiNumberFont   string
)

func init() {
	registerThemePacks()
}

// registerThemePacks 构建内置主题；只提供 curated 主题，不开放任意颜色输入。
func registerThemePacks() {
	// 三套浅色共用纸白背景和中性控件，主题色留给主动作、选中态与图表。
	lightGraphite := Palette{
		Canvas: ui.Hex("#FAFBFC"), Card: ui.Hex("#FFFFFF"), Sidebar: ui.Hex("#EFF1F3"),
		SidebarDeep: ui.Hex("#E5E8EB"), Subtle: ui.Hex("#F3F4F5"), Hairline: ui.Hex("#CFD5DA"),
		Text: ui.Hex("#23272C"), Muted: ui.Hex("#59636D"),
		Accent: ui.Hex("#333B46"), AccentText: ui.Hex("#FFFFFF"), Secondary: ui.Hex("#455E82"),
		Success: ui.Hex("#1B5942"), Warning: ui.Hex("#764B12"), Danger: ui.Hex("#883638"),
		Control: ui.Hex("#F4F5F6"), ControlHover: ui.Hex("#EAEDF0"), ControlPressed: ui.Hex("#E0E4E8"),
		Border: ui.Hex("#757E87"),
	}
	lightFir := lightGraphite
	lightFir.Accent, lightFir.Secondary = ui.Hex("#17604E"), ui.Hex("#585279")
	lightFir.Sidebar, lightFir.SidebarDeep = ui.Hex("#F2F4F1"), ui.Hex("#E9ECE9")
	lightUltramarine := lightGraphite
	lightUltramarine.Accent, lightUltramarine.Secondary = ui.Hex("#254C8A"), ui.Hex("#695778")
	lightUltramarine.Sidebar, lightUltramarine.SidebarDeep = ui.Hex("#EEF1F5"), ui.Hex("#E6EAF0")

	darkGraphite := Palette{
		Dark: true, Canvas: ui.Hex("#181A1E"), Card: ui.Hex("#202328"), Sidebar: ui.Hex("#17191C"),
		SidebarDeep: ui.Hex("#131519"), Subtle: ui.Hex("#282C31"), Hairline: ui.Hex("#394048"),
		Text: ui.Hex("#F3F5F7"), Muted: ui.Hex("#B6C0CA"),
		Accent: ui.Hex("#CFD7E1"), AccentText: ui.Hex("#171B21"), Secondary: ui.Hex("#AFCAEA"),
		Success: ui.Hex("#99D8B3"), Warning: ui.Hex("#F0C789"), Danger: ui.Hex("#F2AAA6"),
		Control: ui.Hex("#24272C"), ControlHover: ui.Hex("#2B2F34"), ControlPressed: ui.Hex("#343940"),
		Border: ui.Hex("#929EAA"),
	}
	darkFir := Palette{
		Dark: true, Canvas: ui.Hex("#171C19"), Card: ui.Hex("#1E2420"), Sidebar: ui.Hex("#181D1A"),
		SidebarDeep: ui.Hex("#131814"), Subtle: ui.Hex("#262D29"), Hairline: ui.Hex("#38423C"),
		Text: ui.Hex("#F2F6F3"), Muted: ui.Hex("#B5C2BA"),
		Accent: ui.Hex("#8ED4B8"), AccentText: ui.Hex("#10251D"), Secondary: ui.Hex("#C5B8E6"),
		Success: ui.Hex("#A5D7AE"), Warning: ui.Hex("#EAC58C"), Danger: ui.Hex("#EEADA3"),
		Control: ui.Hex("#212723"), ControlHover: ui.Hex("#2A312D"), ControlPressed: ui.Hex("#333A36"),
		Border: ui.Hex("#909F97"),
	}
	darkUltramarine := Palette{
		Dark: true, Canvas: ui.Hex("#171B22"), Card: ui.Hex("#1D222A"), Sidebar: ui.Hex("#161A20"),
		SidebarDeep: ui.Hex("#12161C"), Subtle: ui.Hex("#272C35"), Hairline: ui.Hex("#3A424F"),
		Text: ui.Hex("#F2F5FA"), Muted: ui.Hex("#B6C1D0"),
		Accent: ui.Hex("#A7C8FB"), AccentText: ui.Hex("#132135"), Secondary: ui.Hex("#D5B8DF"),
		Success: ui.Hex("#98D6B8"), Warning: ui.Hex("#F0C889"), Danger: ui.Hex("#F4AEAC"),
		Control: ui.Hex("#222731"), ControlHover: ui.Hex("#2B303A"), ControlPressed: ui.Hex("#343B46"),
		Border: ui.Hex("#939FAF"),
	}
	lightPaper := Palette{
		Canvas: ui.Hex("#FAF7F1"), Card: ui.Hex("#FFFDF9"), Sidebar: ui.Hex("#F1ECE2"),
		SidebarDeep: ui.Hex("#EBE4D7"), Subtle: ui.Hex("#F5F0E7"), Hairline: ui.Hex("#E7DFD2"),
		Shadow: ui.RGBA(50, 30, 15, 0.07), Text: ui.Hex("#211C17"), Muted: ui.Hex("#7B6E60"),
		Accent: ui.Hex("#B34A32"), AccentText: ui.Hex("#FFF9F5"), Secondary: ui.Hex("#7C6A55"),
		Success: ui.Hex("#4B7F5D"), Warning: ui.Hex("#B07A2B"), Danger: ui.Hex("#A93C32"),
		Control: ui.Hex("#EDE6DA"), ControlHover: ui.Hex("#E3DACB"), ControlPressed: ui.Hex("#D7CBB9"),
		Border: ui.Hex("#E2D8C9"),
	}
	darkPaper := Palette{
		Dark: true, Canvas: ui.Hex("#171310"), Card: ui.Hex("#201B17"), Sidebar: ui.Hex("#1B1713"),
		SidebarDeep: ui.Hex("#17130F"), Subtle: ui.Hex("#29221C"), Hairline: ui.Hex("#382F27"),
		Shadow: ui.RGBA(0, 0, 0, 0.5), Text: ui.Hex("#F2E9DF"), Muted: ui.Hex("#B0A292"),
		Accent: ui.Hex("#E38463"), AccentText: ui.Hex("#1C110C"), Secondary: ui.Hex("#C9A98A"),
		Success: ui.Hex("#7DB08E"), Warning: ui.Hex("#DCAA60"), Danger: ui.Hex("#E58B78"),
		Control: ui.Hex("#2E2822"), ControlHover: ui.Hex("#383129"), ControlPressed: ui.Hex("#433A30"),
		Border: ui.Hex("#3C332B"),
	}
	// 青橙取自 Motion Prompt #3-080 的实色规格：青色为底、橙色为强调，
	// 强调色与 Danger/Warning 拉开色相，避免语义混淆。
	lightTealAmber := Palette{
		Canvas: ui.Hex("#F1F7F6"), Card: ui.Hex("#FFFFFF"), Sidebar: ui.Hex("#E4EFED"),
		SidebarDeep: ui.Hex("#D8E7E5"), Subtle: ui.Hex("#EAF3F1"), Hairline: ui.Hex("#A9CDC9"),
		Shadow: ui.RGBA(29, 78, 83, 0.08), Text: ui.Hex("#142F33"), Muted: ui.Hex("#4B7075"),
		Accent: ui.Hex("#B45309"), AccentText: ui.Hex("#FFF8ED"), Secondary: ui.Hex("#3F8083"),
		Success: ui.Hex("#17604E"), Warning: ui.Hex("#8A5A0B"), Danger: ui.Hex("#A9352D"),
		Control: ui.Hex("#ECF4F2"), ControlHover: ui.Hex("#DDEAE7"), ControlPressed: ui.Hex("#CDDEDA"),
		Border: ui.Hex("#7FA8A5"),
	}
	darkTealAmber := Palette{
		Dark: true, Canvas: ui.Hex("#0D1C1F"), Card: ui.Hex("#152A2E"), Sidebar: ui.Hex("#102225"),
		SidebarDeep: ui.Hex("#0B191C"), Subtle: ui.Hex("#1D3539"), Hairline: ui.Hex("#35585C"),
		Shadow: ui.RGBA(0, 0, 0, 0.5), Text: ui.Hex("#E6F4F2"), Muted: ui.Hex("#A4C4C1"),
		Accent: ui.Hex("#FF9248"), AccentText: ui.Hex("#261305"), Secondary: ui.Hex("#8CC1BE"),
		Success: ui.Hex("#8ED4B8"), Warning: ui.Hex("#F0C789"), Danger: ui.Hex("#F2AAA6"),
		Control: ui.Hex("#1E3438"), ControlHover: ui.Hex("#273F43"), ControlPressed: ui.Hex("#314A4E"),
		Border: ui.Hex("#7FA8A5"),
	}
	// 靛金取自 Motion Prompt #4-024 青海波的实色规格：靛底配米白与金。
	lightIndigoGold := Palette{
		Canvas: ui.Hex("#F4F1E8"), Card: ui.Hex("#FFFCF5"), Sidebar: ui.Hex("#E9E6DA"),
		SidebarDeep: ui.Hex("#DDD9CA"), Subtle: ui.Hex("#EFECDF"), Hairline: ui.Hex("#B9B8A6"),
		Shadow: ui.RGBA(15, 36, 71, 0.08), Text: ui.Hex("#1B2740"), Muted: ui.Hex("#5A6478"),
		Accent: ui.Hex("#8A6414"), AccentText: ui.Hex("#FFF9EA"), Secondary: ui.Hex("#2F4C87"),
		Success: ui.Hex("#2F6B54"), Warning: ui.Hex("#8A6414"), Danger: ui.Hex("#9B3B33"),
		Control: ui.Hex("#EAE7DA"), ControlHover: ui.Hex("#DBD8C9"), ControlPressed: ui.Hex("#CBC7B6"),
		Border: ui.Hex("#9A9A88"),
	}
	darkIndigoGold := Palette{
		Dark: true, Canvas: ui.Hex("#0F2447"), Card: ui.Hex("#152D53"), Sidebar: ui.Hex("#112A4D"),
		SidebarDeep: ui.Hex("#0C1E3A"), Subtle: ui.Hex("#1C3860"), Hairline: ui.Hex("#3D5680"),
		Shadow: ui.RGBA(0, 0, 0, 0.5), Text: ui.Hex("#E9E2D0"), Muted: ui.Hex("#AABAD2"),
		Accent: ui.Hex("#F5D58A"), AccentText: ui.Hex("#231803"), Secondary: ui.Hex("#9EB8E8"),
		Success: ui.Hex("#8ED4B8"), Warning: ui.Hex("#F0C789"), Danger: ui.Hex("#F2AAA6"),
		Control: ui.Hex("#1B3459"), ControlHover: ui.Hex("#243F68"), ControlPressed: ui.Hex("#2E4B76"),
		Border: ui.Hex("#8399BE"),
	}
	packs := []struct {
		ID, Name, Description string
		Light, Dark           Palette
	}{
		{"ink-gold", "石墨", "银灰分区与石墨强调，便于扫读密集表格。", lightGraphite, darkGraphite},
		{"celadon", "冷杉", "瓷白纸面与森林绿，适合长时间阅读文档。", lightFir, darkFir},
		{"deep-sea", "群青", "冷灰底色与群青线条，让图表与趋势更清晰。", lightUltramarine, darkUltramarine},
		{"vermilion", "朱砂", "宣纸底色与朱砂强调，东方但不复古。", lightPaper, darkPaper},
		{"nb-brutal", "新粗野主义", "墨黑粗框与荧光黄选中，适合需要强视觉锚点的演示与空状态；密集表格请切回石墨。",
			BrutalPalette(false, BrutalWorkbench), BrutalPalette(true, BrutalWorkbench)},
		{"teal-amber", "青橙", "青底橙色强调，冷底暖点，适合扫读趋势与警报。", lightTealAmber, darkTealAmber},
		{"indigo-gold", "靛金", "深靛米白金线，适合报告与周报页面。", lightIndigoGold, darkIndigoGold},
	}
	for _, item := range packs {
		light := buildPackTheme(item.ID, item.Light)
		dark := buildPackTheme(item.ID, item.Dark)
		pack := ThemePack{
			ID: item.ID, Name: item.Name, Description: item.Description,
			Light: light, Dark: dark, LightColor: item.Light, DarkColor: item.Dark,
		}
		themePacks = append(themePacks, pack)
		themePackByID[pack.ID] = pack
		paletteByTheme[light] = item.Light
		paletteByTheme[dark] = item.Dark
	}
	defaultPalette = paletteByTheme[themePacks[0].Light]
}

// buildPackTheme 把调色板套到系统主题的控件语义上。
func buildPackTheme(id string, p Palette) *ui.Theme {
	var t *ui.Theme
	if p.Dark {
		t = ui.DarkTheme()
	} else {
		t = ui.LightTheme()
	}
	ensureFonts()
	t.Background = p.Canvas
	t.Surface = p.Control
	t.SurfaceHover = p.ControlHover
	t.SurfacePressed = p.ControlPressed
	t.Border = p.Border
	t.Text = p.Text
	t.TextMuted = p.Muted
	t.Danger = p.Danger
	t.Warning = p.Warning
	t.Success = p.Success
	t.Scrollbar = p.Muted.Alpha(0.35)
	t = t.WithAccent(p.Accent)
	t.AccentText = p.AccentText
	t.Radius = 10
	t.Spacing = 4
	t.FontSize = 13
	t.Font = uiBodyFont
	t.ScrollbarWidth = 8
	t.FocusRingWidth = 3
	t.FocusRingOffset = 2
	if id == "nb-brutal" {
		// 工作台弱风格：8px 圆角、6px 滚动条、墨黑焦点环，不铺点阵。
		// 2px 墨黑边由 nbCard/nbControl helper 在组件层施加，不改控件默认值。
		t.Radius, t.FontSize = 8, 15
		t.ScrollbarWidth = 6
		t.Focus, t.Scrollbar = p.Border, p.Border
		t.ScrollbarStyle = ui.ScrollbarStyle{Thumb: ui.Hex("#111111").Alpha(0.16), Hover: ui.Hex("#111111").Alpha(0.30)}
		t.Selection = ui.Hex("#FFD60A").Alpha(0.35)
		if p.Dark {
			t.Selection = ui.Hex("#FFD60A").Alpha(0.25)
		}
	} else if id != "vermilion" {
		t.Radius, t.FontSize = 6, 15
		t.Focus, t.Scrollbar = p.Accent, p.Border
		// 输入选区既要与中性输入底区分，也不能遮掉选区里的正文。
		t.Selection = ui.Hex("#898E94")
		if p.Dark {
			t.Selection = ui.Hex("#69717A")
		}
	}
	return t
}

// ensureFonts 选择本机可用的正文字体与数字字体。
func ensureFonts() {
	fontOnce.Do(func() {
		available := map[string]bool{}
		for _, family := range ui.FontFamilies() {
			available[family.Name] = true
		}
		for _, name := range []string{"Noto Sans CJK SC", "Noto Sans CJK HK", "Noto Sans"} {
			if available[name] {
				uiBodyFont = name
				break
			}
		}
		if available["Manrope"] {
			uiNumberFont = "Manrope"
		}
	})
}

// themeForMode 按主题包与明暗模式套用主题。
func themeForMode(c *ui.Context, mode string, systemDark bool, packID string) *ui.Theme {
	pack, ok := themePackByID[packID]
	if !ok {
		pack = themePacks[0]
	}
	dark := mode == "dark" || (mode != "light" && systemDark)
	want := pack.Light
	if dark {
		want = pack.Dark
	}
	if c.Theme() != want {
		c.SetTheme(want)
	}
	return c.Theme()
}

// ThemeOptions 返回设置页的主题摘要。
func ThemeOptions() []ThemeOption {
	out := make([]ThemeOption, 0, len(themePacks))
	for _, pack := range themePacks {
		out = append(out, ThemeOption{
			ID: pack.ID, Name: pack.Name, Description: pack.Description,
			Canvas: pack.LightColor.Canvas, Card: pack.LightColor.Card,
			Accent: pack.LightColor.Accent, Text: pack.LightColor.Text,
			DarkCanvas: pack.DarkColor.Canvas, DarkCard: pack.DarkColor.Card,
			DarkAccent: pack.DarkColor.Accent, DarkText: pack.DarkColor.Text,
		})
	}
	return out
}

// PaletteFor 返回主题对应的调色板。
func PaletteFor(t *ui.Theme) Palette {
	if palette, ok := paletteByTheme[t]; ok {
		return palette
	}
	return defaultPalette
}

// displayFont 是数字与重点指标使用的更精致的字体。
func displayFont() string {
	ensureFonts()
	if uiNumberFont != "" {
		return uiNumberFont
	}
	return uiBodyFont
}

// cardColor 是分组卡片色。
func cardColor(t *ui.Theme) ui.Color { return PaletteFor(t).Card }

// sidebarColor 是侧栏材质色。
func sidebarColor(t *ui.Theme) ui.Color { return PaletteFor(t).Sidebar }

// sidebarDeepColor 是侧栏渐变的另一端。
func sidebarDeepColor(t *ui.Theme) ui.Color { return PaletteFor(t).SidebarDeep }

// subtleColor 用于表头、输入框等次级表面。
func subtleColor(t *ui.Theme) ui.Color { return PaletteFor(t).Subtle }

// hairlineColor 是分组之间的细分割线。
func hairlineColor(t *ui.Theme) ui.Color { return PaletteFor(t).Hairline }

// cardShadow 让卡片从画布上轻轻浮起。
func cardShadow(t *ui.Theme) ui.Color { return PaletteFor(t).Shadow }

// tintedBadge 是状态胶囊：淡色底、同色文字。
func tintedBadge(c *ui.Context, text string, color ui.Color) ui.Element {
	t := c.Theme()
	if isBrutal(t) {
		return nbTag(c, t, text, color, false)
	}
	fill, size := color.Alpha(0.13), float32(11)
	legacy := themePackByID["vermilion"]
	if p, ok := paletteByTheme[t]; ok && t != legacy.Light && t != legacy.Dark {
		// 先在内容底上调色；标签落在选中行时，不让两层染色削弱文字对比。
		fill, size = fill.Over(p.Card), t.FontSize-2
	}
	return ui.Row(c).Padding(2, 8).Radius(999).Shrink(0).
		Background(fill).AlignItems(ui.Center).Children(func() {
		ui.Text(c, text).FontSize(size).FontWeight(600).TextColor(color)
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
