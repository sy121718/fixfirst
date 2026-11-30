package ui

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// actionSpec 描述当前操作的外观；表单数据与提交逻辑仍由各页面负责。
type actionSpec struct {
	ID, Title, CloseLabel string
	Drawer, Dirty         bool
}

type actionScope struct {
	page, site, kb, settings string
	knowledgeTab             int
	workspace                int64
}

type actionLayer struct {
	id      string
	scope   actionScope
	discard bool
}

const sitePickerAction = "site-picker"

func (s *Shell) scopeForAction(id string) actionScope {
	scope := actionScope{page: s.panel}
	// 站点选择器自身可以改变当前站点，其他操作不能更换目标。
	if id == sitePickerAction {
		return scope
	}
	if s.currentSite != nil {
		scope.site, scope.workspace = s.currentSite.Key, s.currentSite.WorkspaceID
	}
	switch s.panel {
	case PanelSiteDetail:
		scope.site, scope.workspace = s.siteDetail.site.Key, s.siteDetail.site.WorkspaceID
	case PanelAI:
		scope.site, scope.workspace = s.aiWork.scope.SiteKey, s.aiWork.scope.WorkspaceID
	case PanelKnowledge:
		scope.kb, scope.knowledgeTab = s.docKB, s.knowledgeTab
	case PanelSettings:
		scope.settings = s.settingsTab
	}
	return scope
}

func (s *Shell) openAction(id string) {
	s.action = actionLayer{id: id, scope: s.scopeForAction(id)}
}

func (s *Shell) closeAction() { s.action = actionLayer{} }

func (s *Shell) expireAction() {
	if s.action.id != "" && s.action.scope != s.scopeForAction(s.action.id) {
		s.closeAction()
	}
}

func (s *Shell) actionOpen(id string) bool {
	s.expireAction()
	return s.action.id == id && id != ""
}

// renderAction 复用原生模态的焦点、Esc 和遮罩处理；只滚动正文，不滚走操作按钮。
func (s *Shell) renderAction(c *ui.Context, spec actionSpec, body, actions func()) {
	if !s.actionOpen(spec.ID) {
		return
	}
	open := true
	t := c.Theme()
	w, h := c.Size()
	top, right, bottom, left := c.SafeArea()
	available := max(float32(1), w-left-right)
	// 正常列表可以没有阴影；浮层用单独的阴影与遮罩区分层次。
	shadow := ui.RGBA(0, 0, 0, 0.15)
	if t.Dark {
		shadow = ui.RGBA(0, 0, 0, 0.38)
	}
	closeLabel := spec.CloseLabel
	if closeLabel == "" {
		closeLabel = "取消"
	}
	dismiss := func() {
		switch {
		case s.action.discard:
			s.action.discard = false // 在放弃确认上按 Esc，安全地回到编辑。
		case spec.Dirty:
			s.action.discard = true
		default:
			s.closeAction()
		}
	}
	panel := ui.DialogBase(c.Key(spec.ID), &open, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.30)).Padding(top, right, bottom, left).Transition(ui.ElementTransition{
			Duration: 200 * time.Millisecond,
			Ease:     ui.EaseOut,
			Enter:    &ui.Motion{Opacity: 0},
			Exit:     &ui.Motion{Opacity: 0},
		})
		panel.Background(cardColor(t)).MinWidth(0).MinHeight(0).Clip()
		if spec.Drawer {
			panel.Absolute().Right(right).Top(top).Bottom(bottom).Width(min(available, float32(528))).
				BorderWidth(0, 0, 0, 1).BorderColor(hairlineColor(t)).Shadow(-4, 0, 24, 0, shadow)
		} else {
			panel.Width(min(float32(448), max(float32(1), available-24))).MaxHeight(max(float32(1), h-top-bottom-24)).
				Radius(12).Border(1, hairlineColor(t)).Shadow(0, 8, 32, 0, shadow)
		}
		padding := float32(24)
		if available < 480 {
			padding = 16
		}
		title := spec.Title
		if s.action.discard {
			title = "放弃未保存的修改？"
		}
		panel.Label(title)
		ui.Column(c).FillWidth().Shrink(0).Padding(16, padding).Children(func() {
			ui.Text(c, title).FillWidth().FontSize(20).FontWeight(600).MaxLines(2).Tooltip(title).Role(ui.RoleHeading).Level(2)
		})
		ui.Divider(c)
		scroll := ui.Scroll(c).FillWidth().MinHeight(0).Shrink(1)
		if spec.Drawer {
			scroll.Grow(1)
		}
		scroll.Children(func() {
			ui.Column(c).FillWidth().MinWidth(0).Padding(16, padding).Gap(12).Children(func() {
				if s.action.discard {
					ui.Text(c, "这些内容还没有保存。继续编辑会保留输入，放弃后不会写入。").FontSize(15)
				} else if body != nil {
					body()
				}
			})
		})
		ui.Divider(c)
		ui.Row(c).FillWidth().Shrink(0).Wrap().Gap(8).AlignItems(ui.Center).Justify(ui.End).Padding(12, padding).Children(func() {
			if s.action.discard {
				if ui.Button(c, "继续编辑").Clicked() {
					s.action.discard = false
				}
				if ui.Button(c, "放弃修改").TextColor(t.Danger).Clicked() {
					s.closeAction()
				}
				return
			}
			if ui.Button(c, closeLabel).Clicked() {
				dismiss()
			}
			if actions != nil {
				actions()
			}
		})
	})
	if panel.Dismissed() && s.action.id == spec.ID {
		dismiss()
	}
}

// formField 同时显示字段名称和控件；占位提示不能代替可见标签。
func formField(c *ui.Context, t *ui.Theme, label string, controls func()) {
	ui.Column(c).FillWidth().MinWidth(0).Gap(4).Children(func() {
		ui.Text(c, label).FontSize(13).FontWeight(600).TextColor(t.Text)
		controls()
	})
}
