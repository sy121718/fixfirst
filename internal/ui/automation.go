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
	// 任务表、预设与调度项都在快照里：这里只读内存，切面板与重绘都不查库。
	refreshAutomationSnapshot(s, c, &s.autoSnap, automationSnapshotKey, automationSnapshot.refreshedAt, s.loadAutomation)
	snap, status, errText := s.autoSnap.peek()
	switch {
	case status == StatusError && snap.loadedAt.IsZero():
		renderStatus(c, t, StatusError, "任务读取失败："+errText)
		if ui.Button(c, "重试").Clicked() {
			s.autoSnap.invalidate()
		}
		return
	case snap.loadedAt.IsZero():
		// 从未加载成功：明确的加载态，绝不把"还没读到"画成"没有任务"。
		renderStatus(c, t, StatusLoading, "正在读取自动化任务…")
		return
	}
	// 已有旧值（重新加载中）：继续展示旧任务，否则会把用户正在填的计划表单
	// 一起藏掉——表单就挂在下面这段渲染里。
	if status == StatusLoading || s.autoSnap.busy() {
		ui.Text(c, "正在刷新任务…").FontSize(11).TextColor(t.TextMuted)
	}
	renderAutomationStats(c, t, snap.counts)
	renderAutomationSchedules(c, s, t, snap)
	renderAutomationPresets(c, s, t, snap.presets)
	renderAutomationWorkspace(c, s, t, snap)
}

// renderAutomationStats 绘制任务统计；计数已在快照里算好。
func renderAutomationStats(c *ui.Context, t *ui.Theme, counts automationCounts) {
	ui.Grid(c).Columns(gridColumns(c, 4)).Gap(12).Children(func() {
		automationStat(c, t, "运行中", counts.running, t.Accent)
		automationStat(c, t, "已完成", counts.complete, t.Success)
		automationStat(c, t, "失败", counts.failed, t.Danger)
		automationStat(c, t, "全部任务", counts.total, t.TextMuted)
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
						// 新任务立刻可见，不等 TTL 或下一次进面板。
						s.autoSnap.invalidate()
					}
				}
			})
		}
	})
}

// renderAutomationWorkspace 绘制任务列表与详情；分组已在快照里算好。
func renderAutomationWorkspace(c *ui.Context, s *Shell, t *ui.Theme, snap automationSnapshot) {
	filter := s.automationFilter
	if filter < 0 || filter >= len(snap.groups) {
		filter = 0
	}
	filtered := snap.groups[filter]
	// 任务列表默认 10 行一页；compact 与宽屏两套布局共用同一份窗口，宽度变化不会让页码跳。
	if s.autoPage.name == "" {
		s.autoPage.name = "任务列表"
	}
	s.autoPage.SetTotal(len(filtered))
	start, end := s.autoPage.Window()
	ui.Row(c).AlignItems(ui.Center).Gap(12).Children(func() {
		sectionHeading(c, t, "任务", fmt.Sprintf("%d 条", len(filtered)))
		ui.Spacer(c)
		choice := s.automationFilter
		if segmented(c, &choice, "全部", "运行中", "已完成", "失败").Label("任务筛选").Changed() {
			s.automationFilter = choice
			// 换筛选组必须回到第 1 页：新组往往没有当前页那么多行，停在第 3 页就是空列表。
			s.autoPage.Reset()
		}
	})
	if len(filtered) == 0 {
		emptyState(c, t, StatusEmpty, "还没有自动化任务",
			"从上方选择工作流运行，任务会记录步骤、证据和报告结果。", nil)
		return
	}

	selected := filtered[0]
	for _, index := range filtered {
		if snap.tasks[index].ID == s.selectedAutomation {
			selected = index
			break
		}
	}
	if snap.tasks[selected].ID != s.selectedAutomation {
		s.selectedAutomation = snap.tasks[selected].ID
	}
	if compactLayout(c) {
		ui.Column(c).Gap(10).Children(func() {
			for _, index := range filtered[start:end] {
				renderAutomationRow(c, s, t, snap.tasks[index], snap.views[index])
			}
			renderAutomationPager(c, s, t)
			renderAutomationDetail(c, t, snap.tasks[selected])
		})
		return
	}
	ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(12).Children(func() {
		ui.Column(c).Width(380).Shrink(0).Gap(8).Children(func() {
			for _, index := range filtered[start:end] {
				renderAutomationRow(c, s, t, snap.tasks[index], snap.views[index])
			}
			renderAutomationPager(c, s, t)
		})
		ui.Column(c).Grow(1).MinWidth(0).Children(func() {
			renderAutomationDetail(c, t, snap.tasks[selected])
		})
	})
}

