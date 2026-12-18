package ui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/seoteam"
)

const aiConfigAction = "ai-workspace-config"

// 页面离开时丢弃浏览与未确认的草稿，已获准运行的取消权独立保留在窗口上。
type aiWorkspaceState struct {
	aiWorkspacePage
	jobs        map[seoteam.Scope]*aiRunJob
	mode        int // 0 对话，1 分析运行
	chat        aiChatState
	chatMu      sync.Mutex
	chatResults []aiChatResult
}

type aiWorkspacePage struct {
	view, kind, target, runID string
	filter, scope             seoteam.Scope
	days                      int
	draft                     aiRunDraft
	followEvidence            []seoteam.Evidence // 仅当前成员获准看到的原摘要；追问不刷新、不继承会话。
	historyFindings           bool
	scopes                    []seoteam.Scope
	read                      *aiWorkspaceRead
	data                      *aiWorkspaceData
	nextRead                  time.Time
	tab, member, node         string
	showPayload               bool
	zoom, fitZoom             float32
	find, historyFilter       aiFindingFilter
	page, pageSize            int
	historyPage               int
	notice                    string
}

type aiWorkspaceData struct {
	runs    []seoteam.Run
	results []aiFindingRow
	detail  *seoteam.Detail
	err     error
}

type aiWorkspaceRead struct {
	cancel context.CancelFunc
	done   chan aiWorkspaceData
}

func aiScope(site Site) seoteam.Scope {
	return seoteam.Scope{WorkspaceID: site.WorkspaceID, SiteKey: site.Key}
}

// 明确断网时可回放上次成功的本机范围；权限错误或未知失败不能沿用旧权限。
func (s *Shell) aiCanReadSites() bool {
	switch s.sitesStatus {
	case StatusDependencyMissing, StatusEmpty:
		return false
	case StatusError:
		title, _ := friendlyError(s.errText)
		return title == "无法连接 Google"
	default:
		return true
	}
}

func aiPermitted(site Site) bool {
	return site.WorkspaceID > 0 && site.Key != "" && !strings.Contains(strings.ToLower(site.Connection), "unverified")
}

// 站点列表是唯一的授权边界，不按显示名、站点序号或当前对比集合取数。
func (s *Shell) aiSite(scope seoteam.Scope) (Site, bool) {
	if !s.aiCanReadSites() {
		return Site{}, false
	}
	for _, site := range s.sites {
		if aiScope(site) == scope && aiPermitted(site) {
			return site, true
		}
	}
	return Site{}, false
}

func (s *Shell) resetAIRead() {
	p := &s.aiWork.aiWorkspacePage
	if p.read != nil {
		p.read.cancel()
	}
	p.read, p.data, p.nextRead = nil, nil, time.Time{}
}

func (s *Shell) leaveAIWorkspace() {
	s.resetAIRead()
	s.aiWork.draft.clearPreview()
	if s.action.id == aiConfigAction {
		s.closeAction()
	}
	s.aiWork.aiWorkspacePage = aiWorkspacePage{}
	s.aiWork.chat.profilesLoaded = false
}

// 权限移除不同于关闭面板：不再向该属性的模型发起后续调用。
func (s *Shell) reconcileAIWorkspace() {
	for scope, job := range s.aiWork.jobs {
		if _, ok := s.aiSite(scope); !ok {
			job.cancel()
			delete(s.aiWork.jobs, scope)
		}
	}
	p := &s.aiWork.aiWorkspacePage
	for _, scope := range []seoteam.Scope{p.scope, p.filter} {
		if scope.SiteKey != "" {
			if _, ok := s.aiSite(scope); !ok {
				s.leaveAIWorkspace()
				s.aiWork.notice = "该属性已不在当前授权范围，已关闭原视图。"
				return
			}
		}
	}
}

func (s *Shell) openSiteAI(site Site, kind, target string) {
	s.openSiteAIForDays(site, kind, target, s.overviewDays)
}

