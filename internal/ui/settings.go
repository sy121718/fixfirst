package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/ai"
	"mygo-seo/internal/aicfg"
	"mygo-seo/internal/automation"
)

// Settings 是设置面板的只读快照。
type Settings struct {
	Database      string
	Model         string
	Provider      string
	OAuth         string
	Browser       string
	Budget        string
	Schedules     string
	Notifications string
	Backup        string
	DataDeletion  string
	ConfigRoot    string
	GA4Bindings   map[string]string
}

// AuditEntry 是一条操作审计记录。
type AuditEntry struct {
	At        string
	Actor     string
	Operation string
	Target    string
	Outcome   string
}

// Approval 是一条待审记录。
// 审批必须绑定站点、对象、字段/动作与参数哈希，界面不能只展示标题。
type Approval struct {
	ID        string
	SiteID    int64
	Title     string
	Action    string
	Object    string
	Field     string
	Params    json.RawMessage
	Diff      ApprovalDiff
	IssuedBy  string
	ExpiresAt string
}

// ApprovalDiff 是审批要展示的精确差异。
type ApprovalDiff struct {
	Site      string
	Object    string
	Field     string
	Action    string
	ParamsOld map[string]any
	ParamsNew map[string]any
}

// DescribeApprovalDiff 生成审批 diff 的纯文本。
// 只描述结构化差异，不把任何模型文本当作批准依据。
func DescribeApprovalDiff(diff ApprovalDiff) string {
	var b strings.Builder
	fmt.Fprintf(&b, "站点：%s\n", orUnknown(diff.Site))
	fmt.Fprintf(&b, "对象：%s\n", orUnknown(diff.Object))
	fmt.Fprintf(&b, "字段：%s\n", orUnknown(diff.Field))
	fmt.Fprintf(&b, "动作：%s\n", orUnknown(diff.Action))
	fmt.Fprintf(&b, "参数：%s\n", describeParamDiff(diff.ParamsOld, diff.ParamsNew))
	return b.String()
}

// describeParamDiff 输出按字段排序的旧值→新值列表。
func describeParamDiff(old, new map[string]any) string {
	keys := make([]string, 0, len(old)+len(new))
	seen := map[string]bool{}
	for key := range old {
		if !seen[key] {
			keys = append(keys, key)
			seen[key] = true
		}
	}
	for key := range new {
		if !seen[key] {
			keys = append(keys, key)
			seen[key] = true
		}
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, fmt.Sprintf("%s: %s → %s", key, valueText(old, key), valueText(new, key)))
	}
	if len(parts) == 0 {
		return "无参数差异"
	}
	return strings.Join(parts, "；")
}

func valueText(values map[string]any, key string) string {
	value, ok := values[key]
	if !ok || value == nil {
		return "未设置"
	}
	return fmt.Sprint(value)
}

// renderApprovals 绘制审批面板；必须展示站点、对象、字段、动作与参数 diff。
func renderApprovals(c *ui.Context, s *Shell) {
	t := c.Theme()
	if s.currentSite == nil {
		emptyState(c, t, StatusDependencyMissing, "先选择站点",
			"审批按站点作用域绑定对象与字段。", func() {
				if ui.Button(c, "去站点组合").Clicked() {
					s.NavTo(PanelSites)
				}
			})
		return
	}
	if s.dep.Approvals == nil {
		emptyState(c, t, StatusDependencyMissing, "审批数据源未接入",
			"写操作前必须在这里确认站点、对象、字段与参数差异；没有数据源时不会自动放行。", nil)
		return
	}
	view := s.View()
	switch view.ApprovalStatus {
	case StatusLoading:
		emptyState(c, t, StatusLoading, "正在加载审批", "读取当前站点的待审记录。", nil)
		return
	case StatusError:
		emptyState(c, t, StatusError, "审批加载失败", view.Err, nil)
		return
	case StatusEmpty, "":
		if len(view.Approvals) == 0 {
			emptyState(c, t, StatusEmpty, "没有待审记录",
				"所有写操作都需要在这里确认后才会执行。", nil)
			return
		}
	}
	for _, approval := range view.Approvals {
		approval := approval
		ui.Column(c).FillWidth().Gap(8).Padding(16).Radius(12).
			Background(cardColor(t)).Border(1, hairlineColor(t).Alpha(0.55)).
			Shadow(0, 1, 3, 0, cardShadow(t)).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, approval.Title).FontSize(14).FontWeight(600)
				tintedBadge(c, StatusLabel(StatusWaitingApproval), t.Warning)
				ui.Spacer(c)
				if ui.Button(c, "审阅").Clicked() {
					s.selectedApproval = approval.ID
					s.showDiff = true
				}
			})
			ui.Textf(c, "对象：%s · 字段：%s · 动作：%s",
				orUnknown(approval.Diff.Object), orUnknown(approval.Diff.Field),
				orUnknown(approval.Action)).FontSize(12).TextColor(t.TextMuted)
			if approval.IssuedBy != "" {
				ui.Text(c, "发起人："+approval.IssuedBy).FontSize(12).TextColor(t.TextMuted)
			}
			if s.showDiff && s.selectedApproval == approval.ID {
				renderApprovalDiff(c, t, s, approval)
			}
		})
	}
}

