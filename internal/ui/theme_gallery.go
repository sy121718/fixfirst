package ui

import "github.com/egoist/mygo/ui"

// renderThemeGallery 在候选主题的局部作用域里绘制列表和真实的应用按钮。
func renderThemeGallery(c *ui.Context, s *Shell, dark bool) {
	ui.Grid(c).FillWidth().Columns(gridColumns(c, 2)).Gap(12).Children(func() {
		for _, pack := range themePacks {
			t := pack.Light
			if dark {
				t = pack.Dark
			}
			selected := s.themeID == pack.ID
			card := ui.Themed(c, t).Key(pack.ID).FillWidth().MinWidth(0).Gap(8).Padding(12).Radius(10).
				Border(1, hairlineColor(t))
			if selected {
				card.Border(2, t.Accent)
			}
			card.Children(func() {
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, pack.Name).FontSize(16).FontWeight(600).Grow(1)
					label := "使用此主题"
					if selected {
						label = "当前主题"
					}
					if ui.PrimaryButton(c, label).FontSize(13).Padding(4, 8).
						Role(ui.RoleToggleButton).Checked(selected).Label(label+"："+pack.Name).
						Clicked() && !selected {
						s.setThemeID(pack.ID)
					}
				})
				ui.Text(c, pack.Description).FontSize(12).TextColor(t.TextMuted)
				ui.Column(c).FillWidth().Clip().Radius(8).Background(cardColor(t)).Border(1, hairlineColor(t)).Children(func() {
					ui.Row(c).FillWidth().Padding(4, 8).Gap(8).Children(func() {
						ui.Text(c, "站点周报").FontSize(13).Grow(1)
						ui.Text(c, "草稿").FontSize(12).TextColor(t.TextMuted)
					})
					ui.Row(c).FillWidth().Padding(4, 8).Gap(8).Background(t.Accent.Alpha(0.10)).Children(func() {
						ui.Box(c).Size(3, 16).Radius(1).Background(t.Accent)
						ui.Text(c, "排名摘要").FontSize(13).FontWeight(600).Grow(1)
						ui.Text(c, "已选").FontSize(12).TextColor(t.Accent)
					})
				})
			})
		}
	})
}
