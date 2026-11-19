package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/contracts"
)

func TestActionLayerKeyboardAndGeometry(t *testing.T) {
	for _, size := range [][2]int{{1180, 760}, {900, 560}, {899, 560}, {320, 568}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			s := NewShell(Deps{})
			var draft string
			saves := 0
			tester := ui.NewTester(func(c *ui.Context) {
				if ui.Button(c, "打开编辑器").Clicked() {
					draft = ""
					s.openAction("editor")
				}
				s.renderAction(c, actionSpec{ID: "editor", Title: "编辑资料", Drawer: true, Dirty: draft != ""}, func() {
					ui.TextInput(c, &draft).Label("草稿")
					for i := 0; i < 30; i++ {
						ui.Textf(c, "第 %d 段", i).Height(32)
					}
				}, func() {
					if ui.PrimaryButton(c, "保存资料").Clicked() {
						saves++
						s.closeAction()
					}
				})
			}, size[0], size[1])
			tester.SetInsets(0, 0, 12, 0)
			click := func(label string) {
				t.Helper()
				if err := tester.Click(label); err != nil {
					t.Fatal(err)
				}
				tester.Frame()
			}
			click("打开编辑器")
			panel, ok := tester.AccessByRole(ui.RoleDialog, "编辑资料")
			if !ok || panel.Bounds.X+panel.Bounds.W != float32(size[0]) || (size[0] > 600 && panel.Bounds.X == 0) {
				t.Fatalf("未贴右显示命名抽屉：%+v", panel)
			}
			if _, ok := tester.AccessByRole(ui.RoleButton, "打开编辑器"); ok {
				t.Fatal("模态打开时背景入口仍可访问")
			}
			if !tester.Focused("草稿") {
				t.Fatal("打开后焦点未进入表单")
			}
			for i := 0; i < 4; i++ {
				tester.Key(ui.Shift, ui.KeyTab)
				if tester.Focused("打开编辑器") {
					t.Fatal("焦点逸出模态")
				}
			}
			footer, ok := tester.AccessByRole(ui.RoleButton, "保存资料")
			r := footer.Bounds
			if !ok || r.Y+r.H > float32(size[1]-12) || r.W < 24 || r.H < 24 {
				t.Fatalf("底部按钮被正文或安全区遮挡或目标过小：%+v", r)
			}
			// Esc 关空表单；点遮罩同样不提交。模态不把焦点吞掉。
			tester.Key(0, ui.KeyEscape)
			tester.Frame()
			if s.actionOpen("editor") || !tester.Focused("打开编辑器") {
				t.Fatal("Esc 未正确关闭并还焦")
			}
			if panel.Bounds.X > 0 {
				click("打开编辑器")
				tester.ClickAt(4, float32(size[1]-10))
				tester.Frame()
				if s.actionOpen("editor") {
					t.Fatal("点击遮罩未关闭空草稿")
				}
			}
			click("打开编辑器")
			click("草稿")
			tester.Type("未保存正文")
			tester.Key(0, ui.KeyEscape)
			tester.Frame()
			click("继续编辑")
			if draft != "未保存正文" || !s.actionOpen("editor") || saves != 0 {
				t.Fatal("放弃确认丢失草稿或误提交")
			}
			click("取消")
			click("放弃修改")
			if s.actionOpen("editor") || saves != 0 {
				t.Fatal("丢弃操作写入或未关闭")
			}
			click("打开编辑器")
			click("保存资料")
			if s.actionOpen("editor") || saves != 1 {
				t.Fatalf("单次提交未正确完成：%d", saves)
			}
		})
	}
}