// renderApprovalDiff 展示精确差异，并给出批准/拒绝入口。
func renderApprovalDiff(c *ui.Context, t *ui.Theme, s *Shell, approval Approval) {
	diff := approval.Diff
	ui.Column(c).Gap(3).Padding(12).Radius(8).
		Background(subtleColor(t)).Children(func() {
		ui.Text(c, "站点："+orUnknown(diff.Site))
		ui.Text(c, "对象："+orUnknown(diff.Object))
		ui.Text(c, "字段："+orUnknown(diff.Field))
		ui.Text(c, "动作："+orUnknown(diff.Action))
		ui.Text(c, "参数："+describeParamDiff(diff.ParamsOld, diff.ParamsNew))
	})
	ui.Row(c).Gap(8).Children(func() {
		if ui.PrimaryButton(c, "批准").Clicked() {
			if err := s.ResolveApproval(context.Background(), approval.ID, ApprovalApprove); err != nil {
				s.setError(err)
			}
		}
		if ui.Button(c, "拒绝").Clicked() {
			if err := s.ResolveApproval(context.Background(), approval.ID, ApprovalReject); err != nil {
				s.setError(err)
			}
		}
	})
}

// settingsTabs 是设置页的分区。
var settingsTabs = []struct{ ID, Label string }{
	{"general", "常规"},
	{"account", "账号与授权"},
	{"sources", "数据源"},
	{"ai", "AI 与向量"},
	{"automation", "自动化"},
	{"notify", "通知"},
	{"data", "数据与存储"},
	{"advanced", "高级与审计"},
}

