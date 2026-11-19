package ui

import (
	"context"

	"github.com/egoist/mygo/ui"
)

// ContentItem 是内容/GEO 工作项，writer 与 auditor 流程独立。
type ContentItem struct {
	ID            string
	URL           string
	Title         string
	WriterState   string
	AuditorState  string
	SpecSnapshot  string
	Sources       []string
	Revision      string
	PreviewText   string
	PublishState  string
	ReadbackURL   string
	WaitingReason string
}

// renderContentCenter 绘制内容/GEO 面板。
// 只有拿到审批与读回结果后才显示为已发布；模型文本不作为完成依据。
func renderContentCenter(c *ui.Context, s *Shell) {
	t := c.Theme()
	ui.Text(c, "内容 / GEO").FontSize(17).Bold()
	if s.currentSite == nil {
		renderStatus(c, t, StatusDependencyMissing, "先选择站点")
		return
	}
	if s.dep.Content == nil {
		renderStatus(c, t, StatusDependencyMissing, "内容数据源未接入")
		return
	}
	items, status, err := s.dep.Content.ListContent(context.Background(), s.currentSite.Scope())
	status = normalizeStatus(status, err, len(items))
	switch status {
	case StatusError:
		renderStatus(c, t, status, "内容加载失败："+errText(err))
		return
	case StatusEmpty:
		renderStatus(c, t, status, "当前站点没有内容工作项")
		return
	case StatusDependencyMissing:
		renderStatus(c, t, status, "内容提供方或凭据缺失")
		return
	}
	for _, item := range items {
		renderContentItem(c, t, item)
	}
}

func renderContentItem(c *ui.Context, t *ui.Theme, item ContentItem) {
	ui.Column(c).FillWidth().Gap(4).Padding(10, 12).Radius(6).Background(t.Surface).
		Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, item.Title).Bold()
				ui.Text(c, item.URL).TextColor(t.TextMuted)
			})
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Badge(c, "writer："+orUnknown(item.WriterState))
				ui.Badge(c, "auditor："+orUnknown(item.AuditorState))
				ui.Badge(c, "发布："+orUnknown(item.PublishState))
				if item.PublishState == "waiting_approval" {
					ui.Badge(c, StatusLabel(StatusWaitingApproval)).TextColor(t.Warning)
				}
			})
			ui.Text(c, "规范快照："+orUnknown(item.SpecSnapshot)).TextColor(t.TextMuted)
			ui.Text(c, "修订："+orUnknown(item.Revision)).TextColor(t.TextMuted)
			if len(item.Sources) > 0 {
				ui.Text(c, "来源："+joinStrings(item.Sources, "；")).TextColor(t.TextMuted)
			}
			if item.PreviewText != "" {
				ui.Text(c, "预览："+item.PreviewText).TextColor(t.TextMuted)
			}
			if item.ReadbackURL != "" {
				ui.Text(c, "读回："+item.ReadbackURL).TextColor(t.Success)
			} else {
				ui.Text(c, "读回：未完成").TextColor(t.TextMuted)
			}
			if item.WaitingReason != "" {
				ui.Text(c, "等待："+item.WaitingReason).TextColor(t.Warning)
			}
		})
}

// errText 返回错误文本，空错误返回明确说明而不是空串。
func errText(err error) string {
	if err == nil {
		return "未知错误"
	}
	return err.Error()
}
