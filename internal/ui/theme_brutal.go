package ui

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// 本文件把主题规范里的 CSS 类翻译为 MyGo 即时模式的链式 Element 与 Painter 自绘。
// 所有 helper 只依赖 token 与参数表，不在绘制时查询主题 ID，避免散落的分支判断。

// 按压节奏取自 Motion Prompt #1-105：按下快、松开慢，避免生硬的等时长回弹。
const (
	brutalAnimation     = 120 * time.Millisecond
	brutalPressDuration = 100 * time.Millisecond
	brutalReleaseTime   = 250 * time.Millisecond
)

// brutalTokensOf 返回当前主题对应的 nb token。非 nb 主题回退到默认亮色 token，
// 这些 helper 只在 nb 主题分支被调用。
func brutalTokensOf(t *ui.Theme) BrutalTokens { return BrutalTokensFor(t != nil && t.Dark) }

// nbButtonStyle 给原生主按钮叠加强风格外观，返回按钮 Element。
// 三态参数：静止 shadow，hover 阴影增大并左上位移，active 阴影归零并右下位移。
// MyGo 的 AnimateWith 在 ReduceMotion 下直接跳到终态，因此无需额外守卫。
func nbButtonStyle(c *ui.Context, t *ui.Theme, b ui.Element, spec BrutalButtonSpec) ui.Element {
	ink := brutalTokensOf(t).Stroke(true)
	hover := b.AnimateWith("nbHover", boolFloat(b.Hovered()), brutalAnimation, ui.EaseOut)
	pressDuration := brutalReleaseTime
	if b.Pressed() {
		pressDuration = brutalPressDuration
	}
	active := b.AnimateWith("nbActive", boolFloat(b.Pressed()), pressDuration, ui.EaseOut)
	tx := -spec.Shift*hover + spec.Shift*active
	shadow := spec.Shadow + (spec.HoverShadow-spec.Shadow)*hover
	if b.Pressed() {
		shadow = 0
	}
	minSize := float32(0)
	if c.Preferences().Pointer == ui.PointerCoarse {
		minSize = 40
	}
	// PrimaryButton 是原生控件，Anton 的 faces 在 hover 时会覆盖 Background，
	// 但 Height/Padding/Radius/Border/Shadow 等链式样式都保留。
	return b.MinWidth(minSize).MinHeight(max(spec.Height, minSize)).Height(spec.Height).
		Padding(0, spec.PaddingX).Radius(spec.Radius).FontSize(spec.FontSize).FontWeight(700).
		Border(spec.BorderWidth, ink).Shadow(shadow, shadow, 0, 0, ink).
		Translate(tx, tx)
}

// boolFloat 把布尔状态转成动画目标值。
func boolFloat(v bool) float32 {
	if v {
		return 1
	}
	return 0
}

// nbPrimaryButton 绘制 nb 主题的主行动按钮。
func nbPrimaryButton(c *ui.Context, t *ui.Theme, label string, style BrutalStyle) ui.Element {
	spec := BrutalButtonFor(style)
	b := ui.PrimaryButton(c, label).TextColor(brutalTokensOf(t).Stroke(true))
	if c.Preferences().Pointer == ui.PointerCoarse {
		b.HitTest(func(x, y float32, r ui.Rect) bool {
			return ui.Rect{X: r.X - 11, Y: r.Y - 11, W: r.W + 22, H: r.H + 22}.Contains(x, y)
		})
	}
	return nbButtonStyle(c, t, b, spec)
}

// nbCard 绘制 nb 主题卡片：白底、墨黑粗框、0 模糊硬影。
// 数据表卡请直接调用 nbDataCard，L1 工作台默认使用弱风格参数。
func nbCard(c *ui.Context, t *ui.Theme, style BrutalStyle, fn func()) ui.Element {
	spec := BrutalCardFor(style)
	tokens := brutalTokensOf(t)
	card := ui.Column(c).FillWidth().Gap(12).Padding(20).Radius(spec.Radius).
		Background(canvasOrPaper(t, style)).Border(spec.BorderWidth, tokens.Stroke(false))
	if spec.Shadow > 0 {
		card.Shadow(spec.Shadow, spec.Shadow, 0, 0, tokens.Stroke(false))
	}
	return card.Children(fn)
}

