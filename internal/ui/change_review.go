package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/localdb"
)

// ChangeImpactSource 提供"改动后 N 天"的点击/展示对比。
// 与 ReportRunner 分离：该能力不属于冻结的 28 报告目录。
type ChangeImpactSource interface {
	ChangeImpact(ctx context.Context, scope contracts.Scope, params json.RawMessage) (contracts.Result, error)
}

const changeReviewAction = "change-review-register"

// changeReviewKinds 是登记改动时可选的改动类型；展示与写入都使用同一组取值。
var changeReviewKinds = [...]struct{ label, value string }{
	{"标题", "title"}, {"描述", "description"}, {"URL / canonical", "canonical"}, {"robots", "robots"}, {"其他", "other"},
}

// changeReviewMetrics 是一段窗口的原始指标；缺失字段不补零。
type changeReviewMetrics struct {
	Start       string  `json:"start"`
	End         string  `json:"end"`
	Days        int     `json:"days"`
	Clicks      float64 `json:"clicks"`
	Impressions float64 `json:"impressions"`
	CTR         float64 `json:"ctr"`
	HasData     bool    `json:"hasData"`
}

// changeReviewWindow 是单个 N 天窗口的前后对比。
type changeReviewWindow struct {
	Days     int                 `json:"days"`
	Before   changeReviewMetrics `json:"before"`
	After    changeReviewMetrics `json:"after"`
	Complete bool                `json:"complete"`
}

// changeReviewImpact 是从对比数据源解析出来的展示数据。
type changeReviewImpact struct {
	URL     string               `json:"url"`
	Windows []changeReviewWindow `json:"windows"`
	Summary string               `json:"summary"`
}

// changeReviewState 缓存当前站点的改动事件与效果对比，避免每帧重读本机库与 GSC。
type changeReviewState struct {
	siteKey string
	seed    int64 // 最后一次登记写入的时间，用于识别缓存失效。
	loaded  bool
	events  []localdb.ChangeEvent
	impacts map[string]changeReviewImpact // refID → 对比数据
	err     string
	// 登记表单的草稿；只在表单打开时读写。
	formDate, formURL, formNote, formErr, notice string
	formKind                                     string
}

// changeReviewSeed 从事件里取最新的检测时间，作为对比缓存的版本号。
func changeReviewSeed(events []localdb.ChangeEvent) int64 {
	var seed int64
	for _, event := range events {
		if event.DetectedAt > seed {
			seed = event.DetectedAt
		}
	}
	return seed
}

// loadChangeReview 读取真实 change_log；未注入数据库时显式说明来源缺失。
func (s *Shell) loadChangeReview(site Site) {
	state := &s.siteDetail.changeReview
	if state.siteKey == site.Key {
		return
	}
	state.siteKey, state.loaded, state.err = site.Key, false, ""
	state.events, state.impacts = nil, nil
	// 读变更记录走只读入口；直接注入 OpenWorkspaceDB 的调用方回退到同一库。
	openReadDB := s.dep.OpenWorkspaceReadDB
	if openReadDB == nil {
		openReadDB = s.dep.OpenWorkspaceDB
	}
	if openReadDB == nil {
		state.err = "本机改动记录库未接入。"
		state.loaded = true
		return
	}
	db, err := openReadDB()
	if err != nil {
		state.err = "打开本机改动记录库失败：" + err.Error()
		state.loaded = true
		return
	}
	state.events, err = localdb.ListChanges(db, site.Key, "", 100)
	if err != nil {
		state.err = "读取本机改动记录失败：" + err.Error()
	}
	state.seed = changeReviewSeed(state.events)
	state.impacts = make(map[string]changeReviewImpact)
	state.loaded = true
}

// resetChangeReview 在重读本地记录、切换站点或登记新事件后丢弃旧缓存。
func (s *Shell) resetChangeReview() {
	state := &s.siteDetail.changeReview
	state.siteKey, state.loaded, state.err = "", false, ""
	state.events, state.impacts = nil, nil
	state.formDate, state.formURL, state.formNote, state.formKind = "", "", "", ""
	state.formErr, state.notice = "", ""
}

