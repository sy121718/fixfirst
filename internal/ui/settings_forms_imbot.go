package ui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/imbot"
)

const (
	imbotSettingsAction   = "settings-imbot"
	imbotManualBindAction = "settings-imbot-manual-bind"
)

type imbotForms struct {
	imbotLoaded      bool
	imbotConfig      imbot.Config
	imbotDraft       imbot.Config
	imbotAggregateMs string
	imbotNotice      string

	imbotTestCheck   settingsCheck
	imbotReportCheck settingsCheck

	manualPlatformIdx int
	manualChatTypeIdx int
	manualChatID      string
	manualLabel       string
}

func (s *Shell) readIMBotSettings() bool {
	cfg, err := s.dep.IMBot.Load()
	if err != nil {
		s.imbotLoaded = false
		s.imbotNotice = "读取机器人配置失败。请检查本机 imbot.json 后重试，不会覆盖原配置。"
		return false
	}
	if !s.imbotLoaded {
		s.imbotNotice = ""
	}
	s.imbotConfig = cfg
	s.imbotLoaded = true
	return true
}

// renderSettingsIMBot 绘制飞书、Telegram 与 QQ 内置机器人的状态、绑定与配置抽屉。
// 摘要和状态文本绝不展示 AppSecret、BotToken、AccessToken 或上游错误原文。
func renderSettingsIMBot(c *ui.Context, s *Shell, t *ui.Theme) {
	if s.dep.IMBot == nil {
		emptyState(c, t, StatusDependencyMissing, "机器人服务未接入", "无法读写本机机器人配置。", nil)
		return
	}
	if !s.imbotLoaded && s.imbotNotice == "" {
		s.readIMBotSettings()
	}
	if !s.imbotLoaded {
		settingsReadFailure(c, t, s.imbotNotice, s.readIMBotSettings)
		return
	}

	cfg := s.imbotConfig
	status := s.dep.IMBot.Status()
	testBusy := s.imbotTestCheck.busy()
	reportBusy := s.imbotReportCheck.busy()

	uiCard(c, t, func() {
		state := "未启用"
		if cfg.Enabled {
			state = "已启用"
		}
		sectionHeading(c, t, "机器人接入（飞书 / Telegram / QQ）", state)
		metaRow(c, t, "运行宿主", imbotOwnerText(status), ui.Color{})
		for _, p := range imbot.AllPlatforms() {
			ps := status.Platforms[p]
			metaRow(c, t, imbot.PlatformLabel(p), imbotPlatformStatusText(cfg, p, ps), ui.Color{})
		}
		if s.imbotTestCheck.result != "" {
			metaRow(c, t, "最近连通性测试", s.imbotTestCheck.result, ui.Color{})
		}
		if s.imbotReportCheck.result != "" {
			metaRow(c, t, "最近测试日报", s.imbotReportCheck.result, ui.Color{})
		}
		if cfg.PendingBind != nil && time.Now().UTC().Before(cfg.PendingBind.ExpiresAt) {
			metaRow(c, t, "待使用绑定码", fmt.Sprintf("%s（有效期至 %s）",
				cfg.PendingBind.Code, cfg.PendingBind.ExpiresAt.Local().Format("15:04")), t.Accent)
			settingsNote(c, "向已连接的飞书、Telegram 或 QQ 机器人发送：/bind "+cfg.PendingBind.Code, t.TextMuted)
		}
		settingsNote(c, s.imbotNotice, t.TextMuted)
		ui.Row(c).Gap(8).Children(func() {
			if primaryButton(c, "配置机器人").Clicked() && s.readIMBotSettings() {
				s.imbotDraft = s.imbotConfig.Clone()
				s.imbotAggregateMs = strconv.Itoa(s.imbotDraft.AggregateMs)
				s.openAction(imbotSettingsAction)
			}
			if ui.Button(c, "生成绑定码").Clicked() {
				s.generateIMBotPairingCode()
			}
			if ui.Button(c, "刷新状态").Clicked() {
				s.readIMBotSettings()
				c.Invalidate()
			}
			if ui.Button(c, "发送测试日报").Disabled(reportBusy || !cfg.Enabled || !cfg.HasReportTargets()).Clicked() {
				s.triggerTestReport(c, cfg)
			}
		})
	})

	uiCard(c, t, func() {
		sectionHeading(c, t, "已绑定会话与每日汇报", fmt.Sprintf("%d 个会话", len(cfg.Bindings)))
		if len(cfg.Bindings) == 0 {
			settingsNote(c, "尚无已绑定会话。点击上方「生成绑定码」并在飞书/Telegram/QQ 中发送 /bind <绑定码>，即可完成安全授权并开启日报推送。", t.TextMuted)
		} else {
			for _, binding := range cfg.Bindings {
				b := binding
				rowKey := string(b.Platform) + ":" + b.ChatID
				ui.Row(c.Key("bind-row:" + rowKey)).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
					tintedBadge(c, imbot.PlatformLabel(b.Platform), t.Accent)
					title := b.Label
					if title == "" {
						title = b.ChatID
					}
					ui.Text(c, title).FontSize(13).Grow(1)
					recv := b.ReceiveReports
					if ui.Checkbox(c.Key("recv:"+rowKey), &recv, "接收每日汇报").Changed() {
						s.toggleBindingReport(b.Platform, b.ChatID, recv)
					}
					if ui.Button(c.Key("unbind:"+rowKey), "解除绑定").Clicked() {
						s.unbindChat(b.Platform, b.ChatID)
					}
				})
			}
		}
		ui.Row(c).Gap(8).Children(func() {
			if ui.Button(c, "手动添加会话").Clicked() {
				s.manualPlatformIdx = 0
				s.manualChatTypeIdx = 0
				s.manualChatID = ""
				s.manualLabel = ""
				s.openAction(imbotManualBindAction)
			}
		})
	})

	if s.actionOpen(imbotManualBindAction) {
		s.renderIMBotManualBindDrawer(c, t)
	}
	if s.actionOpen(imbotSettingsAction) {
		s.renderIMBotConfigDrawer(c, t, testBusy)
	}
}

