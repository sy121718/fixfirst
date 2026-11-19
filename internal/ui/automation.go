package ui

import (
	"context"
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/automation"
)

// renderAutomation 绘制 ARTEX 风格的任务中心：工作流、任务列表、步骤与证据。
func renderAutomation(c *ui.Context, s *Shell) {
	t := c.Theme()
	if s.dep.Automation == nil {
		emptyState(c, t, StatusDependencyMissing, "自动化任务源未接入",
			"需要本地任务存储与报告执行通道。", nil)
		return
	}
	presets := s.dep.Automation.Presets()
	tasks := s.dep.Automation.List()
	renderAutomationStats(c, t, tasks)
	renderAutomationPresets(c, s, t, presets)
	renderAutomationSchedules(c, s, t, presets)
	renderAutomationWorkspace(c, s, t, tasks)
}

// renderAutomationStats 绘制任务统计。
func renderAutomationStats(c *ui.Context, t *ui.Theme, tasks []automation.Task) {
	running, complete, failed := 0, 0, 0
	for _, task := range tasks {
		switch task.Status {
		case automation.StatusQueued, automation.StatusRunning:
			running++
		case automation.StatusComplete:
			complete++
		case automation.StatusFailed:
			failed++
		}
	}
	ui.Grid(c).Columns(gridColumns(c, 4)).Gap(12).Children(func() {
		automationStat(c, t, "运行中", running, t.Accent)
		automationStat(c, t, "已完成", complete, t.Success)
		automationStat(c, t, "失败", failed, t.Danger)
		automationStat(c, t, "全部任务", len(tasks), t.TextMuted)
	})
}

func automationStat(c *ui.Context, t *ui.Theme, label string, value int, color ui.Color) {
	ui.Column(c).FillWidth().Gap(3).Padding(14, 16).Radius(12).
		Background(cardColor(t)).Border(1, hairlineColor(t).Alpha(0.55)).
		Shadow(0, 1, 3, 0, cardShadow(t)).Children(func() {
		ui.Text(c, label).FontSize(11).TextColor(t.TextMuted)
		ui.Text(c, fmt.Sprint(value)).Font(displayFont()).FontSize(24).FontWeight(600).LetterSpacing(-0.3).TextColor(color)
	})
}

// renderAutomationPresets 绘制可立即运行的工作流。
func renderAutomationPresets(c *ui.Context, s *Shell, t *ui.Theme, presets []automation.Workflow) {
	sectionHeading(c, t, "自动化工作流", "在当前站点上立即运行")
	if s.currentSite == nil {
		renderStatus(c, t, StatusDependencyMissing, "先在站点组合中选择一个站点")
	}
	ui.Grid(c).Columns(gridColumns(c, 3)).Gap(12).Children(func() {
		for _, workflow := range presets {
			workflow := workflow
			ui.Column(c).FillWidth().Gap(7).Padding(14, 16).Radius(12).
				Background(cardColor(t)).Border(1, hairlineColor(t).Alpha(0.55)).
				Shadow(0, 1, 3, 0, cardShadow(t)).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
					ui.Text(c, workflow.Title).FontSize(13).FontWeight(600).Grow(1).MinWidth(0).MaxLines(2)
					if workflow.Kind == "skill" {
						tintedBadge(c, "原生 Skill", t.Accent)
					}
				})
				ui.Text(c, workflow.Description).FontSize(11).TextColor(t.TextMuted).MaxLines(3)
				run := ui.Button(c, "运行").Label("运行 "+workflow.Title).
					Padding(4, 12).Radius(7).TextColor(t.Accent).
					Background(t.Accent.Alpha(0.12)).
					Disabled(s.currentSite == nil)
				if run.Clicked() && s.currentSite != nil {
					task, err := s.dep.Automation.Start(context.Background(), *s.currentSite, workflow.ID)
					if err != nil {
						s.setError(err)
					} else {
						s.selectedAutomation = task.ID
					}
				}
			})
		}
	})
}

