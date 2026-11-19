package oauth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"mygo-seo/internal/localcfg"
)

// LoginOptions 控制自动回调登录。
type LoginOptions struct {
	Email       string
	Timeout     time.Duration
	RedirectURI string
	HTTPClient  *http.Client
	OpenBrowser func(string) error
}

// LoginService 负责 loopback 授权、令牌保存与账号登记。
type LoginService struct {
	Store   *localcfg.Store
	Config  Config
	Options LoginOptions
}

// LoginSession 是一次已启动的授权会话；回调服务器已自动监听。
type LoginSession struct {
	authURL     string
	redirectURI string
	service     *LoginService
	listener    net.Listener
	server      *http.Server
	verifier    string
	state       string
	codeCh      chan string
	errCh       chan error
	closeOnce   sync.Once
}

// ConfigFromSettings 从本地设置解析 OAuth 客户端；overrides 优先。
func ConfigFromSettings(settings localcfg.Settings, clientID, credentialRef string) (Config, error) {
	if clientID == "" {
		clientID = settings.Auth.ClientID
	}
	if clientID == "" {
		return Config{}, fmt.Errorf("缺少 OAuth client id，请先运行 auth setup-client")
	}
	if credentialRef == "" {
		credentialRef = settings.Auth.CredentialRef
	}
	secret, err := ResolveSecret(credentialRef)
	if err != nil {
		return Config{}, err
	}
	config := DefaultConfig(clientID, secret)
	if value := getenv("SEO_OAUTH_AUTH_URL"); value != "" {
		config.AuthURL = value
	}
	if value := getenv("SEO_OAUTH_TOKEN_URL"); value != "" {
		config.TokenURL = value
	}
	return config, nil
}

// Begin 启动本机回调服务器并返回授权会话；如配置了 OpenBrowser 会自动打开浏览器。
func (s *LoginService) Begin() (*LoginSession, error) {
	verifier, err := GenerateVerifier()
	if err != nil {
		return nil, err
	}
	stateBytes := make([]byte, 16)
	if _, err := rand.Read(stateBytes); err != nil {
		return nil, err
	}
	state := hex.EncodeToString(stateBytes)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("启动本机回调服务失败: %w", err)
	}
	redirectURI := s.Options.RedirectURI
	if redirectURI == "" {
		redirectURI = "http://" + listener.Addr().String() + "/oauth/callback"
	}
	session := &LoginSession{
		authURL:     s.Config.AuthCodeURL(redirectURI, state, verifier),
		redirectURI: redirectURI,
		service:     s,
		listener:    listener,
		verifier:    verifier,
		state:       state,
		codeCh:      make(chan string, 1),
		errCh:       make(chan error, 1),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/oauth/callback", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("state") != state {
			http.Error(w, "state 不匹配", http.StatusBadRequest)
			session.fail(fmt.Errorf("OAuth state 不匹配"))
			return
		}
		if message := r.URL.Query().Get("error"); message != "" {
			http.Error(w, "授权失败", http.StatusBadRequest)
			session.fail(fmt.Errorf("OAuth 授权失败: %s", message))
			return
		}
		code := r.URL.Query().Get("code")
		if code == "" {
			http.Error(w, "缺少授权码", http.StatusBadRequest)
			session.fail(fmt.Errorf("OAuth 回调缺少授权码"))
			return
		}
		_, _ = w.Write([]byte("授权完成，可以关闭此窗口并回到应用。"))
		select {
		case session.codeCh <- code:
		default:
		}
	})
	session.server = &http.Server{Handler: mux}
	go func() { _ = session.server.Serve(listener) }()
	if s.Options.OpenBrowser != nil {
		_ = s.Options.OpenBrowser(session.authURL)
	}
	return session, nil
}

// AuthURLText 返回浏览器授权地址。
func (s *LoginSession) AuthURLText() string { return s.authURL }

// RedirectURL 返回本机回调地址。
func (s *LoginSession) RedirectURL() string { return s.redirectURI }

// Wait 等待授权回调并兑换令牌；成功后保存令牌与账号。
func (s *LoginSession) Wait(ctx context.Context) (localcfg.Tokens, error) {
	defer s.Close()
	timeout := s.service.Options.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	var code string
	select {
	case code = <-s.codeCh:
	case err := <-s.errCh:
		return localcfg.Tokens{}, err
	case <-timer.C:
		return localcfg.Tokens{}, fmt.Errorf("等待 OAuth 回调超时")
	case <-ctx.Done():
		return localcfg.Tokens{}, ctx.Err()
	}
	client := s.service.Options.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
	}
	token, err := s.service.Config.Exchange(ctx, client, code, s.redirectURI, s.verifier)
	if err != nil {
		return localcfg.Tokens{}, err
	}
	tokens := localcfg.Tokens{
		AccessToken: token.AccessToken, RefreshToken: token.RefreshToken,
		TokenType: token.TokenType, Scope: token.Scope,
		Email: s.service.Options.Email, ClientID: s.service.Config.ClientID,
		TokenURL: s.service.Config.TokenURL,
	}
	if !token.Expiry.IsZero() {
		tokens.Expiry = token.Expiry.UTC().Format(time.RFC3339)
	}
	if err := s.service.Store.SaveTokens(tokens); err != nil {
		return localcfg.Tokens{}, err
	}
	if email := strings.TrimSpace(s.service.Options.Email); email != "" {
		settings, _ := s.service.Store.Settings()
		accounts, _ := s.service.Store.Accounts()
		accounts = append(accounts, localcfg.Account{Email: email, AddedAt: time.Now().UTC().Format(time.RFC3339), Default: true})
		_ = s.service.Store.SaveAccounts(accounts)
		settings.DefaultAccount = email
		_ = s.service.Store.SaveSettings(settings)
	}
	return tokens, nil
}

// Close 关闭回调服务器。
func (s *LoginSession) Close() {
	s.closeOnce.Do(func() {
		if s.server != nil {
			_ = s.server.Close()
		}
	})
}

func (s *LoginSession) fail(err error) {
	select {
	case s.errCh <- err:
	default:
	}
}

// OpenBrowser 用系统默认浏览器打开 URL；使用参数数组，不经过 shell。
func OpenBrowser(url string) error {
	var command *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		command = exec.Command("open", url)
	case "windows":
		command = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		command = exec.Command("xdg-open", url)
	}
	return command.Start()
}

func getenv(key string) string {
	return os.Getenv(key)
}

// DecodeIDTokenEmail 从 id_token 载荷读取 email，仅用于显示，不校验签名。
func DecodeIDTokenEmail(idToken string) string {
	parts := strings.Split(idToken, ".")
	if len(parts) < 2 {
		return ""
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return ""
	}
	var claims struct {
		Email string `json:"email"`
	}
	if json.Unmarshal(payload, &claims) != nil {
		return ""
	}
	return claims.Email
}
