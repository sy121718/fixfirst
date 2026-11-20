package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/researchdata"
)

const (
	researchProjectCreateAction   = "research-project-create"
	researchProjectArchivesAction = "research-project-archives"
)

// researchWorkspaceID 取当前工作区；没有 GSC 站点时使用桌面默认工作区。
func researchWorkspaceID(s *Shell) int64 {
	if s.currentSite != nil && s.currentSite.WorkspaceID > 0 {
		return s.currentSite.WorkspaceID
	}
	return 1
}

func researchProjectSite(project researchdata.Project) Site {
	return Site{
		WorkspaceID: project.WorkspaceID, Key: project.SiteKey, Domain: project.Domain,
		Label: project.Label, Connection: "本地研究",
		MissingSources: []string{"未接入 GSC", "未接入 GA4"},
	}
}

// renderResearchHistory 是分析中心的当前站点研究历史，不再铺动作卡片。
func (s *Shell) renderResearchHistory(c *ui.Context, t *ui.Theme, site Site) {
	s.drainResearchBatch()
	if s.dep.Research == nil {
		emptyState(c, t, StatusDependencyMissing, "研究数据未接入",
			"本机没有可用的研究数据来源。", nil)
		return
	}
	ui.Row(c).FillWidth().AlignItems(ui.Center).Wrap().Gap(8).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
			ui.Text(c, "研究历史").FontSize(18).FontWeight(600)
			ui.Text(c, "当前站点："+site.Label).FontSize(13).TextColor(t.TextMuted)
		})
		if ui.PrimaryButton(c, "去站点研究").Label("去当前站点研究动作台").Clicked() {
			s.openSiteDetail(site)
			s.selectDetailTab(detailResearchTab)
		}
	})
	ui.Text(c, "浏览批次、结果和对比不产生费用；动作在站点工作区的「研究」标签发起，或从研究项目发起。").
		FontSize(11).TextColor(t.TextMuted)
	if notice := s.research.notice(site.Key); notice != "" {
		settingsNote(c, notice, t.TextMuted)
	}
	s.renderResearchRecentBatches(c, t, site)
	s.renderResearchSingleHistory(c, t, site)
	s.renderResearchBatchViewDrawer(c, t, site)
	s.renderResearchResultDrawer(c, t, site)
	s.renderResearchHistoryDrawer(c, t, site)
}

func (s *Shell) renderResearchSingleHistory(c *ui.Context, t *ui.Theme, site Site) {
	runs, err := s.dep.Research.Runs(site, "", time.Time{})
	if err != nil {
		settingsNote(c, "读取单项研究历史失败："+err.Error(), t.Warning)
		return
	}
	limit := len(runs)
	if limit > 12 {
		limit = 12
	}
	sectionHeading(c, t, "最近单项运行", fmt.Sprintf("%d 个", len(runs)))
	if len(runs) == 0 {
		ui.Text(c, "还没有单项研究运行。").FontSize(12).TextColor(t.TextMuted)
		return
	}
	for _, run := range runs[:limit] {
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
				ui.Text(c, fmt.Sprintf("%s · %s · %d 行 · %s", researchdata.TimeLabel(run.StartedAt),
					researchStatusLabel(run.Status), run.RowsCount, researchCostLabel(run))).
					FontSize(10).TextColor(t.TextMuted).SingleLine()
			})
			if ui.Button(c, "查看运行").Label("查看研究运行 " + run.ID).Clicked() {
				s.openResearchResult(site, run)
			}
			if ui.Button(c, "历史与对比").Label("单项历史与对比 " + run.ID).Clicked() {
				s.openResearchHistory(site, run.Action)
			}
		})
	}
	if len(runs) > limit {
		ui.Text(c, fmt.Sprintf("仅显示最近 %d 次；完整历史可在单项结果的历史与对比中查看。", limit)).
			FontSize(10).TextColor(t.TextMuted)
	}
}