// renderSettingsCenter 绘制分区设置页。
func renderSettingsCenter(c *ui.Context, s *Shell) {
	t := c.Theme()
	if s.dep.Settings == nil {
		emptyState(c, t, StatusDependencyMissing, "设置来源未接入", "无法读取账号与运行环境状态。", nil)
		return
	}
	settings, status, err := s.dep.Settings.LoadSettings(context.Background())
	status = normalizeStatus(status, err, 1)
	switch status {
	case StatusError:
		emptyState(c, t, status, "设置读取失败", errText(err), nil)
		return
	case StatusDependencyMissing:
		emptyState(c, t, status, "设置依赖缺失", "账号或运行环境尚未配置。", nil)
		return
	}
	if s.settingsTab == "" {
		s.settingsTab = "general"
	}
	if compactLayout(c) {
		renderSettingsTabsCompact(c, s, t)
		ui.Column(c).FillWidth().Gap(18).Children(func() {
			renderSettingsSection(c, s, t, settings)
		})
		return
	}
	ui.Row(c).FillWidth().AlignItems(ui.Stretch).Gap(16).Children(func() {
		ui.Column(c).Width(190).Shrink(0).Children(func() {
			side := ui.Sidebar(c, &s.settingsTab, func() {
				for _, tab := range settingsTabs {
					ui.SidebarItem(c, tab.ID, settingsTabIcon(tab.ID), tab.Label)
				}
			}).Grow(1).Background(cardColor(t)).Radius(10).Label("设置分区")
			side.Border(1, hairlineColor(t).Alpha(0.55))
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(18).Children(func() {
			renderSettingsSection(c, s, t, settings)
		})
	})
}

// renderSettingsSection 绘制当前设置分区。
func renderSettingsSection(c *ui.Context, s *Shell, t *ui.Theme, settings Settings) {
	switch s.settingsTab {
	case "account":
		renderSettingsAccount(c, s, t, settings)
	case "sources":
		renderSettingsSources(c, s, t, settings)
	case "ai":
		renderSettingsAI(c, s, t)
	case "automation":
		renderSettingsAutomation(c, s, t, settings)
	case "notify":
		renderSettingsNotify(c, s, t)
	case "data":
		renderSettingsData(c, s, t, settings)
	case "advanced":
		renderSettingsAdvanced(c, s, t, settings)
	default:
		renderSettingsGeneral(c, s, t)
	}
}

// renderSettingsTabsCompact 用横向滚动标签代替窄屏下的二级侧栏。
func renderSettingsTabsCompact(c *ui.Context, s *Shell, t *ui.Theme) {
	ui.ScrollHorizontal(c).FillWidth().Children(func() {
		ui.Row(c).Gap(6).Children(func() {
			for _, tab := range settingsTabs {
				tab := tab
				button := ui.Button(c, tab.Label).Padding(4, 10).Radius(8)
				if s.settingsTab == tab.ID {
					button.Background(t.Accent.Alpha(0.12)).TextColor(t.Accent)
				} else {
					button.Background(ui.Transparent).TextColor(t.TextMuted)
				}
				if button.Clicked() {
					s.settingsTab = tab.ID
				}
			}
		})
	})
}

// settingsTabIcon 返回设置分区的图标。
func settingsTabIcon(id string) *ui.SVG {
	switch id {
	case "account":
		return iconApprovals
	case "sources":
		return iconGlobe
	case "ai":
		return iconKnowledge
	case "automation":
		return iconTasks
	case "notify":
		return iconAlert
	case "data":
		return iconKnowledge
	case "advanced":
		return iconReports
	default:
		return iconSettings
	}
}

// renderSettingsGeneral 绘制外观与默认行为。
func renderSettingsGeneral(c *ui.Context, s *Shell, t *ui.Theme) {
	uiCard(c, t, func() {
		sectionHeading(c, t, "主题", "四套 curated 配色，不开放任意颜色")
		choice := 0
		switch s.themeMode {
		case "light":
			choice = 1
		case "dark":
			choice = 2
		}
		ui.Row(c).AlignItems(ui.Center).Gap(12).Children(func() {
			ui.Text(c, "明暗").FontSize(13).Width(90)
			if ui.Segmented(c, &choice, "跟随系统", "浅色", "深色").Label("明暗").Changed() {
				switch choice {
				case 1:
					s.setThemeMode("light")
				case 2:
					s.setThemeMode("dark")
				default:
					s.setThemeMode("system")
				}
			}
		})
		ui.Grid(c).Columns(gridColumns(c, 2)).Gap(10).Children(func() {
			for _, option := range ThemeOptions() {
				option := option
				canvas, cardColorValue := option.Canvas, option.Card
				accent, textColor := option.Accent, option.Text
				if t.Dark {
					canvas, cardColorValue = option.DarkCanvas, option.DarkCard
					accent, textColor = option.DarkAccent, option.DarkText
				}
				selected := s.themeID == option.ID
				card := ui.Column(c).FillWidth().Gap(8).Padding(12).Radius(10).
					Background(canvas).Border(1, hairlineColor(t).Alpha(0.6))
				if selected {
					card.BorderColor(accent).Border(2, accent)
				}
				card.Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Text(c, option.Name).FontSize(14).FontWeight(600).TextColor(textColor).Grow(1)
						if selected {
							tintedBadge(c, "当前", accent)
						}
					})
					ui.Row(c).Gap(5).Children(func() {
						for _, color := range []ui.Color{canvas, cardColorValue, accent, textColor} {
							ui.Box(c).Size(22, 14).Radius(4).Background(color).
								Border(1, textColor.Alpha(0.10))
						}
					})
					ui.Text(c, option.Description).FontSize(11).TextColor(textColor.Alpha(0.65)).MaxLines(2)
					if !selected {
						if ui.Button(c, "使用此主题").Padding(3, 10).Radius(7).
							TextColor(accent).Background(accent.Alpha(0.14)).
							Clicked() {
							s.setThemeID(option.ID)
						}
					}
				})
			}
		})
	})
	uiCard(c, t, func() {
		sectionHeading(c, t, "启动默认值", "下次打开工作台时生效")
		if len(s.sites) == 0 {
			renderStatus(c, t, StatusDependencyMissing, "尚未读取站点，默认站点暂不可选")
		} else {
			labels := make([]string, 0, len(s.sites))
			for _, site := range s.sites {
				labels = append(labels, site.Label)
			}
			current := labels[0]
			for _, site := range s.sites {
				if site.Key == s.defaultSiteKey {
					current = site.Label
				}
			}
			ui.Row(c).AlignItems(ui.Center).Gap(12).Children(func() {
				ui.Text(c, "默认站点").FontSize(13).Width(90)
				if ui.Select(c, &current, labels).Width(260).Label("默认站点").Changed() {
					for _, site := range s.sites {
						if site.Label == current {
							s.setDefaultSite(site.Key)
							break
						}
					}
				}
			})
		}
		choice := 1
		for i, days := range overviewDayOptions {
			if days == s.overviewDays {
				choice = i
			}
		}
		ui.Row(c).AlignItems(ui.Center).Gap(12).Children(func() {
			ui.Text(c, "日期范围").FontSize(13).Width(90)
			if ui.Segmented(c, &choice, "7 天", "28 天", "90 天").Label("默认日期范围").Changed() {
				s.setDefaultOverviewDays(c, overviewDayOptions[choice])
			}
		})
	})
	uiCard(c, t, func() {
		sectionHeading(c, t, "口径", "")
		metaRow(c, t, "时区", "Search Console 默认时区（America/Los_Angeles）", ui.Color{})
		metaRow(c, t, "点击率", "点击次数 ÷ 展示次数", ui.Color{})
		metaRow(c, t, "平均排名", "按展示次数加权的平均排名", ui.Color{})
		ui.Text(c, "首页把 Search Console 的自然搜索与 GA4 的全部渠道并列展示；两者口径不同，不直接相加。").
			FontSize(11).TextColor(t.TextMuted)
	})
}

