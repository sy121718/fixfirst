package ui

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestOverviewViewAllOpensDetailTab 验证概览"查看全部"的跳转：
// 打开当前站点档案、切到目标标签，并把日期范围同步成概览的范围。
func TestOverviewViewAllOpensDetailTab(t *testing.T) {
	site := Site{WorkspaceID: 1, Key: "sc-domain:example.com", Domain: "example.com", Label: "example"}
	cases := []struct {
		name string
		tab  int
		want string
	}{
		{"关键词", detailQueriesTab, "queries"},
		{"页面", detailPagesTab, "pages"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := NewShell(Deps{})
			s.sites = []Site{site}
			s.sitesStatus = StatusReady
			s.currentSite = &s.sites[0]
			s.overviewDays = 90
			s.siteDetail.days = 28

			s.openOverviewDetail(tc.tab)

			if s.panel != PanelSiteDetail {
				t.Fatalf("未进入站点档案：%s", s.panel)
			}
			if aiScope(s.siteDetail.site) != aiScope(site) {
				t.Fatalf("档案站点不一致：%+v", s.siteDetail.site)
			}
			if s.siteDetail.days != 90 {
				t.Fatalf("日期范围未同步：%d", s.siteDetail.days)
			}
			if got := detailTabs[s.siteDetail.tab].kind; got != tc.want {
				t.Fatalf("标签是 %q，期望 %q", got, tc.want)
			}
			if got := s.siteDetail.root().kind; got != tc.want {
				t.Fatalf("根面板 kind 是 %q，期望 %q", got, tc.want)
			}
		})
	}
}

// TestOverviewTablesPageByTen 验证概览三张表默认每页 10 行。
func TestOverviewTablesPageByTen(t *testing.T) {
	s := NewShell(Deps{})
	pages := map[string]*pagedList{
		"热门查询":      &s.overviewQueryPage,
		"热门页面":      &s.overviewPagePage,
		"GA4 热门落地页": &s.overviewLandingPage,
	}
	for name, page := range pages {
		page.SetTotal(25)
		start, end := page.Window()
		if start != 0 || end != overviewTablePageSize {
			t.Fatalf("%s 首页窗口 [%d,%d)，期望 %d 行", name, start, end, overviewTablePageSize)
		}
		if cur, total := page.PageInfo(); cur != 1 || total != 3 {
			t.Fatalf("%s 分页信息 %d/%d，期望 1/3", name, cur, total)
		}
	}
}

// TestOverviewPageSizesApplyToWindow 验证概览表可选每页 10/20/50/100/200，
// 并且总数不参与截断，只影响分页窗口。
func TestOverviewPageSizesApplyToWindow(t *testing.T) {
	page := &pagedList{pageSize: overviewTablePageSize, sizes: overviewPageSizes}
	page.SetTotal(200)
	for _, size := range overviewPageSizes {
		page.pageSize = size
		page.Reset()
		start, end := page.Window()
		if start != 0 || end != size {
			t.Fatalf("每页 %d 行时首页窗口是 [%d,%d)", size, start, end)
		}
		if _, pages := page.PageInfo(); pages != (200+size-1)/size {
			t.Fatalf("每页 %d 行时页数应是 %d", size, (200+size-1)/size)
		}
	}
}

// TestOverviewTableActionRendersAndClicks 验证概览表格卡片的"查看全部"入口可被点击。
func TestOverviewTableActionRendersAndClicks(t *testing.T) {
	clicked := false
	tt := ui.NewTester(func(c *ui.Context) {
		overviewTableCardPaged(c, c.Theme(), "热门查询", "按点击排序", []string{"查询"}, []float32{1},
			[][]string{{"vape"}}, nil, "查看全部", func() { clicked = true })
	}, 900, 600)
	if err := tt.Click("查看全部 · 热门查询"); err != nil {
		t.Fatalf("未找到查看全部入口：%v", err)
	}
	tt.Frame()
	if !clicked {
		t.Fatal("点击查看全部没有触发跳转")
	}
}
