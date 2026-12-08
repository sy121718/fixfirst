package ui

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/automation"
	"mygo-seo/internal/contracts"
	"mygo-seo/internal/dashboard"
)

// Site 是站点工作区展示的站点摘要。Label 必须是真实站点名；
// 演示数据由调用方在 Label 中显式标注“演示”。
type Site struct {
	ID          int64
	WorkspaceID int64
	Key         string
	Domain      string
	Label       string
	Connection  string
	DataDate    string
	GA4Property string
	// GrantID 仅绑定本机授权缓存，不作为展示字段或模型输入。
	GrantID        string `json:"grantId,omitempty"`
	MissingSources []string
}

// Scope 返回站点的 site 作用域；零值不会解释为“全部站点”。
func (s Site) Scope() contracts.Scope {
	return contracts.Scope{
		Level:       contracts.ScopeSite,
		WorkspaceID: s.WorkspaceID,
		SiteID:      s.ID,
	}
}

// renderSiteWorkspace 绘制站点工作区：当前站点、连接状态与全部属性。
func renderSiteWorkspace(c *ui.Context, s *Shell) {
	t := c.Theme()
	view := s.View()
	if s.dep.Sites == nil {
		emptyState(c, t, StatusDependencyMissing, "站点工作区不可用", "站点数据源未接入。", nil)
		return
	}

	switch view.SitesStatus {
	case StatusLoading:
		emptyState(c, t, StatusLoading, "正在读取 Search Console 属性", "首次加载需要访问 Google，请稍候。", nil)
		return
	case StatusError:
		if len(view.Sites) == 0 {
			title, detail := friendlyError(view.Err)
			emptyState(c, t, StatusError, title, detail, func() {
				if primaryButton(c, "重试").Clicked() {
					s.beginSiteLoad(c)
				}
				if s.dep.AuthLogin != nil && ui.Button(c, "登录 Google").Clicked() {
					s.beginLogin(c)
				}
			})
			if s.dep.AuthLogin != nil {
				s.renderLoginStatus(c, t)
			}
			return
		}
		// 有上次成功结果时保留站点，明确标记为陈旧。
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Padding(10, 14).Radius(8).
			Background(t.Warning.Alpha(0.08)).Children(func() {
			ui.Badge(c, "刷新失败").TextColor(t.Warning)
			ui.Text(c, "无法刷新站点，以下为上次成功读取的结果。").FontSize(12).TextColor(t.TextMuted)
			ui.Spacer(c)
			if ui.Button(c, "重试").Clicked() {
				s.beginSiteLoad(c)
			}
		})
	case StatusDependencyMissing:
		emptyState(c, t, StatusDependencyMissing, "尚未连接 Google",
			"需要一次 Search Console 只读授权才能读取站点。", func() {
				if s.dep.AuthLogin != nil {
					if primaryButton(c, "登录 Google").Clicked() {
						s.beginLogin(c)
					}
				}
				if ui.Button(c, "重新读取").Clicked() {
					s.beginSiteLoad(c)
				}
			})
		if s.dep.AuthLogin != nil {
			s.renderLoginStatus(c, t)
		}
		return
	case StatusEmpty:
		emptyState(c, t, StatusEmpty, "没有可用的 Search Console 属性",
			"当前 Google 账号下没有 Search Console 属性，或该账号没有访问权限。", func() {
				if ui.Button(c, "重新读取").Clicked() {
					s.beginSiteLoad(c)
				}
			})
		return
	}

	// 摘要与列表共用同一份任务快照：数据来源是后台的自动化快照，本帧零取数。
	tasks := s.portfolioTaskSnapshot(c)
	renderSitePortfolioStats(c, s, t, view, tasks)
	renderSitePortfolioList(c, s, t, view, tasks)
	if current := view.Site; current != nil {
		uiCard(c, t, func() {
			ui.Row(c).AlignItems(ui.Center).Gap(12).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
					ui.Text(c, "当前站点").FontSize(12).TextColor(t.TextMuted)
					ui.Text(c, current.Label).FontSize(26).FontWeight(600)
					ui.Text(c, current.Domain).FontSize(13).TextColor(t.TextMuted)
				})
				ui.Row(c).Gap(6).Children(func() {
					tintedBadge(c, "GSC 已连接", t.Success)
					if current.GA4Property != "" {
						tintedBadge(c, "GA4 已绑定", t.Accent)
					}
				})
			})
			ui.Divider(c)
			metaRow(c, t, "权限", orUnknown(current.Connection), ui.Color{})
			metaRow(c, t, "数据日期", orUnknown(current.DataDate), ui.Color{})
			if current.GA4Property != "" {
				metaRow(c, t, "GA4 属性", current.GA4Property, ui.Color{})
			} else {
				metaRow(c, t, "GA4 属性", "未手动绑定（首页自动匹配）", ui.Color{})
			}
			if len(current.MissingSources) == 0 {
				metaRow(c, t, "数据来源", "Search Console 已接入，未发现缺失来源", ui.Color{})
			} else {
				metaRow(c, t, "缺失来源", joinStrings(current.MissingSources, "；"), t.Warning)
			}
			ui.Divider(c)
			s.renderGA4Binding(c, t, *current, nil)
			ui.Row(c).Gap(8).Children(func() {
				if primaryButton(c, "运行快速收益").Label("运行 快速收益").Clicked() {
					s.panel = PanelReports
					s.startReport(c, "quick-wins")
				}
				if ui.Button(c, "打开分析中心").Clicked() {
					s.NavTo(PanelReports)
				}
			})
		})
	}

}

