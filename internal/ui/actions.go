package ui

import (
	"github.com/egoist/mygo/ui"
)

// primaryButton 是所有主行动按钮的统一入口：nb 主题套硬阴影与三态，
// 其他主题直接返回原生按钮。签名与 ui.PrimaryButton 前两参一致，
// 现有调用点可原地替换，无需在每处传递主题变量。
func primaryButton(c *ui.Context, label string) ui.Element {
	t := c.Theme()
	if isBrutal(t) {
		return nbPrimaryButton(c, t, label, BrutalWorkbench)
	}
	return ui.PrimaryButton(c, label)
}

// segmented 是所有分段控件的统一入口。原生 Segmented 在浅色主题下用
// t.Background 作选中背景，与画布同色，选中态几乎看不出；这里显式给
// 选中段上主题强调色的淡底与强调文字，所有主题都能一眼分辨。
func segmented(c *ui.Context, selected *int, labels ...string) ui.Element {
	t := c.Theme()
	if isBrutal(t) {
		return nbSegments(c, t, selected, labels...)
	}
	parts := ui.SegmentedBase(c, selected, len(labels))
	track := parts.Track.AlignItems(ui.Stretch).Padding(2).Gap(2).Radius(t.Radius).
		Background(t.Surface).Border(1, t.Border)
	track.Children(func() {
		for i, label := range labels {
			seg := parts.Segment(i).Center().Padding(4, 10).Radius(max(0, t.Radius-3))
			if i == *selected {
				seg.Background(t.Accent.Alpha(0.18)).TextColor(t.Accent).FontWeight(600)
			} else {
				seg.TextColor(t.TextMuted)
			}
			seg.Children(func() { ui.Text(c, label).SingleLine() })
		}
	})
	return track.Label("分段控件")
}

// numericText 为编号、标签和数字统一设置等宽字体与等宽数字。
func numericText(c *ui.Context, e ui.Element) ui.Element {
	t := c.Theme()
	if isBrutal(t) {
		return nbNumeric(c, t, e)
	}
	return e
}
