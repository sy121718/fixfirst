package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/research"
	"mygo-seo/internal/researchdata"
)

const (
	researchRunDrawer     = "research-run"
	researchResultDrawer  = "research-result"
	researchHistoryDrawer = "research-history"
	researchPageSize      = 20
)

var researchCountryOptions = []struct{ Code, Label string }{
	{"us", "美国"}, {"cn", "中国"}, {"gb", "英国"}, {"de", "德国"}, {"jp", "日本"},
	{"fr", "法国"}, {"es", "西班牙"}, {"br", "巴西"}, {"in", "印度"}, {"au", "澳大利亚"},
}

// renderResearchCenter 绘制分析中心的研究数据页；浏览不产生费用。
func (s *Shell) renderResearchCenter(c *ui.Context, t *ui.Theme, site Site) {
	if s.dep.Research == nil {
		emptyState(c, t, StatusDependencyMissing, "研究数据未接入",
			"本机没有可用的研究数据来源。", nil)
		return
	}
	status := s.dep.Research.Status()
	ui.Row(c).FillWidth().AlignItems(ui.Center).Wrap().Gap(8).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
			ui.Text(c, "研究数据").FontSize(18).FontWeight(600)
			ui.Text(c, "当前站点："+site.Label+" · DataForSEO").FontSize(13).TextColor(t.TextMuted)
		})
		if status.Configured {
			tintedBadge(c, "DataForSEO 已配置", t.Success)
		} else {
			tintedBadge(c, "DataForSEO 未配置", t.Warning)
		}
	})
	ui.Text(c, "浏览历史、结果和对比不产生费用；只有勾选费用确认并运行才会调用 DataForSEO。对比是两次运行快照之间的变化，不是按日期汇总的指标。").
		FontSize(11).TextColor(t.TextMuted)
	if !status.Configured {
		uiCard(c, t, func() {
			sectionHeading(c, t, "DataForSEO 凭据未找到", "")
			path := status.Path
			if path == "" {
				path = "config.local.json"
			}
			ui.Text(c, "把 config.local.json 放到 "+path+"，或用 MYGO_SEO_CONFIG 指向该文件；凭据只保存在本机，不进入界面、日志或研究数据。").
				FontSize(13).TextColor(t.TextMuted)
			if status.Error != "" {
				settingsNote(c, status.Error, t.TextMuted)
			}
		})
	}
	if status.Embedding {
		settingsNote(c, "已配置 embedding：研究摘要默认只写本地特征向量；运行前勾选后才会发送摘要生成语义向量。", t.Warning)
	} else {
		settingsNote(c, "未配置 embedding：研究摘要只写入「SEO 研究数据」库并生成本地特征向量，能按关键词与本地特征检索，但不会发送给模型。", t.TextMuted)
	}
	if notice := s.research.notice(site.Key); notice != "" {
		settingsNote(c, notice, t.TextMuted)
	}
	latest := s.researchLatest(site)
	for _, group := range researchdata.Groups() {
		views := make([]researchdata.ActionView, 0)
		for _, view := range researchdata.Views() {
			if view.Group == group {
				views = append(views, view)
			}
		}
		if len(views) == 0 {
			continue
		}
		sectionHeading(c, t, group, fmt.Sprintf("%d 项", len(views)))
		ui.Grid(c).Columns(gridColumns(c, 2)).Gap(12).Children(func() {
			for _, view := range views {
				s.renderResearchCard(c, t, site, view, latest[view.Action], status)
			}
		})
	}
	s.renderResearchRunDrawer(c, t, site, status)
	s.renderResearchResultDrawer(c, t, site)
	s.renderResearchHistoryDrawer(c, t, site)
}

func (s *Shell) renderResearchCard(c *ui.Context, t *ui.Theme, site Site, view researchdata.ActionView, latest researchdata.Run, status ResearchStatus) {
	spec, _ := research.Spec(view.Action)
	running := s.research.isRunning(site, view.Action)
	ui.Column(c).FillWidth().Gap(8).Padding(16).Radius(12).
		Background(cardColor(t)).Border(1, hairlineColor(t).Alpha(0.55)).
		Shadow(0, 1, 3, 0, cardShadow(t)).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, view.Label).FontSize(14).FontWeight(600).Grow(1).MinWidth(0).SingleLine()
			switch {
			case running:
				tintedBadge(c, "运行中", t.Accent)
			case latest.ID != "":
				tintedBadge(c, researchStatusLabel(latest.Status), researchStatusColor(t, latest.Status))
			}
		})
		ui.Text(c, view.Description).FontSize(12).TextColor(t.TextMuted).MaxLines(3)
		if latest.ID != "" {
			ui.Text(c, fmt.Sprintf("最近：%s · %d 行 · %s", researchdata.TimeLabel(latest.StartedAt), latest.RowsCount, researchCostLabel(latest))).
				FontSize(11).TextColor(t.TextMuted)
			if latest.KBStatus != "" {
				ui.Text(c, "知识库："+researchKBLabel(latest.KBStatus)).FontSize(11).TextColor(t.TextMuted)
			}
		} else {
			ui.Text(c, "还没有运行记录").FontSize(11).TextColor(t.TextMuted)
		}
		if spec.IsURL {
			ui.Text(c, "需要页面 URL").FontSize(10).TextColor(t.TextMuted)
		}
		ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
			label := "查看结果"
			if latest.ID != "" && latest.Status == researchdata.StatusPending {
				label = "查看进度"
			}
			if ui.Button(c, label).Label(label + " " + view.Label).Disabled(latest.ID == "").Clicked() {
				s.openResearchResult(site, latest)
			}
			if ui.PrimaryButton(c, "运行（付费）").Label("运行 " + view.Label).Disabled(!status.Configured || running).Clicked() {
				s.openResearchRun(site, view.Action)
			}
			if ui.Button(c, "历史与对比").Label("历史与对比 " + view.Label).Clicked() {
				s.openResearchHistory(site, view.Action)
			}
		})
	})
}

