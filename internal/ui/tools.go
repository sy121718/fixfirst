package ui

import (
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/mcp"
)

var (
	toolsOnce sync.Once
	toolsList []mcp.Tool
)

// renderToolsCenter 绘制冻结的 MCP 工具目录。
func renderToolsCenter(c *ui.Context, s *Shell) {
	t := c.Theme()
	toolsOnce.Do(func() {
		toolsList = mcp.New(contracts.NewRegistry(), nil).ListTools()
	})
	tools := toolsList
	ui.Textf(c, "%d 个标准 MCP 工具，全部通过统一 Dispatcher 执行。", len(tools)).
		FontSize(12).TextColor(t.TextMuted)
	ui.Text(c, "部分工具需要外部提供方凭据或写入审批；本机任务与审计使用 SQLite，未接入时返回 dependency_missing，而不是伪造结果。").
		FontSize(11).TextColor(t.TextMuted)
	ui.Grid(c).Columns(gridColumns(c, 2)).Gap(12).Children(func() {
		for _, tool := range tools {
			tool := tool
			uiCard(c, t, func() {
				ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Text(c, tool.Name).FontSize(13).FontWeight(600).Grow(1).MinWidth(0).SingleLine()
					tintedBadge(c, string(tool.RequiredScope), t.Accent)
					if toolNeedsWrite(tool.Permissions) {
						tintedBadge(c, "写入/审批", t.Warning)
					} else {
						tintedBadge(c, "只读", t.TextMuted)
					}
				})
				ui.Text(c, tool.Description).FontSize(12).TextColor(t.TextMuted).MaxLines(3)
				if len(tool.Permissions) > 0 {
					ui.Text(c, "权限："+joinStrings(tool.Permissions, " · ")).
						FontSize(10).TextColor(t.TextMuted)
				}
			})
		}
	})
}

// toolNeedsWrite 根据权限名判断工具是否包含写入或付费审批。
func toolNeedsWrite(permissions []string) bool {
	for _, permission := range permissions {
		for _, marker := range []string{"write", "submit", "approval", "budget", "approve"} {
			if strings.Contains(permission, marker) {
				return true
			}
		}
	}
	return false
}