// renderAutomationPager 绘制任务列表的翻页条：只有翻页时才请求重绘，
// 其余帧不产生额外渲染，也不重新取数。
func renderAutomationPager(c *ui.Context, s *Shell, t *ui.Theme) {
	if _, pages := s.autoPage.PageInfo(); pages <= 1 {
		return
	}
	ui.Divider(c)
	ui.Column(c).FillWidth().Padding(4, 0).Children(func() {
		if renderPager(c, t, &s.autoPage) {
			c.Invalidate()
		}
	})
}

// renderAutomationRow 绘制任务列表项；展示串由快照预计算。
func renderAutomationRow(c *ui.Context, s *Shell, t *ui.Theme, task automation.Task, view automationTaskView) {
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
		ui.Text(c, view.siteLine).FontSize(11).TextColor(t.TextMuted).SingleLine()
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, view.stepLine).FontSize(11).TextColor(t.TextMuted).Grow(1)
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

// renderAutomationSchedules 绘制本地计划任务与新建入口；摘要与下次运行时间由快照预计算。
func renderAutomationSchedules(c *ui.Context, s *Shell, t *ui.Theme, snap automationSnapshot) {
	presets := snap.presets
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Wrap().Children(func() {
		sectionHeading(c, t, "计划任务", "桌面运行时执行；关闭后暂停")
		ui.Spacer(c)
		if primaryButton(c, "创建计划").Disabled(s.currentSite == nil || len(presets) == 0).Clicked() {
			s.scheduleWorkflow, s.scheduleFrequency, s.scheduleTime = presets[0].Title, 0, "09:00"
			s.scheduleNotice = ""
			s.openAction(scheduleCreateAction)
		}
	})
	if s.currentSite == nil {
		renderStatus(c, t, StatusDependencyMissing, "先在站点组合中选择一个站点")
	} else if len(presets) == 0 {
		renderStatus(c, t, StatusDependencyMissing, "没有可用工作流")
	}
	if s.actionOpen(scheduleCreateAction) {
		renderScheduleAction(c, s, t, presets)
	}
	schedules := snap.schedules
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
					ui.Text(c, schedule.frequencyLine).FontSize(11).TextColor(t.TextMuted)
					ui.Text(c, schedule.nextRunLine).FontSize(10).TextColor(t.TextMuted)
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
					s.autoSnap.invalidate()
				}
			})
		}
	})
}

const scheduleCreateAction = "automation-schedule-create"

// renderScheduleAction 仅在保存成功后关闭；无效时间和存储错误都不丢失输入。
func renderScheduleAction(c *ui.Context, s *Shell, t *ui.Theme, presets []automation.Workflow) {
	labels := make([]string, 0, len(presets))
	workflowID := ""
	for _, workflow := range presets {
		labels = append(labels, workflow.Title)
		if workflow.Title == s.scheduleWorkflow {
			workflowID = workflow.ID
		}
	}
	dirty := s.scheduleTime != "09:00" || s.scheduleFrequency != 0 || (len(labels) > 0 && s.scheduleWorkflow != labels[0])
	s.renderAction(c, actionSpec{ID: scheduleCreateAction, Title: "创建计划", Dirty: dirty}, func() {
		ui.Text(c, "执行站点："+s.currentSite.Label).TextColor(t.TextMuted)
		formField(c, t, "计划工作流", func() {
			ui.Select(c, &s.scheduleWorkflow, labels).FillWidth().Label("计划工作流")
		})
		formField(c, t, "计划频率", func() {
			segmented(c, &s.scheduleFrequency, "每天", "每周一", "每月 1 日").Label("计划频率")
		})
		formField(c, t, "运行时间（HH:MM）", func() {
			ui.TextInput(c, &s.scheduleTime).FillWidth().Placeholder("09:00").Label("运行时间")
		})
		if s.scheduleNotice != "" {
			ui.Text(c, s.scheduleNotice).TextColor(t.Danger)
		}
	}, func() {
		if primaryButton(c, "保存计划").Disabled(workflowID == "").Clicked() {
			clock, err := time.Parse("15:04", s.scheduleTime)
			if err != nil {
				s.scheduleNotice = "请输入有效的运行时间（HH:MM）"
				return
			}
			frequency := [...]string{"daily", "weekly", "monthly"}[s.scheduleFrequency]
			if err := s.dep.Automation.AddSchedule(*s.currentSite, workflowID, frequency, clock.Hour(), clock.Minute()); err != nil {
				s.scheduleNotice = "添加失败：" + err.Error()
				return
			}
			s.autoSnap.invalidate()
			s.closeAction()
		}
	})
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
