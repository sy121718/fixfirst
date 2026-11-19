package ui

import (
	"context"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/contracts"
)

// Site 是站点工作区展示的站点摘要。Label 必须是真实站点名；
// 演示数据由调用方在 Label 中显式标注“演示”。
type Site struct {
	ID             int64
	WorkspaceID    int64
	Key            string
	Domain         string
	Label          string
	Connection     string
	DataDate       string
	MissingSources []string
}

// Scope 返回站点的 site 作用域；零值不会解释为“全部站点”。
func (s Site) Scope() contracts.Scope {
	return contracts.Scope{
		Level:       contracts.ScopeSite,
		WorkspaceID: s.WorkspaceID,
		SiteID:      s.ID,
	}
}

// renderSiteWorkspace 绘制站点工作区：当前站点、连接状态、数据日期、
// 指标与缺失来源，并提供切站入口。
func renderSiteWorkspace(c *ui.Context, s *Shell) {
	t := c.Theme()
	view := s.View()
	if s.dep.Sites == nil {
		renderStatus(c, t, StatusDependencyMissing, "站点数据源未接入")
		return
	}

	if view.SitesStatus == StatusLoading {
		renderStatus(c, t, view.SitesStatus, "正在加载站点列表")
	}
	if view.SitesStatus == StatusError {
		renderStatus(c, t, view.SitesStatus, "站点列表加载失败")
		return
	}
	if view.SitesStatus == StatusEmpty {
		renderStatus(c, t, StatusEmpty, "工作区还没有站点")
		return
	}

	if current := view.Site; current != nil {
		ui.Column(c).FillWidth().Gap(6).Padding(16).Radius(8).Background(t.Surface).
			Children(func() {
				ui.Text(c, "当前站点").FontSize(13).TextColor(t.TextMuted)
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, current.Label).FontSize(20).Bold()
					ui.Badge(c, "连接："+orUnknown(current.Connection))
					ui.Badge(c, "数据日期："+orUnknown(current.DataDate))
				})
				ui.Text(c, current.Domain).TextColor(t.TextMuted)
				if len(current.MissingSources) == 0 {
					ui.Text(c, "缺失来源：无").TextColor(t.TextMuted)
				} else {
					ui.Text(c, "缺失来源：").TextColor(t.Danger)
					for _, source := range current.MissingSources {
						ui.Text(c, "· "+source).TextColor(t.Danger)
					}
				}
			})
		ui.Spacer(c)
	}

	ui.Text(c, "切换站点").FontSize(15).Bold()
	ui.Text(c, "切换站点会清空当前任务、事件游标与审批上下文。").
		FontSize(12).TextColor(t.TextMuted)
	ui.Column(c).Gap(6).Children(func() {
		for _, site := range view.Sites {
			site := site
			row := ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).
				Padding(10, 12).Radius(6).Background(t.Surface)
			row.Children(func() {
				ui.Text(c, site.Label).Bold()
				ui.Text(c, site.Domain).TextColor(t.TextMuted)
				ui.Spacer(c)
				ui.Badge(c, orUnknown(site.Connection))
				if ui.Button(c, "选择").Clicked() {
					if err := s.SelectSite(context.Background(), site.ID); err != nil {
						s.setError(err)
					}
				}
			})
		}
	})
}

// renderStatus 绘制统一的状态提示；未知状态不会显示为成功。
func renderStatus(c *ui.Context, t *ui.Theme, status LoadStatus, detail string) {
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Badge(c, StatusLabel(status)).TextColor(statusColor(t, status))
		ui.Text(c, detail).TextColor(t.TextMuted)
	})
}

// statusColor 为不同状态给出明确的颜色，便于区分失败与普通信息。
func statusColor(t *ui.Theme, status LoadStatus) ui.Color {
	switch status {
	case StatusError:
		return t.Danger
	case StatusPartial, StatusWaitingApproval:
		return t.Warning
	case StatusReady:
		return t.Success
	default:
		return t.TextMuted
	}
}

func orUnknown(value string) string {
	if value == "" {
		return "未采集"
	}
	return value
}
