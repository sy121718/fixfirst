// desktop 是 MyGo SEO 工作台的桌面入口。
// T01 只展示冻结契约状态；不展示模拟业务数据。
package main

import (
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/contracts"
)

type app struct {
	showLayers bool
}

func (a *app) view(c *ui.Context) {
	theme := c.Theme()
	reg := contracts.NewRegistry()
	baseline := contracts.FrozenBaseline()
	counts := reg.Counts()

	ui.Column(c).Fill().Gap(12).Padding(24).Children(func() {
		ui.Text(c, "MyGo SEO 工作台").FontSize(24).Bold()
		ui.Text(c, "T01：契约与工程基座").TextColor(theme.TextMuted)
		ui.Textf(c, "上游基线 %s · %s", baseline.Tag, shortCommit(baseline.Commit))
		ui.Textf(c, "冻结操作 %d 项：命令 %d、帮助入口 %d、报告 %d、MCP %d",
			len(reg.Catalog()), counts["cliTopLevelCommands"], counts["cliHelpEntries"],
			counts["reports"], counts["mcpTools"])
		ui.Text(c, "数据库：未连接（T02 接入 PostgreSQL）").TextColor(theme.TextMuted)
		ui.Text(c, "业务入口尚未接入；此界面不展示模拟数据。").TextColor(theme.TextMuted)

		if ui.Button(c, "显示分层状态").Clicked() {
			a.showLayers = !a.showLayers
		}
		if a.showLayers {
			ui.Text(c, "阶段 A：T01 已完成，T02 待接入").TextColor(theme.TextMuted)
			ui.Text(c, "阶段 B：T03–T07 待接入").TextColor(theme.TextMuted)
			ui.Text(c, "阶段 C：T08–T10 待接入").TextColor(theme.TextMuted)
			ui.Text(c, "阶段 D：T11–T12 待接入").TextColor(theme.TextMuted)
		}
	})
}

func shortCommit(commit string) string {
	if len(commit) > 8 {
		return commit[:8]
	}
	return commit
}

func main() {
	a := &app{}
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{
			Title:     "MyGo SEO 工作台",
			Width:     760,
			Height:    520,
			MinWidth:  560,
			MinHeight: 400,
			StateKey:  "main",
			Content:   ui.View(a.view),
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
