package ui

import (
	"bytes"
	"fmt"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/cli"
	"mygo-seo/internal/contracts"
)

var (
	capabilityOnce     sync.Once
	capabilityRegistry = (*contracts.ManifestRegistry)(nil)
)

var capabilitySurfaces = []struct {
	Label   string
	Surface contracts.Surface
}{
	{"全部", ""},
	{"CLI", contracts.SurfaceCLI},
	{"报告", contracts.SurfaceReport},
	{"MCP", contracts.SurfaceMCP},
	{"研究", contracts.SurfaceResearch},
	{"提交", contracts.SurfaceSubmit},
	{"Skill", contracts.SurfaceSkill},
}

// renderCapabilities 绘制冻结能力目录与兼容 CLI 命令台。
func renderCapabilities(c *ui.Context, s *Shell) {
	t := c.Theme()
	capabilityOnce.Do(func() { capabilityRegistry = contracts.NewRegistry() })
	registry := capabilityRegistry
	counts := registry.Counts()
	ui.Textf(c, "CLI %d 项 · 报告 %d · MCP %d · Skills %d · 研究 %d · 提交 %d",
		counts["cliHelpEntries"], counts["reports"], counts["mcpTools"],
		counts["skillPackages"], counts["researchActions"], counts["submitActions"]).
		FontSize(12).TextColor(t.TextMuted)
	ui.Text(c, "目录来自冻结契约；已接入专用页面或任务入口的能力可直接使用。其余 CLI 能力可在命令台运行。").
		FontSize(11).TextColor(t.TextMuted)

	output, running := s.commandSnapshot()
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Wrap().Children(func() {
		ui.Text(c, "搜索能力").FontSize(12).TextColor(t.TextMuted)
		ui.TextInput(c, &s.capabilityQuery).Placeholder("搜索操作、命令…").Label("搜索能力").Width(200)
		ui.Text(c, "能力类型").FontSize(12).TextColor(t.TextMuted)
		labels := make([]string, 0, len(capabilitySurfaces))
		for _, item := range capabilitySurfaces {
			labels = append(labels, item.Label)
		}
		selected := labels[s.capabilitySurface]
		if ui.Select(c, &selected, labels).Width(140).Label("筛选能力类型").Changed() {
			for i, item := range capabilitySurfaces {
				if item.Label == selected {
					s.capabilitySurface = i
					break
				}
			}
		}
		ui.Spacer(c)
		if running {
			tintedBadge(c, "命令运行中", t.Accent)
		}
		if ui.Button(c, "打开命令台").Clicked() {
			s.commandDraft = s.commandInput
			s.openAction(commandConsoleAction)
		}
	})
	renderCapabilityTable(c, s, t, registry)
	renderCommandConsole(c, s, t, output, running)
}

const commandConsoleAction = "capabilities-command-console"

// renderCommandConsole 只关闭抽屉，不取消执行；重新打开时读取已有输出。
func renderCommandConsole(c *ui.Context, s *Shell, t *ui.Theme, output string, running bool) {
	s.renderAction(c, actionSpec{ID: commandConsoleAction, Title: "兼容命令台", Drawer: true,
		Dirty: s.commandDraft != s.commandInput, CloseLabel: "关闭"}, func() {
		ui.Text(c, "与 CLI 参数完全一致；写操作仍遵循 CLI 的确认与审批规则。").TextColor(t.TextMuted)
		formField(c, t, "CLI 命令", func() {
			ui.TextInput(c, &s.commandDraft).FillWidth().Disabled(running).
				Placeholder("例如：status --json 或 reports list --json").Label("CLI 命令")
		})
		sectionHeading(c, t, "运行输出", "")
		switch {
		case running:
			ui.Text(c, "命令运行中；关闭抽屉不会取消执行，可稍后回来查看输出。").TextColor(t.TextMuted)
		case output != "":
			ui.Text(c, output).FontSize(12)
		default:
			ui.Text(c, "执行后会在这里显示退出码与输出。").TextColor(t.TextMuted)
		}
	}, func() {
		if ui.PrimaryButton(c, "运行命令").Disabled(running || strings.TrimSpace(s.commandDraft) == "").Clicked() {
			s.runCommand(c)
		}
	})
}

