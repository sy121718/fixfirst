package ui

import (
	_ "embed"

	"github.com/egoist/mygo/ui"
)

// 品牌图标由 docs/design 中确认的新粗野主义稿导出，随二进制发布，
// 不依赖运行目录中的资源文件。
//
//go:embed branding/fixfirst-mark-32.svg
var brandMarkData []byte

var brandMark = ui.MustParseSVG(brandMarkData)

// brandIcon 绘制侧栏与窄屏导航共用的品牌标记。
// 用 Image 而非 Icon：Icon 把 SVG 压成单色蒙版，会丢掉黄底高亮。
func brandIcon(c *ui.Context, size float32) ui.Element {
	return ui.Image(c, brandMark).Size(size, size)
}