// renderResearchProjects 是分析中心的研究项目列表/详情，不需要 GSC。
func (s *Shell) renderResearchProjects(c *ui.Context, t *ui.Theme) {
	s.drainResearchBatch()
	if s.dep.Research == nil {
		emptyState(c, t, StatusDependencyMissing, "研究数据未接入",
			"研究项目需要本机研究数据存储。", nil)
		return
	}
	if s.research.projectActive.Domain != "" {
		s.renderResearchProjectDetail(c, t, s.research.projectActive)
		s.renderResearchProjectCreateDrawer(c, t)
		s.renderResearchProjectArchivesDrawer(c, t)
		return
	}
	workspaceID := researchWorkspaceID(s)
	if s.research.projects == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		projects, err := s.dep.Research.Projects(ctx, workspaceID)
		if err != nil {
			s.research.projectNotice = "读取研究项目失败：" + err.Error()
		} else {
			s.research.projects = projects
		}
	}
	ui.Row(c).FillWidth().AlignItems(ui.Center).Wrap().Gap(8).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
			ui.Text(c, "研究项目").FontSize(18).FontWeight(600)
			ui.Text(c, "任意公开域名都可以作为本地研究对象；不需要 GSC，流量只显示 DataForSEO 估算。").
				FontSize(13).TextColor(t.TextMuted)
		})
		if ui.PrimaryButton(c, "新建研究项目").Label("新建本地研究项目").Clicked() {
			s.research.projectDomain = ""
			s.research.projectNotice = ""
			s.openAction(researchProjectCreateAction)
		}
	})
	if s.research.projectNotice != "" {
		settingsNote(c, s.research.projectNotice, t.Warning)
	}
	if len(s.research.projects) == 0 {
		emptyState(c, t, StatusEmpty, "还没有研究项目",
			"新建一个域名即可研究竞品站或未接入 GSC 的站点。", nil)
		s.renderResearchProjectCreateDrawer(c, t)
		return
	}
	ui.Grid(c).Columns(gridColumns(c, 2)).Gap(12).Children(func() {
		for _, project := range s.research.projects {
			project := project
			ui.Column(c).FillWidth().Gap(8).Padding(16).Radius(12).
				Background(cardColor(t)).Border(1, hairlineColor(t).Alpha(0.55)).
				Shadow(0, 1, 3, 0, cardShadow(t)).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Text(c, project.Label).FontSize(14).FontWeight(600).Grow(1).MinWidth(0).SingleLine()
					tintedBadge(c, "本地研究", t.Accent)
				})
				ui.Text(c, "最近使用："+researchdata.TimeLabel(project.LastUsedAt)).FontSize(11).TextColor(t.TextMuted)
				if ui.PrimaryButton(c, "进入 "+project.Domain).Label("进入研究项目 " + project.Domain).Clicked() {
					s.enterResearchProject(project)
				}
			})
		}
	})
	s.renderResearchProjectCreateDrawer(c, t)
}

func (s *Shell) enterResearchProject(project researchdata.Project) {
	s.research.projectActive = project
	s.research.batches = nil
	s.research.batchResult = researchdata.Batch{}
	s.research.archives = nil
	s.research.archivesSite = ""
	s.research.projectNotice = ""
}

func (s *Shell) renderResearchProjectDetail(c *ui.Context, t *ui.Theme, project researchdata.Project) {
	site := researchProjectSite(project)
	ui.Row(c).FillWidth().AlignItems(ui.Center).Wrap().Gap(8).Children(func() {
		if ui.Button(c, "返回研究项目").Clicked() {
			s.research.projectActive = researchdata.Project{}
			s.research.batches = nil
			s.research.archives = nil
			s.research.archivesSite = ""
			return
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
			ui.Text(c, project.Label).FontSize(18).FontWeight(600)
			ui.Text(c, project.SiteKey+" · 本地研究项目").FontSize(12).TextColor(t.TextMuted)
		})
		tintedBadge(c, "未接入 GSC/GA4", t.Warning)
	})
	settingsNote(c, "该项目只使用 DataForSEO 公有数据；搜索量和流量估值不是真实会话。所有结果按此项目入库并在本地归档。", t.TextMuted)
	s.renderResearchHub(c, t, site)
	s.renderResearchProjectArchives(c, t, site)
	if s.research.projectNotice != "" {
		settingsNote(c, s.research.projectNotice, t.Warning)
	}
}

