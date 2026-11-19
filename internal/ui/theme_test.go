package ui

import "testing"

// TestThemePacks 验证内置主题完整且互不相同。
func TestThemePacks(t *testing.T) {
	options := ThemeOptions()
	if len(options) < 4 {
		t.Fatalf("主题数 = %d，期望至少 4 个", len(options))
	}
	seen := map[string]bool{}
	for _, option := range options {
		if option.ID == "" || option.Name == "" || seen[option.ID] {
			t.Fatalf("主题定义不完整或重复: %+v", option)
		}
		seen[option.ID] = true
		if option.Canvas == option.Card || option.Accent == option.Text {
			t.Fatalf("主题 %s 的色板缺少层次: %+v", option.ID, option)
		}
	}
}
