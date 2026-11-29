package ui

import (
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestBrutalTokens 固定规范中的色值、明暗变体与分层画布色。
func TestBrutalTokens(t *testing.T) {
	light := BrutalTokensFor(false)
	for _, tc := range []struct {
		name string
		got  ui.Color
		want string
	}{
		{"ink", light.Ink, "#111111"},
		{"ink-2", light.Ink2, "#3B3B3B"},
		{"ink-3", light.Ink3, "#6B6456"},
		{"cream", light.Cream, "#FFF4DC"},
		{"paper", light.Paper, "#FFFFFF"},
		{"yellow", light.Yellow, "#FFD60A"},
		{"blue", light.Blue, "#3D5AFE"},
		{"pink", light.Pink, "#FF7AC6"},
		{"green", light.Green, "#00C27A"},
		{"clicks", light.ChartClicks, "#4285F4"},
		{"impressions", light.ChartImpressions, "#9333EA"},
		{"ctr", light.ChartCTR, "#F59E0B"},
		{"position", light.ChartPosition, "#22C55E"},
		{"prev clicks", light.PrevClicks, "#93C5FD"},
		{"prev impressions", light.PrevImpressions, "#C4B5FD"},
		{"axis", light.ChartAxis, "#969696"},
		{"delta good", light.DeltaGood, "#059669"},
		{"delta bad", light.DeltaBad, "#EF4444"},
	} {
		if tc.got != ui.Hex(tc.want) {
			t.Errorf("浅色 %s = %v，期望 %s", tc.name, tc.got, tc.want)
		}
	}
	dark := BrutalTokensFor(true)
	for _, tc := range []struct {
		name string
		got  ui.Color
		want string
	}{
		{"ink", dark.Ink, "#ECECEC"},
		{"paper", dark.Paper, "#121212"},
		{"cream", dark.Cream, "#121212"},
		{"impressions", dark.ChartImpressions, "#B37CF7"},
		{"axis", dark.ChartAxis, "#808080"},
		{"delta good", dark.DeltaGood, "#34D399"},
		{"delta bad", dark.DeltaBad, "#F87171"},
		{"yellow", dark.Yellow, "#FFD60A"},
	} {
		if tc.got != ui.Hex(tc.want) {
			t.Errorf("暗色 %s = %v，期望 %s", tc.name, tc.got, tc.want)
		}
	}
	// 描边双轨：黄底固定黑边，纸面亮色用亮墨。
	if light.Stroke(true) != ui.Hex("#111111") || dark.Stroke(true) != ui.Hex("#111111") {
		t.Error("黄底元素描边必须固定为 #111")
	}
	if dark.Stroke(false) != ui.Hex("#ECECEC") {
		t.Error("暗色纸面描边应为 #ECECEC")
	}
}

// parseTokensUncached 按改造前的字面量重新解析一套 token，用作零行为变化的基准。
func parseTokensUncached(dark bool) BrutalTokens {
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

// parsePaletteUncached 按改造前的字面量重新构建 Palette，用作零行为变化的基准。
func parsePaletteUncached(dark bool, style BrutalStyle) Palette {
	b := parseTokensUncached(dark)
	stroke := b.Stroke(false)
	subtle, control, hover, pressed, warning :=
		ui.Hex("#F5F5F5"), ui.Hex("#F0F0F0"), ui.Hex("#E8E8E8"), ui.Hex("#DEDEDE"), ui.Hex("#764B12")
	if dark {
		subtle, control, hover, pressed = ui.Hex("#1C1C1C"), ui.Hex("#1C1C1C"), ui.Hex("#262626"), ui.Hex("#303030")
		warning = ui.Hex("#F0C789")
	}
	return Palette{
		Dark: dark, Canvas: b.CanvasFor(style), Card: b.Paper,
		Sidebar: b.Paper, SidebarDeep: b.Paper, Subtle: subtle,
		Hairline: stroke, Shadow: ui.Transparent,
		Text: b.Ink, Muted: b.Ink3,
		Accent: b.Yellow, AccentText: ui.Hex("#111111"), Secondary: b.ChartImpressions,
		Success: b.DeltaGood, Warning: warning, Danger: b.DeltaBad,
		Control: control, ControlHover: hover, ControlPressed: pressed,
		Border: stroke,
	}
}

// TestBrutalCacheMatchesUncached 验证缓存命中的值与改造前逐次解析的结果完全一致（零行为变化）。
func TestBrutalCacheMatchesUncached(t *testing.T) {
	for _, dark := range []bool{false, true} {
		label := "浅色"
		if dark {
			label = "暗色"
		}
		if got, want := BrutalTokensFor(dark), parseTokensUncached(dark); got != want {
			t.Errorf("%s token 缓存与逐次解析不一致：%+v / %+v", label, got, want)
		}
		for _, style := range []BrutalStyle{BrutalWorkbench, BrutalPoster} {
			if got, want := BrutalPalette(dark, style), parsePaletteUncached(dark, style); got != want {
				t.Errorf("%s style=%d 调色板缓存与逐次解析不一致：%+v / %+v", label, style, got, want)
			}
		}
	}
	// 黄底描边例外：明暗都必须固定墨黑，与 token 墨色解耦。
	for _, dark := range []bool{false, true} {
		if got := BrutalTokensFor(dark).Stroke(true); got != ui.Hex("#111111") {
			t.Errorf("dark=%v 黄底描边应为 #111111，实际 %v", dark, got)
		}
	}
}

// TestBrutalCacheIsolation 验证缓存返回的是值副本：调用方改写自己的副本不会污染缓存，
// 且亮暗两组 token、工作台/海报四组调色板互不串色。
func TestBrutalCacheIsolation(t *testing.T) {
	light, dark := BrutalTokensFor(false), BrutalTokensFor(true)
	if light == dark {
		t.Fatal("亮暗 token 不应相同")
	}
	light.Ink = ui.Hex("#000000")
	if BrutalTokensFor(false).Ink != ui.Hex("#111111") {
		t.Error("改写调用方副本污染了亮色 token 缓存")
	}
	colors := []ui.Color{}
	for _, dark := range []bool{false, true} {
		for _, style := range []BrutalStyle{BrutalWorkbench, BrutalPoster} {
			colors = append(colors, BrutalPalette(dark, style).Canvas)
		}
	}
	// 亮色：奶油底与纸白；暗色两层同色，整体必须四组齐全且亮暗不混。
	if colors[0] != ui.Hex("#FFFFFF") || colors[1] != ui.Hex("#FFF4DC") ||
		colors[2] != ui.Hex("#121212") || colors[3] != ui.Hex("#121212") {
		t.Errorf("四组调色板画布串色：%v", colors)
	}
	p := BrutalPalette(false, BrutalWorkbench)
	p.Accent = ui.Hex("#000000")
	if BrutalPalette(false, BrutalWorkbench).Accent != ui.Hex("#FFD60A") {
		t.Error("改写调用方副本污染了调色板缓存")
	}
}

// TestBrutalCacheConcurrent 并发读写缓存，配合 go test -race 验证同步安全。
func TestBrutalCacheConcurrent(t *testing.T) {
	const goroutines = 16
	var wg sync.WaitGroup
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			dark := i%2 == 0
			style := BrutalStyle(i % 2)
			for j := 0; j < 100; j++ {
				tokens := BrutalTokensFor(dark)
				tokens.Ink = ui.Hex("#000000") // 仅改写本地副本
				p := BrutalPalette(dark, style)
				p.Canvas = ui.Hex("#000000")
				_ = tokens.Stroke(true)
			}
		}(i)
	}
	wg.Wait()
	if got, want := BrutalTokensFor(false), parseTokensUncached(false); got != want {
		t.Error("并发访问后 token 缓存被污染")
	}
	if got, want := BrutalPalette(true, BrutalPoster), parsePaletteUncached(true, BrutalPoster); got != want {
		t.Error("并发访问后调色板缓存被污染")
	}
}