func (s *Shell) researchLatest(site Site) map[string]researchdata.Run {
	if s.dep.Research == nil {
		return map[string]researchdata.Run{}
	}
	if cached, ok := s.research.cachedLatest(site); ok {
		return cached
	}
	runs, err := s.dep.Research.Recent(site)
	if err != nil {
		s.research.setNotice(site.Key, "读取研究记录失败："+err.Error())
		return map[string]researchdata.Run{}
	}
	latest := make(map[string]researchdata.Run)
	for _, run := range runs {
		if _, exists := latest[run.Action]; !exists {
			latest[run.Action] = run
		}
	}
	s.research.storeLatest(site, latest)
	return latest
}

func (s *Shell) openResearchRun(site Site, action string) {
	spec, ok := research.Spec(action)
	if !ok {
		return
	}
	s.research.action = action
	s.research.keywords = ""
	s.research.target = researchTargetDefault(site, spec)
	s.research.scopeMode = ""
	s.research.competitors = ""
	s.research.country = "us"
	s.research.device = "desktop"
	s.research.depth = ""
	s.research.limit = ""
	s.research.confirm = false
	s.research.semantic = false
	s.openAction(researchRunDrawer)
}

func (s *Shell) openResearchResult(site Site, run researchdata.Run) {
	if run.ID == "" || run.SiteKey != site.Key || run.WorkspaceID != site.WorkspaceID {
		return
	}
	s.research.resultRun = run
	s.research.rows = nil
	s.research.tasks = nil
	s.research.loadedRunID = ""
	s.research.rowPage = 0
	s.openAction(researchResultDrawer)
}

func (s *Shell) openResearchHistory(site Site, action string) {
	s.research.historyAction = action
	s.research.since = 0
	s.research.compareA, s.research.compareB = "", ""
	s.research.diff = nil
	s.research.historyKey = ""
	s.research.runs = nil
	s.openAction(researchHistoryDrawer)
}

func (s *Shell) renderResearchRunDrawer(c *ui.Context, t *ui.Theme, site Site, status ResearchStatus) {
	if !s.actionOpen(researchRunDrawer) {
		s.research.confirm = false
		return
	}
	view, ok := researchdata.View(s.research.action)
	spec, specOK := research.Spec(s.research.action)
	if !ok || !specOK {
		s.closeAction()
		return
	}
	dirty := s.researchDraftDirty(site, spec)
	var preview researchdata.Preview
	var previewErr error
	s.renderAction(c, actionSpec{ID: researchRunDrawer, Title: "运行研究 · " + view.Label, Drawer: true, Dirty: dirty}, func() {
		ui.Text(c, view.Description).FontSize(13).TextColor(t.TextMuted)
		if spec.NeedsTarget || spec.IsURL {
			formField(c, t, "目标域名或页面", func() {
				ui.TextInput(c, &s.research.target).FillWidth().
					Placeholder(researchTargetDefault(site, spec)).Label("研究目标")
			})
		} else {
			metaRow(c, t, "站点范围", site.Key, t.TextMuted)
		}
		if spec.NeedsKeywords {
			formField(c, t, researchKeywordLabel(s.research.action, spec), func() {
				ui.TextArea(c, &s.research.keywords).FillWidth().Height(96).FontSize(14).
					Placeholder(researchKeywordPlaceholder(s.research.action)).Label("关键词或问题")
			})
		}
		if s.research.action == research.ActionLinkGap {
			formField(c, t, "竞品域名（2-5 个，每行一个）", func() {
				ui.TextArea(c, &s.research.competitors).FillWidth().Height(80).FontSize(14).
					Placeholder("competitor-a.com").Label("竞品域名")
			})
		}
		if spec.NeedsTarget || spec.IsURL {
			formField(c, t, "目标范围", func() {
				labels := []string{"自动", "域名", "URL 前缀", "URL 精确"}
				selected := researchScopeLabel(s.research.scopeMode)
				if ui.Select(c, &selected, labels).Label("目标范围").Changed() {
					s.research.scopeMode = researchScopeValue(selected)
				}
			})
		}
		ui.Row(c).FillWidth().Wrap().Gap(12).Children(func() {
			ui.Column(c).Grow(1).MinWidth(140).Gap(4).Children(func() {
				ui.Text(c, "国家/地区").FontSize(13).FontWeight(600)
				labels := make([]string, len(researchCountryOptions))
				for i, option := range researchCountryOptions {
					labels[i] = option.Label
				}
				selected := researchCountryLabel(s.research.country)
				if ui.Select(c, &selected, labels).Label("国家/地区").Changed() {
					s.research.country = researchCountryCode(selected)
				}
			})
			if spec.Device {
				ui.Column(c).Grow(1).MinWidth(100).Gap(4).Children(func() {
					ui.Text(c, "设备").FontSize(13).FontWeight(600)
					labels := []string{"桌面", "移动"}
					selected := "桌面"
					if s.research.device == research.DeviceMobile {
						selected = "移动"
					}
					if ui.Select(c, &selected, labels).Label("设备").Changed() {
						if selected == "移动" {
							s.research.device = research.DeviceMobile
						} else {
							s.research.device = research.DeviceDesktop
						}
					}
				})
			}
		})
		ui.Row(c).FillWidth().Wrap().Gap(12).Children(func() {
			ui.Column(c).Grow(1).MinWidth(100).Gap(4).Children(func() {
				ui.Text(c, "深度（可选）").FontSize(13).FontWeight(600)
				ui.TextInput(c, &s.research.depth).FillWidth().Placeholder("默认 20").Label("深度")
			})
			ui.Column(c).Grow(1).MinWidth(100).Gap(4).Children(func() {
				ui.Text(c, "返回上限（可选）").FontSize(13).FontWeight(600)
				ui.TextInput(c, &s.research.limit).FillWidth().Placeholder("默认 100").Label("返回上限")
			})
		})
		if !s.researchInputsValid() {
			ui.Text(c, "深度和返回上限只能填正整数，留空使用默认值。").FontSize(12).TextColor(t.Danger)
		}
		preview, previewErr = s.dep.Research.Prepare(site, s.researchDraft())
		if previewErr != nil {
			ui.Text(c, "还不能运行："+previewErr.Error()).FontSize(12).TextColor(t.Danger)
		} else {
			ui.Column(c).FillWidth().Gap(4).Padding(10, 12).Radius(8).Background(subtleColor(t)).Children(func() {
				sectionHeading(c, t, "本次确认", "")
				metaRow(c, t, "目标", preview.Target, ui.Color{})
				metaRow(c, t, "地区 / 语言", preview.Country+" / "+preview.Language, ui.Color{})
				if preview.Device != "" {
					metaRow(c, t, "设备", researchDeviceLabel(preview.Device), ui.Color{})
				}
				if len(preview.Keywords) > 0 {
					metaRow(c, t, "关键词/问题", fmt.Sprintf("%d 个", len(preview.Keywords)), ui.Color{})
				}
				if len(preview.Competitors) > 0 {
					metaRow(c, t, "竞品", strings.Join(preview.Competitors, "、"), ui.Color{})
				}
				metaRow(c, t, "深度 / 上限", fmt.Sprintf("%d / %d", preview.Depth, preview.Limit), ui.Color{})
				metaRow(c, t, "预估费用", researchEstimateLabel(preview.Estimate), ui.Color{})
				for _, note := range preview.Notes {
					settingsNote(c, note, t.TextMuted)
				}
			})
		}
		if status.Embedding {
			ui.Checkbox(c, &s.research.semantic, "同时生成语义向量（会把研究摘要发送到 embedding 服务）")
		}
		if status.Configured {
			ui.Checkbox(c, &s.research.confirm, "我确认本次运行会产生 DataForSEO 费用")
		} else {
			settingsNote(c, "DataForSEO 未配置，暂时不能运行；历史与已有结果仍可浏览。", t.Warning)
		}
	}, func() {
		disabled := !status.Configured || previewErr != nil || !s.research.confirm || !s.researchInputsValid() ||
			s.research.isRunning(site, s.research.action)
		if ui.PrimaryButton(c, "确认付费并运行").Disabled(disabled).Clicked() {
			s.startResearchRun(c, site)
		}
	})
}

