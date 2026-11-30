package ui

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// 侧栏与窄屏导航都显示发行名 FixFirst，品牌图标随二进制发布且能解析。
func TestBrandIdentity(t *testing.T) {
	if brandMark == nil || len(brandMarkData) == 0 {
		t.Fatal("品牌图标未随二进制发布")
	}
	s := NewShell(Deps{})
	for _, tc := range []struct {
		name  string
		width int
	}{
		{"桌面侧栏", 1280},
		{"窄屏导航", 390},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tt := ui.NewTester(s.Render, tc.width, 800)
			if !tt.HasText("FixFirst") {
				t.Fatalf("%s 未显示发行名：%v", tc.name, tt.Texts())
			}
		})
	}
}
