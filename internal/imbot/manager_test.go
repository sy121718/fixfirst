package imbot

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"mygo-seo/internal/localdb"
)

func TestManagerLifecycleHotReloadAndSQLiteHistory(t *testing.T) {
	dir := t.TempDir()
	db, err := localdb.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("打开 SQLite 失败: %v", err)
	}
	defer db.Close()

	var mu sync.Mutex
	var sentTexts []string
	tgSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/getMe"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok": true, "result": map[string]any{"id": 1, "is_bot": true, "username": "mgr_bot"},
			})
		case strings.HasSuffix(r.URL.Path, "/getUpdates"):
			<-r.Context().Done()
		case strings.HasSuffix(r.URL.Path, "/sendMessage"):
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			if s, ok := body["text"].(string); ok {
				sentTexts = append(sentTexts, s)
			}
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": map[string]any{"message_id": 99}})
		}
	}))
	defer tgSrv.Close()

	cfg := DefaultConfig()
	cfg.Enabled = true
	cfg.Telegram = TelegramConfig{Enabled: true, BotToken: "tok-1", APIBase: tgSrv.URL}
	if err := Save(filepath.Join(dir, ConfigFileName), cfg); err != nil {
		t.Fatal(err)
	}

	mgr, err := NewManager(ManagerOpts{ConfigDir: dir, DB: db})
	if err != nil {
		t.Fatalf("NewManager 失败: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := mgr.Start(ctx, "scheduler"); err != nil {
		t.Fatalf("Manager Start 失败: %v", err)
	}
	defer mgr.Stop()

	// 验证第二个 Manager 同目录启动会自动退让且不冲突。
	mgr2, err := NewManager(ManagerOpts{ConfigDir: dir, DB: db})
	if err != nil {
		t.Fatal(err)
	}
	if err := mgr2.Start(ctx, "desktop"); err != nil {
		t.Fatalf("第二个 Manager Start 不应报错: %v", err)
	}

	// 验证 SQLite HistoryStore 持久化。
	if err := mgr.history.SetActiveSite("telegram:123", "sc-domain:example.com"); err != nil {
		t.Fatal(err)
	}
	if got := mgr.history.GetActiveSite("telegram:123"); got != "sc-domain:example.com" {
		t.Fatalf("GetActiveSite = %q", got)
	}
	_ = mgr.history.Append("telegram:123", "user", "hi")
	_ = mgr.history.Append("telegram:123", "assistant", "hello")
	recent := mgr.history.Recent("telegram:123", 10)
	if len(recent) != 2 || recent[0].Content != "hi" || recent[1].Content != "hello" {
		t.Fatalf("Recent 历史不符: %+v", recent)
	}

	// 验证 GeneratePairingCode + bindWithCode + SendTestReport。
	pair, err := mgr.GeneratePairingCode()
	if err != nil {
		t.Fatal(err)
	}
	ok, err := mgr.bindWithCode(pair.Code, BoundChat{
		Platform: PlatformTelegram, ChatID: "123", ChatType: ChatPrivate, UserID: "123", ReceiveReports: true,
	})
	if err != nil || !ok {
		t.Fatalf("bindWithCode 失败: ok=%v err=%v", ok, err)
	}

	updated, err := mgr.Load()
	if err != nil || len(updated.Bindings) != 1 {
		t.Fatalf("绑定未持久化: err=%v bindings=%+v", err, updated.Bindings)
	}

	// 等待状态心跳并检查非宿主 mgr2.Status()。
	mgr.writeStatusFile()
	st2 := mgr2.Status()
	if st2.OwnerRole != "scheduler" {
		t.Fatalf("非宿主应读到 scheduler 状态，得到 %+v", st2)
	}

	if err := mgr.SendTestReport(context.Background(), updated); err != nil {
		t.Fatalf("SendTestReport 失败: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(sentTexts) == 0 || !strings.Contains(sentTexts[0], "每日 SEO 简报") {
		t.Fatalf("未发出预期测试日报: %+v", sentTexts)
	}
	_ = time.Millisecond
}
