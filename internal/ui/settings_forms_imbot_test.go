package ui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"mygo-seo/internal/automation"
	"mygo-seo/internal/imbot"
)

type settingsIMBotStub struct {
	cfg     imbot.Config
	status  imbot.RuntimeStatus
	saves   int
	saveErr error
	loadErr error
	testFn  func(context.Context, imbot.Config, imbot.Platform) (string, error)
	report  func(context.Context, imbot.Config) error
}

func (f *settingsIMBotStub) Load() (imbot.Config, error) { return f.cfg.Clone(), f.loadErr }
func (f *settingsIMBotStub) Save(cfg imbot.Config) error {
	f.saves++
	if f.saveErr == nil {
		f.cfg = cfg.Clone()
	}
	return f.saveErr
}
func (f *settingsIMBotStub) Status() imbot.RuntimeStatus { return f.status }
func (f *settingsIMBotStub) GeneratePairingCode() (imbot.PairingCode, error) {
	code, err := imbot.GeneratePairingCode(time.Now().UTC())
	if err != nil {
		return imbot.PairingCode{}, err
	}
	f.cfg.PendingBind = &code
	return code, nil
}
func (f *settingsIMBotStub) TestPlatform(ctx context.Context, cfg imbot.Config, p imbot.Platform) (string, error) {
	if f.testFn != nil {
		return f.testFn(ctx, cfg, p)
	}
	return "ok", nil
}
func (f *settingsIMBotStub) SendTestReport(ctx context.Context, cfg imbot.Config) error {
	if f.report != nil {
		return f.report(ctx, cfg)
	}
	return nil
}
func (f *settingsIMBotStub) NotifyTask(automation.Task) {}

func TestSettingsIMBotReadFailureAndSaveAndSecretRedaction(t *testing.T) {
	cfg := imbot.DefaultConfig()
	cfg.Enabled = true
	cfg.Feishu = imbot.FeishuConfig{
		Enabled:   true,
		Domain:    "https://open.feishu.cn",
		AppID:     "cli_test_app",
		AppSecret: "feishu-secret-value-xyz",
		UseCard:   true,
	}
	cfg.Telegram = imbot.TelegramConfig{
		Enabled:  true,
		BotToken: "tg-secret-token-xyz",
	}
	cfg.QQ = imbot.QQConfig{
		Enabled:     true,
		Mode:        "forward_ws",
		WSURL:       "ws://127.0.0.1:3001",
		AccessToken: "qq-secret-token-xyz",
	}

	stub := &settingsIMBotStub{
		cfg:     cfg,
		loadErr: errors.New("imbot.json 权限损坏"),
		status: imbot.RuntimeStatus{
			OwnerPID:  123,
			OwnerRole: "scheduler",
			Enabled:   true,
			Platforms: map[imbot.Platform]imbot.AdapterStatus{
				imbot.PlatformFeishu:   {Platform: imbot.PlatformFeishu, Enabled: true, Connected: true, BotName: "SEO飞书助手"},
				imbot.PlatformTelegram: {Platform: imbot.PlatformTelegram, Enabled: true, Connected: false, LastError: "网络超时"},
				imbot.PlatformQQ:       {Platform: imbot.PlatformQQ, Enabled: true, Connected: true, BotName: "QQBot"},
			},
		},
	}

	s := NewShell(Deps{IMBot: stub})
	tt := settingsTester(s, renderSettingsIMBot)

	// 1. 读取失败时禁止覆盖配置。
	if tt.HasText("配置机器人") {
		t.Fatal("读取失败时不应允许打开配置抽屉")
	}

	// 恢复可读并重试读取，确认摘要里不泄露任何密钥。
	stub.loadErr = nil
	clickSettingsControl(t, tt, "重试读取")
	allTexts := strings.Join(tt.Texts(), "\n")
	for _, secret := range []string{"feishu-secret-value-xyz", "tg-secret-token-xyz", "qq-secret-token-xyz"} {
		if strings.Contains(allTexts, secret) {
			t.Fatalf("摘要页不得泄露凭据 %q", secret)
		}
	}
	if !strings.Contains(allTexts, "SEO飞书助手") || !strings.Contains(allTexts, "常驻调度器托管中") {
		t.Fatalf("应展示实时连接状态与宿主信息: %s", allTexts)
	}

	// 2. 生成绑定码并确认展示。
	clickSettingsControl(t, tt, "生成绑定码")
	if stub.cfg.PendingBind == nil || !tt.HasText(stub.cfg.PendingBind.Code) {
		t.Fatalf("点击生成绑定码后应展示绑定码，实际文本: %q", tt.Texts())
	}

	// 3. 乐观并发保护：打开抽屉后若磁盘配置已被外部修改，拒绝覆盖保存。
	clickSettingsControl(t, tt, "配置机器人")
	if !s.actionOpen(imbotSettingsAction) {
		t.Fatal("应打开配置抽屉")
	}
	stub.cfg.DefaultSite = "https://changed.example/"
	clickSettingsControl(t, tt, "保存机器人设置")
	if stub.saves != 0 || !s.actionOpen(imbotSettingsAction) {
		t.Fatal("并发修改后不应写入并关闭抽屉")
	}

	// 重新打开后保存成功。
	clickSettingsControl(t, tt, "取消")
	clickSettingsControl(t, tt, "配置机器人")
	clickSettingsControl(t, tt, "保存机器人设置")
	if stub.saves != 1 || s.actionOpen(imbotSettingsAction) {
		t.Fatalf("正常保存后应写入 1 次并关闭抽屉: saves=%d open=%v", stub.saves, s.actionOpen(imbotSettingsAction))
	}
}
