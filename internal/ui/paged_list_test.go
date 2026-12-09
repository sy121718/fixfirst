package ui

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// Window 的首/中/末页取值、页码夹取与 pageSize 回落。
func TestPagedListWindow(t *testing.T) {
	cases := []struct {
		name     string
		total    int
		pageSize int
		page     int
		start    int
		end      int
		wantPage int
	}{
		{"没有行", 0, 20, 0, 0, 0, 0},
		{"首页", 45, 20, 0, 0, 20, 0},
		{"中间页", 45, 20, 1, 20, 40, 1},
		{"末页不满", 45, 20, 2, 40, 45, 2},
		{"页码越界夹到末页", 45, 20, 99, 40, 45, 2},
		{"负页码回到首页", 45, 20, -3, 0, 20, 0},
		{"pageSize 为 0 回落到 10", 45, 0, 1, 10, 20, 1},
		{"pageSize 为负回落到 10", 45, -5, 2, 20, 30, 2},
		{"恰好一页", 20, 20, 0, 0, 20, 0},
		{"只有一行", 1, 20, 0, 0, 1, 0},
		{"自定义每页行数", 10, 3, 2, 6, 9, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := &pagedList{page: tc.page, pageSize: tc.pageSize, total: tc.total}
			start, end := p.Window()
			if start != tc.start || end != tc.end {
				t.Fatalf("Window() = (%d, %d)，期望 (%d, %d)", start, end, tc.start, tc.end)
			}
			if p.page != tc.wantPage {
				t.Fatalf("夹取后的页码 = %d，期望 %d", p.page, tc.wantPage)
			}
		})
	}
}

// Prev/Next 到边界不动，PageInfo 与 Reset/SetTotal 的语义。
func TestPagedListNavigation(t *testing.T) {
	p := newPagedList("关键词", 45)
	if cur, pages := p.PageInfo(); cur != 1 || pages != 5 {
		t.Fatalf("PageInfo() = (%d, %d)，期望 (1, 5)", cur, pages)
	}
	p.Prev() // 已在首页，不动。
	if p.page != 0 {
		t.Fatalf("首页 Prev 后页码 = %d，期望 0", p.page)
	}
	p.Next()
	p.Next()
	if p.page != 2 {
		t.Fatalf("两次 Next 后页码 = %d，期望 2", p.page)
	}
	for p.page < p.lastPage() {
		p.Next()
	}
	p.Next() // 已在末页，不动。
	if p.page != 4 {
		t.Fatalf("末页 Next 后页码 = %d，期望 4", p.page)
	}
	p.Reset()
	if p.page != 0 {
		t.Fatalf("Reset 后页码 = %d，期望 0", p.page)
	}

	// 内容变少后页码夹取到新的末页。
	p.Next()
	p.Next()
	p.SetTotal(15)
	if p.page != 1 {
		t.Fatalf("内容变少后页码 = %d，期望夹取到 1", p.page)
	}
	// 内容清空后回到首页并给出 (0, 0) 区间。
	p.SetTotal(0)
	if cur, pages := p.PageInfo(); cur != 1 || pages != 1 {
		t.Fatalf("清空后 PageInfo() = (%d, %d)，期望 (1, 1)", cur, pages)
	}
	if start, end := p.Window(); start != 0 || end != 0 {
		t.Fatalf("清空后 Window() = (%d, %d)，期望 (0, 0)", start, end)
	}
}

// 没有行或只有一页时，翻页条整体不渲染。
func TestRenderPagerVisibility(t *testing.T) {
	cases := []struct {
		name     string
		total    int
		pageSize int
		want     bool
	}{
		{"没有行不渲染", 0, 20, false},
		{"只有一页不渲染", 20, 20, false},
		{"多页渲染", 45, 20, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := &pagedList{name: "关键词", pageSize: tc.pageSize, total: tc.total}
			tt := ui.NewTester(func(c *ui.Context) { renderPager(c, c.Theme(), p) }, 640, 200)
			if got := tt.HasText("下一页"); got != tc.want {
				t.Fatalf("是否渲染翻页条 = %v，期望 %v", got, tc.want)
			}
		})
	}
}

// 点击上一页/下一页既改变页码，也让 renderPager 报告发生翻页。
func TestRenderPagerClickAdvancesPage(t *testing.T) {
	p := newPagedList("关键词", 45)
	tt := ui.NewTester(func(c *ui.Context) { renderPager(c, c.Theme(), p) }, 640, 200)
	if !tt.HasText("45 条 · 第 1 / 5 页") {
		t.Fatalf("首帧未显示总条数与页码")
	}
	if err := tt.Click("关键词下一页"); err != nil {
		t.Fatalf("点击下一页失败：%v", err)
	}
	tt.Frame()
	if p.page != 1 {
		t.Fatalf("点击下一页后页码 = %d，期望 1", p.page)
	}
	tt.Frame()
	if !tt.HasText("第 2 / 5 页") {
		t.Fatalf("点击下一页后未显示第 2 页")
	}
	if err := tt.Click("关键词上一页"); err != nil {
		t.Fatalf("点击上一页失败：%v", err)
	}
	tt.Frame()
	if p.page != 0 {
		t.Fatalf("点击上一页后页码 = %d，期望 0", p.page)
	}
}
