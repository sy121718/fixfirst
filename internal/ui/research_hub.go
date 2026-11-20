package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/research"
	"mygo-seo/internal/researchdata"
)

const (
	researchBatchAction     = "research-batch"
	researchBatchViewAction = "research-batch-view"
	researchAdvancedAction  = "research-advanced"
	researchPlanAction      = "research-plan"
)

type researchBatchOutcome struct {
	Batch researchdata.Batch
	Err   string
}

type researchBatchOption struct {
	ID            string
	Label         string
	Description   string
	Action        researchdata.BatchAction
	NeedsKeywords bool
}

var researchBatchOptions = []researchBatchOption{
	{ID: "keyword_ideas", Label: "关键词建议", Description: "按方向或种子词扩展关键词，带搜索量、难度和意图。", Action: researchdata.BatchAction{Action: research.ActionKeywordIdeas}, NeedsKeywords: true},
	{ID: "keyword_metrics", Label: "关键词指标", Description: "精确查询一组关键词的搜索量、KD、CPC 和意图。", Action: researchdata.BatchAction{Action: research.ActionKeywordMetrics}, NeedsKeywords: true},
	{ID: "serp", Label: "SERP 结果", Description: "查看关键词的实际自然搜索排名。", Action: researchdata.BatchAction{Action: research.ActionSerp}, NeedsKeywords: true},
	{ID: "keyword_competitors", Label: "关键词竞品", Description: "从 SERP 反复出现的域名找竞品站点，不新增付费动作。", Action: researchdata.BatchAction{Action: research.ActionSerp, View: "keyword_competitors"}, NeedsKeywords: true},
	{ID: "ranked_keywords", Label: "网址已有的关键词", Description: "读取目标域名或页面当前已有的关键词、位置和流量估值。", Action: researchdata.BatchAction{Action: research.ActionRankedKeywords}},
	{ID: "competitors", Label: "竞品", Description: "读取与本站共享关键词的自然搜索竞品。", Action: researchdata.BatchAction{Action: research.ActionCompetitors}},
	{ID: "backlinks", Label: "外链域名", Description: "读取引用当前站点的域名与外链规模。", Action: researchdata.BatchAction{Action: research.ActionBacklinks}},
	{ID: "top_pages", Label: "热门页面", Description: "按自然搜索流量估值读取站点热门页面。", Action: researchdata.BatchAction{Action: research.ActionTopPages}},
	{ID: "pages_by_backlinks", Label: "反链页面", Description: "读取获得外链的页面与引用域名规模。", Action: researchdata.BatchAction{Action: research.ActionPagesByBacklinks}},
	{ID: "mentions", Label: "品牌提及", Description: "检索站外页面对目标域名的提及。", Action: researchdata.BatchAction{Action: research.ActionMentions}},
	{ID: "ai_answers", Label: "AI 回答", Description: "读取 Google AI 回答引用的页面；问题由关键词框提供。", Action: researchdata.BatchAction{Action: research.ActionAIAnswers}, NeedsKeywords: true},
	{ID: "serp_overlap", Label: "内容缺口", Description: "比较多个关键词的 SERP 重合；至少两个关键词。", Action: researchdata.BatchAction{Action: research.ActionSerpOverlap}, NeedsKeywords: true},
}

type researchPreset struct {
	ID          string
	Label       string
	Description string
	Actions     []string
}

var researchPresets = []researchPreset{
	{ID: "keyword-opportunities", Label: "关键词机会", Description: "按方向找关键词，再按同一批关键词发现竞品站点。", Actions: []string{"keyword_ideas", "keyword_competitors"}},
	{ID: "competitor-discovery", Label: "竞品与外链", Description: "先从关键词找竞品；再从结果选择竞品，跑关键词和外链。", Actions: []string{"keyword_competitors"}},
	{ID: "site-pages", Label: "页面与已有词", Description: "看已有词、热门页面和本站外链，建立现状基线。", Actions: []string{"ranked_keywords", "top_pages", "backlinks"}},
	{ID: "ai-visibility", Label: "AI 可见性", Description: "读取 AI 回答引用和品牌提及；问题/品牌词由输入框提供。", Actions: []string{"ai_answers", "mentions"}},
}