func (s *Shell) startResearchRun(c *ui.Context, site Site) {
	if s.dep.Research == nil || !s.research.confirm {
		return
	}
	draft := s.researchDraft()
	status := s.dep.Research.Status()
	if !status.Configured {
		s.research.setNotice(site.Key, "DataForSEO 未配置，未发起运行")
		return
	}
	if _, err := s.dep.Research.Prepare(site, draft); err != nil {
		s.research.setNotice(site.Key, "未发起运行："+err.Error())
		return
	}
	s.research.confirm = false
	s.research.setRunning(site, draft.Action, true)
	s.research.invalidateLatest()
	s.research.archives = nil
	s.research.archivesSite = ""
	s.research.setNotice(site.Key, "已发起付费研究，完成后会显示结果与费用")
	s.closeAction()
	view, _ := researchdata.View(draft.Action)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
		defer cancel()
		run, err := s.dep.Research.Run(ctx, site, draft)
		s.research.setRunning(site, draft.Action, false)
		s.research.invalidateLatest()
		if run.ID != "" {
			s.research.requestReload(run.ID)
		}
		s.research.setNotice(site.Key, researchRunNotice(view.Label, run, err))
		c.Invalidate()
	}()
}

func (s *Shell) renderResearchResultDrawer(c *ui.Context, t *ui.Theme, site Site) {
	if !s.actionOpen(researchResultDrawer) {
		return
	}
	run := s.research.resultRun
	if run.ID == "" || run.SiteKey != site.Key || run.WorkspaceID != site.WorkspaceID {
		s.closeAction()
		return
	}
	s.ensureResearchResult(site)
	run = s.research.resultRun
	view, _ := researchdata.View(run.Action)
	resumable := researchdata.HasResumableTasks(s.research.tasks)
	continuing := s.research.isRunning(site, run.Action+"#continue")
	archiving := s.research.isRunning(site, run.Action+"#archive")
	s.renderAction(c, actionSpec{ID: researchResultDrawer, Title: "研究结果 · " + view.Label, Drawer: true, CloseLabel: "关闭"}, func() {
		ui.Row(c).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
			tintedBadge(c, researchStatusLabel(run.Status), researchStatusColor(t, run.Status))
			ui.Text(c, researchdata.TimeLabel(run.StartedAt)).FontSize(12).TextColor(t.TextMuted)
			if run.Partial {
				tintedBadge(c, "部分数据", t.Warning)
			}
		})
		metaRow(c, t, "目标", run.Target, ui.Color{})
		params := researchRunRequest(run)
		if len(params.Keywords) > 0 {
			field := "关键词"
			if run.Action == research.ActionAIAnswers {
				field = "问题"
			}
			metaRow(c, t, field, researchListText(params.Keywords), ui.Color{})
		}
		if len(params.Competitors) > 0 {
			metaRow(c, t, "竞品", researchListText(params.Competitors), ui.Color{})
		}
		if run.ScopeMode != "" {
			metaRow(c, t, "范围", run.ScopeMode, ui.Color{})
		}
		metaRow(c, t, "地区 / 语言 / 设备", strings.Trim(strings.Join([]string{run.Country, run.Language, researchDeviceLabel(run.Device)}, " / "), " /"), ui.Color{})
		metaRow(c, t, "深度 / 上限", fmt.Sprintf("%d / %d", run.Depth, run.Limit), ui.Color{})
		metaRow(c, t, "结果行数", fmt.Sprintf("%d", run.RowsCount), ui.Color{})
		metaRow(c, t, "费用", researchCostLabel(run), ui.Color{})
		if run.RequestHash != "" {
			metaRow(c, t, "参数指纹", run.RequestHash[:min(12, len(run.RequestHash))], t.TextMuted)
		}
		if run.TaskID != "" {
			metaRow(c, t, "提供方任务", shortRunID(run.TaskID), t.TextMuted)
		}
		if run.Note != "" {
			settingsNote(c, run.Note, t.TextMuted)
		}
		if len(run.Warnings) > 0 {
			settingsNote(c, "提醒："+strings.Join(run.Warnings, "；"), t.Warning)
		}
		if len(run.Missing) > 0 {
			settingsNote(c, "缺失："+strings.Join(run.Missing, "；"), t.Warning)
		}
		ui.Text(c, "知识库："+researchKBLabel(run.KBStatus)).FontSize(12).TextColor(t.TextMuted)
		if run.KBStatus == researchdata.KBStatusFailed && run.KBError != "" {
			settingsNote(c, run.KBError, t.Danger)
		}
		if len(s.research.tasks) > 0 {
			sectionHeading(c, t, "提供方任务", fmt.Sprintf("%d 个", len(s.research.tasks)))
			ui.Column(c).FillWidth().Gap(4).Children(func() {
				for _, task := range s.research.tasks {
					line := researchTaskLabel(task.Status) + " · " + task.Question + " · " + shortRunID(task.TaskID)
					if task.Cost != "" {
						line += " · " + task.Cost + " USD"
					}
					ui.Text(c, line).FontSize(12).TextColor(researchTaskColor(t, task.Status)).MaxLines(2)
					if task.Error != "" {
						ui.Text(c, clipText(task.Error, 180)).FontSize(11).TextColor(t.Danger).MaxLines(2)
					}
				}
			})
		}
		if run.View == "keyword_competitors" && len(s.research.rows) > 0 {
			competitors := researchdata.KeywordCompetitors(s.research.rows, run.TargetDomain)
			sectionHeading(c, t, "竞品站点", fmt.Sprintf("%d 个", len(competitors)))
			if len(competitors) == 0 {
				ui.Text(c, "SERP 中没有找到可聚合的竞品域名。").FontSize(12).TextColor(t.TextMuted)
			} else {
				ui.Text(c, "按命中关键词数和最佳位置排序；这是 SERP 结果聚合，不是 Google 官方竞品报告。").
					FontSize(10).TextColor(t.TextMuted)
				ui.Row(c).FillWidth().Padding(6, 8).Gap(8).Background(subtleColor(t)).Children(func() {
					for _, label := range []string{"域名", "命中词", "最佳位置", "平均位置", "最佳 URL"} {
						ui.Text(c, label).FontSize(10).FontWeight(600).TextColor(t.TextMuted).Grow(1).MinWidth(0).SingleLine()
					}
				})
				shown := len(competitors)
				if shown > 10 {
					shown = 10
				}
				for _, item := range competitors[:shown] {
					item := item
					ui.Row(c).FillWidth().Padding(5, 8).Gap(8).Children(func() {
						ui.Text(c, item.Domain).FontSize(11).Grow(1).MinWidth(0).SingleLine()
						ui.Text(c, fmt.Sprintf("%d", item.KeywordCount)).FontSize(11).Grow(1).MinWidth(0)
						ui.Text(c, fmt.Sprintf("%d", item.BestPosition)).FontSize(11).Grow(1).MinWidth(0)
						ui.Text(c, fmt.Sprintf("%.1f", item.AvgPosition)).FontSize(11).Grow(1).MinWidth(0)
						ui.Text(c, item.URL).FontSize(10).TextColor(t.TextMuted).Grow(2).MinWidth(0).SingleLine().Tooltip(item.URL)
					})
				}
				if len(competitors) > shown {
					ui.Text(c, fmt.Sprintf("仅显示前 %d 个竞品域名。", shown)).FontSize(10).TextColor(t.TextMuted)
				}
				domains := topCompetitorDomains(s.research.rows, run.TargetDomain, 3)
				if len(domains) > 0 {
					ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
						if ui.Button(c, "分析前 3 个竞品关键词").Clicked() {
							s.openCompetitorBatch(site, domains, "keywords")
						}
						if ui.Button(c, "分析前 3 个竞品外链").Clicked() {
							s.openCompetitorBatch(site, domains, "backlinks")
						}
					})
				}
			}
		}
		if run.Action == research.ActionKeywordIdeas && len(s.research.rows) > 0 {
			keywords := topKeywordIdeas(s.research.rows, 5)
			if len(keywords) > 0 {
				ui.Row(c).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, "想继续找这些关键词的竞品站点？").FontSize(11).TextColor(t.TextMuted).Grow(1)
					if ui.Button(c, "用前 5 个关键词找竞品").Clicked() {
						s.openKeywordCompetitorBatch(site, keywords)
					}
				})
			}
		}
		s.renderResearchRows(c, t, site, run, view)
	}, func() {
		if resumable {
			if ui.PrimaryButton(c, "继续获取（不计费）").Disabled(continuing).Clicked() {
				s.continueResearch(c, site, run)
			}
		}
		if run.KBStatus == researchdata.KBStatusFailed && run.RowsCount > 0 {
			if ui.Button(c, "重试归档").Disabled(archiving).Clicked() {
				s.retryResearchArchive(c, site, run)
			}
		}
		if run.Action == research.ActionRankedKeywords && len(s.research.rows) > 0 && s.dep.Rankings != nil {
			count := len(uniqueRankedKeywords(s.research.rows))
			if ui.Button(c, fmt.Sprintf("加入前 %d 个到排名跟踪", min(count, 50))).Label("加入已有关键词到排名跟踪").Clicked() {
				s.addRankedKeywordsToTracking(site, run)
			}
		}
		if ui.Button(c, "历史与对比").Clicked() {
			s.openResearchHistory(site, run.Action)
		}
	})
}