// runCommand 在后台调用现有 CLI 引擎，不复制任何命令逻辑。
func (s *Shell) runCommand(c *ui.Context) {
	input := strings.TrimSpace(s.commandDraft)
	if input == "" {
		return
	}
	s.commandMu.Lock()
	if s.commandRunning {
		s.commandMu.Unlock()
		return
	}
	s.commandToken++
	token := s.commandToken
	s.commandRunning = true
	s.commandOutput = ""
	s.commandMu.Unlock()
	s.commandInput = s.commandDraft
	run := s.commandRunner
	if run == nil {
		run = cli.Run
	}
	go func() {
		var stdout, stderr bytes.Buffer
		args := splitCommandArgs(input)
		code := run(args, &stdout, &stderr)
		output := stdout.String()
		if stderr.Len() > 0 {
			if output != "" {
				output += "\n"
			}
			output += "[stderr]\n" + stderr.String()
		}
		if output == "" {
			output = fmt.Sprintf("命令结束，退出码 %d", code)
		} else {
			output = fmt.Sprintf("退出码 %d\n%s", code, output)
		}
		if len(output) > 20000 {
			output = output[:20000] + "\n…（输出已截断）"
		}
		s.commandMu.Lock()
		if token == s.commandToken {
			s.commandRunning = false
			s.commandOutput = output
		}
		s.commandMu.Unlock()
		c.Invalidate()
	}()
}

// commandSnapshot 返回命令台的一致快照。
func (s *Shell) commandSnapshot() (string, bool) {
	s.commandMu.Lock()
	defer s.commandMu.Unlock()
	return s.commandOutput, s.commandRunning
}

// renderCapabilityTable 绘制按类型筛选后的能力表。
func renderCapabilityTable(c *ui.Context, s *Shell, t *ui.Theme, registry *contracts.ManifestRegistry) {
	surface := capabilitySurfaces[s.capabilitySurface].Surface
	query := strings.ToLower(strings.TrimSpace(s.capabilityQuery))
	specs := make([]contracts.OperationSpec, 0)
	for _, spec := range registry.Catalog() {
		if spec.Removed {
			continue
		}
		if surface != "" && spec.Surface != surface {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(spec.ID+" "+spec.Operation), query) {
			continue
		}
		specs = append(specs, spec)
	}
	sectionHeading(c, t, "能力目录", fmt.Sprintf("%d 项", len(specs)))
	if len(specs) == 0 {
		ui.Text(c, "没有匹配的能力").FontSize(12).TextColor(t.TextMuted)
		return
	}
	limit := len(specs)
	if limit > 80 {
		limit = 80
	}
	ui.Text(c, fmt.Sprintf("显示前 %d 项；使用搜索缩小范围。", limit)).
		FontSize(10).TextColor(t.TextMuted)
	ui.Column(c).FillWidth().Clip().Radius(10).Border(1, hairlineColor(t).Alpha(0.7)).
		Children(func() {
			ui.Row(c).FillWidth().Padding(7, 10).Gap(10).Background(subtleColor(t)).Children(func() {
				for _, title := range []string{"操作", "类型", "作用域", "数据库"} {
					ui.Text(c, title).FontSize(11).FontWeight(600).TextColor(t.TextMuted).
						Width(0).Grow(1).MinWidth(0)
				}
			})
			for _, spec := range specs[:limit] {
				spec := spec
				ui.Divider(c)
				ui.Row(c).FillWidth().Padding(7, 10).Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Column(c).Grow(2).MinWidth(0).Gap(1).Children(func() {
						ui.Text(c, spec.Operation).FontSize(12).SingleLine()
						ui.Text(c, spec.ID).FontSize(9).TextColor(t.TextMuted).SingleLine()
					})
					ui.Text(c, string(spec.Surface)).FontSize(11).TextColor(t.TextMuted).Grow(1).MinWidth(0)
					ui.Text(c, string(spec.RequiredScope)).FontSize(11).TextColor(t.TextMuted).Grow(1).MinWidth(0)
					ui.Text(c, boolText(fmt.Sprint(spec.RequiresDB))).FontSize(11).TextColor(t.TextMuted).Grow(1).MinWidth(0)
				})
			}
		})
}

// splitCommandArgs 按空白拆分命令，同时保留单双引号内的空格。
func splitCommandArgs(input string) []string {
	var args []string
	var current strings.Builder
	quote := rune(0)
	flush := func() {
		if current.Len() > 0 {
			args = append(args, current.String())
			current.Reset()
		}
	}
	for _, r := range input {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				current.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote = r
		case r == ' ' || r == '\t' || r == '\n':
			flush()
		default:
			current.WriteRune(r)
		}
	}
	flush()
	return args
}