func (s *Shell) renderIMBotManualBindDrawer(c *ui.Context, t *ui.Theme) {
	s.renderAction(c, actionSpec{ID: imbotManualBindAction, Title: "手动添加绑定会话", Drawer: true}, func() {
		settingsNote(c, "也可直接在聊天窗口发送 `/bind <绑定码>` 自动完成绑定，无需手动填写会话 ID。", t.TextMuted)
		formField(c, t, "平台", func() {
			segmented(c, &s.manualPlatformIdx, "飞书", "Telegram", "QQ").Label("绑定平台")
		})
		formField(c, t, "会话类型", func() {
			segmented(c, &s.manualChatTypeIdx, "私聊", "群聊").Label("会话类型")
		})
		settingsInput(c, t, "会话 ID（Chat ID / 群号 / QQ号）", &s.manualChatID, "例如 oc_xxx / 123456789", false)
		settingsInput(c, t, "备注名称（可选）", &s.manualLabel, "例如 运营日报群", false)
	}, func() {
		chatID := strings.TrimSpace(s.manualChatID)
		if primaryButton(c, "添加绑定").Disabled(chatID == "").Clicked() {
			platforms := imbot.AllPlatforms()
			platform := platforms[s.manualPlatformIdx%len(platforms)]
			chatType := imbot.ChatPrivate
			if s.manualChatTypeIdx == 1 {
				chatType = imbot.ChatGroup
			}
			label := strings.TrimSpace(s.manualLabel)
			if label == "" {
				label = imbot.PlatformLabel(platform) + " · " + chatID
			}
			if s.readIMBotSettings() {
				next := s.imbotConfig.Clone()
				next.UpsertBinding(imbot.BoundChat{
					Platform:       platform,
					ChatID:         chatID,
					ChatType:       chatType,
					ReceiveReports: true,
					Label:          label,
					BoundAt:        time.Now().UTC(),
				})
				if err := s.dep.IMBot.Save(next); err != nil {
					s.imbotNotice = "保存绑定失败：" + err.Error()
				} else {
					s.imbotConfig = next
					s.imbotNotice = "已添加绑定会话"
					s.closeAction()
				}
			}
		}
	})
}