func uniqueRankedKeywords(rows []researchdata.Row) []string {
	seen := make(map[string]bool, len(rows))
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		keyword := strings.TrimSpace(row.Keyword)
		if keyword == "" {
			continue
		}
		key := strings.ToLower(keyword)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, keyword)
	}
	return out
}

// addRankedKeywordsToTracking 复用本机排名库；只写关键词，不发起付费检查。
func (s *Shell) addRankedKeywordsToTracking(site Site, run researchdata.Run) {
	if s.dep.Rankings == nil {
		return
	}
	device := run.Device
	if device == "" {
		device = research.DeviceDesktop
	}
	created, existing, failed := 0, 0, 0
	for _, keyword := range uniqueRankedKeywords(s.research.rows) {
		if created+existing >= 50 {
			break
		}
		added, err := s.dep.Rankings.AddKeyword(site, keyword, run.Country, device)
		switch {
		case err != nil:
			failed++
		case added:
			created++
		default:
			existing++
		}
	}
	notice := fmt.Sprintf("排名跟踪：新增 %d 个，已存在 %d 个", created, existing)
	if failed > 0 {
		notice += fmt.Sprintf("，失败 %d 个", failed)
	}
	s.research.setNotice(site.Key, notice)
}

func (s *Shell) ensureResearchResult(site Site) {
	run := s.research.resultRun
	if run.ID == "" {
		return
	}
	reloaded := s.research.takeReload()
	if s.research.loadedRunID == run.ID && reloaded != run.ID {
		return
	}
	if fresh, err := s.dep.Research.Get(site, run.ID); err == nil {
		s.research.resultRun = fresh
	} else {
		s.research.setNotice(site.Key, "读取运行失败："+err.Error())
	}
	rows, err := s.dep.Research.Rows(site, run.ID)
	if err != nil {
		s.research.setNotice(site.Key, "读取研究结果失败："+err.Error())
	}
	tasks, err := s.dep.Research.Tasks(site, run.ID)
	if err != nil {
		s.research.setNotice(site.Key, "读取任务状态失败："+err.Error())
	}
	s.research.rows = rows
	s.research.tasks = tasks
	s.research.loadedRunID = run.ID
	s.research.rowPage = 0
}