func researchBatchOptionByID(id string) (researchBatchOption, bool) {
	for _, option := range researchBatchOptions {
		if option.ID == id {
			return option, true
		}
	}
	return researchBatchOption{}, false
}

func researchPresetByID(id string) (researchPreset, bool) {
	for _, preset := range researchPresets {
		if preset.ID == id {
			return preset, true
		}
	}
	return researchPreset{}, false
}

// renderResearchHub 是站点研究标签与研究项目共用的动作台。
func (s *Shell) renderResearchHub(c *ui.Context, t *ui.Theme, site Site) {
	if s.dep.Research == nil {
		emptyState(c, t, StatusDependencyMissing, "研究数据未接入",
			"本机没有可用的研究数据来源。", nil)
		return
	}
	s.drainResearchBatch()
	status := s.dep.Research.Status()
	ui.Row(c).FillWidth().AlignItems(ui.Center).Wrap().Gap(8).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
			ui.Text(c, "研究动作台").FontSize(18).FontWeight(600)
			ui.Text(c, "当前研究对象："+site.Label).FontSize(13).TextColor(t.TextMuted)
		})
		if status.Configured {
			tintedBadge(c, "DataForSEO 已配置", t.Success)
		} else {
			tintedBadge(c, "DataForSEO 未配置", t.Warning)
		}
		if ui.Button(c, "AI 出方案").Label("让 AI 生成研究方案").Clicked() {
			s.research.planGoal = ""
			s.research.planErr = ""
			s.openAction(researchPlanAction)
		}
	})
	ui.Text(c, "先选一个方案或自定义动作；所有付费动作在一次确认后运行，查看历史和结果不产生费用。").
		FontSize(11).TextColor(t.TextMuted)
	if !status.Configured {
		settingsNote(c, "没有找到 DataForSEO 凭据，暂时不能运行；研究历史仍可浏览。", t.Warning)
	}
	if status.Embedding {
		settingsNote(c, "默认只归档本地特征向量；是否生成语义向量在运行前单独勾选。", t.TextMuted)
	}
	if notice := s.research.notice(site.Key); notice != "" {
		settingsNote(c, notice, t.TextMuted)
	}

	sectionHeading(c, t, "常用方案", fmt.Sprintf("%d 个", len(researchPresets)))
	ui.Grid(c).Columns(gridColumns(c, 2)).Gap(12).Children(func() {
		for _, preset := range researchPresets {
			preset := preset
			ui.Column(c).FillWidth().Gap(8).Padding(16).Radius(12).
				Background(cardColor(t)).Border(1, hairlineColor(t).Alpha(0.55)).
				Shadow(0, 1, 3, 0, cardShadow(t)).Children(func() {
				ui.Text(c, preset.Label).FontSize(14).FontWeight(600)
				ui.Text(c, preset.Description).FontSize(12).TextColor(t.TextMuted).MaxLines(3)
				ui.Text(c, "包含："+researchPresetActionsText(preset)).FontSize(10).TextColor(t.TextMuted).MaxLines(2)
				if ui.PrimaryButton(c, "选择 "+preset.Label).Label("选择方案 " + preset.Label).
					Disabled(!status.Configured || s.research.batchRunning).Clicked() {
					s.openResearchBatch(site, preset)
				}
			})
		}
		ui.Column(c).FillWidth().Gap(8).Padding(16).Radius(12).
			Background(subtleColor(t)).Border(1, hairlineColor(t).Alpha(0.55)).Children(func() {
			ui.Text(c, "自定义动作").FontSize(14).FontWeight(600)
			ui.Text(c, "自己勾选动作，共享目标、关键词、国家和设备；特殊参数的单项仍可从高级入口运行。").FontSize(12).TextColor(t.TextMuted).MaxLines(3)
			if ui.Button(c, "自定义动作").Label("自定义研究动作").Disabled(!status.Configured || s.research.batchRunning).Clicked() {
				s.openResearchBatchCustom(site)
			}
		})
	})
	ui.Row(c).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "需要 link_gap、索引检查等特殊参数？").FontSize(11).TextColor(t.TextMuted).Grow(1)
		if ui.Button(c, "高级单项").Label("打开高级单项研究").Clicked() {
			s.openAction(researchAdvancedAction)
		}
	})
	s.renderResearchRecentBatches(c, t, site)
	s.renderResearchBatchDrawer(c, t, site)
	s.renderResearchBatchViewDrawer(c, t, site)
	s.renderResearchAdvancedDrawer(c, t, site)
	s.renderResearchPlanDrawer(c, t, site)
	s.renderResearchRunDrawer(c, t, site, status)
	s.renderResearchResultDrawer(c, t, site)
	s.renderResearchHistoryDrawer(c, t, site)
}

