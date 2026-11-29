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

// segmented 是所有分段控件的统一入口：nb 主题加墨黑内框，
// 其余主题保持原生外观。
func segmented(c *ui.Context, selected *int, labels ...string) ui.Element {
	t := c.Theme()
	if isBrutal(t) {
		return nbSegments(c, t, selected, labels...)
	}
	return ui.Segmented(c, selected, labels...)
}

// numericText 为编号、标签和数字统一设置等宽字体与等宽数字。
func numericText(c *ui.Context, e ui.Element) ui.Element {
	t := c.Theme()
	if isBrutal(t) {
		return nbNumeric(c, t, e)
	}
	return e
}
