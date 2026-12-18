package ui

import (
	"bytes"
	"database/sql"
	"fmt"
	"image"
	"image/png"
	"math"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/articlelib"
	"mygo-seo/internal/browser"
	"mygo-seo/internal/localcfg"
	"mygo-seo/internal/localdb"
)

func compositeColor(fg, bg ui.Color) ui.Color {
	a := float64(fg.A) / 255.0
	return ui.Color{
		R: uint8(math.Round(float64(fg.R)*a + float64(bg.R)*(1-a))),
		G: uint8(math.Round(float64(fg.G)*a + float64(bg.G)*(1-a))),
		B: uint8(math.Round(float64(fg.B)*a + float64(bg.B)*(1-a))),
		A: 255,
	}
}

func relativeLuminance(c ui.Color) float64 {
	ch := func(v uint8) float64 {
		s := float64(v) / 255.0
		if s <= 0.04045 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(c.R) + 0.7152*ch(c.G) + 0.0722*ch(c.B)
}

func contrastRatio(fg, bg ui.Color) float64 {
	if fg.A < 255 {
		fg = compositeColor(fg, bg)
	}
	l1 := relativeLuminance(fg)
	l2 := relativeLuminance(bg)
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}

func colorHex(c ui.Color) string {
	return fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B)
}

// TestThemePacksWCAGContrastAudit 对全部内置浅色/深色主题调色板执行 WCAG 2.1 实测对比度审计。
func TestThemePacksWCAGContrastAudit(t *testing.T) {
	type check struct {
		label string
		fg    ui.Color
		bg    ui.Color
		min   float64
	}
	for _, pack := range themePacks {
		for _, variant := range []struct {
			name string
			p    Palette
		}{
			{pack.ID + "/light", pack.LightColor},
			{pack.ID + "/dark", pack.DarkColor},
		} {
			p := variant.p
			checks := []check{
				{"Text on Canvas", p.Text, p.Canvas, 4.5},
				{"Text on Card", p.Text, p.Card, 4.5},
				{"Text on Subtle", p.Text, p.Subtle, 4.5},
				{"Text on Sidebar", p.Text, p.Sidebar, 4.5},
				{"Text on Control", p.Text, p.Control, 4.5},
				{"Muted on Canvas", p.Muted, p.Canvas, 4.5},
				{"Muted on Card", p.Muted, p.Card, 4.5},
				{"Muted on Subtle", p.Muted, p.Subtle, 4.5},
				{"Muted on Sidebar", p.Muted, p.Sidebar, 4.5},
				{"AccentText on Accent", p.AccentText, p.Accent, 4.5},
				{"Secondary on Card", p.Secondary, p.Card, 4.5},
				{"Success on Card", p.Success, p.Card, 4.5},
				{"Warning on Card", p.Warning, p.Card, 4.5},
				{"Danger on Card", p.Danger, p.Card, 4.5},
			}
			// nb-brutal 浅色主题的荧光黄 Accent 仅作实色填充底（上层配墨黑 AccentText），不作白底文字。
			if variant.name != "nb-brutal/light" {
				checks = append(checks,
					check{"Accent on Card", p.Accent, p.Card, 4.5},
					check{"Accent on AccentBadge(0.12)", p.Accent, compositeColor(p.Accent.Alpha(0.12), p.Card), 4.5},
				)
			}
			for _, c := range checks {
				ratio := contrastRatio(c.fg, c.bg)
				if ratio < c.min {
					t.Errorf("[%s] %s (%s / %s) 对比度 %.2f < %.1f", variant.name, c.label, colorHex(c.fg), colorHex(c.bg), ratio, c.min)
				}
			}
		}
	}
}

func isInteractiveRole(r ui.Role) bool {
	switch r {
	case ui.RoleButton, ui.RoleTextField, ui.RoleComboBox, ui.RoleCheckBox, ui.RoleTab, ui.RoleTreeItem, ui.RoleSwitch, ui.RoleRadio:
		return true
	default:
		return false
	}
}

func rectOverlapArea(a, b ui.Rect) float32 {
	x1 := max(a.X, b.X)
	y1 := max(a.Y, b.Y)
	x2 := min(a.X+a.W, b.X+b.W)
	y2 := min(a.Y+a.H, b.Y+b.H)
	if x2 <= x1 || y2 <= y1 {
		return 0
	}
	return (x2 - x1) * (y2 - y1)
}

