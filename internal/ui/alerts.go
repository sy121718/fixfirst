package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/automation"
	"mygo-seo/internal/contracts"
	"mygo-seo/internal/dashboard"
	"mygo-seo/internal/notify"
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
	// 任务警报（含报告 json.Unmarshal 与警告归并）在快照里派生好，这里只合并
	// 首页数据警报并排序，不再读任务表。
	refreshAutomationSnapshot(s, c, &s.alertsSnap, automationSnapshotKey, alertsSnapshot.refreshedAt, s.loadAlerts)
	snap, status, errText := s.alertsSnap.peek()
	switch {
	case status == StatusError && snap.loadedAt.IsZero():
		renderStatus(c, t, StatusError, "警报来源读取失败："+errText)
		if ui.Button(c, "重试").Clicked() {
			s.alertsSnap.invalidate()
		}
		return
	case snap.loadedAt.IsZero():
		renderStatus(c, t, StatusLoading, "正在读取任务以汇总警报…")
		return
	}
	// 首页数据警报只有个位数；任务警报在快照里已按时间倒序排好。
	// 因此这里不再把两股流拼成整表再整体排序，而是合并两条已排序流后只取当前页区间。
	dataItems := deriveDataAlerts(overview)
	sort.SliceStable(dataItems, func(i, j int) bool { return dataItems[i].At.After(dataItems[j].At) })
	var counts alertSeverityCount
	counts.add(dataItems)
	counts.add(snap.items)
	total := counts.errors + counts.warnings
	if s.alertsPage.name == "" {
		s.alertsPage.name = "警报列表"
	}
	s.alertsPage.SetTotal(total)
	start, end := s.alertsPage.Window()
	visible := mergeAlertWindow(dataItems, snap.items, start, end)
	ui.Grid(c).Columns(gridColumns(c, 3)).Gap(12).Children(func() {
		automationStat(c, t, "错误", counts.errors, t.Danger)
		automationStat(c, t, "警告", counts.warnings, t.Warning)
		automationStat(c, t, "需要处理", total, t.TextMuted)
	})
	if loading && total == 0 {
		renderStatus(c, t, StatusLoading, "正在读取首页数据以评估异常")
	}
	if total > 0 && s.dep.Notifications != nil {
		ui.Row(c).Children(func() {
			if ui.Button(c, "发送警报摘要").Clicked() {
				// 摘要覆盖全部警报，只有点击时才物化整表。
				s.sendAlertDigest(c, mergeAlertWindow(dataItems, snap.items, 0, total))
			}
		})
	}
	if s.alertNotice != "" {
		ui.Text(c, s.alertNotice).FontSize(11).TextColor(t.TextMuted)
	}
	if total == 0 {
		emptyState(c, t, StatusEmpty, "没有需要处理的警报",
			"搜索表现下降、任务失败或报告出现警告时，会在这里汇总。", nil)
		return
	}
	ui.Column(c).Gap(8).Children(func() {
		for _, item := range visible {
			renderAlertCard(c, s, t, item)
		}
	})
	if renderPager(c, t, &s.alertsPage) {
		c.Invalidate()
	}
}

// alertSeverityCount 累计错误与警告条数：统计不必物化整表。
type alertSeverityCount struct {
	errors   int
	warnings int
}

func (n *alertSeverityCount) add(items []alertItem) {
	for _, item := range items {
		if item.Severity == "error" {
			n.errors++
		} else {
			n.warnings++
		}
	}
}

