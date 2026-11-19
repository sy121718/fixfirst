package notify

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestConfigRoundTripAndPermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notify.json")
	cfg := Config{
		Enabled: true, WebhookURL: "https://example.com/hook", WebhookSecret: "s",
		TelegramToken: "token", TelegramChatID: "42",
		Email: EmailConfig{Enabled: false, Host: "smtp.example.com", Port: 587, From: "a@example.com", To: "b@example.com"},
	}
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("权限 = %o，期望 600", info.Mode().Perm())
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.Enabled || loaded.TelegramChatID != "42" || loaded.Email.Port != 587 {
		t.Fatalf("配置回读失败: %+v", loaded)
	}
}

func TestWebhookSignatureAndTelegram(t *testing.T) {
	var gotPayload []byte
	var gotSignature string
	var telegramText string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/hook":
			gotPayload, _ = io.ReadAll(r.Body)
			gotSignature = r.Header.Get("X-MyGo-SEO-Signature")
			w.WriteHeader(http.StatusOK)
		case r.URL.Path == "/bottoken/sendMessage":
			_ = r.ParseForm()
			telegramText = r.Form.Get("text")
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	cfg := Config{
		Enabled: true, WebhookURL: server.URL + "/hook", WebhookSecret: "secret",
		TelegramToken: "token", TelegramChatID: "42",
	}
	client := NewClient(cfg)
	client.TelegramAPIBase = server.URL
	msg := Message{Title: "任务完成", Body: "演示站点完成检查", At: time.Now()}
	if err := client.Send(context.Background(), msg); err != nil {
		t.Fatal(err)
	}
	mac := hmac.New(sha256.New, []byte("secret"))
	mac.Write(gotPayload)
	want := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if gotSignature != want {
		t.Fatalf("签名 = %q，期望 %q", gotSignature, want)
	}
	var decoded Message
	if err := json.Unmarshal(gotPayload, &decoded); err != nil || decoded.Title != "任务完成" {
		t.Fatalf("Webhook 载荷错误: %v %+v", err, decoded)
	}
	if telegramText == "" || !contains(telegramText, "任务完成") {
		t.Fatalf("Telegram 文本 = %q", telegramText)
	}
}

func TestDisabledAndValidation(t *testing.T) {
	client := NewClient(Config{})
	if err := client.Send(context.Background(), Message{Title: "x"}); err != nil {
		t.Fatalf("禁用时应静默: %v", err)
	}
	if err := (Config{TelegramToken: "token"}).Validate(); err == nil {
		t.Fatal("仅有 token 应校验失败")
	}
	if err := (Config{WebhookURL: "not-a-url"}).Validate(); err == nil {
		t.Fatal("非法 webhook 应校验失败")
	}
}

func contains(text, part string) bool {
	for i := 0; i+len(part) <= len(text); i++ {
		if text[i:i+len(part)] == part {
			return true
		}
	}
	return false
}