// renderSettingsAccount 绘制 Google 授权与 GA4 绑定。
func renderSettingsAccount(c *ui.Context, s *Shell, t *ui.Theme, settings Settings) {
	uiCard(c, t, func() {
		ui.Row(c).AlignItems(ui.Center).Gap(12).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, "Google 账号").FontSize(12).TextColor(t.TextMuted)
				ui.Text(c, orUnknown(settings.OAuth)).FontSize(17).FontWeight(600)
			})
			if strings.Contains(settings.OAuth, "已登录") {
				tintedBadge(c, "已授权", t.Success)
			} else {
				tintedBadge(c, "未授权", t.Warning)
			}
		})
		ui.Text(c, "Search Console 与 GA4 共用同一次只读授权；令牌只保存在本机 0600 文件中。").
			FontSize(12).TextColor(t.TextMuted)
		if s.dep.AuthLogin != nil {
			state := s.AuthStateView()
			label := "登录 Google"
			if strings.Contains(settings.OAuth, "已登录") {
				label = "重新登录 Google"
			}
			ui.Row(c).Gap(8).Children(func() {
				if ui.PrimaryButton(c, label).Clicked() {
					s.beginLogin(c)
				}
				if state.Busy {
					ui.Button(c, "等待授权…").Disabled(true)
				}
			})
			s.renderLoginStatus(c, t)
		}
	})
	uiCard(c, t, func() {
		sectionHeading(c, t, "GA4 属性绑定", fmt.Sprintf("%d 个", len(settings.GA4Bindings)))
		if len(settings.GA4Bindings) == 0 {
			ui.Text(c, "还没有手动绑定。首页会先按域名自动匹配；匹配不唯一时可在概览页选择。").
				FontSize(12).TextColor(t.TextMuted)
		} else {
			for key, property := range settings.GA4Bindings {
				label := key
				for _, site := range s.sites {
					if site.Key == key {
						label = site.Label
						break
					}
				}
				metaRow(c, t, label, property, ui.Color{})
			}
		}
		ui.Row(c).Gap(8).Children(func() {
			if ui.Button(c, "打开概览").Clicked() {
				s.NavTo(PanelOverview)
			}
		})
	})
}

// renderSettingsSources 绘制数据源与运行环境。
func renderSettingsSources(c *ui.Context, s *Shell, t *ui.Theme, settings Settings) {
	uiCard(c, t, func() {
		sectionHeading(c, t, "Search Console", fmt.Sprintf("%d 个属性", len(s.sites)))
		if s.currentSite != nil {
			metaRow(c, t, "当前属性", s.currentSite.Domain, ui.Color{})
			metaRow(c, t, "权限", orUnknown(s.currentSite.Connection), ui.Color{})
		}
		ui.Row(c).Gap(8).Children(func() {
			if ui.Button(c, "刷新站点").Clicked() {
				s.beginSiteLoad(c)
			}
			if ui.Button(c, "站点组合").Clicked() {
				s.NavTo(PanelSites)
			}
		})
	})
	uiCard(c, t, func() {
		sectionHeading(c, t, "Google Analytics 4", "首页自动匹配或手动绑定")
		if overview, _, _ := s.overviewSnapshot(); overview != nil && overview.GA4.Connected {
			metaRow(c, t, "属性", overview.GA4.PropertyName, ui.Color{})
			metaRow(c, t, "口径", "全部渠道", ui.Color{})
		} else {
			renderStatus(c, t, StatusDependencyMissing, "进入概览后读取，或尚未绑定")
		}
	})
	uiCard(c, t, func() {
		sectionHeading(c, t, "运行环境", "本机配置")
		ui.Grid(c).Columns(gridColumns(c, 2)).GapX(24).GapY(10).Children(func() {
			metaRow(c, t, "数据库", orUnknown(settings.Database), ui.Color{})
			metaRow(c, t, "浏览器", orUnknown(settings.Browser), ui.Color{})
			metaRow(c, t, "模型", orUnknown(settings.Model), ui.Color{})
			metaRow(c, t, "提供方", orUnknown(settings.Provider), ui.Color{})
			metaRow(c, t, "预算", orUnknown(settings.Budget), ui.Color{})
			metaRow(c, t, "计划任务", orUnknown(settings.Schedules), ui.Color{})
			metaRow(c, t, "通知", orUnknown(settings.Notifications), ui.Color{})
		})
	})
}