func researchPresetActionsText(preset researchPreset) string {
	labels := make([]string, 0, len(preset.Actions))
	for _, id := range preset.Actions {
		if option, ok := researchBatchOptionByID(id); ok {
			labels = append(labels, option.Label)
		}
	}
	return strings.Join(labels, " + ")
}

func (s *Shell) openResearchBatch(site Site, preset researchPreset) {
	s.research.hubPreset = preset.ID
	s.research.batchTarget = researchdata.DefaultTarget(site.Key)
	s.research.batchKeywords = ""
	s.research.batchCompetitors = ""
	s.research.batchCountry = "us"
	s.research.batchDevice = research.DeviceDesktop
	s.research.batchDepth = ""
	s.research.batchLimit = ""
	s.research.batchConfirm = false
	s.research.batchSemantic = false
	s.research.batchErr = ""
	s.research.batchPlanJSON = ""
	s.research.batchPlanNote = ""
	s.research.batchResult = researchdata.Batch{}
	s.research.batchRunning = false
	s.research.batchExtra = nil
	s.research.batchChecks = make(map[string]*ui.CheckState, len(researchBatchOptions))
	for _, option := range researchBatchOptions {
		state := ui.CheckOff
		if slices.Contains(preset.Actions, option.ID) {
			state = ui.CheckOn
		}
		s.research.batchChecks[option.ID] = &state
	}
	s.openAction(researchBatchAction)
}

func (s *Shell) openResearchBatchCustom(site Site) {
	s.openResearchBatch(site, researchPreset{ID: "custom", Label: "自定义动作"})
}

func (s *Shell) ensureBatchChecks() {
	if s.research.batchChecks != nil {
		return
	}
	s.research.batchChecks = make(map[string]*ui.CheckState, len(researchBatchOptions))
	for _, option := range researchBatchOptions {
		state := ui.CheckOff
		s.research.batchChecks[option.ID] = &state
	}
}

func (s *Shell) selectedBatchOptions() []researchBatchOption {
	s.ensureBatchChecks()
	out := make([]researchBatchOption, 0)
	for _, option := range researchBatchOptions {
		if state, ok := s.research.batchChecks[option.ID]; ok && state != nil && *state == ui.CheckOn {
			out = append(out, option)
		}
	}
	return out
}