func (s *Shell) openSiteAIForDays(site Site, kind, target string, days int) {
	s.leaveAIWorkspace()
	s.NavTo(PanelAI)
	scope := aiScope(site)
	if _, ok := s.aiSite(scope); !ok {
		s.aiWork.notice = "无法准备分析：该属性不在当前授权范围。"
		return
	}
	if days != 7 && days != 28 && days != 90 {
		days = 28
	}
	if kind == "" {
		kind = "site"
	}
	s.aiWork.aiWorkspacePage = aiWorkspacePage{view: "prepare", filter: scope, scope: scope, kind: kind, target: target, days: days}
}

func (s *Shell) openAIRun(run seoteam.Run) {
	s.aiWork.mode = 1
	if _, ok := s.aiSite(run.Scope); !ok || run.ID == "" {
		return
	}
	p := &s.aiWork.aiWorkspacePage
	if p.view == "" {
		p.historyFilter, p.historyPage = p.find, p.page
	}
	s.resetAIRead()
	p.view, p.scope, p.runID, p.tab = "run", run.Scope, run.ID, "会话"
	p.followEvidence = nil
	p.member, p.node, p.notice, p.zoom, p.page, p.find = "", "", "", 0, 0, aiFindingFilter{}
}

func (s *Shell) aiHistory(filter seoteam.Scope, findings bool) {
	s.leaveAIWorkspace()
	s.aiWork.mode = 1
	s.aiWork.filter, s.aiWork.historyFindings = filter, findings
}

func (s *Shell) renderAIWorkspace(c *ui.Context) {
	s.reconcileAIWorkspace()
	s.drainAIJobs()
	p := &s.aiWork.aiWorkspacePage
	s.renderToolApprovals(c, c.Theme())
	if p.view == "prepare" {
		s.renderAIPrepare(c)
		return
	}
	if p.view == "launch" {
		aiNote(c, "已确认请求，正在建立本机运行记录…")
		s.renderAICancel(c, s.aiWork.jobs[p.scope])
		if ui.Button(c, "返回本站运行").Clicked() {
			s.aiHistory(p.scope, false)
		}
		return
	}
	if p.view == "run" {
		s.ensureAIRead(c, []seoteam.Scope{p.scope})
		if ui.Button(c, "返回运行列表").Clicked() {
			filter, page := p.historyFilter, p.historyPage
			s.aiHistory(p.filter, p.historyFindings)
			p.find, p.page = filter, page
			return
		}
		if p.data != nil && p.data.detail != nil {
			s.renderAIRun(c, p.data.detail)
		} else {
			s.aiReadStatus(c)
		}
		return
	}
	ui.Row(c).FillWidth().AlignItems(ui.Center).Wrap().Gap(10).Children(func() {
		if segmented(c, &s.aiWork.mode, "对话", "分析运行").Label("AI 工作台视图").Changed() {
			s.aiWork.chat.notice = ""
		}
		if s.aiWork.mode != 1 && s.currentSite != nil {
			ui.Text(c, "AI 对话 · "+s.currentSite.Label).FontSize(13).TextColor(c.Theme().TextMuted).Grow(1).MinWidth(0)
			if ui.Button(c, "用团队深入分析").Clicked() {
				s.openSiteAIForDays(*s.currentSite, "site", "", s.overviewDays)
			}
		}
	})
	if s.aiWork.mode != 1 {
		s.renderAIChat(c)
		return
	}
	s.renderAIHistory(c)
}

func aiNote(c *ui.Context, text string) {
	if text != "" {
		ui.Text(c, text).FillWidth().MinWidth(0).FontSize(13).TextColor(c.Theme().TextMuted)
	}
}

func aiScopeLabel(scope seoteam.Scope) string {
	return fmt.Sprintf("%s · 工作区 %d", scope.SiteKey, scope.WorkspaceID)
}