// renderSettingsAI 绘制知识库使用的 embedding、rerank 与对话提供方配置。
func renderSettingsAI(c *ui.Context, s *Shell, t *ui.Theme) {
	if !s.aiLoaded {
		cfg, err := aicfg.Load()
		if err != nil {
			s.aiNotice = "读取 AI 配置失败：" + err.Error()
		} else {
			s.aiConfig = cfg
			if cfg.Backend == string(ai.BackendOllama) {
				s.aiBackend = 1
			}
			s.aiTimeout = fmt.Sprint(cfg.TimeoutSeconds)
		}
		s.aiLoaded = true
	}
	uiCard(c, t, func() {
		sectionHeading(c, t, "AI 提供方", "用于文档向量、rerank 与知识库问答")
		ui.Segmented(c, &s.aiBackend, "OpenAI 兼容", "本地 Ollama").Label("AI 后端")
		ui.Text(c, "OpenAI 兼容后端支持 OpenAI、Azure 兼容网关与其他兼容 /v1 接口；Ollama 只访问本机服务。").
			FontSize(11).TextColor(t.TextMuted)
	})
	uiCard(c, t, func() {
		sectionHeading(c, t, "连接", "")
		placeholder := "https://api.openai.com/v1"
		if s.aiBackend == 1 {
			placeholder = "http://127.0.0.1:11434"
		}
		ui.TextInput(c, &s.aiConfig.BaseURL).Placeholder(placeholder).Label("API Base URL")
		ui.TextInput(c, &s.aiConfig.APIKey).Placeholder("sk-…").Label("API Key").Password()
	})
	uiCard(c, t, func() {
		sectionHeading(c, t, "模型", "留空表示不启用对应能力")
		ui.Grid(c).Columns(gridColumns(c, 2)).GapX(24).GapY(10).Children(func() {
			ui.TextInput(c, &s.aiConfig.EmbeddingModel).Placeholder("text-embedding-3-small").
				Label("Embedding 模型")
			ui.TextInput(c, &s.aiConfig.ChatModel).Placeholder("gpt-4o-mini").
				Label("对话模型")
			ui.TextInput(c, &s.aiTimeout).Placeholder("30").Label("请求超时（秒）")
		})
	})
	uiCard(c, t, func() {
		sectionHeading(c, t, "Rerank（可选）", "召回后二次排序，失败时回退本地打分")
		ui.TextInput(c, &s.aiConfig.RerankURL).Placeholder("https://api.example.com/v1/rerank").
			Label("Rerank URL")
		ui.TextInput(c, &s.aiConfig.RerankModel).Placeholder("bge-reranker-v2-m3").
			Label("Rerank 模型")
	})
	uiCard(c, t, func() {
		sectionHeading(c, t, "当前能力", "")
		cfg := s.aiConfig.Normalized()
		if cfg.EmbeddingReady() {
			metaRow(c, t, "向量", cfg.Backend+" · "+cfg.EmbeddingModel, t.Success)
		} else {
			metaRow(c, t, "向量", "未配置，知识库回退到本地特征向量", t.Warning)
		}
		if cfg.ChatReady() {
			metaRow(c, t, "问答", cfg.Backend+" · "+cfg.ChatModel, t.Success)
		} else {
			metaRow(c, t, "问答", "未配置，只提供检索与引用", t.TextMuted)
		}
		if cfg.RerankReady() {
			metaRow(c, t, "Rerank", cfg.RerankURL, t.Success)
		} else {
			metaRow(c, t, "Rerank", "未配置，使用本地混合打分", t.TextMuted)
		}
		ui.Text(c, "AI 配置只保存在本机 ai-config.json（0600）；API Key 不写入日志、任务证据或对话。").
			FontSize(11).TextColor(t.TextMuted)
		ui.Text(c, "启用后，文档分块（embedding）、问题与引用资料（问答）会发送到所配置的服务；Ollama 默认只访问本机。").
			FontSize(11).TextColor(t.Warning)
		ui.Text(c, "切换 embedding 模型后需重建文档向量，否则旧向量按空间隔离、不参与语义召回。").
			FontSize(11).TextColor(t.TextMuted)
	})
	testing, testNotice := s.aiTestSnapshot()
	ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
		if ui.PrimaryButton(c, "保存 AI 配置").Clicked() {
			cfg, err := s.saveAIConfig()
			if err != nil {
				s.aiNotice = "保存失败：" + err.Error()
			} else {
				s.aiConfig = cfg
				if err := s.applyAIConfig(); err != nil {
					s.aiNotice = "配置已保存，但应用到知识库失败：" + err.Error()
				} else {
					s.aiNotice = "AI 配置已保存（0600）"
				}
			}
		}
		if ui.Button(c, "测试连接").Disabled(testing).Clicked() {
			cfg, err := s.saveAIConfig()
			if err != nil {
				s.aiNotice = "配置不正确：" + err.Error()
			} else {
				s.aiConfig = cfg
				if err := s.applyAIConfig(); err != nil {
					s.aiNotice = "配置已保存，但应用到知识库失败：" + err.Error()
				} else {
					s.startAITest(c, cfg)
				}
			}
		}
		if testing {
			ui.Text(c, "正在测试…").FontSize(11).TextColor(t.TextMuted)
		}
	})
	if s.aiNotice != "" {
		ui.Text(c, s.aiNotice).FontSize(11).TextColor(t.TextMuted)
	}
	if testNotice != "" {
		ui.Text(c, testNotice).FontSize(11).TextColor(t.TextMuted)
	}
}

// aiTestSnapshot 读取 AI 连接测试状态。
func (s *Shell) aiTestSnapshot() (bool, string) {
	s.aiTestMu.Lock()
	defer s.aiTestMu.Unlock()
	return s.aiTesting, s.aiTestNotice
}

