package ui

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/aicfg"
	"mygo-seo/internal/notify"
)

// settingsNotifyStub 仅记录显式保存，不访问任何外部渠道。
type settingsNotifyStub struct {
	NotificationSource
	cfg     notify.Config
	saves   int
	saveErr error
	loadErr error
	send    func(context.Context, notify.Config) error
	lastErr string
}

func (f *settingsNotifyStub) Load() (notify.Config, error) { return f.cfg, f.loadErr }
func (f *settingsNotifyStub) Save(cfg notify.Config) error {
	f.saves++
	if f.saveErr == nil {
		f.cfg = cfg
	}
	return f.saveErr
}
func (f *settingsNotifyStub) SendTest(ctx context.Context, cfg notify.Config) error {
	return f.send(ctx, cfg)
}

func (f *settingsNotifyStub) LastStatus() (time.Time, string) {
	if f.lastErr != "" {
		return time.Unix(1600000000, 0), f.lastErr
	}
	return time.Time{}, ""
}

func clickSettingsControl(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatalf("不能点击 %s：%v；文本 %q", label, err, tt.Texts())
	}
}

func replaceSettingsField(t *testing.T, tt *ui.Tester, name, value string) {
	t.Helper()
	field, ok := tt.AccessByRole(ui.RoleTextField, name)
	if !ok || field.Bounds.H <= 0 {
		t.Fatalf("未找到字段 %s", name)
	}
	r := field.Bounds
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(value)
	tt.Frame()
}

func requireSettingsButton(t *testing.T, tt *ui.Tester, name string, disabled bool) {
	t.Helper()
	b, ok := tt.AccessByRole(ui.RoleButton, name)
	if !ok || b.Disabled != disabled {
		t.Fatalf("按钮 %s 未显示或禁用状态不是 %t", name, disabled)
	}
}

func waitSettingsText(t *testing.T, tt *ui.Tester, fragment string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if strings.Contains(strings.Join(tt.Texts(), "\n"), fragment) {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("未出现结果 %q，文本 %q", fragment, tt.Texts())
}

func settingsTester(s *Shell, render func(*ui.Context, *Shell, *ui.Theme)) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		ui.Column(c).FillWidth().Gap(8).Children(func() { render(c, s, c.Theme()) })
	}, 1280, 920)
}