func (s *Shell) renderAIHistory(c *ui.Context) {
	p := &s.aiWork.aiWorkspacePage
	sectionHeading(c, c.Theme(), "分析历史", "本机记录")
	aiNote(c, "只查看当前获授权的属性。选择一个属性后可准备分析；浏览和刷新历史不会调用模型。")
	aiNote(c, p.notice)
	if len(s.sites) == 0 || !s.aiCanReadSites() {
		aiNote(c, "当前没有可浏览的授权属性。请先在站点组合确认连接和权限。")
		return
	}
	labels := []string{"全部已授权属性"}
	lookup := map[string]seoteam.Scope{}
	var scopes []seoteam.Scope
	for _, site := range s.sites {
		scope := aiScope(site)
		if !aiPermitted(site) {
			continue
		}
		label := aiScopeLabel(scope)
		if _, exists := lookup[label]; exists {
			continue
		}
		labels = append(labels, label)
		lookup[label] = scope
		scopes = append(scopes, scope)
	}
	selected := labels[0]
	if p.filter.SiteKey != "" {
		selected = aiScopeLabel(p.filter)
	}
	formField(c, c.Theme(), "站点范围", func() {
		if ui.Select(c, &selected, labels).FillWidth().Label("筛选运行站点").Changed() {
			p.filter = lookup[selected]
			p.page, p.find, p.notice = 0, aiFindingFilter{}, ""
			s.resetAIRead()
		}
	})
	ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
		mode := 0
		if p.historyFindings {
			mode = 1
		}
		if segmented(c, &mode, "运行记录", "跨运行发现").Label("浏览内容").Changed() {
			p.historyFindings, p.page, p.find = mode == 1, 0, aiFindingFilter{}
			s.resetAIRead()
		}
		if ui.Button(c, "刷新本机记录").Clicked() {
			s.resetAIRead()
		}
		site, allowed := s.aiSite(p.filter)
		if primaryButton(c, "准备本站分析").Disabled(!allowed).Clicked() && allowed {
			s.openSiteAI(site, "site", "")
		}
	})
	if p.view == "prepare" {
		return
	}
	if p.filter.SiteKey != "" {
		scopes = []seoteam.Scope{p.filter}
	}
	s.ensureAIRead(c, scopes)
	if p.data == nil || p.data.err != nil {
		s.aiReadStatus(c)
		return
	}
	if p.historyFindings {
		s.renderAIFindings(c, p.data.results, true)
		return
	}
	if len(p.data.runs) == 0 {
		aiNote(c, "没有已保存的分析运行。旧任务快照不能补建为团队会话。")
		return
	}
	start, end := s.aiPagination(c, len(p.data.runs))
	uiCard(c, c.Theme(), func() {
		for _, run := range p.data.runs[start:end] {
			if _, ok := s.aiSite(run.Scope); !ok {
				continue
			}
			ui.Column(c.Key(run.ID)).FillWidth().Gap(4).Children(func() {
				ui.Text(c, aiTemplateLabel(run.Template)).FontWeight(600)
				aiNote(c, aiScopeLabel(run.Scope)+" · "+formatTaskTime(run.StartedAt)+" · "+aiEngineLabel(run.Engine)+" · "+aiStatusLabel(run.Status))
				if ui.Button(c, "查看分析").Label("查看分析 " + run.ID).Clicked() {
					s.openAIRun(run)
				}
			})
			ui.Divider(c)
		}
	})
}