// renderAutomationWorkspace 绘制任务列表与详情。
func renderAutomationWorkspace(c *ui.Context, s *Shell, t *ui.Theme, tasks []automation.Task) {
	filtered := make([]automation.Task, 0, len(tasks))
	for _, task := range tasks {
		match := true
		switch s.automationFilter {
		case 1:
			match = task.Status == automation.StatusQueued || task.Status == automation.StatusRunning
		case 2:
			match = task.Status == automation.StatusComplete
		case 3:
			match = task.Status == automation.StatusFailed
		}
		if match {
			filtered = append(filtered, task)
		}
	}
	ui.Row(c).AlignItems(ui.Center).Gap(12).Children(func() {
		sectionHeading(c, t, "任务", fmt.Sprintf("%d 条", len(filtered)))
		ui.Spacer(c)
		choice := s.automationFilter
		if ui.Segmented(c, &choice, "全部", "运行中", "已完成", "失败").Label("任务筛选").Changed() {
			s.automationFilter = choice
		}
	})
	if len(filtered) == 0 {
		emptyState(c, t, StatusEmpty, "还没有自动化任务",
			"从上方选择工作流运行，任务会记录步骤、证据和报告结果。", nil)
		return
	}

	var selected *automation.Task
	for i := range filtered {
		if filtered[i].ID == s.selectedAutomation {
			selected = &filtered[i]
			break
		}
	}
	if selected == nil {
		selected = &filtered[0]
		s.selectedAutomation = selected.ID
	}
	if compactLayout(c) {
		ui.Column(c).Gap(10).Children(func() {
			for _, task := range filtered {
				renderAutomationRow(c, s, t, task)
			}
			renderAutomationDetail(c, t, *selected)
		})
		return
	}
	ui.Row(c).FillWidth().AlignItems(ui.Stretch).Gap(12).Children(func() {
		ui.Column(c).Width(380).Shrink(0).Gap(8).Children(func() {
			for _, task := range filtered {
				renderAutomationRow(c, s, t, task)
			}
		})
		ui.Column(c).Grow(1).MinWidth(0).Children(func() {
			renderAutomationDetail(c, t, *selected)
		})
	})
}

// renderAutomationRow 绘制任务列表项。
func renderAutomationRow(c *ui.Context, s *Shell, t *ui.Theme, task automation.Task) {
	selected := task.ID == s.selectedAutomation
	row := ui.Column(c).FillWidth().Gap(4).Padding(12, 14).Radius(10).
		Background(cardColor(t)).Border(1, hairlineColor(t).Alpha(0.55))
	if selected {
		row.BorderColor(t.Accent).Background(t.Accent.Alpha(0.07))
	}
	row.Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			tintedBadge(c, automationStatusLabel(task.Status), automationStatusColor(t, task.Status))
			ui.Text(c, task.Title).FontSize(13).FontWeight(600).Grow(1).MinWidth(0).SingleLine()
		})
		ui.Text(c, task.SiteLabel+" · "+formatTaskTime(task.CreatedAt)).
			FontSize(11).TextColor(t.TextMuted).SingleLine()
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, fmt.Sprintf("%d 步 · %d 条证据", len(task.Steps), len(task.Evidence))).
				FontSize(11).TextColor(t.TextMuted).Grow(1)
			if ui.Button(c, "查看").Clicked() {
				s.selectedAutomation = task.ID
			}
		})
	})
}

