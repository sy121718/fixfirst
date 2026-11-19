package ui

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/notify"
)

const notifySettingsAction = "settings-notifications"

func (s *Shell) readNotifySettings() bool {
	cfg, err := s.dep.Notifications.Load()
	if err != nil {
		s.notifyLoaded, s.notifyNotice = false, "读取通知配置失败。请检查本机 notifications.json 后重试，不会覆盖原配置。"
		return false
	}
	if !s.notifyLoaded {
		s.notifyNotice = ""
	}
	s.notifyConfig, s.notifyLoaded = cfg, true
	return true
}

func notifyPortText(port int) string {
	if port == 0 {
		return "587"
	}
	return strconv.Itoa(port)
}

// renderSettingsNotify 的摘要只展示渠道名和状态，不显示目的地址、凭据或上游错误原文。
func renderSettingsNotify(c *ui.Context, s *Shell, t *ui.Theme) {
	if s.dep.Notifications == nil {
		emptyState(c, t, StatusDependencyMissing, "通知来源未接入", "无法读写本机通知配置。", nil)
		return
	}
	if !s.notifyLoaded && s.notifyNotice == "" {
		s.readNotifySettings()
	}
	if !s.notifyLoaded {
		settingsReadFailure(c, t, s.notifyNotice, s.readNotifySettings)
		return
	}
	busy := s.notifyCheck.busy()
	result := s.notifyCheck.result
	if busy {
		result = "正在发送测试通知…"
	} else if result == "" {
		result = "尚未测试"
	}
	cfg := s.notifyConfig
	uiCard(c, t, func() {
		state := "未启用"
		if cfg.Enabled {
			state = "已启用"
		}
		sectionHeading(c, t, "外部通知", state)
		var channels []string
		if cfg.WebhookURL != "" {
			channels = append(channels, "Webhook")
		}
		if cfg.TelegramToken != "" && cfg.TelegramChatID != "" {
			channels = append(channels, "Telegram")
		}
		if cfg.Email.Enabled {
			channels = append(channels, "邮件")
		}
		if len(channels) == 0 {
			channels = append(channels, "无")
		}
		metaRow(c, t, "已配置渠道", strings.Join(channels, " / "), ui.Color{})
		metaRow(c, t, "最近测试通知", result, ui.Color{})
		if at, errText := s.dep.Notifications.LastStatus(); !at.IsZero() {
			status := "发送成功"
			if errText != "" {
				status = "发送失败"
			}
			metaRow(c, t, "最近发送", status+" · "+at.Local().Format("01-02 15:04"), ui.Color{})
		}
		settingsNote(c, s.notifyNotice, t.TextMuted)
		if ui.Button(c, "配置通知渠道").Clicked() && s.readNotifySettings() {
			s.notifyDraft, s.notifyEmailPort = s.notifyConfig, notifyPortText(s.notifyConfig.Email.Port)
			s.openAction(notifySettingsAction)
		}
	})
	if !s.actionOpen(notifySettingsAction) {
		return
	}
	dirty := s.notifyDraft != s.notifyConfig || s.notifyEmailPort != notifyPortText(s.notifyConfig.Email.Port)
	s.renderAction(c, actionSpec{ID: notifySettingsAction, Title: "通知渠道配置", Drawer: true, Dirty: dirty}, func() {
		settingsNote(c, "启用后会向配置的渠道发送任务结果；测试会先保存，再向所有配置的渠道实际发送一条测试通知。", t.Warning)
		settingsNote(c, s.notifyNotice, t.TextMuted)
		settingsNote(c, "最近测试通知："+result, t.TextMuted)
		draft, problem := s.notifyDraftConfig()
		settingsNote(c, problem, t.Warning)
		if problem == "" && (!draft.Enabled || !hasChannel(draft)) {
			settingsNote(c, "测试通知需要启用外部通知并配置至少一个有效渠道。", t.TextMuted)
		}
		ui.Checkbox(c, &s.notifyDraft.Enabled, "启用外部通知")
		settingsInput(c, t, "Webhook URL", &s.notifyDraft.WebhookURL, "https://example.com/hooks/seo", true)
		settingsInput(c, t, "Webhook 签名密钥", &s.notifyDraft.WebhookSecret, "可选，用于 HMAC 签名", true)
		settingsInput(c, t, "Telegram Bot Token", &s.notifyDraft.TelegramToken, "Bot token", true)
		settingsInput(c, t, "Telegram Chat ID", &s.notifyDraft.TelegramChatID, "chat id", false)
		ui.Checkbox(c, &s.notifyDraft.Email.Enabled, "启用邮件通知")
		settingsInput(c, t, "SMTP Host", &s.notifyDraft.Email.Host, "smtp.example.com", false)
		settingsInput(c, t, "SMTP 端口", &s.notifyEmailPort, "587", false)
		settingsInput(c, t, "SMTP 用户名", &s.notifyDraft.Email.Username, "可选", false)
		settingsInput(c, t, "SMTP 密码", &s.notifyDraft.Email.Password, "可选", true)
		settingsInput(c, t, "发件人", &s.notifyDraft.Email.From, "发件邮箱", false)
		settingsInput(c, t, "收件人", &s.notifyDraft.Email.To, "单个收件邮箱", false)
		settingsNote(c, "凭据仅保存在本机 notifications.json（0600）。邮件支持 SMTP STARTTLS，推荐使用 587 端口。", t.TextMuted)
	}, func() {
		draft, problem := s.notifyDraftConfig()
		if ui.PrimaryButton(c, "保存通知设置").Disabled(busy || problem != "").Clicked() {
			s.submitNotifySettings(c, draft, false)
		}
		if ui.Button(c, "保存并发送测试通知").Disabled(busy || problem != "" || !draft.Enabled || !hasChannel(draft)).Clicked() {
			s.submitNotifySettings(c, draft, true)
		}
	})
}

func (s *Shell) notifyDraftConfig() (notify.Config, string) {
	cfg := s.notifyDraft
	port, err := strconv.Atoi(strings.TrimSpace(s.notifyEmailPort))
	if err != nil || port < 1 || port > 65535 {
		return cfg, "SMTP 端口必须是 1 至 65535 之间的整数。"
	}
	cfg.Email.Port = port
	if err := cfg.Validate(); err != nil {
		return cfg, err.Error() // notify.Validate 的错误仅包含字段名，不包含输入值。
	}
	return cfg, ""
}

func (s *Shell) submitNotifySettings(c *ui.Context, cfg notify.Config, test bool) {
	source := s.dep.Notifications
	if saved, err := source.Load(); err != nil || saved != s.notifyConfig {
		s.notifyNotice = "本机通知配置已变化或无法读取，未保存。草稿已保留；重新打开可载入最新配置。"
		return
	}
	if err := source.Save(cfg); err != nil {
		s.notifyNotice = "保存通知设置失败，请检查本机目录权限后重试。草稿已保留。"
		return
	}
	s.notifyConfig, s.notifyDraft, s.notifyEmailPort = cfg, cfg, strconv.Itoa(cfg.Email.Port)
	s.notifyNotice = "通知设置已保存（0600）"
	if !test {
		s.closeAction()
		return
	}
	s.notifyCheck.start(c, 30*time.Second, func(ctx context.Context) string {
		if err := source.SendTest(ctx, cfg); err != nil {
			return "测试通知未全部发送成功，请检查渠道配置、权限及网络。"
		}
		return "测试通知已发送"
	})
}