func (s *Shell) aiPagination(c *ui.Context, count int) (int, int) {
	p := &s.aiWork.aiWorkspacePage
	size := p.pageSize
	if size <= 0 {
		size = TaskPageSize
	}
	last := max(0, (count-1)/size)
	p.page = min(max(0, p.page), last)
	if last > 0 {
		ui.Row(c).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Textf(c, "%d / %d 页 · %d 条", p.page+1, last+1, count).FontSize(13)
			ui.Spacer(c)
			if newSize, changed := renderPageSizeSelect(c, c.Theme(), "分析历史每页行数", size); changed {
				p.pageSize, p.page = newSize, 0
			}
			if ui.Button(c, "上一页").Disabled(p.page == 0).Clicked() {
				p.page--
			}
			if ui.Button(c, "下一页").Disabled(p.page == last).Clicked() {
				p.page++
			}
		})
	}
	return p.page * size, min(count, (p.page+1)*size)
}

func (s *Shell) aiReadStatus(c *ui.Context) {
	p := &s.aiWork.aiWorkspacePage
	if p.data != nil && p.data.err != nil {
		aiNote(c, "本机记录读取失败："+p.data.err.Error())
		if ui.Button(c, "重读本机记录").Clicked() {
			s.resetAIRead()
		}
		return
	}
	aiNote(c, "正在读取本机记录…")
}

// 异步只读回放按精确范围缓存。切换视图或授权集合就放弃旧通道，防止晚返回的记录进入新列表。
func (s *Shell) ensureAIRead(c *ui.Context, scopes []seoteam.Scope) {
	p := &s.aiWork.aiWorkspacePage
	if !slices.Equal(scopes, p.scopes) {
		s.resetAIRead()
		p.scopes = slices.Clone(scopes)
	}
	if p.read != nil {
		select {
		case result := <-p.read.done:
			p.read.cancel()
			p.read, p.data = nil, &result
			p.nextRead = time.Now().Add(time.Second)
		default:
			return
		}
	}
	if p.data != nil {
		// 只轮询这个窗口已确认且仍在执行的详情，不轮询离线历史、更不重放调用。
		job := s.aiWork.jobs[p.scope]
		if p.view != "run" || job == nil || job.id != p.runID || p.data.err != nil {
			return
		}
		c.After(time.Second)
		if time.Now().Before(p.nextRead) {
			return
		}
	}
	store, err := s.teamRecords()
	if err != nil || store == nil {
		if err == nil {
			err = errors.New("本机分析记录库未接入")
		}
		p.data = &aiWorkspaceData{err: err}
		return
	}
	scope, id, findings := p.scope, p.runID, p.historyFindings
	openDB := s.dep.OpenWorkspaceDB
	allowed := slices.Clone(scopes)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	done := make(chan aiWorkspaceData, 1)
	p.read = &aiWorkspaceRead{cancel: cancel, done: done}
	go func() {
		defer cancel()
		var data aiWorkspaceData
		if id != "" {
			d, err := store.Detail(ctx, scope, id)
			data.err = err
			if err == nil && d.Run.Scope == scope && d.Run.ID == id {
				data.detail, data.results = &d, aiFindingRows(&d)
			} else if err == nil {
				data.err = errors.New("找不到范围匹配的运行记录")
			}
		} else {
			for _, sc := range allowed {
				runs, err := store.Runs(ctx, sc)
				if err != nil {
					data.err = err
					break
				}
				for _, run := range runs {
					if run.Scope != sc {
						continue
					}
					data.runs = append(data.runs, run)
					if findings {
						d, err := store.Detail(ctx, sc, run.ID)
						if err != nil {
							data.err = err
							break
						}
						if d.Run.Scope == sc && d.Run.ID == run.ID {
							data.results = append(data.results, aiFindingRows(&d)...)
						}
					}
				}
				if data.err != nil {
					break
				}
			}
			sort.SliceStable(data.runs, func(i, j int) bool { return data.runs[i].StartedAt.After(data.runs[j].StartedAt) })
			sort.SliceStable(data.results, func(i, j int) bool { return data.results[i].run.StartedAt.After(data.results[j].run.StartedAt) })
		}
		if data.err == nil {
			aiFindingSources(ctx, openDB, data.results)
		}
		done <- data
		c.Invalidate()
	}()
}