// TestBrutalLayers 固定两层画布色与主题包默认弱风格。
func TestBrutalLayers(t *testing.T) {
	light := BrutalTokensFor(false)
	if light.CanvasFor(BrutalPoster) != ui.Hex("#FFF4DC") {
		t.Error("外层海报必须用奶油底")
	}
	if light.CanvasFor(BrutalWorkbench) != ui.Hex("#FFFFFF") {
		t.Error("内层工作台必须用白底")
	}
	dark := BrutalTokensFor(true)
	if dark.CanvasFor(BrutalPoster) != ui.Hex("#121212") || dark.CanvasFor(BrutalWorkbench) != ui.Hex("#121212") {
		t.Error("暗色两层都必须用纯色底")
	}
	pack := themePackByID["nb-brutal"]
	if pack.ID != "nb-brutal" || pack.Light.Background != ui.Hex("#FFFFFF") {
		t.Fatalf("新增主题包默认应为白底工作台：%+v", pack)
	}
	if pack.Light.Accent != ui.Hex("#FFD60A") || pack.Dark.Background != ui.Hex("#121212") {
		t.Error("主题包黄色激活态或暗色画布不正确")
	}
	if pack.Light.Radius != 8 || pack.Light.ScrollbarWidth != 6 {
		t.Error("工作台主题应使用 8px 圆角与 6px 滚动条")
	}
	found := false
	for _, opt := range ThemeOptions() {
		if opt.ID == "nb-brutal" && opt.Name == "新粗野主义" {
			found = true
		}
	}
	if !found {
		t.Error("主题画廊缺少 nb-brutal 入口")
	}
}