// renderSitePortfolioList 在查看与设为主站之间保留明确区别；列表状态独立于档案目标。
func renderSitePortfolioList(c *ui.Context, s *Shell, t *ui.Theme, view *ViewState, tasks detailTasks) {
	lookup := make(map[string]Site, len(view.Sites))
	rows := make([]detailRow, 0, len(view.Sites))
	for _, site := range view.Sites {
		key := fmt.Sprintf("%d:%s", site.WorkspaceID, site.Key)
		lookup[key] = site
		rows = append(rows, detailRow{key: key, title: site.Label, summary: site.Domain + " " + site.Connection})
	}
	list := &s.siteDetail.portfolio
	// 只有站点列表内容变化才替换行集合；普通重绘、hover 与翻页不重新筛选排序。
	list.setRowsIfSignature(portfolioSignature(view.Sites), rows)
	window := detailListWindow(c, "Search Console 属性", list, detailNameOrders)
	ui.Column(c).FillWidth().Clip().Radius(12).Background(cardColor(t)).
		Border(1, hairlineColor(t).Alpha(0.55)).Shadow(0, 1, 3, 0, cardShadow(t)).
		Children(func() {
			for i, row := range window {
				site := lookup[row.key]
				if i > 0 {
					ui.Divider(c)
				}
				isCurrent := view.Site != nil && aiScope(*view.Site) == aiScope(site)
				identity := fmt.Sprintf("%s · 工作区 %d", site.Key, site.WorkspaceID)
				allowed := s.aiCanReadSites() && aiPermitted(site)
				ui.Row(c).Key(row.key).FillWidth().AlignItems(ui.Center).Gap(8).Wrap().
					Padding(12, 16).Children(func() {
					property := ui.ButtonBase(c).Label("打开站点工作区 " + identity).Disabled(!allowed).
						Grow(1).MinWidth(0).Column().AlignItems(ui.Start).Gap(2).Tooltip("打开此属性的单站工作区")
					property.Children(func() {
						ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
							ui.Text(c, site.Label).FontSize(14).FontWeight(600).TextColor(t.Accent).SingleLine()
							if isCurrent {
								tintedBadge(c, "当前", t.Accent)
							}
						})
						ui.Text(c, site.Domain).FontSize(12).TextColor(t.TextMuted).SingleLine()
					})
					if property.Clicked() {
						s.openSiteDetail(site)
					}
					ui.Text(c, orUnknown(site.Connection)).FontSize(12).TextColor(t.TextMuted)
					if site.GA4Property != "" {
						tintedBadge(c, "GA4", t.Accent)
					} else {
						tintedBadge(c, "GA4 未绑定", t.TextMuted)
					}
					if task, ok := tasks.latest(site.Key); ok {
						tintedBadge(c, automationStatusLabel(task.Status), automationStatusColor(t, task.Status))
					}
					if ui.Button(c, "查看档案").Label("查看档案 " + identity).Disabled(!allowed).Clicked() {
						s.openSiteDetail(site)
					}
					if isCurrent {
						ui.Text(c, "已选择").FontSize(12).TextColor(t.TextMuted)
					} else if ui.Button(c, "切换").Clicked() {
						if err := s.SelectSiteAsync(c, site.ID); err != nil {
							s.setError(err)
						}
					}
				})
			}
		})
}

