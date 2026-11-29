package ui

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestIsBrutalOnlyForNBTheme(t *testing.T) {
	pack := themePackByID["nb-brutal"]
	if !isBrutal(pack.Light) || !isBrutal(pack.Dark) {
		t.Fatal("nb-brutal 明暗主题应被识别")
	}
	for _, other := range themePacks {
		if other.ID == "nb-brutal" {
			continue
		}
		if isBrutal(other.Light) || isBrutal(other.Dark) {
			t.Fatalf("非 nb 主题 %s 不应被识别为 brutal", other.ID)
		}
	}
	if isBrutal(nil) {
		t.Fatal("nil 主题不应被识别为 brutal")
	}
}

func TestBrutalCardUsesHardStroke(t *testing.T) {
	pack := themePackByID["nb-brutal"]
	tokens := BrutalTokensFor(false)
	if tokens.Ink != ui.Hex("#111111") {
		t.Fatalf("墨色 = %v", tokens.Ink)
	}
	if tokens.Yellow != ui.Hex("#FFD60A") {
		t.Fatalf("强调色 = %v", tokens.Yellow)
	}
	if pack.Light == nil || pack.Dark == nil {
		t.Fatal("nb-brutal 主题缺少明暗变体")
	}
}