func (s *Shell) renderIMBotConfigDrawer(c *ui.Context, t *ui.Theme, testBusy bool) {
	dirty := !s.imbotDraft.Equal(s.imbotConfig) || s.imbotAggregateMs != strconv.Itoa(s.imbotConfig.AggregateMs)
	s.renderAction(c, actionSpec{ID: imbotSettingsAction, Title: "机器人接入配置", Drawer: true, Dirty: dirty}, func() {
		settingsNote(c, "凭据仅保存在本机 imbot.json（0600）。常驻调度器运行时会自动热重载。", t.TextMuted)
		settingsNote(c, s.imbotNotice, t.TextMuted)
		draft, problem := s.imbotDraftConfig()
		settingsNote(c, problem, t.Warning)

		ui.Checkbox(c, &s.imbotDraft.Enabled, "启用机器人接入")
		ui.Checkbox(c, &s.imbotDraft.GroupRequireAt, "群聊需 @机器人 才触发 AI 对话（斜杠指令可直接触发）")
		ui.Checkbox(c, &s.imbotDraft.AllowWriteConfirm, "写入与付费操作需发送 /confirm 确认码")
		ui.Checkbox(c, &s.imbotDraft.AIDigest, "每日汇报附加 AI 重点解读")
		settingsInput(c, t, "默认站点（可选）", &s.imbotDraft.DefaultSite, "例如 sc-domain:example.com", false)
		settingsInput(c, t, "AI 连接 ID（留空用默认）", &s.imbotDraft.AIProfileID, "留空使用默认 AI 配置", false)
		settingsInput(c, t, "消息防抖聚合（毫秒）", &s.imbotAggregateMs, "1200", false)

		sectionHeading(c, t, "飞书（官方 WebSocket 长连接）", "无需公网 IP")
		ui.Checkbox(c, &s.imbotDraft.Feishu.Enabled, "启用飞书机器人")
		feishuDomainChoice := 0
		if strings.Contains(s.imbotDraft.Feishu.Domain, "larksuite.com") {
			feishuDomainChoice = 1
		}
		formField(c, t, "飞书平台", func() {
			if segmented(c, &feishuDomainChoice, "国内飞书", "国际 Lark").Label("飞书平台").Changed() {
				if feishuDomainChoice == 1 {
					s.imbotDraft.Feishu.Domain = "https://open.larksuite.com"
				} else {
					s.imbotDraft.Feishu.Domain = "https://open.feishu.cn"
				}
			}
		})
		settingsInput(c, t, "飞书 App ID", &s.imbotDraft.Feishu.AppID, "cli_xxx", false)
		settingsInput(c, t, "飞书 App Secret", &s.imbotDraft.Feishu.AppSecret, "App Secret", true)
		ui.Checkbox(c, &s.imbotDraft.Feishu.UseCard, "使用飞书交互卡片回复与推日报")

		sectionHeading(c, t, "Telegram（长轮询）", "自动复用网络代理设置")
		ui.Checkbox(c, &s.imbotDraft.Telegram.Enabled, "启用 Telegram 机器人")
		settingsInput(c, t, "Telegram Bot Token", &s.imbotDraft.Telegram.BotToken, "123456:ABC...", true)

		sectionHeading(c, t, "QQ（OneBot v11 WebSocket）", "适配 NapCat / Lagrange")
		ui.Checkbox(c, &s.imbotDraft.QQ.Enabled, "启用 QQ 机器人")
		qqModeChoice := 0
		if s.imbotDraft.QQ.Mode == "reverse_ws" {
			qqModeChoice = 1
		}
		formField(c, t, "QQ 连接模式", func() {
			if segmented(c, &qqModeChoice, "正向 WS（连协议端）", "反向 WS（监听本地）").Label("QQ 连接模式").Changed() {
				if qqModeChoice == 1 {
					s.imbotDraft.QQ.Mode = "reverse_ws"
				} else {
					s.imbotDraft.QQ.Mode = "forward_ws"
				}
			}
		})
		if s.imbotDraft.QQ.Mode == "reverse_ws" {
			settingsInput(c, t, "QQ 反向 WS 监听地址", &s.imbotDraft.QQ.ListenAddr, "127.0.0.1:8082", false)
		} else {
			settingsInput(c, t, "OneBot WebSocket 地址", &s.imbotDraft.QQ.WSURL, "ws://127.0.0.1:3001", false)
		}
		settingsInput(c, t, "OneBot Access Token", &s.imbotDraft.QQ.AccessToken, "可选，若协议端开启鉴权则填写", true)
		_ = draft
	}, func() {
		draft, problem := s.imbotDraftConfig()
		if primaryButton(c, "保存机器人设置").Disabled(testBusy || problem != "").Clicked() {
			s.submitIMBotSettings(draft, false, "", c)
		}
		if ui.Button(c, "测试飞书").Disabled(testBusy || problem != "" || !draft.Feishu.Enabled).Clicked() {
			s.submitIMBotSettings(draft, true, imbot.PlatformFeishu, c)
		}
		if ui.Button(c, "测试 Telegram").Disabled(testBusy || problem != "" || !draft.Telegram.Enabled).Clicked() {
			s.submitIMBotSettings(draft, true, imbot.PlatformTelegram, c)
		}
		if ui.Button(c, "测试 QQ").Disabled(testBusy || problem != "" || !draft.QQ.Enabled).Clicked() {
			s.submitIMBotSettings(draft, true, imbot.PlatformQQ, c)
		}
	})
}

func (s *Shell) imbotDraftConfig() (imbot.Config, string) {
	cfg := s.imbotDraft.Clone()
	msText := strings.TrimSpace(s.imbotAggregateMs)
	if msText == "" {
		msText = "1200"
	}
	ms, err := strconv.Atoi(msText)
	if err != nil || ms < 100 || ms > 10000 {
		return cfg, "消息防抖聚合时间必须是 100 至 10000 之间的毫秒数。"
	}
	cfg.AggregateMs = ms
	cfg = cfg.Normalized()
	if err := cfg.Validate(); err != nil {
		return cfg, err.Error()
	}
	return cfg, ""
}