// mergeAlertWindow 取两条"按时间倒序"警报流合并后的 [start, end) 区间。
//
// 任务警报来自快照且已排序，数据警报只有个位数：合并退化成一次线性归并，
// 每帧不再对上百条告警整体排序，也不物化整表。
// 时间相同的两条按"数据警报在前"排列，与原先 append(data, tasks...) 的稳定序一致。
func mergeAlertWindow(data, tasks []alertItem, start, end int) []alertItem {
	if end <= start {
		return nil
	}
	out := make([]alertItem, 0, end-start)
	i, j := 0, 0
	for idx := 0; idx < end && (i < len(data) || j < len(tasks)); idx++ {
		takeData := j >= len(tasks) || (i < len(data) && !data[i].At.Before(tasks[j].At))
		var item alertItem
		if takeData {
			item = data[i]
			i++
		} else {
			item = tasks[j]
			j++
		}
		if idx >= start {
			out = append(out, item)
		}
	}
	return out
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
			specific := specificResultAlerts(task)
			items = append(items, specific...)
			if len(task.Result.Warnings) > 0 && len(specific) == 0 {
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

// specificResultAlerts 解析索引与性能报告，生成具体警报。
func specificResultAlerts(task automation.Task) []alertItem {
	if task.Result == nil || len(task.Result.Data) == 0 {
		return nil
	}
	switch task.Workflow {
	case "index-health":
		return indexAlerts(task)
	case "performance-health":
		return performanceAlerts(task)
	default:
		return nil
	}
}

func indexAlerts(task automation.Task) []alertItem {
	var payload struct {
		DataStatus string `json:"dataStatus"`
		Findings   struct {
			Snapshot struct {
				Available  bool `json:"available"`
				Indexed    *int `json:"indexed"`
				NotIndexed *int `json:"notIndexed"`
				Total      *int `json:"total"`
			} `json:"snapshot"`
		} `json:"findings"`
	}
	if err := json.Unmarshal(task.Result.Data, &payload); err != nil {
		return nil
	}
	snapshot := payload.Findings.Snapshot
	if !snapshot.Available || snapshot.NotIndexed == nil || snapshot.Total == nil || *snapshot.Total <= 0 {
		return nil
	}
	if *snapshot.NotIndexed <= 0 {
		return nil
	}
	ratio := float64(*snapshot.NotIndexed) / float64(*snapshot.Total) * 100
	severity := "warning"
	if ratio >= 30 {
		severity = "error"
	}
	reason := fmt.Sprintf("未收录 %d / 总计 %d（%.1f%%）", *snapshot.NotIndexed, *snapshot.Total, ratio)
	if payload.DataStatus != "" {
		reason += "；数据状态：" + payload.DataStatus
	}
	return []alertItem{{
		Title: "索引覆盖需要复查", Site: task.SiteLabel, At: task.UpdatedAt,
		Severity: severity, Reason: reason, TaskID: task.ID,
	}}
}

func performanceAlerts(task automation.Task) []alertItem {
	var payload struct {
		Score         *int `json:"score"`
		LabDataStatus struct {
			Status string `json:"status"`
		} `json:"labDataStatus"`
		FieldDataStatus struct {
			Status string `json:"status"`
		} `json:"fieldDataStatus"`
		LabMetrics map[string]struct {
			Value  *float64 `json:"value"`
			Unit   string   `json:"unit"`
			Rating string   `json:"rating"`
		} `json:"labMetrics"`
		FieldMetrics map[string]struct {
			P75    *float64 `json:"p75"`
			Unit   string   `json:"unit"`
			Rating string   `json:"rating"`
		} `json:"fieldMetrics"`
	}
	if err := json.Unmarshal(task.Result.Data, &payload); err != nil {
		return nil
	}
	type finding struct {
		label, value, rating string
		bad                  bool
	}
	var findings []finding
	for _, metric := range []struct {
		key, label, unit string
		good, poor       float64
	}{
		{"largest_contentful_paint", "LCP", "ms", 2500, 4000},
		{"cumulative_layout_shift", "CLS", "", 0.1, 0.25},
		{"interaction_to_next_paint", "INP", "ms", 200, 500},
	} {
		if field, ok := payload.FieldMetrics[metric.key]; ok && field.P75 != nil {
			bad := field.Rating == "poor" || *field.P75 > metric.good
			if bad {
				findings = append(findings, finding{
					label: metric.label, value: fmt.Sprintf("%.0f%s", *field.P75, metric.unit),
					rating: field.Rating, bad: true,
				})
			}
			continue
		}
		if lab, ok := payload.LabMetrics[metric.key]; ok && lab.Value != nil {
			bad := lab.Rating == "poor" || *lab.Value > metric.good
			if bad {
				findings = append(findings, finding{
					label: metric.label, value: fmt.Sprintf("%.0f%s", *lab.Value, metric.unit),
					rating: lab.Rating, bad: true,
				})
			}
		}
	}
	if len(findings) == 0 && (payload.Score == nil || *payload.Score >= 50) {
		return nil
	}
	var parts []string
	for _, item := range findings {
		parts = append(parts, item.label+" "+item.value)
	}
	if payload.Score != nil && *payload.Score < 50 {
		parts = append(parts, fmt.Sprintf("Lighthouse 性能分 %d", *payload.Score))
	}
	severity := "warning"
	for _, item := range findings {
		if item.rating == "poor" {
			severity = "error"
		}
	}
	if len(parts) == 0 {
		return nil
	}
	return []alertItem{{
		Title: "Core Web Vitals 需要关注", Site: task.SiteLabel, At: task.UpdatedAt,
		Severity: severity, Reason: strings.Join(parts, "；"), TaskID: task.ID,
	}}
}

// sendAlertDigest 把当前警报摘要发送到已配置的外部渠道。
func (s *Shell) sendAlertDigest(c *ui.Context, items []alertItem) {
	if s.dep.Notifications == nil {
		return
	}
	var lines []string
	for i, item := range items {
		if i >= 20 {
			lines = append(lines, "…其余警报请在应用内查看")
			break
		}
		lines = append(lines, fmt.Sprintf("· [%s] %s（%s）：%s",
			item.Severity, item.Title, item.Site, item.Reason))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	err := s.dep.Notifications.SendMessage(ctx, notify.Message{
		Title: "FixFirst 警报摘要",
		Body:  strings.Join(lines, "\n"),
		At:    time.Now(),
	})
	if err != nil {
		s.alertNotice = "发送失败：" + err.Error()
	} else {
		s.alertNotice = "警报摘要已发送"
	}
}