// startAITest 在后台测试 AI 连接，避免网络请求阻塞界面。
func (s *Shell) startAITest(c *ui.Context, cfg aicfg.Config) {
	s.aiTestMu.Lock()
	if s.aiTesting {
		s.aiTestMu.Unlock()
		return
	}
	s.aiTestToken++
	token := s.aiTestToken
	s.aiTesting = true
	s.aiTestNotice = ""
	s.aiTestMu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		notice := testAIConfig(ctx, cfg)
		s.aiTestMu.Lock()
		if token == s.aiTestToken {
			s.aiTesting = false
			s.aiTestNotice = notice
		}
		s.aiTestMu.Unlock()
		c.Invalidate()
	}()
}

// saveAIConfig 规范化并保存 AI 配置。
func (s *Shell) saveAIConfig() (aicfg.Config, error) {
	cfg := s.aiConfig
	if s.aiBackend == 1 {
		cfg.Backend = string(ai.BackendOllama)
	} else {
		cfg.Backend = string(ai.BackendOpenAI)
	}
	seconds, err := strconv.Atoi(strings.TrimSpace(s.aiTimeout))
	if err != nil || seconds <= 0 {
		seconds = int(ai.DefaultTimeout / time.Second)
	}
	cfg.TimeoutSeconds = seconds
	cfg = cfg.Normalized()
	if _, err := ai.New(cfg.ClientConfig()); err != nil {
		return cfg, err
	}
	if err := aicfg.Save(cfg); err != nil {
		return cfg, err
	}
	s.aiTimeout = fmt.Sprint(cfg.TimeoutSeconds)
	return cfg, nil
}

// applyAIConfig 把已保存的配置应用到打开中的知识库。
func (s *Shell) applyAIConfig() error {
	if s.dep.Documents == nil {
		return nil
	}
	return s.dep.Documents.ReloadAI()
}

// testAIConfig 依次测试配置的向量、对话与 rerank 能力。
func testAIConfig(ctx context.Context, cfg aicfg.Config) string {
	client, err := ai.New(cfg.ClientConfig())
	if err != nil {
		return "测试失败：" + err.Error()
	}
	if !cfg.EmbeddingReady() && !cfg.ChatReady() && !cfg.RerankReady() {
		return "请先填写 embedding 模型、对话模型或 rerank URL"
	}
	var notes []string
	if cfg.EmbeddingReady() {
		vectors, space, err := client.Embed(ctx, []string{"连接测试"})
		if err != nil {
			notes = append(notes, "向量失败："+err.Error())
		} else {
			dim := 0
			if len(vectors) > 0 {
				dim = len(vectors[0])
			}
			notes = append(notes, fmt.Sprintf("向量可用（%s，%d 维）", space, dim))
		}
	}
	if cfg.ChatReady() {
		_, err := client.Chat(ctx, "你是连接测试助手，只回复 OK。", "连接测试")
		if err != nil {
			notes = append(notes, "对话失败："+err.Error())
		} else {
			notes = append(notes, "对话可用")
		}
	}
	if cfg.RerankReady() {
		_, err := client.Rerank(ctx, "连接测试", []string{"测试文档"})
		if err != nil {
			notes = append(notes, "Rerank 失败："+err.Error())
		} else {
			notes = append(notes, "Rerank 可用")
		}
	}
	return strings.Join(notes, "；")
}

// renderSettingsAutomation 绘制自动化执行器状态。
func renderSettingsAutomation(c *ui.Context, s *Shell, t *ui.Theme, settings Settings) {
	running, complete, failed := 0, 0, 0
	if s.dep.Automation != nil {
		for _, task := range s.dep.Automation.List() {
			switch task.Status {
			case automation.StatusQueued, automation.StatusRunning:
				running++
			case automation.StatusComplete:
				complete++
			case automation.StatusFailed:
				failed++
			}
		}
	}
	ui.Grid(c).Columns(gridColumns(c, 3)).Gap(12).Children(func() {
		automationStat(c, t, "运行中", running, t.Accent)
		automationStat(c, t, "已完成", complete, t.Success)
		automationStat(c, t, "失败", failed, t.Danger)
	})
	uiCard(c, t, func() {
		sectionHeading(c, t, "执行器", orUnknown(settings.Schedules))
		state := SchedulerStatus()
		if state.Running {
			ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
				tintedBadge(c, "常驻执行器运行中", t.Success)
				ui.Text(c, fmt.Sprintf("PID %d · %d 个计划 · %s 更新",
					state.PID, state.Schedules, state.UpdatedAt.Local().Format("15:04:05"))).
					FontSize(11).TextColor(t.TextMuted)
			})
		} else {
			renderStatus(c, t, StatusDependencyMissing, "常驻执行器未运行；桌面关闭后计划任务暂停")
			if state.Binary == "" {
				ui.Text(c, "未找到 mygo-seo-scheduler；发行包会与桌面一起安装。").
					FontSize(11).TextColor(t.TextMuted)
			} else if ui.PrimaryButton(c, "启动常驻执行器").Clicked() {
				if s.dep.Automation != nil {
					s.dep.Automation.StopScheduler()
				}
				if err := StartScheduler(); err != nil {
					s.schedulerNotice = "启动失败：" + err.Error()
				} else {
					s.schedulerNotice = "已启动，状态将在刷新后更新"
				}
			}
		}
		if s.schedulerNotice != "" {
			ui.Text(c, s.schedulerNotice).FontSize(11).TextColor(t.TextMuted)
		}
		ui.Text(c, "常驻执行器读取本机自动化计划与通知配置；关闭桌面后仍按计划运行。").
			FontSize(11).TextColor(t.TextMuted)
		metaRow(c, t, "预算", orUnknown(settings.Budget), ui.Color{})
		metaRow(c, t, "通知", orUnknown(settings.Notifications), ui.Color{})
		ui.Row(c).Gap(8).Children(func() {
			if ui.PrimaryButton(c, "打开自动化").Clicked() {
				s.NavTo(PanelAutomation)
			}
			if ui.Button(c, "刷新状态").Clicked() {
				s.schedulerNotice = ""
			}
		})
	})
}