func (s *Shell) submitIMBotSettings(cfg imbot.Config, runTest bool, platform imbot.Platform, c *ui.Context) {
	source := s.dep.IMBot
	if saved, err := source.Load(); err != nil || !saved.Equal(s.imbotConfig) {
		s.imbotNotice = "本机机器人配置已变化或无法读取，未保存。草稿已保留；重新打开可载入最新配置。"
		return
	}
	if err := source.Save(cfg); err != nil {
		s.imbotNotice = "保存机器人设置失败，请检查本机目录权限后重试。草稿已保留。"
		return
	}
	saved, err := source.Load()
	if err != nil {
		saved = cfg
	}
	s.imbotConfig = saved
	s.imbotDraft = saved.Clone()
	s.imbotAggregateMs = strconv.Itoa(saved.AggregateMs)
	s.imbotNotice = "机器人设置已保存（0600）"
	if !runTest {
		s.closeAction()
		return
	}
	s.imbotTestCheck.start(c, 20*time.Second, func(ctx context.Context) string {
		botName, testErr := source.TestPlatform(ctx, saved, platform)
		if testErr != nil {
			return fmt.Sprintf("%s 测试失败：%s", imbot.PlatformLabel(platform), testErr.Error())
		}
		return fmt.Sprintf("%s 已连通（%s）", imbot.PlatformLabel(platform), botName)
	})
}

func (s *Shell) generateIMBotPairingCode() {
	if !s.readIMBotSettings() {
		return
	}
	code, err := s.dep.IMBot.GeneratePairingCode()
	if err != nil {
		s.imbotNotice = "生成绑定码失败：" + err.Error()
		return
	}
	s.readIMBotSettings()
	s.imbotNotice = "已生成 10 分钟有效的绑定码：" + code.Code
}

func (s *Shell) triggerTestReport(c *ui.Context, cfg imbot.Config) {
	source := s.dep.IMBot
	s.imbotReportCheck.start(c, 30*time.Second, func(ctx context.Context) string {
		if err := source.SendTestReport(ctx, cfg); err != nil {
			return "测试日报发送失败：" + err.Error()
		}
		return "测试日报已发送到已绑定会话"
	})
}

func (s *Shell) toggleBindingReport(platform imbot.Platform, chatID string, receive bool) {
	if !s.readIMBotSettings() {
		return
	}
	next := s.imbotConfig.Clone()
	for i := range next.Bindings {
		if next.Bindings[i].Platform == platform && next.Bindings[i].ChatID == chatID {
			next.Bindings[i].ReceiveReports = receive
		}
	}
	if err := s.dep.IMBot.Save(next); err != nil {
		s.imbotNotice = "更新日报订阅状态失败"
		return
	}
	s.imbotConfig = next
}

func (s *Shell) unbindChat(platform imbot.Platform, chatID string) {
	if !s.readIMBotSettings() {
		return
	}
	next := s.imbotConfig.Clone()
	if !next.RemoveBinding(platform, chatID) {
		return
	}
	if err := s.dep.IMBot.Save(next); err != nil {
		s.imbotNotice = "解除绑定失败"
		return
	}
	s.imbotConfig = next
	s.imbotNotice = "已解除会话绑定"
}

func imbotOwnerText(st imbot.RuntimeStatus) string {
	if !st.Enabled {
		return "未启用"
	}
	switch st.OwnerRole {
	case "scheduler":
		return fmt.Sprintf("常驻调度器托管中（PID %d）", st.OwnerPID)
	case "desktop":
		return fmt.Sprintf("桌面端运行中（PID %d）", st.OwnerPID)
	default:
		return "等待启动"
	}
}

func imbotPlatformStatusText(cfg imbot.Config, p imbot.Platform, st imbot.AdapterStatus) string {
	enabled := false
	switch p {
	case imbot.PlatformFeishu:
		enabled = cfg.Feishu.Enabled
	case imbot.PlatformTelegram:
		enabled = cfg.Telegram.Enabled
	case imbot.PlatformQQ:
		enabled = cfg.QQ.Enabled
	}
	if !enabled {
		return "未启用"
	}
	if !cfg.Enabled {
		return "已配置（全局总开关未开启）"
	}
	if st.Connected {
		if st.BotName != "" {
			return "已连接 · " + st.BotName
		}
		return "已连接"
	}
	if st.LastError != "" {
		return "未连接 · " + st.LastError
	}
	return "连接中 / 等待接入"
}