func (s *Shell) researchBatchDraft(site Site) researchdata.BatchDraft {
	depth, _ := strconv.Atoi(strings.TrimSpace(s.research.batchDepth))
	limit, _ := strconv.Atoi(strings.TrimSpace(s.research.batchLimit))
	selected := s.selectedBatchOptions()
	splitAction := ""
	for _, option := range selected {
		if option.Action.Action == research.ActionAIAnswers {
			splitAction = research.ActionAIAnswers
		}
	}
	keywords := splitDraftTerms(splitAction, s.research.batchKeywords)
	actions := make([]researchdata.BatchAction, 0)
	for _, option := range selected {
		action := option.Action
		if option.NeedsKeywords {
			action.Keywords = keywords
		}
		actions = append(actions, action)
	}
	actions = append(actions, s.research.batchExtra...)
	title := "研究方案"
	if preset, ok := researchPresetByID(s.research.hubPreset); ok && preset.ID != "custom" && preset.ID != "competitor-extra" {
		title = preset.Label
	}
	if s.research.hubPreset == "ai" {
		title = "AI 研究方案"
	}
	if s.research.hubPreset == "competitor-extra" {
		title = "竞品研究"
	}
	return researchdata.BatchDraft{
		Title: title, Target: strings.TrimSpace(s.research.batchTarget),
		Keywords: keywords, Country: s.research.batchCountry, Language: "",
		Device: s.research.batchDevice, Depth: depth, Limit: limit,
		Actions: actions, PlanJSON: s.research.batchPlanJSON, Confirmed: s.research.batchConfirm, Semantic: s.research.batchSemantic,
	}
}

