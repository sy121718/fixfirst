package imbot

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestConfigSaveLoadPermissionsAndValidation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ConfigFileName)

	cfg := DefaultConfig()
	cfg.Enabled = true
	cfg.Feishu = FeishuConfig{
		Enabled:   true,
		Domain:    "https://open.feishu.cn/",
		AppID:     "cli_12345",
		AppSecret: "super-feishu-secret",
		UseCard:   true,
	}
	cfg.Telegram = TelegramConfig{
		Enabled:  true,
		BotToken: "123456:super-tg-secret",
	}
	cfg.QQ = QQConfig{
		Enabled:     true,
		Mode:        "forward_ws",
		WSURL:       "ws://127.0.0.1:3001",
		AccessToken: "super-qq-secret",
	}

	if err := Save(path, cfg); err != nil {
		t.Fatalf("Save 失败: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("配置文件权限 = %o，期望 0600", info.Mode().Perm())
	}

	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load 失败: %v", err)
	}
	if loaded.Feishu.Domain != "https://open.feishu.cn" {
		t.Fatalf("域名未规范化: %q", loaded.Feishu.Domain)
	}
	if !loaded.Equal(cfg.Normalized()) {
		t.Fatalf("往返配置不一致: got=%+v want=%+v", loaded, cfg.Normalized())
	}

	// 错误信息不得泄露任何凭据原文。
	bad := cfg
	bad.Feishu.Domain = "ftp://bad.example"
	err = bad.Validate()
	if err == nil || strings.Contains(err.Error(), "super-feishu-secret") || strings.Contains(err.Error(), "super-tg-secret") {
		t.Fatalf("Validate 错误不合规或泄露密钥: %v", err)
	}

	badQQ := DefaultConfig()
	badQQ.QQ.Enabled = true
	badQQ.QQ.Mode = "forward_ws"
	badQQ.QQ.WSURL = "http://not-ws"
	badQQ.QQ.AccessToken = "qq-token-secret"
	err = badQQ.Validate()
	if err == nil || strings.Contains(err.Error(), "qq-token-secret") {
		t.Fatalf("QQ Validate 错误不合规: %v", err)
	}
}

func TestPairingCodeAndBindings(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	code, err := GeneratePairingCode(now)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(code.Code, "FX-") || len(code.Code) != 9 {
		t.Fatalf("绑定码格式异常: %q", code.Code)
	}

	cfg := DefaultConfig()
	cfg.PendingBind = &code

	if cfg.ConsumePairingCode("FX-WRONG", now.Add(time.Minute)) {
		t.Fatal("错误绑定码不应通过")
	}
	if cfg.PendingBind == nil {
		t.Fatal("错误尝试不应清掉有效绑定码")
	}
	if !cfg.ConsumePairingCode(strings.ToLower(code.Code), now.Add(time.Minute)) {
		t.Fatal("有效绑定码应消费成功")
	}
	if cfg.PendingBind != nil {
		t.Fatal("绑定码只能使用一次")
	}
	if cfg.ConsumePairingCode(code.Code, now.Add(2*time.Minute)) {
		t.Fatal("已消费的绑定码不能重复使用")
	}

	// 过期检查。
	expired := code
	cfg.PendingBind = &expired
	if cfg.ConsumePairingCode(code.Code, now.Add(11*time.Minute)) {
		t.Fatal("过期绑定码不应通过")
	}

	cfg.UpsertBinding(BoundChat{
		Platform: PlatformFeishu, ChatID: "oc_1", ChatType: ChatGroup,
		UserID: "ou_1", Label: "SEO群", ReceiveReports: true,
	})
	if _, ok := cfg.FindBinding(PlatformFeishu, "oc_1", "ou_1"); !ok {
		t.Fatal("应查到已绑定群聊")
	}
	if !cfg.HasReportTargets() {
		t.Fatal("应检测到开启日报推送的绑定")
	}
	if !cfg.RemoveBinding(PlatformFeishu, "oc_1") {
		t.Fatal("RemoveBinding 应返回 true")
	}
	if _, ok := cfg.FindBinding(PlatformFeishu, "oc_1", "ou_1"); ok {
		t.Fatal("解绑后不应再查到")
	}
}
