package ui

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"
)

// gallerySettings 只提供进入常规设置页所需的空快照，不读取外部数据。
type gallerySettings struct{}

func (gallerySettings) LoadSettings(context.Context) (Settings, LoadStatus, error) {
	return Settings{}, StatusReady, nil
}

// TestThemeGallery 在真实设置页验证局部主题、按钮命中、明暗优先级与原 ID 落盘。
func TestThemeGallery(t *testing.T) {
	for _, tc := range []struct {
		name          string
		width, height int
		systemDark    bool
	}{{"桌面浅色", 1280, 800, false}, {"窄窗深色", 390, 844, true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("MYGO_SEO_HOME", t.TempDir())
			prefs := LivePreferences{}
			s := NewShell(Deps{Settings: gallerySettings{}, Preferences: prefs})
			s.NavTo(PanelSettings)
			var active *ui.Theme
			tt := ui.NewTesterWith(func(c *ui.Context) {
				s.Render(c)
				active = c.Theme()
			}, tc.width, tc.height, ui.TesterOptions{Dark: tc.systemDark})
			if s.themeID != "ink-gold" || active.Dark != tc.systemDark || !tt.HasText("站点周报") || !tt.HasText("排名摘要") || !tt.HasText("已选") {
				t.Fatal("默认主题、跟随系统或列表预览不正确")
			}
			otherMode := "深色"
			if tc.systemDark {
				otherMode = "浅色"
			}
			if err := tt.Click(otherMode); err != nil || active.Dark == tc.systemDark {
				t.Fatalf("手动明暗切换失败：%v", err)
			}
			if err := tt.Click("跟随系统"); err != nil || active.Dark != tc.systemDark {
				t.Fatalf("恢复跟随系统失败：%v", err)
			}
			for _, pack := range themePacks {
				want := pack.Light
				if tc.systemDark {
					want = pack.Dark
				}
				label := "使用此主题：" + pack.Name
				if s.themeID == pack.ID {
					label = "当前主题：" + pack.Name
				}
				r, ok := tt.Find(label)
				if !ok {
					t.Fatalf("%s 未在画廊中找到：%v", label, r)
				}
				// 完全滚出视口的卡片宽高为 0，必须先滚动再校验排版宽度。
				if r.Y+r.H >= float32(tc.height) {
					tt.Scroll(float32(tc.width)/2, float32(tc.height-60), 0, r.Y+r.H/2-float32(tc.height)/2)
					r, _ = tt.Find(label)
				}
				if r.W <= 0 || r.X < 0 || r.X+r.W > float32(tc.width) {
					t.Fatalf("%s 未在可用宽度内排版：%v", label, r)
				}
				tt.Move(1, 1)
				// 取按钮内边距的实色像素，防止预览错误地借用当前窗口主题。
				pixel := tt.Image().RGBAAt(int(r.X+5), int(r.Y+r.H/2))
				if ui.RGB(pixel.R, pixel.G, pixel.B) != want.Accent {
					t.Fatalf("%s 的实际主按钮色为 %v，期望 %v（位置 %v）", label, pixel, want.Accent, r)
				}
				if err := tt.Click(label); err != nil || active != want {
					t.Fatalf("%s 未应用：%v", label, err)
				}
				if a, ok := tt.Access("当前主题：" + pack.Name); !ok || !a.Checked {
					t.Fatalf("%s 缺少当前选择状态", pack.Name)
				}
				stored, err := prefs.Load()
				if err != nil || stored.ThemeID != pack.ID || stored.Theme != "system" {
					t.Fatalf("%s 偏好读取为 %+v：%v", pack.Name, stored, err)
				}
			}
		})
	}
}