// ga4PropertySource 提供可绑定的 GA4 属性列表。
type ga4PropertySource interface {
	ListGA4Properties(ctx context.Context) ([]dashboard.PropertyOption, error)
}

// renderGA4Binding 是概览、站点和设置共用的短弹窗；只有显式打开后才读取候选。
func (s *Shell) renderGA4Binding(c *ui.Context, t *ui.Theme, site Site, properties []dashboard.PropertyOption) {
	const id = "ga4-binding"
	if ui.Button(c, "管理 GA4 绑定").Clicked() {
		s.ga4Choice, s.ga4BindFailed = "", false
		s.openAction(id)
		if len(properties) == 0 {
			s.ensureGA4Properties(c)
		}
	}
	if !s.actionOpen(id) {
		return
	}
	var errText string
	var loading bool
	if len(properties) == 0 {
		properties, errText, loading = s.ga4PropsSnapshot()
	}
	_, canBind := s.dep.Overview.(interface{ BindGA4(string, string) error })
	labels := make([]string, 0, len(properties))
	ids := make(map[string]string, len(properties))
	for _, p := range properties {
		label := p.Name + " · " + p.ID // 同名属性必须能按 ID 区分。
		labels = append(labels, label)
		ids[label] = p.ID
		if s.ga4Choice == "" && site.GA4Property == p.ID {
			s.ga4Choice = label
		}
	}
	if len(labels) != 0 && s.ga4Choice == "" {
		s.ga4Choice = "请选择属性"
	}
	changed := ids[s.ga4Choice] != "" && ids[s.ga4Choice] != site.GA4Property
	s.renderAction(c, actionSpec{ID: id, Title: "GA4 属性绑定", Dirty: changed}, func() {
		metaRow(c, t, "当前站点", site.Label, ui.Color{})
		settingsNote(c, site.Key, t.TextMuted)
		current := site.GA4Property
		if current == "" {
			current = "未绑定"
		}
		metaRow(c, t, "当前绑定", current, ui.Color{})
		if s.ga4BindFailed {
			settingsNote(c, "绑定更改未保存，原绑定和所选属性均已保留。请检查本机配置及权限后重试。", t.Warning)
		}
		if !canBind {
			settingsNote(c, "绑定服务未接入，不能更改站点绑定。", t.Warning)
		}
		switch {
		case loading:
			settingsNote(c, "正在读取 GA4 属性…", t.TextMuted)
		case len(labels) > 0:
			formField(c, t, "GA4 属性", func() {
				ui.Select(c, &s.ga4Choice, labels).FillWidth().MinWidth(0).Label("GA4 属性")
			})
		default:
			if errText != "" {
				settingsNote(c, "GA4 属性读取失败，请检查网络或 Google 授权后重试。", t.Warning)
			}
			settingsNote(c, "没有可用的候选属性。请确认 Google 账号拥有对应属性的 Analytics 只读权限。", t.TextMuted)
			if _, ok := s.dep.Overview.(ga4PropertySource); ok {
				if ui.Button(c, "重试读取属性").Clicked() {
					s.resetGA4Properties(c)
				}
			}
		}
	}, func() {
		apply := func(property string) {
			if err := s.bindOverviewGA4(c, property); err != nil {
				s.ga4BindFailed = true
				return
			}
			s.closeAction()
		}
		// 解绑针对已保存的绑定，即使候选读取尚未完成、为空或失败也可执行。
		if site.GA4Property != "" && ui.Button(c, "解除当前绑定").Disabled(!canBind).Clicked() {
			apply("")
		}
		selected := ids[s.ga4Choice]
		if primaryButton(c, "绑定所选属性").Disabled(!canBind || selected == "" || selected == site.GA4Property).Clicked() {
			apply(selected)
		}
	})
}

