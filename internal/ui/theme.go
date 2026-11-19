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
	lightInk := Palette{
		Canvas: ui.Hex("#F6F3EE"), Card: ui.Hex("#FFFDFA"), Sidebar: ui.Hex("#EEEAE2"),
		SidebarDeep: ui.Hex("#E9E4DA"), Subtle: ui.Hex("#F2EEE7"), Hairline: ui.Hex("#E1DBD0"),
		Shadow: ui.RGBA(36, 28, 18, 0.07), Text: ui.Hex("#1D1B18"), Muted: ui.Hex("#746D62"),
		Accent: ui.Hex("#8A6A2F"), AccentText: ui.Hex("#FFFDF8"), Secondary: ui.Hex("#6F7F6A"),
		Success: ui.Hex("#3F7A5C"), Warning: ui.Hex("#B07622"), Danger: ui.Hex("#AA473C"),
		Control: ui.Hex("#E9E3D8"), ControlHover: ui.Hex("#DFD8CA"), ControlPressed: ui.Hex("#D3CAB9"),
		Border: ui.Hex("#D9D1C3"),
	}
	darkInk := Palette{
		Dark: true, Canvas: ui.Hex("#161513"), Card: ui.Hex("#201E1B"), Sidebar: ui.Hex("#1A1815"),
		SidebarDeep: ui.Hex("#171512"), Subtle: ui.Hex("#26231F"), Hairline: ui.Hex("#332F29"),
		Shadow: ui.RGBA(0, 0, 0, 0.5), Text: ui.Hex("#F0EBE2"), Muted: ui.Hex("#A39B8D"),
		Accent: ui.Hex("#D2AE6A"), AccentText: ui.Hex("#1B1710"), Secondary: ui.Hex("#9AA88F"),
		Success: ui.Hex("#71B08F"), Warning: ui.Hex("#D7A157"), Danger: ui.Hex("#DE8074"),
		Control: ui.Hex("#2A2722"), ControlHover: ui.Hex("#35312B"), ControlPressed: ui.Hex("#403B33"),
		Border: ui.Hex("#3A352D"),
	}
	lightCeladon := Palette{
		Canvas: ui.Hex("#F2F6F3"), Card: ui.Hex("#FCFFFD"), Sidebar: ui.Hex("#E7EFEA"),
		SidebarDeep: ui.Hex("#E0EAE4"), Subtle: ui.Hex("#EDF3EF"), Hairline: ui.Hex("#D9E5DE"),
		Shadow: ui.RGBA(20, 50, 36, 0.07), Text: ui.Hex("#16241D"), Muted: ui.Hex("#63736B"),
		Accent: ui.Hex("#2F7D6A"), AccentText: ui.Hex("#F7FFFC"), Secondary: ui.Hex("#6B8F7E"),
		Success: ui.Hex("#3D8A62"), Warning: ui.Hex("#AC7A2B"), Danger: ui.Hex("#AE4A40"),
		Control: ui.Hex("#E2EAE5"), ControlHover: ui.Hex("#D5E1DA"), ControlPressed: ui.Hex("#C7D6CE"),
		Border: ui.Hex("#D2DFD8"),
	}
	darkCeladon := Palette{
		Dark: true, Canvas: ui.Hex("#101715"), Card: ui.Hex("#18221E"), Sidebar: ui.Hex("#131C18"),
		SidebarDeep: ui.Hex("#101815"), Subtle: ui.Hex("#1E2A24"), Hairline: ui.Hex("#293832"),
		Shadow: ui.RGBA(0, 0, 0, 0.5), Text: ui.Hex("#E6F0EA"), Muted: ui.Hex("#94A69C"),
		Accent: ui.Hex("#78C6AE"), AccentText: ui.Hex("#0E1B16"), Secondary: ui.Hex("#9AC0AE"),
		Success: ui.Hex("#73BE8F"), Warning: ui.Hex("#D4A55E"), Danger: ui.Hex("#DF8176"),
		Control: ui.Hex("#22302A"), ControlHover: ui.Hex("#2B3B34"), ControlPressed: ui.Hex("#34463E"),
		Border: ui.Hex("#2C3A33"),
	}
	lightSea := Palette{
		Canvas: ui.Hex("#F2F4F7"), Card: ui.Hex("#FFFFFF"), Sidebar: ui.Hex("#E7EBF1"),
		SidebarDeep: ui.Hex("#E0E5ED"), Subtle: ui.Hex("#EEF1F6"), Hairline: ui.Hex("#DBE1EA"),
		Shadow: ui.RGBA(20, 30, 60, 0.08), Text: ui.Hex("#171C26"), Muted: ui.Hex("#667085"),
		Accent: ui.Hex("#3B5BDB"), AccentText: ui.Hex("#FFFFFF"), Secondary: ui.Hex("#7A6AD1"),
		Success: ui.Hex("#2F8A67"), Warning: ui.Hex("#B7791F"), Danger: ui.Hex("#B5443C"),
		Control: ui.Hex("#E5E8EF"), ControlHover: ui.Hex("#DADEE8"), ControlPressed: ui.Hex("#CCD3E0"),
		Border: ui.Hex("#D6DDE8"),
	}
	darkSea := Palette{
		Dark: true, Canvas: ui.Hex("#0F1219"), Card: ui.Hex("#171C25"), Sidebar: ui.Hex("#12161E"),
		SidebarDeep: ui.Hex("#0F131A"), Subtle: ui.Hex("#1D2430"), Hairline: ui.Hex("#29313F"),
		Shadow: ui.RGBA(0, 0, 0, 0.5), Text: ui.Hex("#E9EDF5"), Muted: ui.Hex("#98A2B3"),
		Accent: ui.Hex("#8FA4FF"), AccentText: ui.Hex("#10162A"), Secondary: ui.Hex("#B1A7FF"),
		Success: ui.Hex("#6DBB98"), Warning: ui.Hex("#D9A95F"), Danger: ui.Hex("#E5867A"),
		Control: ui.Hex("#202733"), ControlHover: ui.Hex("#2A3241"), ControlPressed: ui.Hex("#343D4E"),
		Border: ui.Hex("#2B3341"),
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
	packs := []struct {
		ID, Name, Description string
		Light, Dark           Palette
	}{
		{"ink-gold", "墨金", "暖纸、墨色与哑光金，克制而贵气。", lightInk, darkInk},
		{"celadon", "青瓷", "青灰与玉色，安静、干净、耐看。", lightCeladon, darkCeladon},
		{"deep-sea", "深海", "深蓝与靛青，偏工具与数据感。", lightSea, darkSea},
		{"vermilion", "朱砂", "宣纸底色与朱砂强调，东方但不复古。", lightPaper, darkPaper},
	}
	for _, item := range packs {
		light := buildPackTheme(item.Light)
		dark := buildPackTheme(item.Dark)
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
func buildPackTheme(p Palette) *ui.Theme {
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