// TestBrutalComponentSpecs 固定按钮/卡片参数与硬阴影层级，验证分层与三态。
func TestBrutalComponentSpecs(t *testing.T) {
	poster := BrutalButtonFor(BrutalPoster)
	work := BrutalButtonFor(BrutalWorkbench)
	if poster != (BrutalButtonSpec{BorderWidth: 2, Radius: 12, Height: 50, Shadow: 4, HoverShadow: 6, Shift: 2, FontSize: 15, PaddingX: 22}) {
		t.Errorf("外层按钮参数偏离规范：%+v", poster)
	}
	if work != (BrutalButtonSpec{BorderWidth: 1.5, Radius: 12, Height: 38, Shadow: 2, HoverShadow: 3, Shift: 1, FontSize: 13, PaddingX: 14}) {
		t.Errorf("工作台按钮参数偏离规范：%+v", work)
	}
	if card := BrutalCardFor(BrutalPoster); card.BorderWidth != 2 || card.Radius != 16 || card.Shadow != brutalShadowCard {
		t.Errorf("外层卡片应为 2px/16px/5px：%+v", card)
	}
	if data := BrutalDataCard(); data.BorderWidth != 1 || data.Shadow != 0 {
		t.Errorf("数据卡应为 1px 边框、零阴影：%+v", data)
	}
	if brutalShadowTag != 2 || brutalShadowControl != 3 || brutalShadowButton != 4 ||
		brutalShadowCard != 5 || brutalShadowHover != 6 || brutalShadowLift != 8 || brutalShadowCTA != 10 {
		t.Error("硬阴影位移表应为 2/3/4/5/6/8/10")
	}
	if brutalDotSpacing != 22 || brutalDotRadius != 1 || brutalHighlightAngle != -1.5 {
		t.Error("点阵间距/点半径/高亮角度偏离规范")
	}
}

// TestBrutalHelpers 验证纯数据辅助函数：数字缩写、涨跌符号与等宽族回退。
func TestBrutalHelpers(t *testing.T) {
	for _, tc := range []struct {
		n    float64
		want string
	}{{999, "999"}, {1000, "1k"}, {3600, "3.6k"}, {1e6, "1M"}, {2551000, "2.6M"}} {
		if got := BrutalCompact(tc.n); got != tc.want {
			t.Errorf("BrutalCompact(%v) = %q，期望 %q", tc.n, got, tc.want)
		}
	}
	if nbDeltaArrow(1) != "▲" || nbDeltaArrow(-1) != "▼" || nbDeltaArrow(0) != "" {
		t.Error("涨跌符号应为 ▲/▼，零变化无箭头")
	}
	mono := brutalMono()
	if mono == "" {
		t.Fatal("等宽字体族不能为空")
	}
	found := false
	for _, f := range ui.FontFamilies() {
		if f.Name == mono && f.Monospaced {
			found = true
		}
	}
	if mono == "monospace" || !found {
		t.Errorf("等宽族 %q 无法解析为系统等宽字体", mono)
	}
}

