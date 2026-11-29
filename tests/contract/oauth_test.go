package contract_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"mygo-seo/internal/localcfg"
	"mygo-seo/internal/oauth"
)

func TestOAuthPKCEAndRefresh(t *testing.T) {
	var forms []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		forms = append(forms, r.Form.Encode())
		w.Header().Set("Content-Type", "application/json")
		if r.Form.Get("grant_type") == "refresh_token" {
			fmt.Fprint(w, `{"access_token":"refreshed-access","expires_in":3600,"token_type":"Bearer"}`)
			return
		}
		fmt.Fprint(w, `{"access_token":"first-access","refresh_token":"refresh-1","expires_in":3600,"token_type":"Bearer","scope":"s1"}`)
	}))
	defer server.Close()

	config := oauth.Config{ClientID: "client", ClientSecret: "secret", AuthURL: "https://auth.example", TokenURL: server.URL}
	verifier, err := oauth.GenerateVerifier()
	if err != nil {
		t.Fatalf("生成 verifier 失败: %v", err)
	}
	authURL := config.AuthCodeURL("http://127.0.0.1:1/cb", "state-1", verifier)
	for _, want := range []string{"code_challenge_method=S256", "state=state-1", "access_type=offline"} {
		if !strings.Contains(authURL, want) {
			t.Fatalf("授权 URL 缺少 %s: %s", want, authURL)
		}
	}
	token, err := config.Exchange(context.Background(), server.Client(), "code-1", "http://127.0.0.1:1/cb", verifier)
	if err != nil || token.AccessToken != "first-access" || token.RefreshToken != "refresh-1" {
		t.Fatalf("授权码交换失败: %+v (%v)", token, err)
	}
	if !strings.Contains(forms[0], "code_verifier=") {
		t.Fatalf("交换请求缺少 PKCE verifier: %s", forms[0])
	}
	refreshed, err := config.Refresh(context.Background(), server.Client(), token.RefreshToken)
	if err != nil || refreshed.AccessToken != "refreshed-access" {
		t.Fatalf("刷新失败: %+v (%v)", refreshed, err)
	}
}