// renderAutomationDetail 绘制任务步骤、证据与报告结果。
func renderAutomationDetail(c *ui.Context, t *ui.Theme, task automation.Task) {
	uiCard(c, t, func() {
		ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, task.Title).FontSize(18).FontWeight(600)
				ui.Text(c, task.SiteLabel).FontSize(12).TextColor(t.TextMuted)
			})
			tintedBadge(c, automationStatusLabel(task.Status), automationStatusColor(t, task.Status))
		})
		ui.Row(c).Gap(14).Children(func() {
			ui.Text(c, "触发："+triggerLabel(task.Trigger)).FontSize(11).TextColor(t.TextMuted)
			ui.Text(c, "创建："+formatTaskTime(task.CreatedAt)).FontSize(11).TextColor(t.TextMuted)
			if !task.UpdatedAt.IsZero() {
				ui.Text(c, "更新："+formatTaskTime(task.UpdatedAt)).FontSize(11).TextColor(t.TextMuted)
			}
		})
		if task.Error != "" {
			ui.Text(c, "错误："+task.Error).FontSize(12).TextColor(t.Danger)
		}
		ui.Divider(c)
		sectionHeading(c, t, "执行步骤", "")
		ui.Column(c).Gap(8).Children(func() {
			for _, step := range task.Steps {
				ui.Row(c).AlignItems(ui.Start).Gap(10).Children(func() {
					color := automationStatusColor(t, step.Status)
					ui.Box(c).Size(8, 8).Radius(999).Background(color).Margin(5, 0, 0, 0)
					ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
						ui.Text(c, step.Title).FontSize(12).FontWeight(500)
						if step.Detail != "" {
							ui.Text(c, step.Detail).FontSize(11).TextColor(t.TextMuted)
						}
					})
					tintedBadge(c, automationStatusLabel(step.Status), color)
				})
			}
		})
	})
	if len(task.Evidence) > 0 {
		uiCard(c, t, func() {
			sectionHeading(c, t, "证据", fmt.Sprintf("%d 条", len(task.Evidence)))
			for _, evidence := range task.Evidence {
				ui.Column(c).FillWidth().Gap(2).Padding(10, 12).Radius(8).
					Background(subtleColor(t)).Children(func() {
					ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
						ui.Text(c, evidence.Label).FontSize(11).FontWeight(600).TextColor(t.TextMuted)
						ui.Text(c, formatTaskTime(evidence.At)).FontSize(10).TextColor(t.TextMuted)
					})
					ui.Text(c, evidence.Detail).FontSize(11).TextColor(t.TextMuted).MaxLines(6)
				})
			}
		})
	}
	if task.Result != nil {
		uiCard(c, t, func() {
			sectionHeading(c, t, "报告结果", task.WorkflowTitle)
			BuildReportView(*task.Result).Render(c)
		})
	}
}

func automationStatusLabel(status automation.Status) string {
	switch status {
	case automation.StatusQueued:
		return "排队中"
	case automation.StatusRunning:
		return "运行中"
	case automation.StatusComplete:
		return "已完成"
	case automation.StatusFailed:
		return "失败"
	case automation.StatusWaitingApproval:
		return "等待审批"
	default:
		return "未知"
	}
}

func automationStatusColor(t *ui.Theme, status automation.Status) ui.Color {
	switch status {
	case automation.StatusRunning:
		return t.Accent
	case automation.StatusComplete:
		return t.Success
	case automation.StatusFailed:
		return t.Danger
	case automation.StatusWaitingApproval:
		return t.Warning
	default:
		return t.TextMuted
	}
}

func triggerLabel(trigger automation.Trigger) string {
	if trigger == automation.TriggerScheduled {
		return "计划任务"
	}
	return "手动"
}

func formatTaskTime(value time.Time) string {
	if value.IsZero() {
		return "—"
	}
	return value.Local().Format("01-02 15:04")
}

