package ui

import (
	"fmt"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
)

// BrutalStyle 区分 Neo-Brutalism 的两种视觉强度：外层海报与内层工作台。
// 工作台是默认值：白底、墨黑边框、黄色激活态，但不铺点阵也不做大旋转。
type BrutalStyle uint8

const (
	// BrutalWorkbench 是日常数据工作台使用的弱风格。
	BrutalWorkbench BrutalStyle = iota
	// BrutalPoster 是营销页、启动页使用的完整强风格。
	BrutalPoster
)

// BrutalTokens 是主题规范中的设计变量在 Go 侧的数据表示。
// 颜色取 ui.Color，透明度派生统一用 Alpha，不引入 CSS 变量或 RGB 字符串。
type BrutalTokens struct {
	Ink              ui.Color // 边框、正文、硬阴影
	Ink2             ui.Color // 次级正文
	Ink3             ui.Color // 三级说明
	Cream            ui.Color // 外层画布
	Paper            ui.Color // 卡片/内层画布
	Yellow           ui.Color // 强调与激活态
	Blue             ui.Color // 主行动/选中环
	Pink             ui.Color // 贴纸
	Green            ui.Color // 装饰色，与语义 Success 分离
	ChartClicks      ui.Color
	ChartImpressions ui.Color
	ChartCTR         ui.Color
	ChartPosition    ui.Color
	PrevClicks       ui.Color
	PrevImpressions  ui.Color
	ChartAxis        ui.Color
	DeltaGood        ui.Color
	DeltaBad         ui.Color
}

// nb 主题色值缓存：ui.Color 是值类型，返回副本不会被绘制引擎改写，
// 因此可以安全共享；所有 ui.Hex 只在首次访问时解析一次。
var (
	brutalCacheOnce   sync.Once
	brutalLight       BrutalTokens
	brutalDark        BrutalTokens
	brutalWorkLight   Palette
	brutalWorkDark    Palette
	brutalPosterLight Palette
	brutalPosterDark  Palette
)

// 黄底元素的固定墨黑描边/文字色与亮色海报点阵色，在包初始化时各解析一次。
var (
	brutalInkColor = ui.Hex("#111111")
	brutalDotColor = ui.Hex("#11111121")
)

// initBrutalCache 一次性解析明暗 token 与四组调色板。
// 构建调色板时直接传入已解析的 token，避免回调导出函数造成 sync.Once 重入。
func initBrutalCache() {
	brutalCacheOnce.Do(func() {
		brutalLight = parseBrutalTokens(false)
		brutalDark = parseBrutalTokens(true)
		brutalWorkLight = buildBrutalPalette(false, BrutalWorkbench, brutalLight)
		brutalWorkDark = buildBrutalPalette(true, BrutalWorkbench, brutalDark)
		brutalPosterLight = buildBrutalPalette(false, BrutalPoster, brutalLight)
		brutalPosterDark = buildBrutalPalette(true, BrutalPoster, brutalDark)
	})
}

// BrutalTokensFor 返回明暗两套 token 的副本。暗色只改变墨色、纸色与需要提亮的图表/涨跌色。
func BrutalTokensFor(dark bool) BrutalTokens {
	initBrutalCache()
	if dark {
		return brutalDark
	}
	return brutalLight
}