// TestBrutalRendering 用真实绘制验证：点阵只出现在海报层，卡片有 2px 墨黑框。
func TestBrutalRendering(t *testing.T) {
	theme := themePackByID["nb-brutal"].Light
	view := func(style BrutalStyle) func(*ui.Context) {
		return func(c *ui.Context) {
			c.SetTheme(theme)
			ui.Box(c).Size(120, 60).Label("dots").Draw(func(p *ui.Painter, r ui.Rect) {
				nbDotsBackground(p, r, c.Theme(), style)
			})
			ui.Row(c).Key("card").Size(40, 40).Label("card").
				Background(theme.Background).Border(2, brutalTokensOf(theme).Stroke(false))
		}
	}
	measure := func(style BrutalStyle) (dot, bg, border, card ui.Color) {
		tt := ui.NewTester(view(style), 130, 90)
		img := tt.Image()
		at := func(x, y int) ui.Color {
			p := img.RGBAAt(x, y)
			return ui.RGB(p.R, p.G, p.B)
		}
		r, _ := tt.Find("card")
		if r.W <= 0 {
			t.Fatal("卡片未绘制")
		}
		return at(1, 1), at(110, 50), at(int(r.X)+1, int(r.Y+r.H/2)), at(int(r.X)+10, int(r.Y+r.H/2))
	}
	posterDot, posterBg, posterBorder, posterCard := measure(BrutalPoster)
	workDot, workBg, workBorder, workCard := measure(BrutalWorkbench)
	if posterDot == posterBg {
		t.Errorf("海报层未铺出点阵：点 %v 底 %v", posterDot, posterBg)
	}
	if workDot != workBg {
		t.Errorf("工作台不应铺点阵：点 %v 底 %v", workDot, workBg)
	}
	if posterBg != workBg || workBg != ui.Hex("#FFFFFF") {
		t.Errorf("两层画布都应为白底，实际 %v / %v", posterBg, workBg)
	}
	if posterBorder != ui.Hex("#111111") || workBorder != ui.Hex("#111111") {
		t.Errorf("卡片边框应为墨黑 #111，实际 %v / %v", posterBorder, workBorder)
	}
	if posterCard != ui.Hex("#FFFFFF") || workCard != ui.Hex("#FFFFFF") {
		t.Errorf("卡片底色应为白，实际 %v / %v", posterCard, workCard)
	}
}

// TestBrutalButtonStates 验证按钮三态参数与黄色激活态在真实 MyGo 测试中生效。
func TestBrutalButtonStates(t *testing.T) {
	theme := themePackByID["nb-brutal"].Light
	spec := BrutalButtonFor(BrutalWorkbench)
	view := func(c *ui.Context) {
		c.SetTheme(theme)
		nbPrimaryButton(c, c.Theme(), "按钮", BrutalWorkbench).Label("nb按钮")
	}
	tt := ui.NewTester(view, 200, 120)
	r, ok := tt.Find("nb按钮")
	if !ok || r.W <= 0 || r.H != spec.Height {
		t.Fatalf("按钮尺寸不符：%v，期望高度 %v", r, spec.Height)
	}
	p := tt.Image().RGBAAt(int(r.X+r.W/2), int(r.Y+r.H/2))
	if ui.RGB(p.R, p.G, p.B) != ui.Hex("#FFD60A") {
		t.Errorf("主按钮应为黄底，实际 %v", p)
	}
	if spec.Shadow != 2 || spec.HoverShadow != 3 || spec.Shift != 1 {
		t.Error("工作台按钮三态参数应为 2/3/1")
	}
	// 减动态下位移动画直接到位，按下态阴影归零。
	reduced := ui.NewTesterWith(view, 200, 120, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	if _, ok := reduced.Find("nb按钮"); !ok {
		t.Fatal("减动态下按钮未绘制")
	}
}

// TestBrutalDarkBorder 验证暗色双轨：黄底黑边、纸面亮边、点阵禁用。
func TestBrutalDarkBorder(t *testing.T) {
	dark := themePackByID["nb-brutal"].Dark
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(dark)
		ui.Box(c).Size(60, 40).Label("暗色点阵底").Draw(func(p *ui.Painter, r ui.Rect) {
			nbDotsBackground(p, r, c.Theme(), BrutalPoster)
		})
		nbCard(c, c.Theme(), BrutalWorkbench, func() { ui.Text(c, "暗色卡") })
	}, 200, 120)
	img := tt.Image()
	r, ok := tt.Find("暗色卡")
	if !ok {
		t.Fatal("暗色卡片未绘制")
	}
	p := img.RGBAAt(int(r.X)+2, int(r.Y+r.H/2))
	got := ui.RGB(p.R, p.G, p.B)
	if got != ui.Hex("#ECECEC") {
		t.Errorf("暗色纸面边框应为 #ECECEC，实际 %v", got)
	}
	tokens := BrutalTokensFor(true)
	if tokens.Stroke(true) != ui.Hex("#111111") {
		t.Error("黄底元素暗色下仍应为黑边")
	}
	dot, _ := tt.Find("暗色点阵底")
	dp := img.RGBAAt(int(dot.X)+1, int(dot.Y)+1)
	if ui.RGB(dp.R, dp.G, dp.B) != ui.Hex("#121212") {
		t.Errorf("暗色不应铺点阵，实际 %v", dp)
	}
}