func encodeRGBA(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func isBlankImage(img image.Image) bool {
	b := img.Bounds()
	if b.Empty() {
		return true
	}
	first := img.At(b.Min.X, b.Min.Y)
	for y := b.Min.Y; y < b.Max.Y; y += 17 {
		for x := b.Min.X; x < b.Max.X; x += 17 {
			if img.At(x, y) != first {
				return false
			}
		}
	}
	return true
}

// TestDesktopAllPanelsVisualAndLayoutAudit 遍历桌面端全部 16 个主页面及设置页标签，
// 在标准桌面与窄屏两种视口下检查：白屏/纯色异常、横向溢出、零尺寸控件、交互控件重叠遮挡及静态帧抖动。
func TestDesktopAllPanelsVisualAndLayoutAudit(t *testing.T) {
	home := t.TempDir()
	dbPath := filepath.Join(home, "mygo-seo.db")
	t.Setenv("MYGO_SEO_HOME", home)

	readDB, err := localdb.OpenReadOnly(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer readDB.Close()
	writeDB, err := localdb.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer writeDB.Close()

	cfg := &localcfg.Store{Root: home}
	s := NewDesktopShell(DesktopOptions{
		Deps: Deps{
			Articles:            articlelib.NewStore(writeDB),
			ArticleSecrets:      articlelib.NewFileSecretStore(cfg),
			ArticlePreviewDir:   filepath.Join(home, "cache"),
			OpenWorkspaceDB:     func() (*sql.DB, error) { return writeDB, nil },
			OpenWorkspaceReadDB: func() (*sql.DB, error) { return readDB, nil },
		},
	})
	s.sites = []Site{{ID: 1, WorkspaceID: 1, Key: "https://example.com/", Label: "example.com"}}
	s.currentSite = &s.sites[0]

	panels := []string{
		PanelOverview, PanelSites, PanelSiteDetail, PanelAI,
		PanelAutomation, PanelAlerts, PanelRankings, PanelTasks,
		PanelReports, PanelContent, PanelSkills, PanelKnowledge,
		PanelTools, PanelCapabilities, PanelApprovals, PanelSettings,
	}

	viewports := []struct {
		name string
		w, h int
	}{
		{"desktop-1280x860", 1280, 860},
		{"narrow-960x680", 960, 680},
	}

	for _, vp := range viewports {
		tt := ui.NewTester(func(c *ui.Context) { s.Render(c) }, vp.w, vp.h)
		for _, panel := range panels {
			s.NavTo(panel)
			tt.Frame()
			tt.Frame()

			img1 := tt.Image()
			if isBlankImage(img1) {
				t.Errorf("[%s/%s] 画面异常：整屏纯色或白屏", vp.name, panel)
			}

			// 检查两帧静态渲染是否稳定（无无故抖动）
			snap1 := encodeRGBA(t, img1)
			tt.Frame()
			snap2 := encodeRGBA(t, tt.Image())
			if changed, rect, _, err := browser.PixelDiff(snap1, snap2); err != nil {
				t.Errorf("[%s/%s] 像素对比失败: %v", vp.name, panel, err)
			} else if changed > 0 {
				t.Logf("[%s/%s] 提示：相邻静态帧存在 %d 像素变化（可能含加载动画），区域 %v", vp.name, panel, changed, rect)
			}

			// 几何布局审计：溢出、退化尺寸、交互控件重叠
			type boxItem struct {
				Role   ui.Role
				Name   string
				Bounds ui.Rect
			}
			var interactives []boxItem
			for _, node := range tt.AccessAll() {
				if node.Offscreen {
					continue
				}
				b := node.Bounds
				if isInteractiveRole(node.Role) {
					if b.W <= 1 || b.H <= 1 {
						t.Errorf("[%s/%s] 可见交互控件尺寸退化: role=%v name=%q bounds=%+v", vp.name, panel, node.Role, node.Name, b)
						continue
					}
					if b.X < -2 || b.X+b.W > float32(vp.w)+2 {
						t.Errorf("[%s/%s] 交互控件横向溢出视口(%d): role=%v name=%q bounds=(%.0f,%.0f,%.0f,%.0f)",
							vp.name, panel, vp.w, node.Role, node.Name, b.X, b.Y, b.W, b.H)
					}
					interactives = append(interactives, boxItem{Role: node.Role, Name: node.Name, Bounds: b})
				}
			}
			for i := 0; i < len(interactives); i++ {
				for j := i + 1; j < len(interactives); j++ {
					a, b := interactives[i], interactives[j]
					overlap := rectOverlapArea(a.Bounds, b.Bounds)
					if overlap <= 0 {
						continue
					}
					minArea := min(a.Bounds.W*a.Bounds.H, b.Bounds.W*b.Bounds.H)
					if minArea > 0 && overlap/minArea > 0.4 {
						t.Errorf("[%s/%s] 交互控件重叠遮挡: (%v %q) 与 (%v %q) 重叠 %.0f%%",
							vp.name, panel, a.Role, a.Name, b.Role, b.Name, 100*overlap/minArea)
					}
				}
			}
		}
	}
}