// 验证长内容在自己的模态内滚动，背景列表和操作栏不跟随移动。
func TestActionScrollStaysInsidePanel(t *testing.T) {
	for _, drawer := range []bool{false, true} {
		s := NewShell(Deps{})
		lastClicked := false
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Scroll(c).Fill().Children(func() {
				ui.Column(c).FillWidth().Children(func() {
					if ui.Button(c, "打开").Clicked() {
						s.openAction("scroll")
					}
					ui.Box(c).Height(1800)
				})
			})
			s.renderAction(c, actionSpec{ID: "scroll", Drawer: drawer, Title: "操作详情"}, func() {
				for i := range 28 {
					ui.Textf(c, "说明 %d", i).Height(36)
				}
				if ui.Button(c, "表单末项").Clicked() {
					lastClicked = true
				}
			}, nil)
		}, 320, 480)
		before, _ := tt.Find("打开")
		if err := tt.Click("打开"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		footer, ok := tt.AccessByRole(ui.RoleButton, "取消")
		if !ok || footer.Bounds.Y+footer.Bounds.H > 480 {
			t.Fatalf("drawer=%v: 窄窗下没有可见的取消入口：%+v", drawer, footer.Bounds)
		}
		tt.Scroll(150, 180, 0, 2000)
		tt.Frame()
		if err := tt.Click("表单末项"); err != nil || !lastClicked {
			t.Fatalf("drawer=%v: 滚动后末项不可操作：%v", drawer, err)
		}
		footAfter, _ := tt.AccessByRole(ui.RoleButton, "取消")
		if footer.Bounds != footAfter.Bounds {
			t.Fatalf("操作栏随正文滚动：%+v -> %+v", footer.Bounds, footAfter.Bounds)
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		after, _ := tt.Find("打开")
		if before != after || !tt.Focused("打开") {
			t.Fatalf("模态滚动改变了背景列表或还焦位置：%+v -> %+v", before, after)
		}
	}
}

func TestHeaderOpensSiteDrawerWithoutChangingPrimary(t *testing.T) {
	v := newOpsJourney(t, PanelTools, Deps{})
	v.click("选择站点")
	panel, ok := v.AccessByRole(ui.RoleDialog, "选择站点")
	if !ok || panel.Bounds.X <= 0 || panel.Bounds.X+panel.Bounds.W != 1280 {
		t.Fatalf("顶栏未打开靠右的站点面板：%+v", panel)
	}
	v.click("演示站 B")
	if len(v.s.compareSites()) != 2 || v.s.currentSite.Key != "a" {
		t.Fatal("对比勾选误切换了业务站点")
	}
	v.click("切换到 演示站 B")
	if !v.s.actionOpen(sitePickerAction) || v.s.currentSite.Key != "b" {
		t.Fatal("站点选择器未保留在当前站切换后的面板中")
	}
	v.click("只留当前")
	v.Key(0, ui.KeyEscape)
	v.Frame()
	if v.s.actionOpen(sitePickerAction) || !v.Focused("选择站点") || len(v.s.compareSites()) != 1 || v.s.compareSites()[0].Key != "b" {
		t.Fatal("收起选择器后，当前站、对比选择或焦点不正确")
	}
}

func TestReportParametersKeepBoundSite(t *testing.T) {
	site := Site{ID: 1, WorkspaceID: 1, Key: "a", Domain: "sc-domain:a.example"}
	calls := 0
	s := NewShell(Deps{Reports: auditDemoReports(func(_ context.Context, req contracts.Request) (contracts.Result, error) {
		calls++
		var params map[string]string
		if err := json.Unmarshal(req.Params, &params); err != nil || params["site"] != site.Domain || req.Scope != site.Scope() {
			t.Fatalf("报告请求丢失原站点：%v %v", params, err)
		}
		return contracts.Result{Status: contracts.StatusComplete}, nil
	})})
	if err := s.runReportForSiteWithParams(t.Context(), site, "audit-page", json.RawMessage(`{"site":"sc-domain:b.example"}`), 0); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{`[]`, `null`} {
		s.reportRunning = true
		if err := s.runReportForSiteWithParams(t.Context(), site, "audit-page", json.RawMessage(invalid), 0); err == nil || s.reportRunning || s.reportErr == "" {
			t.Fatal("参数错误必须可见且不能让报告卡在运行中")
		}
	}
	if calls != 1 {
		t.Fatalf("无效请求不应发给执行器：%d", calls)
	}
}

func TestActionsCannotFollowAnotherTarget(t *testing.T) {
	s := NewShell(Deps{})
	s.panel, s.knowledgeTab, s.docKB = PanelKnowledge, 0, "kb-a"
	s.currentSite = &Site{Key: "site-a"}
	for _, change := range []func(){
		func() { s.currentSite = &Site{Key: "site-b"} },
		func() { s.docKB = "kb-b" },
		func() { s.knowledgeTab++ },
		func() { s.NavTo(PanelOverview) },
	} {
		s.openAction("new-doc")
		change()
		if s.actionOpen("new-doc") {
			t.Fatal("操作随站点、库或页面切换保留下来")
		}
	}
}