// renderChangeReview 绘制"改动回看"标签：登记入口、事件时间轴、字段级 drift 与效果对比。
func (s *Shell) renderChangeReview(c *ui.Context, t *ui.Theme, site Site) {
	ui.Text(c, "改动回看").FontSize(18).FontWeight(600)
	ui.Text(c, "这里只展示本机记录的改动、抓取快照的字段变化与 GSC 原始指标。时间相关不等于因果，工具不替你判断改动是否生效。").
		FontSize(12).TextColor(t.TextMuted)
	s.loadChangeReview(site)
	state := &s.siteDetail.changeReview
	ui.Row(c).FillWidth().Gap(8).Wrap().Children(func() {
		if ui.Button(c, "登记改动").Label("登记一条改动").Clicked() {
			state.formDate = time.Now().Format("2006-01-02")
			state.formKind = changeReviewKinds[0].value
			state.formErr = ""
			state.notice = ""
			s.openAction(changeReviewAction)
		}
		if ui.Button(c, "重读本地记录").Clicked() {
			s.resetChangeReview()
		}
		if state.notice != "" {
			ui.Text(c, state.notice).FontSize(12).TextColor(t.Success)
		}
	})
	if state.err != "" {
		settingsNote(c, state.err, t.Warning)
	}
	if len(state.events) == 0 && state.err == "" {
		emptyState(c, t, StatusEmpty, "还没有登记的改动",
			"点「登记改动」记录一次日期、页面与改动类型；之后可在这里按 7/14/28 天回看 GSC 原始指标。", nil)
	}
	ui.Column(c).FillWidth().Gap(10).Children(func() {
		for _, event := range state.events {
			s.renderChangeEvent(c, t, site, event)
		}
	})
	s.renderChangeReviewForm(c, t, site)
}

// renderChangeEvent 绘制一条改动事件；drift 事件显示字段级前后对比，登记事件显示对比数据。
func (s *Shell) renderChangeEvent(c *ui.Context, t *ui.Theme, site Site, event localdb.ChangeEvent) {
	uiCard(c, t, func() {
		ui.Row(c).FillWidth().Gap(8).Wrap().Children(func() {
			ui.Text(c, changeEventDate(event.DetectedAt)).FontSize(12).TextColor(t.TextMuted)
			ui.Text(c, changeEventLabel(event.Kind)).FontSize(13).FontWeight(600)
			if event.RefID != "" {
				ui.Text(c, event.RefID).FontSize(12).TextColor(t.TextMuted)
			}
		})
		switch {
		case event.Kind == "manual":
			s.renderManualDetail(c, t, site, event)
		case strings.HasPrefix(event.Kind, "drift:"):
			ui.Text(c, changeDriftDetail(event)).FontSize(12)
		default:
			ui.Text(c, event.Detail).FontSize(12).TextColor(t.TextMuted)
		}
	})
}