func TestLocalOAuthTokenStoreRefreshes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MYGO_SEO_HOME", home)
	storeCfg, err := localcfg.Open()
	if err != nil {
		t.Fatalf("打开本地配置失败: %v", err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"access_token":"new-access","expires_in":3600,"token_type":"Bearer"}`)
	}))
	defer server.Close()
	if err := storeCfg.SaveTokens(localcfg.Tokens{
		AccessToken: "expired", RefreshToken: "refresh-1",
		Expiry: time.Now().Add(-time.Hour).Format(time.RFC3339),
	}); err != nil {
		t.Fatalf("保存令牌失败: %v", err)
	}
	store := &oauth.LocalTokenStore{
		Store:  storeCfg,
		Config: oauth.Config{ClientID: "client", ClientSecret: "secret", TokenURL: server.URL},
	}
	access, err := store.AccessToken(context.Background(), 0)
	if err != nil || access != "new-access" {
		t.Fatalf("自动刷新失败: %q (%v)", access, err)
	}
	saved, _ := storeCfg.LoadTokens()
	if saved.AccessToken != "new-access" {
		t.Fatalf("刷新后令牌未保存: %+v", saved)
	}
}

func TestOAuthCLIRefreshAndLoginGuard(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MYGO_SEO_HOME", home)
	t.Setenv("TEST_OAUTH_SECRET", "secret")
	t.Setenv("MYGO_SEO_DSN", "")
	storeCfg, _ := localcfg.Open()
	settings, _ := storeCfg.Settings()
	settings.Auth.ClientID = "client"
	settings.Auth.CredentialRef = "env:TEST_OAUTH_SECRET"
	_ = storeCfg.SaveSettings(settings)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"access_token":"cli-access","expires_in":3600,"token_type":"Bearer"}`)
	}))
	defer server.Close()
	t.Setenv("SEO_OAUTH_TOKEN_URL", server.URL)
	if err := storeCfg.SaveTokens(localcfg.Tokens{
		AccessToken: "old", RefreshToken: "refresh-1",
		Expiry: time.Now().Add(-time.Hour).Format(time.RFC3339),
	}); err != nil {
		t.Fatalf("保存令牌失败: %v", err)
	}
	code, stdout, stderr := runCLI("auth", "refresh", "--json")
	if code != 0 || !strings.Contains(stdout, `"refreshed": true`) {
		t.Fatalf("auth refresh 失败: code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	saved, _ := storeCfg.LoadTokens()
	if saved.AccessToken != "cli-access" {
		t.Fatalf("CLI 刷新未保存令牌: %+v", saved)
	}

	// 没有 client 配置时 login 必须立即显式降级，而不是挂起等待回调。
	emptyHome := t.TempDir()
	t.Setenv("MYGO_SEO_HOME", emptyHome)
	code, stdout, _ = runCLI("auth", "login", "--json")
	if code != 3 {
		t.Fatalf("缺客户端时 auth login 应显式降级并退出 3，得到 %d", code)
	}
	var payload struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal([]byte(stdout), &payload); err != nil || payload.Status != "dependency_missing" {
		t.Fatalf("auth login 缺客户端结果不符: %v / %s", err, stdout)
	}
}

func TestOAuthResolveSecret(t *testing.T) {
	t.Setenv("TEST_SECRET", "value")
	secret, err := oauth.ResolveSecret("env:TEST_SECRET")
	if err != nil || secret != "value" {
		t.Fatalf("env 凭据解析失败: %q (%v)", secret, err)
	}
	file := t.TempDir() + "/secret"
	if err := os.WriteFile(file, []byte("file-secret\n"), 0o600); err != nil {
		t.Fatalf("写临时密钥失败: %v", err)
	}
	secret, err = oauth.ResolveSecret("file:" + file)
	if err != nil || secret != "file-secret" {
		t.Fatalf("file 凭据解析失败: %q (%v)", secret, err)
	}
	if _, err := oauth.ResolveSecret("raw-secret"); err == nil {
		t.Fatalf("明文字面量凭据必须被拒绝")
	}
}

func TestOAuthAutoCallback(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MYGO_SEO_HOME", home)
	storeCfg, err := localcfg.Open()
	if err != nil {
		t.Fatalf("打开本地配置失败: %v", err)
	}
	tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"access_token":"auto-access","refresh_token":"auto-refresh","expires_in":3600,"token_type":"Bearer","scope":"s"}`)
	}))
	defer tokenServer.Close()
	var opened string
	service := &oauth.LoginService{
		Store:  storeCfg,
		Config: oauth.Config{ClientID: "client", ClientSecret: "secret", AuthURL: "https://auth.example", TokenURL: tokenServer.URL},
		Options: oauth.LoginOptions{
			Email: "auto@example.com", Timeout: 5 * time.Second,
			OpenBrowser: func(url string) error { opened = url; return nil },
		},
	}
	session, err := service.Begin()
	if err != nil {
		t.Fatalf("启动自动回调登录失败: %v", err)
	}
	defer session.Close()
	if opened == "" || !strings.Contains(opened, "client_id=client") {
		t.Fatalf("未自动打开授权 URL: %q", opened)
	}
	parsed, err := url.Parse(session.AuthURLText())
	if err != nil {
		t.Fatalf("授权 URL 非法: %v", err)
	}
	state := parsed.Query().Get("state")
	go func() {
		response, err := http.Get(session.RedirectURL() + "?code=auto-code&state=" + url.QueryEscape(state))
		if err == nil {
			response.Body.Close()
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	tokens, err := session.Wait(ctx)
	if err != nil {
		t.Fatalf("自动回调登录失败: %v", err)
	}
	if tokens.AccessToken != "auto-access" || tokens.RefreshToken != "auto-refresh" {
		t.Fatalf("令牌不符: %+v", tokens)
	}
	saved, _ := storeCfg.LoadTokens()
	if saved.AccessToken != "auto-access" || saved.Email != "auto@example.com" {
		t.Fatalf("令牌未保存: %+v", saved)
	}
}
