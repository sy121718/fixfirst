package ui

import (
	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/netproxy"
)

const networkSettingsAction = "settings-network"

// networkForms 保存网络代理的已保存配置与编辑草稿。
type networkForms struct {
	networkLoaded bool
	networkConfig netproxy.Config
	networkDraft  netproxy.Config
	networkNotice string
}

func (s *Shell) readNetworkSettings() bool {
	cfg, err := netproxy.Load()
	if err != nil {
		s.networkLoaded = false
		s.networkNotice = "读取网络代理配置失败。请检查本机 network.json 后重试，不会覆盖原配置。"
		return false
	}
	if !s.networkLoaded {
		s.networkNotice = ""
	}
	s.networkConfig, s.networkLoaded = cfg, true
	return true
}

// renderSettingsNetwork 显示当前生效代理，并提供自动、手动和关闭三种模式。
func renderSettingsNetwork(c *ui.Context, s *Shell, t *ui.Theme) {
	if !s.networkLoaded && s.networkNotice == "" {
		s.readNetworkSettings()
	}
	if !s.networkLoaded {
		settingsReadFailure(c, t, s.networkNotice, s.readNetworkSettings)
		return
	}
	cfg := s.networkConfig
	status := netproxy.Current()
	uiCard(c, t, func() {
		state := "已开启"
		if !cfg.Enabled {
			state = "已关闭"
		}
		sectionHeading(c, t, "网络代理", state)
		mode := "自动检测系统代理"
		if !cfg.Enabled {
			mode = "不使用代理"
		} else if cfg.Mode == netproxy.ModeManual {
			mode = "手动代理"
		}
		metaRow(c, t, "模式", mode, ui.Color{})
		metaRow(c, t, "当前生效", networkEffectiveText(status), ui.Color{})
		metaRow(c, t, "来源", networkSourceLabel(status.Source), ui.Color{})
		if cfg.Bypass != "" {
			metaRow(c, t, "自定义绕过", cfg.Bypass, ui.Color{})
		}
		settingsNote(c, status.Note, t.TextMuted)
		settingsNote(c, s.networkNotice, t.TextMuted)
		ui.Text(c, "默认绕过 localhost、127.0.0.1 与 ::1；自动检测读取 GNOME、KDE 与 Windows 的系统手动代理，读不到时再使用环境变量。").
			FontSize(11).TextColor(t.TextMuted)
		if ui.Button(c, "配置网络代理").Clicked() && s.readNetworkSettings() {
			s.networkDraft = s.networkConfig
			s.openAction(networkSettingsAction)
		}
	})
	if !s.actionOpen(networkSettingsAction) {
		return
	}
	dirty := s.networkDraft != s.networkConfig
	s.renderAction(c, actionSpec{ID: networkSettingsAction, Title: "网络代理", Drawer: true, Dirty: dirty}, func() {
		settingsNote(c, "默认启用自动检测；所有 HTTP 请求会使用这里的设置，修改后立即生效，无需重启。", t.TextMuted)
		settingsNote(c, s.networkNotice, t.TextMuted)
		_, problem := s.networkDraftConfig()
		settingsNote(c, problem, t.Warning)
		choice := networkModeChoice(s.networkDraft)
		formField(c, t, "代理模式", func() {
			if ui.Segmented(c, &choice, "自动检测", "手动代理", "不使用代理").Label("代理模式").Changed() {
				switch choice {
				case 0:
					s.networkDraft.Enabled = true
					s.networkDraft.Mode = netproxy.ModeAuto
				case 1:
					s.networkDraft.Enabled = true
					s.networkDraft.Mode = netproxy.ModeManual
				default:
					s.networkDraft.Enabled = false
				}
			}
		})
		if s.networkDraft.Enabled && s.networkDraft.Mode == netproxy.ModeManual {
			settingsInput(c, t, "代理地址", &s.networkDraft.URL, "http://127.0.0.1:7897", false)
			settingsNote(c, "支持 http、https、socks5。需要认证时可在地址中填写账号密码；地址仅保存在本机 0600 文件，设置摘要会隐藏账号密码。", t.Warning)
		} else if s.networkDraft.Enabled {
			settingsNote(c, "自动检测会读取系统手动代理；PAC 自动配置脚本暂不支持。需要认证的系统代理请改用手动代理。", t.TextMuted)
		}
		settingsInput(c, t, "绕过代理", &s.networkDraft.Bypass, "可选，例如 *.example.com,192.168.0.0/16", false)
		settingsNote(c, "localhost、127.0.0.1、::1 始终直连；这里的规则会与系统或环境变量的绕过列表合并。", t.TextMuted)
		settingsNote(c, "实际代理："+networkEffectiveText(netproxy.Current())+" · "+networkSourceLabel(netproxy.Current().Source), t.TextMuted)
	}, func() {
		draft, problem := s.networkDraftConfig()
		if ui.PrimaryButton(c, "保存代理设置").Disabled(problem != "").Clicked() {
			s.submitNetworkSettings(c, draft)
		}
	})
}

func (s *Shell) networkDraftConfig() (netproxy.Config, string) {
	cfg := s.networkDraft.Normalized()
	if err := cfg.Validate(); err != nil {
		return cfg, err.Error()
	}
	return cfg, ""
}

func (s *Shell) submitNetworkSettings(c *ui.Context, cfg netproxy.Config) {
	if saved, err := netproxy.Load(); err != nil || saved != s.networkConfig {
		s.networkNotice = "本机网络代理配置已变化或无法读取，未保存。草稿已保留；重新打开可载入最新配置。"
		return
	}
	if err := netproxy.Save(cfg); err != nil {
		s.networkNotice = "保存网络代理设置失败，请检查本机目录权限后重试。草稿已保留。"
		return
	}
	status, err := netproxy.Configure(cfg)
	s.networkConfig, s.networkDraft = cfg, cfg
	if err != nil {
		s.networkNotice = "配置已保存，但应用失败；请检查代理地址后重试。"
		return
	}
	s.networkNotice = "网络代理设置已保存并立即生效（0600）"
	if cfg.Enabled && cfg.Mode == netproxy.ModeAuto && status.Source == "none" {
		s.networkNotice += "；当前未检测到代理，使用直连"
	}
	if status.Source == "system" {
		s.networkNotice += "；已使用系统代理"
	}
	s.closeAction()
	c.Invalidate()
}

func networkModeChoice(cfg netproxy.Config) int {
	if !cfg.Enabled {
		return 2
	}
	if cfg.Mode == netproxy.ModeManual {
		return 1
	}
	return 0
}

func networkEffectiveText(status netproxy.Status) string {
	if !status.Enabled {
		return "直连（代理已关闭）"
	}
	if status.Proxy != "" {
		return status.Proxy
	}
	switch status.Source {
	case "system":
		return "已检测到系统代理"
	case "environment":
		return "已读取环境变量代理"
	default:
		return "直连"
	}
}

func networkSourceLabel(source string) string {
	switch source {
	case "system":
		return "系统代理"
	case "environment":
		return "环境变量"
	case "manual":
		return "手动配置"
	case "disabled":
		return "代理已关闭"
	case "none":
		return "未检测到代理（直连）"
	default:
		return "未知"
	}
}