func (s *Shell) renderResearchBatchDrawer(c *ui.Context, t *ui.Theme, site Site) {
	if !s.actionOpen(researchBatchAction) {
		return
	}
	s.ensureBatchChecks()
	status := s.dep.Research.Status()
	preset, _ := researchPresetByID(s.research.hubPreset)
	title := "运行研究动作"
	if preset.ID != "" && preset.ID != "custom" {
		title = "运行方案 · " + preset.Label
	}
	dirty := s.research.batchKeywords != "" || s.research.batchCompetitors != "" ||
		s.research.batchTarget != researchdata.DefaultTarget(site.Key)
	var preview researchdata.BatchPreview
	var previewErr error
	s.renderAction(c, actionSpec{ID: researchBatchAction, Title: title, Drawer: true, Dirty: dirty}, func() {
		ui.Text(c, "一次确认运行选中的动作；每项仍独立落库、独立计费，单项失败不会自动重试。").FontSize(13).TextColor(t.TextMuted)
		if s.research.batchPlanNote != "" {
			settingsNote(c, "AI 方案："+s.research.batchPlanNote, t.TextMuted)
		}
		formField(c, t, "研究对象域名或页面", func() {
			ui.TextInput(c, &s.research.batchTarget).FillWidth().
				Placeholder(researchdata.DefaultTarget(site.Key)).Label("研究对象")
		})
		formField(c, t, "方向、种子词或问题（每行一个）", func() {
			ui.TextArea(c, &s.research.batchKeywords).FillWidth().Height(88).FontSize(14).
				Placeholder("例如：crm for small business").Label("研究方向或关键词")
		})
		settingsNote(c, "关键词类动作共用这里的内容；AI 回答动作把每行当作一个问题。", t.TextMuted)
		sectionHeading(c, t, "选择动作", fmt.Sprintf("%d 个", len(s.selectedBatchOptions())))
		ui.Column(c).FillWidth().Gap(5).Children(func() {
			for _, option := range researchBatchOptions {
				option := option
				state := s.research.batchChecks[option.ID]
				if ui.CheckboxState(c, state, option.Label).Changed() {
					// CheckState 已由控件更新；这里只保留顺序语义。
				}
				ui.Text(c, option.Description).FontSize(10).TextColor(t.TextMuted).MaxLines(2)
			}
		})
		ui.Row(c).FillWidth().Wrap().Gap(12).Children(func() {
			ui.Column(c).Grow(1).MinWidth(140).Gap(4).Children(func() {
				ui.Text(c, "国家/地区").FontSize(13).FontWeight(600)
				labels := make([]string, len(researchCountryOptions))
				for i, option := range researchCountryOptions {
					labels[i] = option.Label
				}
				selected := researchCountryLabel(s.research.batchCountry)
				if ui.Select(c, &selected, labels).Label("批次国家").Changed() {
					s.research.batchCountry = researchCountryCode(selected)
				}
			})
			ui.Column(c).Grow(1).MinWidth(100).Gap(4).Children(func() {
				ui.Text(c, "设备").FontSize(13).FontWeight(600)
				labels := []string{"桌面", "移动"}
				selected := "桌面"
				if s.research.batchDevice == research.DeviceMobile {
					selected = "移动"
				}
				if ui.Select(c, &selected, labels).Label("批次设备").Changed() {
					if selected == "移动" {
						s.research.batchDevice = research.DeviceMobile
					} else {
						s.research.batchDevice = research.DeviceDesktop
					}
				}
			})
		})
		ui.Row(c).FillWidth().Wrap().Gap(12).Children(func() {
			ui.Column(c).Grow(1).MinWidth(100).Gap(4).Children(func() {
				ui.Text(c, "深度（可选）").FontSize(13).FontWeight(600)
				ui.TextInput(c, &s.research.batchDepth).FillWidth().Placeholder("默认 20").Label("批次深度")
			})
			ui.Column(c).Grow(1).MinWidth(100).Gap(4).Children(func() {
				ui.Text(c, "返回上限（可选）").FontSize(13).FontWeight(600)
				ui.TextInput(c, &s.research.batchLimit).FillWidth().Placeholder("默认 100").Label("批次返回上限")
			})
		})
		draft := s.researchBatchDraft(site)
		preview, previewErr = s.dep.Research.PrepareBatch(site, draft)
		if previewErr != nil {
			ui.Text(c, "还不能运行："+previewErr.Error()).FontSize(12).TextColor(t.Danger)
		} else if len(preview.Items) > 0 {
			ui.Column(c).FillWidth().Gap(4).Padding(10, 12).Radius(8).Background(subtleColor(t)).Children(func() {
				sectionHeading(c, t, "本次确认", "")
				metaRow(c, t, "目标", draft.Target, ui.Color{})
				metaRow(c, t, "动作", fmt.Sprintf("%d 个", len(preview.Items)), ui.Color{})
				for _, item := range preview.Items {
					line := item.Label
					if item.Estimate != "" {
						line += " · " + item.Estimate + " USD（估）"
					}
					if item.Problem != "" {
						line += " · " + item.Problem
					}
					ui.Text(c, line).FontSize(11).TextColor(func() ui.Color {
						if item.Problem != "" {
							return t.Danger
						}
						return t.TextMuted
					}())
				}
				metaRow(c, t, "预估合计", researchEstimateLabel(preview.Estimate), ui.Color{})
				for _, note := range preview.Notes {
					settingsNote(c, note, t.TextMuted)
				}
			})
		}
		if status.Embedding {
			ui.Checkbox(c, &s.research.batchSemantic, "同时生成语义向量（会把研究摘要发送到 embedding 服务）")
		}
		if status.Configured {
			ui.Checkbox(c, &s.research.batchConfirm, "我确认本次运行会产生 DataForSEO 费用")
		} else {
			settingsNote(c, "DataForSEO 未配置，暂时不能运行。", t.Warning)
		}
		if s.research.batchRunning {
			ui.Text(c, "正在运行，已完成的动作会显示在下面。").FontSize(12).TextColor(t.Accent)
			for _, run := range s.batchProgressSnapshot() {
				ui.Text(c, fmt.Sprintf("%s · %s · %s", run.Action, researchStatusLabel(run.Status), researchCostLabel(run))).
					FontSize(11).TextColor(t.TextMuted)
			}
		}
		if s.research.batchErr != "" {
			settingsNote(c, "批次错误："+s.research.batchErr, t.Danger)
		}
		if s.research.batchResult.ID != "" {
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				ui.Text(c, "最近批次："+researchBatchStatusLabel(s.research.batchResult.Status)).FontSize(12).TextColor(t.TextMuted).Grow(1)
				if ui.Button(c, "查看批次结果").Label("查看最近研究批次").Clicked() {
					s.openResearchBatchView(site, s.research.batchResult)
				}
			})
		}
	}, func() {
		disabled := !status.Configured || previewErr != nil || !s.research.batchConfirm ||
			s.research.batchRunning || preview.Problems() > 0 || len(preview.Items) == 0
		label := fmt.Sprintf("确认付费并运行 %d 项", len(preview.Items))
		if ui.PrimaryButton(c, label).Disabled(disabled).Clicked() {
			s.startResearchBatch(c, site)
		}
	})
}

