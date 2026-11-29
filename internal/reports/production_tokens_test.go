package reports

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"mygo-seo/internal/localcfg"
	"mygo-seo/internal/oauth"
	"mygo-seo/internal/providers"
)

// 生产令牌存储必须按 connectionID 隔离、并发刷新单飞、提前刷新并把结果写回本地。
func TestProductionOAuthTokenStoreSingleFlightAndIsolation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MYGO_SEO_HOME", home)
	settings, err := localcfg.Open()
	if err != nil {
		t.Fatal(err)
	}
	var hits atomic.Int32
	var payloadMu sync.Mutex
	payload := `{"access_token":"fresh-1","expires_in":3600,"token_type":"Bearer"}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("解析表单失败: %v", err)
		}
		hits.Add(1)
		time.Sleep(20 * time.Millisecond)
		payloadMu.Lock()
		body := payload
		payloadMu.Unlock()
		fmt.Fprint(w, body)
	}))
	defer server.Close()
	if err := settings.SaveTokens(localcfg.Tokens{
		AccessToken: "seed-1", RefreshToken: "refresh-1",
		Expiry: time.Now().Add(-time.Hour).Format(time.RFC3339),
	}); err != nil {
		t.Fatal(err)
	}
	var clockMu sync.Mutex
	now := time.Now()
	clock := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return now
	}
	store := newProductionTokenStore(settings, oauth.Config{
		ClientID: "client", ClientSecret: "secret", TokenURL: server.URL,
	}, server.Client(), clock)

	const workers = 12
	var wg sync.WaitGroup
	errCh := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			token, err := store.AccessToken(context.Background(), productionConnectionID)
			if err == nil && token != "fresh-1" {
				err = fmt.Errorf("令牌 = %q", token)
			}
			errCh <- err
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		if err != nil {
			t.Fatalf("并发取值失败: %v", err)
		}
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("并发刷新请求数 = %d，期望 1（单飞）", got)
	}
	saved, _ := settings.LoadTokens()
	if saved.AccessToken != "fresh-1" {
		t.Fatalf("刷新结果未写回本地: %+v", saved)
	}

	// 强制刷新发起独立请求；未知连接不得共享本机令牌，直接 dependency_missing。
	if err := store.Refresh(context.Background(), productionConnectionID); err != nil {
		t.Fatalf("强制刷新失败: %v", err)
	}
	if got := hits.Load(); got != 2 {
		t.Fatalf("强制刷新请求数 = %d，期望 2", got)
	}
	if _, err := store.AccessToken(context.Background(), 99); err == nil ||
		!strings.Contains(err.Error(), providers.CodeDependencyMissing) {
		t.Fatalf("未知连接应 dependency_missing，得到 %v", err)
	}

	// 提前刷新缓冲：令牌尚未过期但剩余寿命不足 60 秒时主动刷新。
	payloadMu.Lock()
	payload = `{"access_token":"fresh-2","expires_in":30,"token_type":"Bearer"}`
	payloadMu.Unlock()
	tok, err := store.AccessToken(context.Background(), productionConnectionID)
	if err != nil || tok != "fresh-1" {
		t.Fatalf("短寿命令牌当次仍应可用: %q (%v)", tok, err)
	}
	// 推进时钟到距到期不足 60 秒，下一次取值应提前刷新，不等真正过期。
	clockMu.Lock()
	now = now.Add(3541 * time.Second)
	clockMu.Unlock()
	tok, err = store.AccessToken(context.Background(), productionConnectionID)
	if err != nil || tok != "fresh-2" {
		t.Fatalf("提前刷新未生效: %q (%v)", tok, err)
	}
	if got := hits.Load(); got != 3 {
		t.Fatalf("提前刷新请求数 = %d，期望 3", got)
	}
}

// 生产构造路径必须把 OAuthTokenStore 接到 GSC/GA4 的 provider 配置。
func TestProductionProvidersUseConnectionTokenStore(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MYGO_SEO_HOME", home)
	settings, err := localcfg.Open()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEST_OAUTH_SECRET", "secret")
	prefs, _ := settings.Settings()
	prefs.Auth.ClientID = "client"
	prefs.Auth.CredentialRef = "env:TEST_OAUTH_SECRET"
	if err := settings.SaveSettings(prefs); err != nil {
		t.Fatal(err)
	}
	if err := settings.SaveTokens(localcfg.Tokens{
		AccessToken: "seed", RefreshToken: "refresh",
		Expiry: time.Now().Add(time.Hour).Format(time.RFC3339),
	}); err != nil {
		t.Fatal(err)
	}
	cfg := productionGoogleConfig(settings)
	if cfg.GSC.TokenStore == nil || cfg.GA4.TokenStore == nil {
		t.Fatal("生产 GSC/GA4 配置未注入令牌存储")
	}
	if cfg.GSC.ConnectionID != productionConnectionID || cfg.GA4.ConnectionID != productionConnectionID {
		t.Fatalf("生产 ConnectionID 未设置: gsc=%d ga4=%d", cfg.GSC.ConnectionID, cfg.GA4.ConnectionID)
	}
	token, err := cfg.GSC.TokenStore.AccessToken(context.Background(), cfg.GSC.ConnectionID)
	if err != nil || token != "seed" {
		t.Fatalf("本地令牌未作为种子: %q (%v)", token, err)
	}
	// 客户端配置缺失时必须显式降级为 nil，不得伪造成静态 token。
	empty := t.TempDir()
	t.Setenv("MYGO_SEO_HOME", empty)
	other, _ := localcfg.Open()
	if productionGoogleConfig(other).GSC.TokenStore != nil {
		t.Fatal("缺客户端配置时不应构造令牌存储")
	}
}