// renderSettingsData 绘制本机存储与数据合规。
func renderSettingsData(c *ui.Context, s *Shell, t *ui.Theme, settings Settings) {
	uiCard(c, t, func() {
		sectionHeading(c, t, "本机存储", "SQLite 单文件，不需要安装数据库服务")
		metaRow(c, t, "配置目录", orUnknown(settings.ConfigRoot), ui.Color{})
		metaRow(c, t, "SQLite", "mygo-seo.db（任务、计划、记忆、文档、排名、官方数据缓存）", ui.Color{})
		metaRow(c, t, "偏好", "workspace-prefs.json", ui.Color{})
		metaRow(c, t, "通知", "notifications.json（0600）", ui.Color{})
		metaRow(c, t, "AI 配置", "ai-config.json（0600）", ui.Color{})
		metaRow(c, t, "数据缓存", "api_cache · 约 15 分钟后台刷新", ui.Color{})
		metaRow(c, t, "GA4 绑定", "ga4-bindings.json", ui.Color{})
		metaRow(c, t, "令牌", "tokens.json（0600，不包含 OAuth secret）", ui.Color{})
		ui.Text(c, "旧版 automation-tasks.json / memory.json / rank-tracking.json 会在首次启动时自动导入，原文件保留。").
			FontSize(11).TextColor(t.TextMuted)
	})
	uiCard(c, t, func() {
		sectionHeading(c, t, "备份与删除", "遵循运维文档")
		metaRow(c, t, "备份", orUnknown(settings.Backup), ui.Color{})
		metaRow(c, t, "数据删除", orUnknown(settings.DataDeletion), ui.Color{})
		ui.Text(c, "删除本机配置会同时移除账号令牌、偏好与本地任务；站点数据仍保留在 Google 侧。").
			FontSize(11).TextColor(t.TextMuted)
	})
	uiCard(c, t, func() {
		sectionHeading(c, t, "隐私", "")
		ui.Text(c, "应用不发送遥测、反馈或业务数据；日志与任务证据不写入 OAuth token、secret 或原始 GSC/GA4 行。").
			FontSize(12).TextColor(t.TextMuted)
	})
}

// renderSettingsAdvanced 绘制诊断与操作审计。
func renderSettingsAdvanced(c *ui.Context, s *Shell, t *ui.Theme, settings Settings) {
	uiCard(c, t, func() {
		sectionHeading(c, t, "诊断", "")
		metaRow(c, t, "数据库", orUnknown(settings.Database), ui.Color{})
		metaRow(c, t, "浏览器", orUnknown(settings.Browser), ui.Color{})
		metaRow(c, t, "提供方", orUnknown(settings.Provider), ui.Color{})
		ui.Row(c).Gap(8).Children(func() {
			if ui.Button(c, "刷新站点").Clicked() {
				s.beginSiteLoad(c)
			}
			if ui.Button(c, "本地任务").Tooltip("查看 SQLite 自动化任务、步骤、事件与证据").
				Clicked() {
				s.NavTo(PanelTasks)
			}
		})
	})
	sectionHeading(c, t, "操作审计", "按站点作用域")
	if s.currentSite == nil {
		renderStatus(c, t, StatusDependencyMissing, "先选择站点")
		return
	}
	if s.dep.Audit == nil {
		renderStatus(c, t, StatusDependencyMissing, "审计数据源未接入")
		return
	}
	entries, status, err := s.dep.Audit.ListAudit(context.Background(), s.currentSite.Scope(), s.currentSite.Key)
	status = normalizeStatus(status, err, len(entries))
	switch status {
	case StatusError:
		renderStatus(c, t, status, "审计加载失败："+errText(err))
		return
	case StatusEmpty:
		renderStatus(c, t, status, "暂无审计记录")
		return
	}
	ui.Column(c).Gap(6).Children(func() {
		for _, entry := range entries {
			ui.Textf(c, "%s · %s · %s · %s · %s",
				entry.At, entry.Actor, entry.Operation, entry.Target, entry.Outcome).
				FontSize(12).TextColor(t.TextMuted)
		}
	})
}