func (s *Shell) batchProgressSnapshot() []researchdata.Run {
	s.research.batchMu.Lock()
	defer s.research.batchMu.Unlock()
	return append([]researchdata.Run(nil), s.research.batchRuns...)
}

func (s *Shell) startResearchBatch(c *ui.Context, site Site) {
	if s.dep.Research == nil || !s.research.batchConfirm || s.research.batchRunning {
		return
	}
	draft := s.researchBatchDraft(site)
	draft.Confirmed = true
	if _, err := s.dep.Research.PrepareBatch(site, draft); err != nil {
		s.research.batchErr = err.Error()
		return
	}
	s.research.batchRunning = true
	s.research.batchErr = ""
	s.research.batchPlanJSON = ""
	s.research.batchPlanNote = ""
	s.research.batchResult = researchdata.Batch{}
	s.research.batchMu.Lock()
	s.research.batchRuns = nil
	s.research.batchMu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		defer cancel()
		batch, err := s.dep.Research.RunBatch(ctx, site, draft, func(run researchdata.Run) {
			s.research.batchMu.Lock()
			s.research.batchRuns = append(s.research.batchRuns, run)
			s.research.batchMu.Unlock()
			c.Invalidate()
		})
		outcome := researchBatchOutcome{Batch: batch}
		if err != nil {
			outcome.Err = err.Error()
		}
		s.research.batchResults <- outcome
		c.Invalidate()
	}()
}

// drainResearchBatch 只在界面线程应用批次完成结果，避免跨 goroutine 写界面状态。
func (s *Shell) drainResearchBatch() {
	select {
	case outcome := <-s.research.batchResults:
		s.research.batchRunning = false
		s.research.batchResult = outcome.Batch
		s.research.batchErr = outcome.Err
		s.research.invalidateLatest()
		s.research.batches = nil
		s.research.archives = nil
		s.research.archivesSite = ""
	default:
	}
}

func (s *Shell) renderResearchRecentBatches(c *ui.Context, t *ui.Theme, site Site) {
	if s.research.batches == nil {
		batches, err := s.dep.Research.Batches(site, 6)
		if err != nil {
			settingsNote(c, "读取研究批次失败："+err.Error(), t.Warning)
		} else {
			s.research.batches = batches
		}
	}
	sectionHeading(c, t, "最近研究批次", fmt.Sprintf("%d 个", len(s.research.batches)))
	if len(s.research.batches) == 0 {
		ui.Text(c, "还没有研究批次。选一个方案开始，或在自定义动作中自己勾选。").FontSize(12).TextColor(t.TextMuted)
		return
	}
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		for _, batch := range s.research.batches {
			batch := batch
			ui.Row(c).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Padding(7, 8).Radius(8).
				Background(subtleColor(t)).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, batch.Title).FontSize(13).FontWeight(600).SingleLine()
					ui.Text(c, fmt.Sprintf("%s · %d 项 · %s", researchBatchStatusLabel(batch.Status), len(batch.Actions()), researchBatchCostLabel(batch))).
						FontSize(10).TextColor(t.TextMuted).SingleLine()
				})
				if ui.Button(c, "查看批次").Label("查看批次 " + batch.ID).Clicked() {
					s.openResearchBatchView(site, batch)
				}
			})
		}
	})
}

