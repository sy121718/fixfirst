// Package oauth 实现 Google OAuth loopback + PKCE 的最小原生流程。
package oauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"mygo-seo/internal/localcfg"
)

// Config 是 OAuth 客户端配置。
type Config struct {
	ClientID     string
	ClientSecret string
	AuthURL      string
	TokenURL     string
	Scopes       []string
}

// DefaultConfig 返回 Google OAuth 默认端点。
func DefaultConfig(clientID, clientSecret string) Config {
	return Config{
		ClientID: clientID, ClientSecret: clientSecret,
		AuthURL:  "https://accounts.google.com/o/oauth2/v2/auth",
		TokenURL: "https://oauth2.googleapis.com/token",
		Scopes: []string{
			"https://www.googleapis.com/auth/webmasters.readonly",
			"https://www.googleapis.com/auth/analytics.readonly",
		},
	}
}

// Token 是一次 OAuth 交换/刷新结果。
type Token struct {
	AccessToken  string
	RefreshToken string
	TokenType    string
	Expiry       time.Time
	Scope        string
}

// GenerateVerifier 生成 PKCE verifier。
func GenerateVerifier() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// Challenge 计算 PKCE S256 challenge。
func Challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// AuthCodeURL 构造授权 URL。
func (c Config) AuthCodeURL(redirectURI, state, verifier string) string {
	query := url.Values{}
	query.Set("client_id", c.ClientID)
	query.Set("redirect_uri", redirectURI)
	query.Set("response_type", "code")
	query.Set("scope", strings.Join(c.Scopes, " "))
	query.Set("access_type", "offline")
	query.Set("prompt", "consent")
	query.Set("state", state)
	query.Set("code_challenge", Challenge(verifier))
	query.Set("code_challenge_method", "S256")
	return c.AuthURL + "?" + query.Encode()
}

// Exchange 用授权码换取令牌。
func (c Config) Exchange(ctx context.Context, client *http.Client, code, redirectURI, verifier string) (Token, error) {
	form := url.Values{}
	form.Set("code", code)
	form.Set("client_id", c.ClientID)
	form.Set("client_secret", c.ClientSecret)
	form.Set("redirect_uri", redirectURI)
	form.Set("grant_type", "authorization_code")
	form.Set("code_verifier", verifier)
	return c.tokenRequest(ctx, client, form)
}

// Refresh 用 refresh token 刷新访问令牌。
func (c Config) Refresh(ctx context.Context, client *http.Client, refreshToken string) (Token, error) {
	form := url.Values{}
	form.Set("client_id", c.ClientID)
	form.Set("client_secret", c.ClientSecret)
	form.Set("refresh_token", refreshToken)
	form.Set("grant_type", "refresh_token")
	return c.tokenRequest(ctx, client, form)
}