func TestSettingsAIStartsWithSavedSummary(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MYGO_SEO_HOME", root)
	cfg := aicfg.Config{Backend: "ollama", ChatModel: "saved-model", APIKey: "test-key-only", RerankURL: "https://example.invalid/secret-rerank", TimeoutSeconds: 55}
	if err := aicfg.Save(cfg); err != nil {
		t.Fatal(err)
	}
	readSaved := func() string {
		b, err := os.ReadFile(filepath.Join(root, aicfg.FileName))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	before := readSaved()
	stamp := time.Unix(1_600_000_000, 0)
	if err := os.Chtimes(filepath.Join(root, aicfg.FileName), stamp, stamp); err != nil {
		t.Fatal(err)
	}
	s := NewShell(Deps{})
	tt := settingsTester(s, renderSettingsAI)
	texts := strings.Join(tt.Texts(), "\n")
	if strings.Contains(texts, cfg.APIKey) || strings.Contains(texts, cfg.RerankURL) || !strings.Contains(texts, cfg.ChatModel) {
		t.Fatal("摘要应显示已保存的模型，不应泄露密钥或 URL")
	}
	if _, ok := tt.AccessByRole(ui.RoleTextField, ""); ok {
		t.Fatal("摘要里面不应有输入框")
	}
	clickSettingsControl(t, tt, "配置 AI 提供方")
	if field, ok := tt.AccessByRole(ui.RoleTextField, "API Key"); !ok || !field.Password {
		t.Fatal("API Key 应使用密码框")
	}
	clickSettingsControl(t, tt, "取消")
	if readSaved() != before || tt.HasText("保存 AI 配置") {
		t.Fatal("开关配置面板不应写盘或保留表单")
	}
	clickSettingsControl(t, tt, "配置 AI 提供方")
	replaceSettingsField(t, tt, "请求超时（秒）", "invalid")
	requireSettingsButton(t, tt, "保存 AI 配置", true)
	requireSettingsButton(t, tt, "保存并测试连接", true)
	clickSettingsControl(t, tt, "取消")
	clickSettingsControl(t, tt, "继续编辑")
	if s.aiTimeout != "invalid" {
		t.Fatal("继续编辑后丢失草稿")
	}
	clickSettingsControl(t, tt, "取消")
	clickSettingsControl(t, tt, "放弃修改")
	clickSettingsControl(t, tt, "配置 AI 提供方")
	info, err := os.Stat(filepath.Join(root, aicfg.FileName))
	if err != nil || !info.ModTime().Equal(stamp) {
		t.Fatal("打开、校验或取消导致了文件写入", err)
	}
	if s.aiTimeout != "55" || s.aiDraft != cfg || readSaved() != before {
		t.Fatal("放弃或重开后未还原已有配置")
	}
	replaceSettingsField(t, tt, "请求超时（秒）", "75")
	clickSettingsControl(t, tt, "保存 AI 配置")
	cfg.TimeoutSeconds = 75
	if got, err := aicfg.Load(); err != nil || got != cfg {
		t.Fatal("保存单字段时不应改动其他已保存配置", err)
	}
	clickSettingsControl(t, tt, "配置 AI 提供方")
	replaceSettingsField(t, tt, "请求超时（秒）", "90")
	cfg.APIKey = "changed-elsewhere"
	if err := aicfg.Save(cfg); err != nil {
		t.Fatal(err)
	}
	clickSettingsControl(t, tt, "保存 AI 配置")
	if got, err := aicfg.Load(); err != nil || got != cfg || s.aiTimeout != "90" || !s.actionOpen(aiSettingsAction) {
		t.Fatal("不能用旧草稿覆盖其他入口新保存的凭据")
	}
}

func TestSettingsAIReadFailureAndUnknownBackend(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MYGO_SEO_HOME", root)
	if err := os.WriteFile(filepath.Join(root, aicfg.FileName), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	s := NewShell(Deps{})
	tt := settingsTester(s, renderSettingsAI)
	if tt.HasText("配置 AI 提供方") || !tt.HasText("重试读取") {
		t.Fatal("不可覆盖读取失败的配置")
	}
	cfg := aicfg.Config{Backend: "other-backend", APIKey: "keep-this", TimeoutSeconds: 33}
	if err := aicfg.Save(cfg); err != nil {
		t.Fatal(err)
	}
	clickSettingsControl(t, tt, "重试读取")
	clickSettingsControl(t, tt, "配置 AI 提供方")
	requireSettingsButton(t, tt, "保存 AI 配置", true)
	clickSettingsControl(t, tt, "OpenAI 兼容")
	requireSettingsButton(t, tt, "保存 AI 配置", false)
	clickSettingsControl(t, tt, "取消")
	clickSettingsControl(t, tt, "放弃修改")
	if got, err := aicfg.Load(); err != nil || got != cfg {
		t.Fatal("不得默默重置无法识别的已有后端")
	}
}

func TestSettingsNotifyReadFailureCannotOverwrite(t *testing.T) {
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	f := &settingsNotifyStub{cfg: notify.Config{WebhookSecret: "only-for-test"}, loadErr: errors.New("不可读")}
	s := NewShell(Deps{Notifications: f})
	tt := settingsTester(s, renderSettingsNotify)
	if tt.HasText("保存通知设置") || tt.HasText("保存并发送测试通知") {
		t.Fatal("读取失败时不应允许覆盖通知配置")
	}
	f.loadErr = nil
	clickSettingsControl(t, tt, "重试读取")
	clickSettingsControl(t, tt, "配置通知渠道")
	f.loadErr = errors.New("编辑期间配置文件不可读")
	clickSettingsControl(t, tt, "保存通知设置")
	if !s.actionOpen(notifySettingsAction) {
		t.Fatal("读取失败后不得写入或关闭表单")
	}
	clickSettingsControl(t, tt, "取消")
	if f.saves != 0 || f.cfg.WebhookSecret != "only-for-test" {
		t.Fatal("重试、打开、取消均不应写入配置")
	}
}

// settingsRoundTrip 在内存中模拟模型端点，不监听端口也不发起网络连接。
type settingsRoundTrip func(*http.Request) (*http.Response, error)

func (f settingsRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSettingsAIExplicitTestPersistsBeforeRequest(t *testing.T) {
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	cfg := aicfg.Config{Backend: "openai", RerankURL: "https://example.invalid/private-hook", APIKey: "sample-secret", TimeoutSeconds: 30}
	if err := aicfg.Save(cfg); err != nil {
		t.Fatal(err)
	}
	atRequest := make(chan aicfg.Config, 1)
	release := make(chan struct{}, 1)
	defer close(release)
	transport := http.DefaultTransport
	http.DefaultTransport = settingsRoundTrip(func(req *http.Request) (*http.Response, error) {
		saved, _ := aicfg.Load()
		atRequest <- saved
		select {
		case <-release:
			return &http.Response{StatusCode: 403, Body: io.NopCloser(strings.NewReader(cfg.RerankURL + " " + cfg.APIKey)), Header: make(http.Header)}, nil
		case <-req.Context().Done():
			return nil, req.Context().Err()
		}
	})
	defer func() { http.DefaultTransport = transport }()
	s := NewShell(Deps{})
	tt := settingsTester(s, renderSettingsAI)
	clickSettingsControl(t, tt, "配置 AI 提供方")
	replaceSettingsField(t, tt, "请求超时（秒）", "42")
	clickSettingsControl(t, tt, "保存并测试连接")
	select {
	case saved := <-atRequest:
		cfg.TimeoutSeconds = 42
		if saved != cfg {
			t.Fatal("测试端点调用前未保存当前草稿")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("未执行显式连接测试")
	}
	requireSettingsButton(t, tt, "保存并测试连接", true)
	requireSettingsButton(t, tt, "保存 AI 配置", true)
	release <- struct{}{}
	waitSettingsText(t, tt, "Rerank 测试失败")
	if s.aiDraft != cfg || !s.actionOpen(aiSettingsAction) {
		t.Fatal("失败时应保留当前配置供修改")
	}
	clickSettingsControl(t, tt, "取消")
	texts := strings.Join(tt.Texts(), "\n")
	if strings.Contains(texts, cfg.RerankURL) || strings.Contains(texts, cfg.APIKey) || !strings.Contains(texts, "Rerank 测试失败") {
		t.Fatal("最近测试必须显示真实失败，不能暴露响应正文或连接地址")
	}
}

func TestSettingsAITestReportsOnlyUsableResponses(t *testing.T) {
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	original := http.DefaultTransport
	defer func() { http.DefaultTransport = original }()
	cfg := aicfg.Config{Backend: "openai", BaseURL: "https://example.invalid", ChatModel: "model", APIKey: "test-key", RerankURL: "https://example.invalid/rerank"}
	for _, tc := range []struct{ chat, rerank, wantChat, wantRerank string }{
		{`{"choices":[{"message":{"content":""}}]}`, `{}`, "对话测试失败", "Rerank 测试失败"},
		{`{"choices":[{"message":{"content":"OK"}}]}`, `{"results":[{"index":0}]}`, "对话可用", "Rerank 可用"},
	} {
		http.DefaultTransport = settingsRoundTrip(func(r *http.Request) (*http.Response, error) {
			body := tc.chat
			if r.URL.Path == "/rerank" {
				body = tc.rerank
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
		})
		result := testAIConfig(context.Background(), cfg)
		if !strings.Contains(result, tc.wantChat) || !strings.Contains(result, tc.wantRerank) {
			t.Fatal("连接结果与实际模型响应不符：", result)
		}
	}
}

func TestSettingsNotifyDraftValidationAndTest(t *testing.T) {
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	cfg := notify.Config{WebhookURL: "https://example.invalid/private-webhook", WebhookSecret: "private-signature", TelegramToken: "private-token", TelegramChatID: "test-chat", Email: notify.EmailConfig{Port: 2525, Password: "private-password"}}
	sent := make(chan notify.Config, 1)
	reply := make(chan error, 1)
	f := &settingsNotifyStub{cfg: cfg, lastErr: cfg.WebhookURL, send: func(ctx context.Context, sentCfg notify.Config) error {
		sent <- sentCfg
		select {
		case err := <-reply:
			return err
		case <-ctx.Done():
			return ctx.Err()
		}
	}}
	s := NewShell(Deps{Notifications: f})
	tt := settingsTester(s, renderSettingsNotify)
	tt.SetSize(1200, 1320)
	for _, secret := range []string{cfg.WebhookURL, cfg.WebhookSecret, cfg.TelegramToken, cfg.Email.Password} {
		if strings.Contains(strings.Join(tt.Texts(), "\n"), secret) {
			t.Fatal("通知摘要暴露凭据")
		}
	}
	clickSettingsControl(t, tt, "配置通知渠道")
	for _, name := range []string{"Webhook URL", "Webhook 签名密钥", "Telegram Bot Token", "SMTP 密码"} {
		if field, ok := tt.AccessByRole(ui.RoleTextField, name); !ok || !field.Password {
			t.Fatal("敏感输入未掩码：" + name)
		}
	}
	requireSettingsButton(t, tt, "保存并发送测试通知", true) // 关闭总开关时不能把空发送报告为成功。
	clickSettingsControl(t, tt, "启用外部通知")
	replaceSettingsField(t, tt, "SMTP 端口", "65536")
	requireSettingsButton(t, tt, "保存通知设置", true)
	requireSettingsButton(t, tt, "保存并发送测试通知", true)
	clickSettingsControl(t, tt, "取消")
	clickSettingsControl(t, tt, "放弃修改")
	clickSettingsControl(t, tt, "配置通知渠道")
	if s.notifyDraft != cfg || s.notifyEmailPort != "2525" || f.saves != 0 {
		t.Fatal("取消修改不应写入旧配置")
	}
	clickSettingsControl(t, tt, "启用外部通知")
	f.saveErr = errors.New("不可写")
	clickSettingsControl(t, tt, "保存并发送测试通知")
	if f.saves != 1 || f.cfg != cfg || !s.notifyDraft.Enabled || !s.actionOpen(notifySettingsAction) || len(sent) != 0 {
		t.Fatal("保存失败后应留下草稿且不能外发")
	}
	f.saveErr = nil
	clickSettingsControl(t, tt, "保存并发送测试通知")
	cfg.Enabled = true
	select {
	case got := <-sent:
		if got != cfg || f.cfg != got || f.saves != 2 {
			t.Fatal("未使用成功保存的完整通知配置测试")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("未触发假通知来源")
	}
	requireSettingsButton(t, tt, "保存并发送测试通知", true)
	reply <- errors.New(cfg.WebhookURL)
	waitSettingsText(t, tt, "测试通知未全部发送成功")
	if !s.actionOpen(notifySettingsAction) || s.notifyDraft != cfg {
		t.Fatal("测试失败时应留下草稿")
	}
	clickSettingsControl(t, tt, "取消")
	if strings.Contains(strings.Join(tt.Texts(), "\n"), cfg.WebhookURL) {
		t.Fatal("通知失败结果泄露地址")
	}
}