func (s *Shell) openResearchBatchView(site Site, batch researchdata.Batch) {
	if batch.ID == "" {
		return
	}
	s.research.batchView = batch
	s.research.batchViewRuns = nil
	s.research.batchViewLoaded = ""
	s.openAction(researchBatchViewAction)
}

func (s *Shell) renderResearchBatchViewDrawer(c *ui.Context, t *ui.Theme, site Site) {
	if !s.actionOpen(researchBatchViewAction) {
		return
	}
	batch := s.research.batchView
	if batch.ID == "" || batch.SiteKey != site.Key || batch.WorkspaceID != site.WorkspaceID {
		s.closeAction()
		return
	}
	if s.research.batchViewLoaded != batch.ID {
		if fresh, err := s.dep.Research.Batch(site, batch.ID); err == nil {
			batch = fresh
			s.research.batchView = fresh
		}
		if runs, err := s.dep.Research.RunsByBatch(site, batch.ID); err == nil {
			s.research.batchViewRuns = runs
			s.research.batchViewLoaded = batch.ID
		}
	}
	s.renderAction(c, actionSpec{ID: researchBatchViewAction, Title: "研究批次 · " + batch.Title, Drawer: true, CloseLabel: "关闭"}, func() {
		ui.Row(c).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
			tintedBadge(c, researchBatchStatusLabel(batch.Status), researchBatchStatusColor(t, batch.Status))
			ui.Text(c, researchdata.TimeLabel(batch.CreatedAt)).FontSize(11).TextColor(t.TextMuted)
		})
		metaRow(c, t, "动作数", fmt.Sprintf("%d 项", len(batch.Actions())), ui.Color{})
		metaRow(c, t, "预估费用", researchEstimateLabel(batch.CostEstimated), ui.Color{})
		metaRow(c, t, "实际费用", researchBatchCostLabel(batch), ui.Color{})
		if batch.PlanJSON != "" && batch.PlanJSON != "{}" {
			var plan struct {
				Rationale string `json:"rationale"`
			}
			if json.Unmarshal([]byte(batch.PlanJSON), &plan) == nil && plan.Rationale != "" {
				settingsNote(c, "方案理由："+plan.Rationale, t.TextMuted)
			}
		}
		if batch.Note != "" {
			settingsNote(c, batch.Note, t.TextMuted)
		}
		sectionHeading(c, t, "动作结果", fmt.Sprintf("%d 个", len(s.research.batchViewRuns)))
		if len(s.research.batchViewRuns) == 0 {
			ui.Text(c, "这个批次还没有可见结果。").FontSize(12).TextColor(t.TextMuted)
		}
		for _, run := range s.research.batchViewRuns {
			run := run
			view, _ := researchdata.View(run.Action)
			label := view.Label
			if run.View == "keyword_competitors" {
				label = "关键词竞品"
			}
			ui.Row(c).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Padding(7, 8).Radius(8).
				Background(subtleColor(t)).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, label+" · "+run.Target).FontSize(12).FontWeight(600).SingleLine()
					ui.Text(c, researchStatusLabel(run.Status)+" · "+fmt.Sprintf("%d 行", run.RowsCount)+" · "+researchCostLabel(run)).
						FontSize(10).TextColor(t.TextMuted).SingleLine()
				})
				if ui.Button(c, "查看结果").Label("查看 " + run.ID + " 的结果").Disabled(run.ID == "").Clicked() {
					s.openResearchResult(site, run)
				}
			})
		}
	}, func() {})
}

func (s *Shell) renderResearchAdvancedDrawer(c *ui.Context, t *ui.Theme, site Site) {
	if !s.actionOpen(researchAdvancedAction) {
		return
	}
	s.renderAction(c, actionSpec{ID: researchAdvancedAction, Title: "高级单项研究", Drawer: true, CloseLabel: "关闭"}, func() {
		ui.Text(c, "需要 link_gap、索引检查等特殊参数时使用；每项仍单独确认费用。").FontSize(12).TextColor(t.TextMuted)
		ui.Column(c).FillWidth().Gap(5).Children(func() {
			for _, view := range researchdata.Views() {
				view := view
				ui.Row(c).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Text(c, view.Label).FontSize(13).FontWeight(600)
						ui.Text(c, view.Description).FontSize(10).TextColor(t.TextMuted).MaxLines(2)
					})
					if ui.Button(c, "打开 "+view.Label).Label("打开单项 " + view.Label).Clicked() {
						s.closeAction()
						s.openResearchRun(site, view.Action)
					}
				})
			}
		})
	}, func() {})
}