// parseBrutalTokens 按明暗解析一套 token，只在缓存初始化时调用。
func parseBrutalTokens(dark bool) BrutalTokens {
	if dark {
		return BrutalTokens{
			Ink: ui.Hex("#ECECEC"), Ink2: ui.Hex("#9E9E9E"), Ink3: ui.Hex("#9E9E9E"),
			Cream: ui.Hex("#121212"), Paper: ui.Hex("#121212"),
			Yellow: ui.Hex("#FFD60A"), Blue: ui.Hex("#3D5AFE"), Pink: ui.Hex("#FF7AC6"), Green: ui.Hex("#00C27A"),
			ChartClicks: ui.Hex("#4285F4"), ChartImpressions: ui.Hex("#B37CF7"),
			ChartCTR: ui.Hex("#F59E0B"), ChartPosition: ui.Hex("#22C55E"),
			PrevClicks: ui.Hex("#93C5FD"), PrevImpressions: ui.Hex("#C4B5FD"), ChartAxis: ui.Hex("#808080"),
			DeltaGood: ui.Hex("#34D399"), DeltaBad: ui.Hex("#F87171"),
		}
	}
	return BrutalTokens{
		Ink: ui.Hex("#111111"), Ink2: ui.Hex("#3B3B3B"), Ink3: ui.Hex("#6B6456"),
		Cream: ui.Hex("#FFF4DC"), Paper: ui.Hex("#FFFFFF"),
		Yellow: ui.Hex("#FFD60A"), Blue: ui.Hex("#3D5AFE"), Pink: ui.Hex("#FF7AC6"), Green: ui.Hex("#00C27A"),
		ChartClicks: ui.Hex("#4285F4"), ChartImpressions: ui.Hex("#9333EA"),
		ChartCTR: ui.Hex("#F59E0B"), ChartPosition: ui.Hex("#22C55E"),
		PrevClicks: ui.Hex("#93C5FD"), PrevImpressions: ui.Hex("#C4B5FD"), ChartAxis: ui.Hex("#969696"),
		DeltaGood: ui.Hex("#059669"), DeltaBad: ui.Hex("#EF4444"),
	}
}

// CanvasFor 按层级返回画布色：外层用奶油底，内层始终用纸色。
// 暗色无论哪一层都用纯色 #121212，不铺点阵。
func (b BrutalTokens) CanvasFor(style BrutalStyle) ui.Color {
	if style == BrutalPoster {
		return b.Cream
	}
	return b.Paper
}

// Stroke 返回描边色。黄底元素在暗色下仍用墨黑描边，纸面元素用亮墨，
// 避免 #111 描边在 #121212 底上消失。
func (b BrutalTokens) Stroke(onYellow bool) ui.Color {
	if onYellow {
		return brutalInkColor
	}
	return b.Ink
}

// BrutalPalette 返回缓存的调色板副本，使原有 helper 自动跟随主题。
// 注册的主题包固定使用工作台弱风格；海报页单独取 BrutalPoster 调色板。
func BrutalPalette(dark bool, style BrutalStyle) Palette {
	initBrutalCache()
	switch {
	case style == BrutalPoster && dark:
		return brutalPosterDark
	case style == BrutalPoster:
		return brutalPosterLight
	case dark:
		return brutalWorkDark
	default:
		return brutalWorkLight
	}
}

// buildBrutalPalette 把 token 翻译成现有 Palette 字段，只在缓存初始化时调用。
func buildBrutalPalette(dark bool, style BrutalStyle, b BrutalTokens) Palette {
	stroke := b.Stroke(false)
	subtle := ui.Hex("#F5F5F5")
	control := ui.Hex("#F0F0F0")
	hover := ui.Hex("#E8E8E8")
	pressed := ui.Hex("#DEDEDE")
	warning := ui.Hex("#764B12")
	if dark {
		subtle, control, hover, pressed = ui.Hex("#1C1C1C"), ui.Hex("#1C1C1C"), ui.Hex("#262626"), ui.Hex("#303030")
		warning = ui.Hex("#F0C789")
	}
	return Palette{
		Dark: dark, Canvas: b.CanvasFor(style), Card: b.Paper,
		Sidebar: b.Paper, SidebarDeep: b.Paper, Subtle: subtle,
		Hairline: stroke, Shadow: ui.Transparent,
		Text: b.Ink, Muted: b.Ink3,
		Accent: b.Yellow, AccentText: brutalInkColor, Secondary: b.ChartImpressions,
		Success: b.DeltaGood, Warning: warning, Danger: b.DeltaBad,
		Control: control, ControlHover: hover, ControlPressed: pressed,
		Border: stroke,
	}
}