// ensureGA4Properties 在后台读取 GA4 属性列表。
func (s *Shell) ensureGA4Properties(c *ui.Context) {
	source, ok := s.dep.Overview.(ga4PropertySource)
	if !ok {
		return
	}
	s.ga4PropsMu.Lock()
	if s.ga4PropsLoading || s.ga4PropsLoaded {
		s.ga4PropsMu.Unlock()
		return
	}
	s.ga4PropsToken++
	token := s.ga4PropsToken
	s.ga4PropsLoading = true
	s.ga4PropsErr = ""
	s.ga4PropsMu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		properties, err := source.ListGA4Properties(ctx)
		s.ga4PropsMu.Lock()
		if token == s.ga4PropsToken {
			s.ga4PropsLoading = false
			if err != nil {
				s.ga4PropsErr = err.Error()
			} else {
				s.ga4Props = properties
				s.ga4PropsLoaded = true
			}
		}
		s.ga4PropsMu.Unlock()
		c.Invalidate()
	}()
}

// ga4PropsSnapshot 返回 GA4 属性列表状态。
func (s *Shell) ga4PropsSnapshot() ([]dashboard.PropertyOption, string, bool) {
	s.ga4PropsMu.Lock()
	defer s.ga4PropsMu.Unlock()
	return append([]dashboard.PropertyOption(nil), s.ga4Props...), s.ga4PropsErr, s.ga4PropsLoading
}

// resetGA4Properties 清除错误并重新读取属性列表。
func (s *Shell) resetGA4Properties(c *ui.Context) {
	s.ga4PropsMu.Lock()
	s.ga4PropsToken++
	s.ga4PropsLoaded = false
	s.ga4PropsErr = ""
	s.ga4PropsMu.Unlock()
	s.ensureGA4Properties(c)
	c.Invalidate()
}

// renderStatus 绘制统一的状态提示；未知状态不会显示为成功。
func renderStatus(c *ui.Context, t *ui.Theme, status LoadStatus, detail string) {
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Badge(c, StatusLabel(status)).TextColor(statusColor(t, status))
		ui.Text(c, detail).TextColor(t.TextMuted)
	})
}

// statusColor 为不同状态给出明确的颜色，便于区分失败与普通信息。
func statusColor(t *ui.Theme, status LoadStatus) ui.Color {
	switch status {
	case StatusError:
		return t.Danger
	case StatusPartial, StatusWaitingApproval, StatusDependencyMissing:
		return t.Warning
	case StatusReady:
		return t.Success
	default:
		return t.TextMuted
	}
}

func orUnknown(value string) string {
	if value == "" {
		return "未采集"
	}
	return value
}

// renderSitePortfolioStats 绘制多站点组合摘要。
func renderSitePortfolioStats(c *ui.Context, s *Shell, t *ui.Theme, view *ViewState, tasks detailTasks) {
	ga4Bound := 0
	for _, site := range view.Sites {
		if site.GA4Property != "" {
			ga4Bound++
		}
	}
	ui.Grid(c).Columns(gridColumns(c, 4)).Gap(12).Children(func() {
		automationStat(c, t, "站点", len(view.Sites), t.Accent)
		automationStat(c, t, "GSC 已连接", len(view.Sites), t.Success)
		automationStat(c, t, "GA4 已绑定", ga4Bound, t.Accent)
		automationStat(c, t, "运行中任务", tasks.running, t.Warning)
	})
}

// latest 返回站点最近一条自动化任务。
func (tasks detailTasks) latest(siteKey string) (automation.Task, bool) {
	task, ok := tasks.bySite[siteKey]
	return task, ok
}

// portfolioSignature 汇总站点列表的身份与展示字段。
// 只有内容真正变化时才重建组合列表的行集合，普通重绘不重新筛选排序。
func portfolioSignature(sites []Site) uint64 {
	const (
		offset64 = 14695981039346656037
		prime64  = 1099511628211
	)
	sig := uint64(offset64)
	mix := func(value string) {
		for i := 0; i < len(value); i++ {
			sig ^= uint64(value[i])
			sig *= prime64
		}
		sig ^= 0x1f
		sig *= prime64
	}
	for _, site := range sites {
		mix(strconv.FormatInt(site.ID, 10))
		mix(strconv.FormatInt(site.WorkspaceID, 10))
		mix(site.Key)
		mix(site.Label)
		mix(site.Domain)
		mix(site.Connection)
		mix(site.GA4Property)
		for _, missing := range site.MissingSources {
			mix(missing)
		}
		mix("")
	}
	return sig
}