func (s *Shell) ensureProjectArchives(site Site) {
	if s.research.archivesSite == site.Key {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	archives, err := s.dep.Research.Archives(ctx, site)
	if err != nil {
		s.research.projectNotice = "读取项目归档失败：" + err.Error()
		s.research.archives = nil
		s.research.archivesSite = site.Key
		return
	}
	s.research.archives = archives
	s.research.archivesSite = site.Key
}

func (s *Shell) renderResearchProjectArchives(c *ui.Context, t *ui.Theme, site Site) {
	s.ensureProjectArchives(site)
	sectionHeading(c, t, "知识库归档", fmt.Sprintf("%d 篇", len(s.research.archives)))
	if len(s.research.archives) == 0 {
		ui.Text(c, "还没有归档；研究完成后会自动写入本项目「SEO 研究数据」库。").
			FontSize(12).TextColor(t.TextMuted)
		return
	}
	ui.Row(c).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "研究摘要已写入本地知识库，默认包含本地特征向量。").FontSize(11).TextColor(t.TextMuted).Grow(1)
		if ui.Button(c, "查看归档").Label("查看研究项目知识库归档").Clicked() {
			s.openAction(researchProjectArchivesAction)
		}
	})
	for i, document := range s.research.archives {
		if i >= 4 {
			break
		}
		ui.Text(c, "· "+document.Title+"（v"+fmt.Sprint(document.VersionNo)+"）").
			FontSize(11).TextColor(t.TextMuted).SingleLine()
	}
}

func (s *Shell) renderResearchProjectCreateDrawer(c *ui.Context, t *ui.Theme) {
	if !s.actionOpen(researchProjectCreateAction) {
		return
	}
	s.renderAction(c, actionSpec{ID: researchProjectCreateAction, Title: "新建研究项目", Drawer: true, CloseLabel: "取消"}, func() {
		ui.Text(c, "输入任意公开域名。研究项目不要求 GSC；会单独保存历史、研究数据和知识库。").FontSize(13).TextColor(t.TextMuted)
		formField(c, t, "网站域名", func() {
			ui.TextInput(c, &s.research.projectDomain).FillWidth().
				Placeholder("example.com").Label("研究项目域名")
		})
		if s.research.projectNotice != "" {
			settingsNote(c, s.research.projectNotice, t.Danger)
		}
	}, func() {
		domain := strings.TrimSpace(s.research.projectDomain)
		if ui.PrimaryButton(c, "创建并进入").Disabled(domain == "").Clicked() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			project, err := s.dep.Research.CreateProject(ctx, researchWorkspaceID(s), domain)
			if err != nil {
				s.research.projectNotice = err.Error()
				return
			}
			s.research.projects = nil
			s.enterResearchProject(project)
			s.research.projectDomain = ""
			s.closeAction()
		}
	})
}

func (s *Shell) renderResearchProjectArchivesDrawer(c *ui.Context, t *ui.Theme) {
	if !s.actionOpen(researchProjectArchivesAction) {
		return
	}
	s.renderAction(c, actionSpec{ID: researchProjectArchivesAction, Title: "研究项目归档", Drawer: true, CloseLabel: "关闭"}, func() {
		if len(s.research.archives) == 0 {
			ui.Text(c, "还没有归档。").FontSize(12).TextColor(t.TextMuted)
			return
		}
		ui.Column(c).FillWidth().Gap(6).Children(func() {
			for _, document := range s.research.archives {
				ui.Column(c).FillWidth().Gap(2).Padding(8, 10).Radius(8).Background(subtleColor(t)).Children(func() {
					ui.Text(c, document.Title).FontSize(12).FontWeight(600).SingleLine()
					ui.Text(c, fmt.Sprintf("v%d · %s · %s", document.VersionNo, document.Category,
						researchdata.TimeLabel(document.UpdatedAt))).FontSize(10).TextColor(t.TextMuted)
					if document.Source != "" {
						ui.Text(c, document.Source).FontSize(10).TextColor(t.TextMuted).SingleLine()
					}
				})
			}
		})
	}, func() {})
}