func researchBatchStatusLabel(status string) string {
	switch status {
	case researchdata.BatchStatusRunning:
		return "运行中"
	case researchdata.BatchStatusComplete:
		return "完成"
	case researchdata.BatchStatusPartial:
		return "部分完成"
	case researchdata.BatchStatusFailed:
		return "失败"
	case researchdata.BatchStatusUnknown:
		return "结果未知"
	default:
		return orUnknown(status)
	}
}

func researchBatchStatusColor(t *ui.Theme, status string) ui.Color {
	switch status {
	case researchdata.BatchStatusComplete:
		return t.Success
	case researchdata.BatchStatusPartial, researchdata.BatchStatusUnknown:
		return t.Warning
	case researchdata.BatchStatusFailed:
		return t.Danger
	default:
		return t.Accent
	}
}

func researchBatchCostLabel(batch researchdata.Batch) string {
	if batch.CostActual != "" {
		return batch.CostActual + " " + batch.CostCurrency + "（实际）"
	}
	if batch.CostEstimated != "" {
		return batch.CostEstimated + " " + batch.CostCurrency + "（估）"
	}
	return "未提供"
}

// openCompetitorBatch 从竞品结果带入显式外部竞品动作；用户仍需确认费用。
func (s *Shell) openCompetitorBatch(site Site, domains []string, kind string) {
	s.openResearchBatch(site, researchPreset{ID: "competitor-extra", Label: "竞品研究"})
	extra := make([]researchdata.BatchAction, 0, len(domains))
	for _, domain := range domains {
		switch kind {
		case "keywords":
			extra = append(extra, researchdata.BatchAction{
				Action: research.ActionRankedKeywords, Target: domain, External: true, View: "competitor_keywords",
			})
		case "backlinks":
			extra = append(extra, researchdata.BatchAction{
				Action: research.ActionBacklinks, Target: domain, External: true, View: "competitor_backlinks",
			})
		}
	}
	s.research.batchExtra = extra
	s.research.batchTarget = researchdata.DefaultTarget(site.Key)
}

// openKeywordCompetitorBatch 把关键词建议结果带入关键词竞品方案。
func (s *Shell) openKeywordCompetitorBatch(site Site, keywords []string) {
	s.openResearchBatch(site, researchPreset{ID: "keyword-competitors-from-ideas", Label: "关键词竞品", Actions: []string{"keyword_competitors"}})
	s.research.batchKeywords = strings.Join(keywords, "\n")
	s.research.batchTarget = researchdata.DefaultTarget(site.Key)
}

func topCompetitorDomains(rows []researchdata.Row, targetDomain string, limit int) []string {
	competitors := researchdata.KeywordCompetitors(rows, targetDomain)
	if limit <= 0 || limit > len(competitors) {
		limit = len(competitors)
	}
	out := make([]string, 0, limit)
	for _, item := range competitors[:limit] {
		out = append(out, item.Domain)
	}
	return out
}

func topKeywordIdeas(rows []researchdata.Row, limit int) []string {
	seen := make(map[string]bool)
	out := make([]string, 0, limit)
	for _, row := range rows {
		keyword := strings.TrimSpace(row.Keyword)
		if keyword == "" || seen[strings.ToLower(keyword)] {
			continue
		}
		seen[strings.ToLower(keyword)] = true
		out = append(out, keyword)
		if len(out) >= limit {
			break
		}
	}
	return out
}