// nbDataCard 绘制 L2 数据卡：1px 边框、零阴影，不干扰数字阅读。
func nbDataCard(c *ui.Context, t *ui.Theme, fn func()) ui.Element {
	spec := BrutalDataCard()
	tokens := brutalTokensOf(t)
	return ui.Column(c).FillWidth().Gap(8).Padding(12).Radius(spec.Radius).
		Background(tokens.Paper).Border(spec.BorderWidth, tokens.Stroke(false)).Children(fn)
}

// nbTag 绘制等宽胶囊标签；等宽字体缺失时回退到系统等宽族。
// 黄底标签在暗色下仍用黑边，纸面标签用亮墨边。
func nbTag(c *ui.Context, t *ui.Theme, text string, fill ui.Color, onYellow bool) ui.Element {
	tokens := brutalTokensOf(t)
	ink := tokens.Stroke(onYellow)
	textColor := ink
	if onYellow {
		textColor = brutalInkColor
	}
	return ui.Row(c).Padding(5, 12).Radius(999).Shrink(0).Gap(8).
		Background(fill).Border(2, ink).Shadow(brutalShadowTag, brutalShadowTag, 0, 0, ink).
		AlignItems(ui.Center).Children(func() {
		ui.Text(c, text).Font(brutalMono()).FontSize(12).FontWeight(700).
			LetterSpacing(1).FontFeatures("tnum").TextColor(textColor)
	})
}

// nbHighlight 绘制 -1.5° 旋转的黄色马克笔高亮块；仅用于外层海报的大标题。
func nbHighlight(c *ui.Context, t *ui.Theme, text string) ui.Element {
	tokens := brutalTokensOf(t)
	ink := tokens.Stroke(true)
	return ui.Row(c).Key("nb-highlight").Padding(0, 4).Radius(14).
		Background(tokens.Yellow).Border(3, ink).Shadow(brutalShadowCard, brutalShadowCard, 0, 0, ink).
		Transform(ui.Rotation(brutalHighlightAngle)).AlignItems(ui.Center).Children(func() {
		ui.Text(c, text).FontSize(15).FontWeight(700).TextColor(brutalInkColor)
	})
}

// nbLiftCard 绘制海报式旋转卡；工作台默认不调用，deg 为 0 时等价于普通卡。
func nbLiftCard(c *ui.Context, t *ui.Theme, deg float32, fn func()) ui.Element {
	card := nbCard(c, t, BrutalPoster, fn)
	if deg == 0 {
		return card
	}
	return card.Key("nb-lift").Transform(ui.Rotation(deg))
}

// nbPanel 绘制透明底、2px 边框的分组面板。桌面浮层保留实色底以免被背景穿透。
func nbPanel(c *ui.Context, t *ui.Theme, transparent bool, fn func()) ui.Element {
	tokens := brutalTokensOf(t)
	e := ui.Column(c).FillWidth().Gap(8).Padding(12).Radius(8).Border(2, tokens.Stroke(false))
	if transparent {
		e.Background(ui.Transparent)
	} else {
		e.Background(tokens.Paper)
	}
	return e.Children(fn)
}

// nbPop 绘制弹出层：纸底、黑边、4px 硬影，遮罩仍由调用方控制。
func nbPop(c *ui.Context, t *ui.Theme, fn func()) ui.Element {
	tokens := brutalTokensOf(t)
	ink := tokens.Stroke(false)
	return ui.Column(c).FillWidth().Gap(8).Padding(12).Radius(8).
		Background(tokens.Paper).Border(2, ink).Shadow(brutalShadowButton, brutalShadowButton, 0, 0, ink).Children(fn)
}