// renderManualDetail 显示登记内容，并在 GSC 可用时加载 7/14/28 天对比。
func (s *Shell) renderManualDetail(c *ui.Context, t *ui.Theme, site Site, event localdb.ChangeEvent) {
	var detail struct {
		Kind string `json:"kind"`
		Note string `json:"note"`
	}
	if err := json.Unmarshal([]byte(event.Detail), &detail); err == nil && detail.Note != "" {
		ui.Text(c, detail.Note).FontSize(13)
	}
	if s.dep.ChangeImpact == nil {
		emptyState(c, t, StatusDependencyMissing, "效果对比需要 GSC 数据",
			"未接入 GSC 数据源；这里不展示任何点击或展示数字。", nil)
		return
	}
	date := changeEventDate(event.DetectedAt)
	state := &s.siteDetail.changeReview
	key := fmt.Sprintf("%s\x00%s", date, event.RefID)
	impact, loaded := state.impacts[key]
	if !loaded {
		params, _ := json.Marshal(map[string]string{"site": site.Key, "date": date, "url": event.RefID})
		result, err := s.dep.ChangeImpact.ChangeImpact(context.Background(), site.Scope(), params)
		if err != nil || result.Status == contracts.StatusFailed {
			settingsNote(c, "效果对比读取失败："+friendlyErrText(err, result.Status), t.Warning)
			return
		}
		if result.Status == contracts.StatusDependencyMissing {
			emptyState(c, t, StatusDependencyMissing, "效果对比需要 GSC 数据",
				"GSC 凭据或数据源缺失；不展示估算数字。", nil)
			return
		}
		if err := json.Unmarshal(result.Data, &impact); err != nil {
			settingsNote(c, "效果对比数据无法解析。", t.Warning)
			return
		}
		state.impacts[key] = impact
	}
	for _, window := range impact.Windows {
		ui.Row(c).FillWidth().Gap(8).Wrap().Children(func() {
			ui.Text(c, fmt.Sprintf("%d 天后", window.Days)).FontSize(12).FontWeight(600).Width(72)
			ui.Text(c, fmt.Sprintf("%s → %s · %s → %s 次点击 · %s → %s CTR",
				rangeText(window.Before), rangeText(window.After),
				numText(window.Before.Clicks, window.Before.HasData), numText(window.After.Clicks, window.After.HasData),
				pctText(window.Before.CTR, window.Before.HasData), pctText(window.After.CTR, window.After.HasData))).FontSize(12)
			if !window.Complete {
				ui.Text(c, fmt.Sprintf("未满 %d 天", window.Days)).FontSize(11).TextColor(t.Warning)
			}
		})
	}
	if impact.Summary != "" {
		ui.Text(c, impact.Summary).FontSize(11).TextColor(t.TextMuted)
	}
}

// rangeText 显示原始日期范围，不替用户推断数据新鲜度。
func rangeText(metrics changeReviewMetrics) string {
	if !metrics.HasData {
		return metrics.Start + " 起（无数据）"
	}
	return fmt.Sprintf("%s..%s（%d 天）", metrics.Start, metrics.End, metrics.Days)
}

func numText(value float64, hasData bool) string {
	if !hasData {
		return "未采集"
	}
	return fmt.Sprintf("%.0f", value)
}

func pctText(value float64, hasData bool) string {
	if !hasData {
		return "未采集"
	}
	return fmt.Sprintf("%.1f%%", value)
}

func friendlyErrText(err error, status string) string {
	if err != nil {
		return err.Error()
	}
	return status
}

func changeEventDate(at int64) string {
	return time.Unix(at, 0).Format("2006-01-02")
}

func changeEventLabel(kind string) string {
	switch {
	case kind == "manual":
		return "登记改动"
	case kind == "drift:baseline":
		return "首轮基线（静默）"
	case strings.HasPrefix(kind, "drift:"):
		return "字段变化 · " + changeDriftLabel(strings.TrimPrefix(kind, "drift:"))
	default:
		return kind
	}
}

// changeReviewLabel / changeReviewValue 在展示标签与内部取值之间转换。
func changeReviewLabel(value string) string {
	for _, kind := range changeReviewKinds {
		if kind.value == value {
			return kind.label
		}
	}
	return changeReviewKinds[0].label
}

func changeReviewValue(label string) string {
	for _, kind := range changeReviewKinds {
		if kind.label == label {
			return kind.value
		}
	}
	return changeReviewKinds[0].value
}

// changeSeverityLabel 把内部严重度翻译成用户能懂的中文。
func changeSeverityLabel(severity string) string {
	switch severity {
	case "critical":
		return "紧急"
	case "high":
		return "高"
	case "medium":
		return "中"
	case "low":
		return "低"
	default:
		return orUnknown(severity)
	}
}