// 硬阴影位移表：CSS 的 0 blur 投影在 MyGo 里统一写作 Shadow(d,d,0,0,ink)。
const (
	brutalShadowTag     float32 = 2
	brutalShadowControl float32 = 3
	brutalShadowButton  float32 = 4
	brutalShadowCard    float32 = 5
	brutalShadowHover   float32 = 6
	brutalShadowLift    float32 = 8
	brutalShadowCTA     float32 = 10

	brutalDotSpacing     float32 = 22
	brutalDotRadius      float32 = 1
	brutalHighlightAngle float32 = -1.5
)

// BrutalButtonSpec 是按钮两档参数：工作台克制、外层海报完整。
type BrutalButtonSpec struct {
	BorderWidth float32
	Radius      float32
	Height      float32
	Shadow      float32
	HoverShadow float32
	Shift       float32 // hover 左上、active 右下的位移绝对值
	FontSize    float32
	PaddingX    float32
}

// BrutalButtonFor 返回层级对应的按钮参数；L1 为 1.5px/2px/3px，L0 为 2px/4px/6px。
func BrutalButtonFor(style BrutalStyle) BrutalButtonSpec {
	if style == BrutalPoster {
		return BrutalButtonSpec{BorderWidth: 2, Radius: 12, Height: 50, Shadow: 4, HoverShadow: 6, Shift: 2, FontSize: 15, PaddingX: 22}
	}
	return BrutalButtonSpec{BorderWidth: 1.5, Radius: 12, Height: 38, Shadow: 2, HoverShadow: 3, Shift: 1, FontSize: 13, PaddingX: 14}
}

// BrutalCardSpec 是卡片两档参数；数据表卡用零阴影弱风格。
type BrutalCardSpec struct {
	BorderWidth float32
	Radius      float32
	Shadow      float32
}

// BrutalCardFor 返回层级对应的卡片参数。
func BrutalCardFor(style BrutalStyle) BrutalCardSpec {
	if style == BrutalPoster {
		return BrutalCardSpec{BorderWidth: 2, Radius: 16, Shadow: brutalShadowCard}
	}
	return BrutalCardSpec{BorderWidth: 2, Radius: 12, Shadow: brutalShadowCard}
}

// BrutalDataCard 是 L2 数据卡：细边框、零阴影，不干扰数字阅读。
func BrutalDataCard() BrutalCardSpec { return BrutalCardSpec{BorderWidth: 1, Radius: 10, Shadow: 0} }

// BrutalCompact 把大数字缩写为 3.6k / 2.5M，并去掉多余的 .0。
// 只用于展示层；表格和报告数值不走这里。
func BrutalCompact(n float64) string {
	unit := ""
	switch {
	case n >= 1e6:
		n, unit = n/1e6, "M"
	case n >= 1e3:
		n, unit = n/1e3, "k"
	}
	s := strings.TrimSuffix(fmt.Sprintf("%.1f", n), ".0")
	return s + unit
}

var (
	brutalFontOnce sync.Once
	brutalMonoFont string
	brutalSansFont string
)

// brutalFonts 选择等宽与正文族。环境没有 JetBrains Mono 时回退到系统等宽字体，
// 没有 Inter 时沿用项目已有的正文字体，保证中文不出现方块。
func brutalFonts() (mono, sans string) {
	brutalFontOnce.Do(func() {
		families := ui.FontFamilies()
		available := make(map[string]bool, len(families))
		for _, f := range families {
			available[f.Name] = true
		}
		switch {
		case available["JetBrains Mono Variable"]:
			mono = "JetBrains Mono Variable"
		case available["JetBrains Mono"]:
			mono = "JetBrains Mono"
		default:
			// 取一个真实存在且被识别为等宽的字体作为回退，避免字符串 "monospace"
			// 在部分后端无法断言具体族。
			mono = "monospace"
			for _, f := range families {
				if f.Monospaced {
					mono = f.Name
					break
				}
			}
		}
		ensureFonts()
		sans = uiBodyFont
		for _, name := range []string{"Inter Variable", "Inter"} {
			if available[name] {
				sans = name + ", " + uiBodyFont
				break
			}
		}
		brutalMonoFont, brutalSansFont = mono, sans
	})
	return brutalMonoFont, brutalSansFont
}

// brutalMono 返回等宽字体族字符串。
func brutalMono() string {
	mono, _ := brutalFonts()
	return mono
}