// nbSegments 绘制分段控件：1.5px 墨黑内框，选中段用荧光黄底和墨黑字。
// 不用原生 Segmented：其浅色选中态取画布底色，在白底下几乎看不出。
func nbSegments(c *ui.Context, t *ui.Theme, selected *int, labels ...string) ui.Element {
	ink := brutalTokensOf(t).Stroke(true)
	yellow := brutalTokensOf(t).Yellow
	parts := ui.SegmentedBase(c, selected, len(labels))
	track := parts.Track.AlignItems(ui.Stretch).Padding(2).Gap(2).Radius(8).
		Background(ui.Transparent).InsetShadow(0, 0, 0, 1.5, ink)
	track.Children(func() {
		for i, label := range labels {
			seg := parts.Segment(i).Center().Padding(4, 10).Radius(6)
			if i == *selected {
				seg.Background(yellow).TextColor(brutalInkColor).FontWeight(700)
			} else {
				seg.TextColor(brutalTokensOf(t).Ink3)
			}
			seg.Children(func() { ui.Text(c, label).SingleLine() })
		}
	})
	return track.Label("分段控件")
}

// nbControl 绘制输入框/下拉框的 1.5px 墨黑边框与白色底。
func nbControl(c *ui.Context, t *ui.Theme, e ui.Element) ui.Element {
	return e.Border(1.5, brutalTokensOf(t).Stroke(false)).Background(brutalTokensOf(t).Paper)
}

// nbNavActive 把导航选中态调整为黄底黑字 + 2px 黑色内框。
func nbNavActive(c *ui.Context, t *ui.Theme, e ui.Element, active bool) ui.Element {
	if !active {
		return e
	}
	ink := brutalInkColor
	return e.Background(brutalTokensOf(t).Yellow).TextColor(ink).InsetShadow(0, 0, 0, 2, ink)
}

// nbTableRow 绘制表格行 hover 淡黄底，统一一档强度，不使用六档变体。
func nbTableRow(c *ui.Context, t *ui.Theme, e ui.Element) ui.Element {
	hover := e.Hovered()
	fill := brutalTokensOf(t).Yellow.Alpha(0.10)
	if hover {
		return e.Background(fill)
	}
	return e.Background(ui.Transparent)
}

// nbNumeric 为数字/编号/等宽标签统一设置等宽字体、等宽数字与右对齐。
func nbNumeric(c *ui.Context, t *ui.Theme, e ui.Element) ui.Element {
	return e.Font(brutalMono()).FontFeatures("tnum")
}

// nbDotsBackground 在 Draw 回调中铺 22px 间距、1px 点的点阵；暗色直接跳过。
// 只用于 L0 外层海报页，工作台明确禁止铺点阵。
func nbDotsBackground(p *ui.Painter, r ui.Rect, t *ui.Theme, style BrutalStyle) {
	if t == nil || t.Dark || style != BrutalPoster {
		return
	}
	dot := ui.NewCanvas(int(brutalDotSpacing), int(brutalDotSpacing))
	dot.Draw(p, func(cp *ui.Painter) {
		cp.FillPath((&ui.Path{}).Circle(brutalDotRadius, brutalDotRadius, brutalDotRadius), brutalDotColor)
	})
	bitmap := dot.Bitmap()
	for y := float32(0); y < r.H; y += brutalDotSpacing {
		for x := float32(0); x < r.W; x += brutalDotSpacing {
			p.Image(bitmap, ui.Rect{X: r.X + x, Y: r.Y + y, W: brutalDotSpacing, H: brutalDotSpacing}, ui.FillBox)
		}
	}
}

// canvasOrPaper 按层级选择画布：外层奶油底，内层纸白。
func canvasOrPaper(t *ui.Theme, style BrutalStyle) ui.Color {
	return brutalTokensOf(t).CanvasFor(style)
}

// nbDeltaArrow 把涨跌方向转成主题符号；零变化不显示箭头。
func nbDeltaArrow(change float64) string {
	switch {
	case change > 0:
		return "▲"
	case change < 0:
		return "▼"
	default:
		return ""
	}
}
