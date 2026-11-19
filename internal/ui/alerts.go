package ui

import (
	"fmt"
	"sort"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/automation"
	"mygo-seo/internal/contracts"
	"mygo-seo/internal/dashboard"
)

// alertItem 是由任务结果或首页数据派生的警报。
type alertItem struct {
	Title    string
	Site     string
	At       time.Time
	Severity string
	Reason   string
	TaskID   string
}

// renderAlerts 绘制失败与警告任务的收件箱。
func renderAlerts(c *ui.Context, s *Shell) {
	t := c.Theme()
	if s.dep.Automation == nil {
		emptyState(c, t, StatusDependencyMissing, "警报来源未接入",
			"需要自动化任务存储才能汇总失败与警告。", nil)
		return
	}
	if s.dep.Overview != nil && s.currentSite != nil {
		s.ensureOverview(c)
	}
	overview, _, loading := s.overviewSnapshot()
	items := append(deriveDataAlerts(overview), deriveAlerts(s.dep.Automation.List())...)
	sort.SliceStable(items, func(i, j int) bool { return items[i].At.After(items[j].At) })
	errors, warnings := 0, 0
	for _, item := range items {
		if item.Severity == "error" {
			errors++
		} else {
			warnings++
		}
	}
	ui.Grid(c).Columns(gridColumns(c, 3)).Gap(12).Children(func() {
		automationStat(c, t, "错误", errors, t.Danger)
		automationStat(c, t, "警告", warnings, t.Warning)
		automationStat(c, t, "需要处理", len(items), t.TextMuted)
	})
	if loading && len(items) == 0 {
		renderStatus(c, t, StatusLoading, "正在读取首页数据以评估异常")
	}
	if len(items) == 0 {
		emptyState(c, t, StatusEmpty, "没有需要处理的警报",
			"搜索表现下降、任务失败或报告出现警告时，会在这里汇总。", nil)
		return
	}
	ui.Column(c).Gap(8).Children(func() {
		for _, item := range items {
			renderAlertCard(c, s, t, item)
		}
	})
}

func renderAlertCard(c *ui.Context, s *Shell, t *ui.Theme, item alertItem) {
	color := t.Warning
	label := "警告"
	if item.Severity == "error" {
		color = t.Danger
		label = "错误"
	}
	uiCard(c, t, func() {
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			tintedBadge(c, label, color)
			ui.Text(c, item.Title).FontSize(14).FontWeight(600).Grow(1).MinWidth(0)
			ui.Text(c, formatTaskTime(item.At)).FontSize(10).TextColor(t.TextMuted)
		})
		ui.Text(c, item.Site).FontSize(11).TextColor(t.TextMuted)
		ui.Text(c, item.Reason).FontSize(12).TextColor(t.TextMuted).MaxLines(4)
		ui.Row(c).Children(func() {
			if item.TaskID != "" {
				if ui.Button(c, "查看任务").Clicked() {
					s.selectedAutomation = item.TaskID
					s.NavTo(PanelAutomation)
				}
			} else if ui.Button(c, "打开概览").Clicked() {
				s.NavTo(PanelOverview)
			}
		})
	})
}

// deriveAlerts 从任务状态与报告完整性派生警报。
func deriveAlerts(tasks []automation.Task) []alertItem {
	var items []alertItem
	for _, task := range tasks {
		switch {
		case task.Status == automation.StatusFailed:
			reason := task.Error
			if reason == "" {
				reason = "任务执行失败"
			}
			items = append(items, alertItem{Title: task.Title, Site: task.SiteLabel,
				At: task.UpdatedAt, Severity: "error", Reason: reason, TaskID: task.ID})
		case task.Result != nil:
			if task.Result.Status == contracts.StatusFailed {
				items = append(items, alertItem{Title: task.Title, Site: task.SiteLabel,
					At: task.UpdatedAt, Severity: "error", Reason: "报告返回失败状态", TaskID: task.ID})
				continue
			}
			if task.Result.Status == contracts.StatusDependencyMissing {
				items = append(items, alertItem{Title: task.Title, Site: task.SiteLabel,
					At: task.UpdatedAt, Severity: "warning",
					Reason: "报告依赖缺失；结果不代表没有数据", TaskID: task.ID})
				continue
			}
			if len(task.Result.Warnings) > 0 {
				items = append(items, alertItem{Title: task.Title, Site: task.SiteLabel,
					At: task.UpdatedAt, Severity: "warning",
					Reason: fmt.Sprintf("报告有 %d 条警告：%s", len(task.Result.Warnings), task.Result.Warnings[0]),
					TaskID: task.ID})
			}
		}
	}
	return items
}

// deriveDataAlerts 按首页环比生成搜索/流量异常警报。
func deriveDataAlerts(overview *dashboard.Overview) []alertItem {
	if overview == nil {
		return nil
	}
	var items []alertItem
	site := overview.Site.Label
	now := overview.LoadedAt
	add := func(title string, current, previous float64, threshold float64, lowerIsBetter bool) {
		if previous <= 0 {
			return
		}
		change := (current - previous) / previous
		bad := change < -threshold
		if lowerIsBetter {
			bad = change > threshold
		}
		if !bad {
			return
		}
		direction := "下降"
		if change > 0 {
			direction = "上升"
		}
		items = append(items, alertItem{
			Title: title, Site: site, At: now, Severity: "warning",
			Reason: fmt.Sprintf("%s %.1f%%，当前 %s / 上一周期 %s",
				direction, absPercent(change), formatMetric(current), formatMetric(previous)),
		})
	}
	add("点击次数异常", overview.Search.Clicks, overview.Previous.Clicks, 0.20, false)
	add("展示次数异常", overview.Search.Impressions, overview.Previous.Impressions, 0.20, false)
	add("平均点击率异常", overview.Search.CTR, overview.Previous.CTR, 0.20, false)
	add("平均排名变差", overview.Search.Position, overview.Previous.Position, 0.20, true)
	add("GA4 会话异常", overview.GA4.Sessions, overview.GA4.PrevSessions, 0.20, false)
	if overview.Health.Known && overview.Health.Score < 60 {
		reason := fmt.Sprintf("健康分 %d（%s）", overview.Health.Score, overview.Health.Grade)
		if len(overview.Health.Factors) > 0 {
			reason += "；" + overview.Health.Factors[0]
		}
		items = append(items, alertItem{
			Title: "站点健康分偏低", Site: site, At: now, Severity: "warning", Reason: reason,
		})
	}
	return items
}

func absPercent(change float64) float64 {
	if change < 0 {
		change = -change
	}
	return change * 100
}

func formatMetric(value float64) string {
	if value < 10 {
		return fmt.Sprintf("%.2f", value)
	}
	return formatCount(value)
}