func (s *Shell) renderResearchRows(c *ui.Context, t *ui.Theme, site Site, run researchdata.Run, view researchdata.ActionView) {
	if len(s.research.rows) == 0 {
		ui.Text(c, "本次运行没有可展示的结果行。").FontSize(12).TextColor(t.TextMuted)
		if run.Status == researchdata.StatusPending {
			ui.Text(c, "提供方仍在处理，可点击“继续获取”查看是否就绪。").FontSize(12).TextColor(t.TextMuted)
		}
		return
	}
	pages := (len(s.research.rows) + researchPageSize - 1) / researchPageSize
	page := s.research.rowPage
	if page >= pages {
		page = pages - 1
	}
	if page < 0 {
		page = 0
	}
	s.research.rowPage = page
	start := page * researchPageSize
	end := min(start+researchPageSize, len(s.research.rows))
	allowTrack := run.Action == research.ActionRankedKeywords && s.dep.Rankings != nil
	if len(view.Columns) > 3 {
		ui.Text(c, "表格可左右滚动查看全部列。").FontSize(10).TextColor(t.TextMuted)
	}
	ui.ScrollHorizontal(c).FillWidth().MinWidth(0).Children(func() {
		width := float32(150*len(view.Columns) + 70)
		if width < 560 {
			width = 560
		}
		ui.Column(c).Width(width).MinWidth(width).Children(func() {
			ui.Row(c).FillWidth().Padding(7, 8).Gap(8).Background(subtleColor(t)).Children(func() {
				for _, column := range view.Columns {
					ui.Text(c, column.Label).FontSize(11).FontWeight(600).TextColor(t.TextMuted).
						Grow(column.Width).MinWidth(0).SingleLine()
				}
				if allowTrack {
					ui.Text(c, "排名").FontSize(11).FontWeight(600).TextColor(t.TextMuted).Width(54)
				}
			})
			for _, row := range s.research.rows[start:end] {
				row := row
				ui.Row(c).FillWidth().Padding(6, 8).Gap(8).AlignItems(ui.Center).
					BorderWidth(0, 0, 0, 1).BorderColor(hairlineColor(t).Alpha(0.5)).Children(func() {
					for _, column := range view.Columns {
						value := researchdata.Cell(row.Data, column.Key)
						ui.Text(c, value).FontSize(12).Grow(column.Width).MinWidth(0).SingleLine().Tooltip(value)
					}
					if allowTrack {
						if ui.Button(c, "加入").Width(54).Padding(3, 8).Radius(6).
							Label("将 " + row.Keyword + " 加入排名跟踪").Disabled(row.Keyword == "").Clicked() {
							device := run.Device
							if device == "" {
								device = research.DeviceDesktop
							}
							created, err := s.dep.Rankings.AddKeyword(site, row.Keyword, run.Country, device)
							switch {
							case err != nil:
								s.research.setNotice(site.Key, "加入排名跟踪失败："+err.Error())
							case created:
								s.research.setNotice(site.Key, "已加入排名跟踪："+row.Keyword)
							default:
								s.research.setNotice(site.Key, "关键词已在排名跟踪中："+row.Keyword)
							}
						}
					}
				})
			}
		})
	})
	if pages > 1 {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, fmt.Sprintf("第 %d / %d 页", page+1, pages)).FontSize(11).TextColor(t.TextMuted)
			ui.Spacer(c)
			if ui.Button(c, "上一页").Disabled(page == 0).Clicked() {
				s.research.rowPage--
			}
			if ui.Button(c, "下一页").Disabled(page+1 >= pages).Clicked() {
				s.research.rowPage++
			}
		})
	}
}