// changeDriftLabel 使用用户能懂的字段名，不暴露内部 kind 命名。
func changeDriftLabel(kind string) string {
	switch kind {
	case "title":
		return "标题"
	case "meta":
		return "摘要"
	case "canonical":
		return "canonical"
	case "robots":
		return "robots"
	case "sitemap":
		return "sitemap"
	case "h1":
		return "H1"
	default:
		return kind
	}
}

// changeDriftDetail 从 drift 事件的 JSON 详情渲染"旧 → 新"字段级对比与基线说明。
func changeDriftDetail(event localdb.ChangeEvent) string {
	if event.Kind == "drift:baseline" {
		return "首轮只记录基线，不把初始化当作改动。"
	}
	var change struct {
		Kind     string `json:"kind"`
		Severity string `json:"severity"`
		Before   string `json:"before"`
		After    string `json:"after"`
	}
	if err := json.Unmarshal([]byte(event.Detail), &change); err != nil {
		return event.Detail
	}
	before, after := change.Before, change.After
	if before == "" {
		before = "（空）"
	}
	if after == "" {
		after = "（空）"
	}
	return fmt.Sprintf("%s → %s · 严重度 %s", before, after, changeSeverityLabel(change.Severity))
}

// renderChangeReviewForm 复用模态层登记一条改动：只写本机 change_log，不发起任何网络请求。
func (s *Shell) renderChangeReviewForm(c *ui.Context, t *ui.Theme, site Site) {
	if !s.actionOpen(changeReviewAction) {
		return
	}
	state := &s.siteDetail.changeReview
	s.renderAction(c, actionSpec{ID: changeReviewAction, Title: "登记改动", CloseLabel: "取消"}, func() {
		ui.Text(c, "只记录你这次改动的事实；日期按 GSC 口径可能晚几天体现在数据里。").FontSize(12).TextColor(t.TextMuted)
		formField(c, t, "改动日期（YYYY-MM-DD）", func() {
			ui.TextInput(c, &state.formDate).FillWidth().Label("改动日期").Placeholder("2026-11-20")
		})
		formField(c, t, "页面 URL（留空表示全站）", func() {
			ui.TextInput(c, &state.formURL).FillWidth().Label("页面 URL").Placeholder("https://example.test/guide")
		})
		formField(c, t, "改动类型", func() {
			selected := changeReviewLabel(state.formKind)
			labels := make([]string, 0, len(changeReviewKinds))
			for _, kind := range changeReviewKinds {
				labels = append(labels, kind.label)
			}
			if ui.Select(c, &selected, labels).FillWidth().Label("改动类型").Changed() {
				state.formKind = changeReviewValue(selected)
			}
		})
		formField(c, t, "改了什么", func() {
			ui.TextInput(c, &state.formNote).FillWidth().Label("改了什么").Placeholder("把标题改成更具体的产品描述")
		})
		if state.formErr != "" {
			settingsNote(c, state.formErr, t.Warning)
		}
	}, func() {
		if primaryButton(c, "保存改动").Clicked() {
			state.formErr = ""
			date, err := time.Parse("2006-01-02", state.formDate)
			if err != nil {
				state.formErr = "改动日期必须写成 YYYY-MM-DD。"
				return
			}
			if strings.TrimSpace(state.formNote) == "" {
				state.formErr = "请填写改了什么。"
				return
			}
			if s.dep.OpenWorkspaceDB == nil {
				state.formErr = "本机改动记录库未接入，无法登记。"
				return
			}
			db, err := s.dep.OpenWorkspaceDB()
			if err != nil {
				state.formErr = "打开本机改动记录库失败：" + err.Error()
				return
			}
			detail, _ := json.Marshal(map[string]string{"kind": state.formKind, "note": strings.TrimSpace(state.formNote)})
			if err := localdb.AppendChange(db, site.Key, "manual", strings.TrimSpace(state.formURL),
				date.Unix(), string(detail)); err != nil {
				state.formErr = "写入本机改动记录失败：" + err.Error()
				return
			}
			s.closeAction()
			s.resetChangeReview()
			state.notice = "已登记改动：" + state.formDate
			c.Invalidate()
		}
	})
}