// renderSettingsNotify 绘制 Webhook、Telegram 与 SMTP 通知配置。
func renderSettingsNotify(c *ui.Context, s *Shell, t *ui.Theme) {
	if s.dep.Notifications == nil {
		emptyState(c, t, StatusDependencyMissing, "通知来源未接入",
			"无法读写本机通知配置。", nil)
		return
	}
	if !s.notifyLoaded {
		cfg, err := s.dep.Notifications.Load()
		if err != nil {
			s.notifyNotice = "读取通知配置失败：" + err.Error()
		} else {
			s.notifyConfig = cfg
			if cfg.Email.Port <= 0 {
				s.notifyConfig.Email.Port = 587
			}
			s.notifyEmailPort = fmt.Sprint(s.notifyConfig.Email.Port)
		}
		s.notifyLoaded = true
	}
	uiCard(c, t, func() {
		sectionHeading(c, t, "通知", "任务完成/失败时推送到外部渠道")
		ui.Checkbox(c, &s.notifyConfig.Enabled, "启用外部通知")
		ui.Text(c, "Webhook 支持 HMAC 签名；Telegram 使用 Bot API；邮件使用 SMTP STARTTLS（推荐 587 端口）。").
			FontSize(11).TextColor(t.TextMuted)
	})
	uiCard(c, t, func() {
		sectionHeading(c, t, "Webhook", "")
		ui.TextInput(c, &s.notifyConfig.WebhookURL).Placeholder("https://example.com/hooks/seo").
			Label("Webhook URL")
		ui.TextInput(c, &s.notifyConfig.WebhookSecret).Placeholder("可选签名密钥").
			Label("Webhook 签名密钥").Password()
	})
	uiCard(c, t, func() {
		sectionHeading(c, t, "Telegram", "")
		ui.TextInput(c, &s.notifyConfig.TelegramToken).Placeholder("Bot token").
			Label("Telegram Bot Token").Password()
		ui.TextInput(c, &s.notifyConfig.TelegramChatID).Placeholder("chat id").
			Label("Telegram Chat ID")
	})
	uiCard(c, t, func() {
		sectionHeading(c, t, "邮件", "SMTP")
		ui.Checkbox(c, &s.notifyConfig.Email.Enabled, "启用邮件通知")
		ui.Grid(c).Columns(gridColumns(c, 2)).GapX(24).GapY(8).Children(func() {
			ui.TextInput(c, &s.notifyConfig.Email.Host).Placeholder("smtp.example.com").
				Label("SMTP Host")
			ui.TextInput(c, &s.notifyEmailPort).Placeholder("587").Label("SMTP 端口")
			ui.TextInput(c, &s.notifyConfig.Email.Username).Placeholder("SMTP 用户名（可选）").
				Label("SMTP 用户名")
			ui.TextInput(c, &s.notifyConfig.Email.Password).Placeholder("SMTP 密码（可选）").
				Label("SMTP 密码").Password()
			ui.TextInput(c, &s.notifyConfig.Email.From).Placeholder("发件人邮箱").
				Label("发件人")
			ui.TextInput(c, &s.notifyConfig.Email.To).Placeholder("收件人邮箱").
				Label("收件人")
		})
	})
	ui.Row(c).Gap(8).Children(func() {
		if ui.PrimaryButton(c, "保存通知设置").Clicked() {
			if err := s.saveNotifyConfig(); err != nil {
				s.notifyNotice = "保存失败：" + err.Error()
			} else {
				s.notifyNotice = "通知设置已保存（0600）"
			}
		}
		if ui.Button(c, "发送测试通知").Clicked() {
			if err := s.saveNotifyConfig(); err != nil {
				s.notifyNotice = "配置不正确：" + err.Error()
			} else {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				err := s.dep.Notifications.SendTest(ctx, s.notifyConfig)
				cancel()
				if err != nil {
					s.notifyNotice = "测试失败：" + err.Error()
				} else {
					s.notifyNotice = "测试通知已发送"
				}
			}
		}
	})
	if s.notifyNotice != "" {
		ui.Text(c, s.notifyNotice).FontSize(11).TextColor(t.TextMuted)
	}
	if at, errText := s.dep.Notifications.LastStatus(); !at.IsZero() {
		status := "最近发送成功 · " + at.Local().Format("01-02 15:04")
		if errText != "" {
			status = "最近发送失败 · " + errText
		}
		ui.Text(c, status).FontSize(10).TextColor(t.TextMuted)
	}
}

// saveNotifyConfig 校验并保存通知配置。
func (s *Shell) saveNotifyConfig() error {
	port, err := strconv.Atoi(strings.TrimSpace(s.notifyEmailPort))
	if err != nil || port <= 0 {
		port = 587
	}
	s.notifyConfig.Email.Port = port
	return s.dep.Notifications.Save(s.notifyConfig)
}