// renderAutomationSchedules 绘制本地计划任务与新建入口。
func renderAutomationSchedules(c *ui.Context, s *Shell, t *ui.Theme, presets []automation.Workflow) {
	sectionHeading(c, t, "计划任务", "桌面运行时执行；关闭后暂停")
	uiCard(c, t, func() {
		if s.currentSite == nil {
			renderStatus(c, t, StatusDependencyMissing, "先在站点组合中选择一个站点")
			return
		}
		if len(presets) == 0 {
			renderStatus(c, t, StatusDependencyMissing, "没有可用工作流")
			return
		}
		labels := make([]string, 0, len(presets))
		for _, workflow := range presets {
			labels = append(labels, workflow.Title)
		}
		if !containsLabel(labels, s.scheduleWorkflow) {
			s.scheduleWorkflow = labels[0]
		}
		if s.scheduleTime == "" {
			s.scheduleTime = "09:00"
		}
		ui.Row(c).AlignItems(ui.Center).Gap(10).Wrap().Children(func() {
			ui.Text(c, "工作流").FontSize(12).TextColor(t.TextMuted)
			selected := s.scheduleWorkflow
			if ui.Select(c, &selected, labels).Width(240).Label("计划工作流").Changed() {
				s.scheduleWorkflow = selected
			}
			ui.Text(c, "频率").FontSize(12).TextColor(t.TextMuted)
			if ui.Segmented(c, &s.scheduleFrequency, "每天", "每周一", "每月 1 日").
				Label("计划频率").Changed() {
				// 选择即时保存到 s.scheduleFrequency。
			}
			ui.Text(c, "时间").FontSize(12).TextColor(t.TextMuted)
			ui.TextInput(c, &s.scheduleTime).Width(80).Placeholder("09:00").Label("运行时间")
			if ui.PrimaryButton(c, "添加计划").Clicked() {
				workflowID := ""
				for _, workflow := range presets {
					if workflow.Title == s.scheduleWorkflow {
						workflowID = workflow.ID
						break
					}
				}
				hour, minute := parseClock(s.scheduleTime)
				frequency := []string{"daily", "weekly", "monthly"}[s.scheduleFrequency]
				if err := s.dep.Automation.AddSchedule(*s.currentSite, workflowID, frequency, hour, minute); err != nil {
					s.scheduleNotice = "添加失败：" + err.Error()
				} else {
					s.scheduleNotice = "计划已添加"
				}
			}
		})
		if s.scheduleNotice != "" {
			ui.Text(c, s.scheduleNotice).FontSize(11).TextColor(t.TextMuted)
		}
	})
	schedules := s.dep.Automation.ListSchedules()
	if len(schedules) == 0 {
		ui.Text(c, "还没有计划任务。").FontSize(12).TextColor(t.TextMuted)
		return
	}
	ui.Column(c).FillWidth().Clip().Radius(12).Background(cardColor(t)).
		Border(1, hairlineColor(t).Alpha(0.55)).Children(func() {
		for i, schedule := range schedules {
			schedule := schedule
			if i > 0 {
				ui.Divider(c)
			}
			ui.Row(c).FillWidth().Padding(12, 16).AlignItems(ui.Center).Gap(12).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, schedule.WorkflowTitle).FontSize(13).FontWeight(600)
					ui.Text(c, schedule.SiteLabel+" · "+scheduleFrequencyLabel(schedule.Frequency, schedule.Hour, schedule.Minute)).
						FontSize(11).TextColor(t.TextMuted)
					ui.Text(c, "下次："+formatTaskTime(schedule.NextRun)).FontSize(10).TextColor(t.TextMuted)
				})
				if schedule.Enabled {
					tintedBadge(c, "启用", t.Success)
				} else {
					tintedBadge(c, "暂停", t.TextMuted)
				}
				label := "暂停"
				if !schedule.Enabled {
					label = "启用"
				}
				if ui.Button(c, label).Clicked() {
					s.dep.Automation.ToggleSchedule(schedule.ID, !schedule.Enabled)
				}
			})
		}
	})
}

// parseClock 解析 HH:MM；非法输入回退 09:00。
func parseClock(value string) (int, int) {
	if parsed, err := time.Parse("15:04", value); err == nil {
		return parsed.Hour(), parsed.Minute()
	}
	return 9, 0
}

func scheduleFrequencyLabel(frequency string, hour, minute int) string {
	clock := fmt.Sprintf("%02d:%02d", hour, minute)
	switch frequency {
	case "weekly":
		return "每周一 " + clock
	case "monthly":
		return "每月 1 日 " + clock
	default:
		return "每天 " + clock
	}
}