func (s *Shell) continueResearch(c *ui.Context, site Site, run researchdata.Run) {
	if s.dep.Research == nil {
		return
	}
	key := run.Action + "#continue"
	if s.research.isRunning(site, key) {
		return
	}
	s.research.setRunning(site, key, true)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		updated, err := s.dep.Research.Continue(ctx, site, run.ID)
		s.research.setRunning(site, key, false)
		s.research.invalidateLatest()
		s.research.batchViewLoaded = ""
		s.research.requestReload(run.ID)
		if err != nil {
			s.research.setNotice(site.Key, "继续获取失败："+err.Error())
		} else {
			s.research.setNotice(site.Key, fmt.Sprintf("继续获取完成：%s · %d 行 · %s", researchStatusLabel(updated.Status), updated.RowsCount, researchCostLabel(updated)))
		}
		c.Invalidate()
	}()
}

func (s *Shell) retryResearchArchive(c *ui.Context, site Site, run researchdata.Run) {
	if s.dep.Research == nil {
		return
	}
	key := run.Action + "#archive"
	if s.research.isRunning(site, key) {
		return
	}
	s.research.setRunning(site, key, true)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		updated, err := s.dep.Research.RetryArchive(ctx, site, run.ID)
		s.research.setRunning(site, key, false)
		s.research.requestReload(run.ID)
		if err != nil {
			s.research.setNotice(site.Key, "重试归档失败："+err.Error())
		} else {
			s.research.setNotice(site.Key, "归档状态："+researchKBLabel(updated.KBStatus))
		}
		c.Invalidate()
	}()
}

func (s *Shell) renderResearchHistoryDrawer(c *ui.Context, t *ui.Theme, site Site) {
	if !s.actionOpen(researchHistoryDrawer) {
		return
	}
	action := s.research.historyAction
	view, ok := researchdata.View(action)
	if !ok {
		s.closeAction()
		return
	}
	since := researchSince(s.research.since)
	key := fmt.Sprintf("%s|%s|%d", site.Key, action, s.research.since)
	if s.research.historyKey != key || s.research.takeHistoryDirty() {
		runs, err := s.dep.Research.Runs(site, action, since)
		if err != nil {
			s.research.setNotice(site.Key, "读取研究历史失败："+err.Error())
			runs = nil
		}
		s.research.runs = runs
		s.research.historyKey = key
	}
	s.renderAction(c, actionSpec{ID: researchHistoryDrawer, Title: "历史与对比 · " + view.Label, Drawer: true, CloseLabel: "关闭"}, func() {
		ui.Text(c, "每次运行都是不可变快照；打开运行可查看当时的参数、费用、任务与归档记录。对比不会调用 DataForSEO。").
			FontSize(11).TextColor(t.TextMuted)
		if ui.Segmented(c, &s.research.since, "7 天", "28 天", "90 天", "全部").Label("时间范围").Changed() {
			s.research.since = max(0, min(s.research.since, 3))
			s.research.historyKey = ""
			s.research.diff = nil
			s.research.compareA, s.research.compareB = "", ""
		}
		if len(s.research.runs) == 0 {
			ui.Text(c, "这个时间范围内还没有运行记录。").FontSize(12).TextColor(t.TextMuted)
		} else {
			sectionHeading(c, t, "运行记录", fmt.Sprintf("%d 次", len(s.research.runs)))
			limit := min(len(s.research.runs), 80)
			ui.Column(c).FillWidth().Gap(6).Children(func() {
				for _, run := range s.research.runs[:limit] {
					run := run
					ui.Column(c).FillWidth().Gap(4).Padding(8, 10).Radius(8).Background(subtleColor(t)).Children(func() {
						ui.Row(c).FillWidth().Wrap().Gap(6).AlignItems(ui.Center).Children(func() {
							ui.Text(c, researchdata.TimeLabel(run.StartedAt)).FontSize(12).FontWeight(600)
							tintedBadge(c, researchStatusLabel(run.Status), researchStatusColor(t, run.Status))
							ui.Text(c, fmt.Sprintf("%d 行 · %s", run.RowsCount, researchCostLabel(run))).FontSize(11).TextColor(t.TextMuted)
							if run.KBStatus != "" {
								ui.Text(c, "归档："+researchKBLabel(run.KBStatus)).FontSize(10).TextColor(t.TextMuted)
							}
							if s.research.compareA == run.ID {
								tintedBadge(c, "左", t.Accent)
							}
							if s.research.compareB == run.ID {
								tintedBadge(c, "右", t.Accent)
							}
						})
						ui.Text(c, fmt.Sprintf("%s · %s · %s · 参数 %s", run.Target, run.Country, researchDeviceLabel(run.Device), shortHash(run.RequestHash))).
							FontSize(10).TextColor(t.TextMuted).MaxLines(2)
						ui.Row(c).Wrap().Gap(6).Children(func() {
							if ui.Button(c, "查看").Clicked() {
								s.openResearchResult(site, run)
							}
							if ui.Button(c, "设为左").Label("设为左 " + run.ID).Clicked() {
								s.research.compareA = run.ID
								s.research.diff = nil
							}
							if ui.Button(c, "设为右").Label("设为右 " + run.ID).Clicked() {
								s.research.compareB = run.ID
								s.research.diff = nil
							}
						})
					})
				}
			})
			if len(s.research.runs) > limit {
				ui.Textf(c, "仅显示最近 %d 次；缩小时间范围可查看更早记录。", limit).FontSize(10).TextColor(t.TextMuted)
			}
		}
		if s.research.compareA != "" || s.research.compareB != "" {
			ui.Text(c, "已选择左："+shortRunID(s.research.compareA)+" · 右："+shortRunID(s.research.compareB)).
				FontSize(11).TextColor(t.TextMuted)
		}
		if s.research.diff != nil {
			s.renderResearchDiff(c, t, *s.research.diff)
		}
	}, func() {
		disabled := s.research.compareA == "" || s.research.compareB == "" || s.research.compareA == s.research.compareB
		if ui.PrimaryButton(c, "对比所选").Disabled(disabled).Clicked() {
			s.compareResearchRuns(site)
		}
	})
}