func (c Config) tokenRequest(ctx context.Context, client *http.Client, form url.Values) (Token, error) {
	if c.ClientID == "" || c.ClientSecret == "" {
		return Token{}, fmt.Errorf("缺少 OAuth client id/secret")
	}
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return Token{}, err
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response, err := client.Do(request)
	if err != nil {
		return Token{}, err
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if response.StatusCode >= 400 {
		return Token{}, fmt.Errorf("OAuth 端点返回 %d", response.StatusCode)
	}
	var payload struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		TokenType    string `json:"token_type"`
		ExpiresIn    int64  `json:"expires_in"`
		Scope        string `json:"scope"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return Token{}, fmt.Errorf("解析 OAuth 响应失败: %w", err)
	}
	if payload.AccessToken == "" {
		return Token{}, fmt.Errorf("OAuth 响应缺少 access_token")
	}
	return Token{
		AccessToken: payload.AccessToken, RefreshToken: payload.RefreshToken,
		TokenType: payload.TokenType, Expiry: time.Now().Add(time.Duration(payload.ExpiresIn) * time.Second),
		Scope: payload.Scope,
	}, nil
}

// LocalTokenStore 用本地令牌文件实现 providers.TokenStore，过期前自动刷新。
type LocalTokenStore struct {
	Store      *localcfg.Store
	Config     Config
	HTTPClient *http.Client
	Now        func() time.Time
}

// AccessToken 返回有效访问令牌；过期时刷新并按 0600 保存。
func (s *LocalTokenStore) AccessToken(ctx context.Context, _ int64) (string, error) {
	tokens, err := s.Store.LoadTokens()
	if err != nil {
		return "", err
	}
	if tokens.AccessToken != "" && s.valid(tokens) {
		return tokens.AccessToken, nil
	}
	if tokens.RefreshToken == "" {
		return "", fmt.Errorf("缺少 OAuth 令牌，请先运行 auth login")
	}
	return s.refresh(ctx, tokens)
}

// Refresh 强制刷新访问令牌。
func (s *LocalTokenStore) Refresh(ctx context.Context, _ int64) error {
	tokens, err := s.Store.LoadTokens()
	if err != nil {
		return err
	}
	if tokens.RefreshToken == "" {
		return fmt.Errorf("缺少 refresh token，请重新 auth login")
	}
	_, err = s.refresh(ctx, tokens)
	return err
}

func (s *LocalTokenStore) refresh(ctx context.Context, tokens localcfg.Tokens) (string, error) {
	client := s.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	refreshed, err := s.Config.Refresh(ctx, client, tokens.RefreshToken)
	if err != nil {
		return "", err
	}
	if refreshed.RefreshToken == "" {
		refreshed.RefreshToken = tokens.RefreshToken
	}
	tokens.AccessToken = refreshed.AccessToken
	tokens.RefreshToken = refreshed.RefreshToken
	tokens.TokenType = refreshed.TokenType
	tokens.Scope = refreshed.Scope
	if !refreshed.Expiry.IsZero() {
		tokens.Expiry = refreshed.Expiry.UTC().Format(time.RFC3339)
	}
	if err := s.Store.SaveTokens(tokens); err != nil {
		return "", err
	}
	return refreshed.AccessToken, nil
}

func (s *LocalTokenStore) valid(tokens localcfg.Tokens) bool {
	if tokens.Expiry == "" {
		return true
	}
	expiry, err := time.Parse(time.RFC3339, tokens.Expiry)
	if err != nil {
		return false
	}
	now := time.Now()
	if s.Now != nil {
		now = s.Now()
	}
	return now.Add(time.Minute).Before(expiry)
}

// ResolveSecret 解析受控凭据引用：env:NAME 或 file:/path。不保存/打印明文。
func ResolveSecret(ref string) (string, error) {
	switch {
	case strings.HasPrefix(ref, "env:"):
		value := strings.TrimSpace(os.Getenv(strings.TrimPrefix(ref, "env:")))
		if value == "" {
			return "", fmt.Errorf("凭据引用 %s 对应的环境变量为空", ref)
		}
		return value, nil
	case strings.HasPrefix(ref, "file:"):
		data, err := os.ReadFile(strings.TrimPrefix(ref, "file:"))
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(string(data)), nil
	default:
		return "", fmt.Errorf("凭据引用必须是 env:NAME 或 file:/path")
	}
}

// StoreFromLocal 用本地 settings/tokens 构造令牌存储；缺客户端或令牌时返回错误。
func StoreFromLocal(storeCfg *localcfg.Store) (*LocalTokenStore, error) {
	settings, err := storeCfg.Settings()
	if err != nil {
		return nil, err
	}
	tokens, err := storeCfg.LoadTokens()
	if err != nil {
		return nil, err
	}
	if tokens.AccessToken == "" && tokens.RefreshToken == "" {
		return nil, fmt.Errorf("缺少 OAuth 令牌，请先运行 auth login")
	}
	clientID := settings.Auth.ClientID
	if clientID == "" {
		clientID = tokens.ClientID
	}
	if clientID == "" {
		return nil, fmt.Errorf("缺少 OAuth client id")
	}
	secret, err := ResolveSecret(settings.Auth.CredentialRef)
	if err != nil {
		return nil, err
	}
	config := DefaultConfig(clientID, secret)
	if tokens.TokenURL != "" {
		config.TokenURL = tokens.TokenURL
	}
	if value := os.Getenv("SEO_OAUTH_TOKEN_URL"); value != "" {
		config.TokenURL = value
	}
	return &LocalTokenStore{Store: storeCfg, Config: config}, nil
}