func (s *Shell) compareResearchRuns(site Site) {
	var before, after researchdata.Run
	found := 0
	for _, run := range s.research.runs {
		if run.ID == s.research.compareA {
			before, found = run, found+1
		}
		if run.ID == s.research.compareB {
			after, found = run, found+1
		}
	}
	if found != 2 || before.ID == after.ID {
		s.research.setNotice(site.Key, "请选择两次不同的运行")
		return
	}
	if before.StartedAt.After(after.StartedAt) {
		before, after = after, before
	}
	diff, err := s.dep.Research.Diff(site, before, after)
	if err != nil {
		s.research.setNotice(site.Key, "对比失败："+err.Error())
		return
	}
	s.research.diff = &diff
}

func (s *Shell) renderResearchDiff(c *ui.Context, t *ui.Theme, diff researchdata.Diff) {
	sectionHeading(c, t, "对比结果", fmt.Sprintf("新增 %d · 消失 %d · 变化 %d · 未变 %d", diff.New, diff.Removed, diff.Changed, diff.Same))
	for _, note := range diff.Notes {
		settingsNote(c, note, t.Warning)
	}
	if len(diff.TargetMoves) > 0 {
		ui.Text(c, "目标域名位置").FontSize(13).FontWeight(600)
		for _, move := range diff.TargetMoves {
			ui.Text(c, fmt.Sprintf("%s：%s → %s", move.Keyword, researchPositionLabel(move.Before), researchPositionLabel(move.After))).
				FontSize(12).TextColor(t.TextMuted).MaxLines(2)
		}
	}
	shown := 0
	for _, row := range diff.Rows {
		if row.Status == researchdata.DiffSame {
			continue
		}
		if shown >= 80 {
			break
		}
		shown++
		line := researchDiffStatusLabel(row.Status) + " · " + row.Label
		if len(row.Changes) > 0 {
			parts := make([]string, 0, len(row.Changes))
			for _, change := range row.Changes {
				parts = append(parts, fmt.Sprintf("%s %s → %s", change.Label,
					researchMetricValue(change.Before, change.BeforeKnown),
					researchMetricValue(change.After, change.AfterKnown)))
			}
			line += "：" + strings.Join(parts, "；")
		}
		ui.Text(c, line).FontSize(12).TextColor(t.TextMuted).MaxLines(3)
	}
	if shown == 0 {
		ui.Text(c, "两次运行没有新增、消失或数值变化。").FontSize(12).TextColor(t.TextMuted)
	} else if diff.New+diff.Removed+diff.Changed > 80 {
		ui.Text(c, "仅显示前 80 条变化。").FontSize(10).TextColor(t.TextMuted)
	}
}

func researchTargetDefault(site Site, spec research.ActionSpec) string {
	target := researchdata.DefaultTarget(site.Key)
	if spec.IsURL && !strings.Contains(target, "://") {
		target = "https://" + strings.TrimSuffix(target, "/") + "/"
	}
	return target
}

func (s *Shell) researchDraftDirty(site Site, spec research.ActionSpec) bool {
	return s.research.keywords != "" || s.research.competitors != "" || s.research.scopeMode != "" ||
		s.research.country != "us" || s.research.device != "desktop" || s.research.depth != "" || s.research.limit != "" ||
		s.research.target != researchTargetDefault(site, spec)
}

func researchKeywordLabel(action string, spec research.ActionSpec) string {
	switch action {
	case research.ActionAIAnswers:
		return "问题（每行一个，最多 10 个）"
	case research.ActionIndexCheck:
		return "页面短语（查询会自动加 site: 限定）"
	case research.ActionSerpOverlap:
		return "关键词（至少 2 个，最多 10 个，每行一个）"
	case research.ActionKeywordIdeas:
		return "种子关键词（最多 5 个，每行一个）"
	}
	if spec.MaxKeywords > 0 {
		return fmt.Sprintf("关键词（最多 %d 个，每行一个）", spec.MaxKeywords)
	}
	return "关键词（每行一个）"
}

func researchRunRequest(run researchdata.Run) research.Request {
	var req research.Request
	if run.ParamsJSON != "" {
		_ = json.Unmarshal([]byte(run.ParamsJSON), &req)
	}
	return req
}

func researchListText(values []string) string {
	shown := values
	suffix := ""
	if len(values) > 3 {
		shown = values[:3]
		suffix = fmt.Sprintf(" 等 %d 个", len(values))
	}
	return strings.Join(shown, "；") + suffix
}

func researchKeywordPlaceholder(action string) string {
	switch action {
	case research.ActionAIAnswers:
		return "例如：最好的本地 SEO 工具有哪些？"
	case research.ActionSerpOverlap:
		return "至少两个关键词，每行一个"
	case research.ActionKeywordIdeas:
		return "种子关键词，每行一个"
	case research.ActionIndexCheck:
		return "用于检查该 URL 的页面短语"
	default:
		return "关键词，每行一个"
	}
}

func researchScopeLabel(value string) string {
	switch value {
	case research.ScopeDomain:
		return "域名"
	case research.ScopePrefix:
		return "URL 前缀"
	case research.ScopeExact:
		return "URL 精确"
	default:
		return "自动"
	}
}

func researchScopeValue(label string) string {
	switch label {
	case "域名":
		return research.ScopeDomain
	case "URL 前缀":
		return research.ScopePrefix
	case "URL 精确":
		return research.ScopeExact
	default:
		return ""
	}
}

func researchCountryLabel(code string) string {
	for _, option := range researchCountryOptions {
		if option.Code == code {
			return option.Label
		}
	}
	return researchCountryOptions[0].Label
}

func researchCountryCode(label string) string {
	for _, option := range researchCountryOptions {
		if option.Label == label {
			return option.Code
		}
	}
	return "us"
}

func researchDeviceLabel(device string) string {
	if device == research.DeviceMobile {
		return "移动"
	}
	if device == research.DeviceDesktop {
		return "桌面"
	}
	return "—"
}

func researchStatusLabel(status string) string {
	switch status {
	case researchdata.StatusRunning:
		return "运行中"
	case researchdata.StatusPending:
		return "等待结果"
	case researchdata.StatusSucceeded:
		return "完成"
	case researchdata.StatusPartial:
		return "部分结果"
	case researchdata.StatusFailed:
		return "失败"
	case researchdata.StatusUnknown:
		return "结果未知"
	case researchdata.StatusInterrupted:
		return "已中断"
	default:
		return "—"
	}
}

func researchStatusColor(t *ui.Theme, status string) ui.Color {
	switch status {
	case researchdata.StatusSucceeded:
		return t.Success
	case researchdata.StatusPartial, researchdata.StatusPending:
		return t.Warning
	case researchdata.StatusFailed, researchdata.StatusUnknown, researchdata.StatusInterrupted:
		return t.Danger
	case researchdata.StatusRunning:
		return t.Accent
	default:
		return t.TextMuted
	}
}

func researchTaskLabel(status string) string {
	switch status {
	case researchdata.TaskPending:
		return "等待"
	case researchdata.TaskDone:
		return "完成"
	case researchdata.TaskUnknown:
		return "未知"
	case researchdata.TaskFailed:
		return "失败"
	default:
		return status
	}
}

func researchTaskColor(t *ui.Theme, status string) ui.Color {
	switch status {
	case researchdata.TaskDone:
		return t.Text
	case researchdata.TaskPending:
		return t.Warning
	case researchdata.TaskUnknown, researchdata.TaskFailed:
		return t.Danger
	default:
		return t.TextMuted
	}
}

func researchKBLabel(status string) string {
	switch status {
	case researchdata.KBStatusIndexed:
		return "已归档到「SEO 研究数据」（含语义向量）"
	case researchdata.KBStatusLocalOnly:
		return "已归档到「SEO 研究数据」（本地向量）"
	case researchdata.KBStatusFailed:
		return "归档失败"
	case researchdata.KBStatusSkipped:
		return "未归档（没有结果）"
	default:
		return "—"
	}
}

func researchCostLabel(run researchdata.Run) string {
	currency := run.CostCurrency
	if currency == "" {
		currency = "USD"
	}
	if run.CostActual != "" {
		return run.CostActual + " " + currency + "（实际）"
	}
	if run.CostEstimated != "" {
		return run.CostEstimated + " " + currency + "（估）"
	}
	return "费用未提供"
}

func researchEstimateLabel(value string) string {
	if value == "" {
		return "未提供，按实际调用计费"
	}
	return value + " USD（估算，实际以端点为准）"
}

func researchRunNotice(label string, run researchdata.Run, err error) string {
	if err != nil && run.ID == "" {
		return "运行未开始：" + err.Error()
	}
	prefix := label + "：" + researchStatusLabel(run.Status)
	if run.ID != "" {
		prefix += fmt.Sprintf(" · %d 行 · %s", run.RowsCount, researchCostLabel(run))
	}
	switch run.Status {
	case researchdata.StatusPending:
		return prefix + "；打开结果可免费继续获取"
	case researchdata.StatusUnknown:
		return prefix + "；结果未知，可能已计费，不会自动重试"
	}
	if err != nil {
		return prefix + "；" + err.Error()
	}
	return prefix
}

func researchSince(index int) time.Time {
	now := time.Now()
	switch index {
	case 0:
		return now.Add(-7 * 24 * time.Hour)
	case 1:
		return now.Add(-28 * 24 * time.Hour)
	case 2:
		return now.Add(-90 * 24 * time.Hour)
	default:
		return time.Time{}
	}
}

func researchDiffStatusLabel(status string) string {
	switch status {
	case researchdata.DiffNew:
		return "新增"
	case researchdata.DiffRemoved:
		return "消失"
	case researchdata.DiffChanged:
		return "变化"
	default:
		return "未变"
	}
}

func researchPositionLabel(position *int64) string {
	if position == nil || *position <= 0 {
		return "未上榜"
	}
	return fmt.Sprintf("%d", *position)
}

func researchNumber(value float64) string {
	if value == float64(int64(value)) {
		return fmt.Sprintf("%d", int64(value))
	}
	return fmt.Sprintf("%.2f", value)
}

func researchMetricValue(value float64, known bool) string {
	if !known {
		return "未知"
	}
	return researchNumber(value)
}

func shortRunID(value string) string {
	if len(value) <= 10 {
		return value
	}
	return "…" + value[len(value)-8:]
}

func shortHash(value string) string {
	if value == "" {
		return "—"
	}
	return value[:min(8, len(value))]
}
