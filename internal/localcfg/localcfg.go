// Package localcfg 保存 CLI 的本地配置、连接引用、缓存与日志。
// 凭据只保存引用或密文指针，不保存明文密钥；所有文件权限 0600。
package localcfg

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Store 是本地状态根目录。
type Store struct {
	Root string
}

// Settings 是本地偏好与初始化状态。
type Settings struct {
	Telemetry       bool       `json:"telemetry"`
	PrivacyAccepted bool       `json:"privacyAccepted"`
	Onboarded       bool       `json:"onboarded"`
	DefaultAccount  string     `json:"defaultAccount,omitempty"`
	Auth            AuthConfig `json:"auth"`
	MCP             MCPConfig  `json:"mcp"`
}

// AuthConfig 保存 OAuth 客户端引用与令牌存储方式，不保存密钥明文。
type AuthConfig struct {
	TokenStorage  string `json:"tokenStorage,omitempty"`
	ClientID      string `json:"clientId,omitempty"`
	CredentialRef string `json:"credentialRef,omitempty"`
}

// MCPConfig 记录已安装的 MCP 客户端。
type MCPConfig struct {
	InstalledClients []string `json:"installedClients,omitempty"`
}

// Account 是本地登记的账号引用。
type Account struct {
	Email         string `json:"email"`
	CredentialRef string `json:"credentialRef,omitempty"`
	AddedAt       string `json:"addedAt"`
	Default       bool   `json:"default,omitempty"`
}

// Connection 是提供方或统计源的连接引用。
type Connection struct {
	Key           string `json:"key"`
	Kind          string `json:"kind"`
	Provider      string `json:"provider"`
	Property      string `json:"property,omitempty"`
	CredentialRef string `json:"credentialRef,omitempty"`
	Installed     bool   `json:"installed"`
	Connected     bool   `json:"connected"`
	UpdatedAt     string `json:"updatedAt"`
}

// Open 打开本地状态根目录并确保子目录存在。
func Open() (*Store, error) {
	root := os.Getenv("MYGO_SEO_HOME")
	if root == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return nil, fmt.Errorf("无法定位用户配置目录: %w", err)
		}
		root = filepath.Join(base, "mygo-seo")
	}
	store := &Store{Root: root}
	for _, dir := range []string{root, filepath.Join(root, "cache"), filepath.Join(root, "logs"), filepath.Join(root, "sites")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
	}
	return store, nil
}

// Path 返回根目录下的文件路径。
func (s *Store) Path(name string) string {
	return filepath.Join(s.Root, name)
}

// Load 读取 JSON 文件；不存在时返回零值。
func (s *Store) Load(name string, out any) error {
	data, err := os.ReadFile(s.Path(name))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	return json.Unmarshal(data, out)
}

// Save 原子写入 0600 JSON 文件。
func (s *Store) Save(name string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.Root, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, s.Path(name))
}

// Settings 读取本地设置。
func (s *Store) Settings() (Settings, error) {
	var settings Settings
	err := s.Load("settings.json", &settings)
	return settings, err
}

// SaveSettings 保存本地设置。
func (s *Store) SaveSettings(settings Settings) error {
	return s.Save("settings.json", settings)
}

// Accounts 读取账号列表。
func (s *Store) Accounts() ([]Account, error) {
	var accounts []Account
	err := s.Load("accounts.json", &accounts)
	return accounts, err
}

// SaveAccounts 保存账号列表。
func (s *Store) SaveAccounts(accounts []Account) error {
	return s.Save("accounts.json", accounts)
}

// Connections 读取连接映射。
func (s *Store) Connections() (map[string]Connection, error) {
	connections := map[string]Connection{}
	err := s.Load("connections.json", &connections)
	return connections, err
}

// SaveConnections 保存连接映射。
func (s *Store) SaveConnections(connections map[string]Connection) error {
	return s.Save("connections.json", connections)
}

// AppendFeedback 把反馈写入本地文件；不发送到上游。
func (s *Store) AppendFeedback(message string) error {
	entry := map[string]any{"at": time.Now().UTC().Format(time.RFC3339), "message": message}
	data, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(s.Path("feedback.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	_, err = file.Write(append(data, '\n'))
	return err
}

// DirStats 统计目录内文件数与总字节数。
func (s *Store) DirStats(subdir string) (int, int64, error) {
	files, bytes := 0, int64(0)
	err := filepath.WalkDir(filepath.Join(s.Root, subdir), func(_ string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		files++
		bytes += info.Size()
		return nil
	})
	return files, bytes, err
}

// ClearDir 清空缓存目录。
func (s *Store) ClearDir(subdir string) error {
	dir := filepath.Join(s.Root, subdir)
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	return os.MkdirAll(dir, 0o700)
}

// PruneLogs 删除早于 maxAge 的日志。
func (s *Store) PruneLogs(maxAge time.Duration) (int, error) {
	dir := filepath.Join(s.Root, "logs")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, err
	}
	cutoff := time.Now().Add(-maxAge)
	removed := 0
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil || info.IsDir() {
			continue
		}
		if info.ModTime().Before(cutoff) {
			if err := os.Remove(filepath.Join(dir, entry.Name())); err == nil {
				removed++
			}
		}
	}
	return removed, nil
}

// Tokens 是本地 OAuth 令牌；文件 0600，不写日志。
type Tokens struct {
	AccessToken  string `json:"accessToken"`
	RefreshToken string `json:"refreshToken,omitempty"`
	TokenType    string `json:"tokenType,omitempty"`
	Expiry       string `json:"expiry,omitempty"`
	Scope        string `json:"scope,omitempty"`
	Email        string `json:"email,omitempty"`
	ClientID     string `json:"clientId,omitempty"`
	TokenURL     string `json:"tokenUrl,omitempty"`
}

// LoadTokens 读取本地令牌。
func (s *Store) LoadTokens() (Tokens, error) {
	var tokens Tokens
	err := s.Load("tokens.json", &tokens)
	return tokens, err
}

// SaveTokens 保存本地令牌。
func (s *Store) SaveTokens(tokens Tokens) error {
	return s.Save("tokens.json", tokens)
}

// ClearTokens 删除本地令牌。
func (s *Store) ClearTokens() error {
	err := os.Remove(s.Path("tokens.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// PendingOAuth 是两步式 OAuth 登录的临时状态；文件 0600，完成后删除。
type PendingOAuth struct {
	State       string `json:"state"`
	Verifier    string `json:"verifier"`
	RedirectURI string `json:"redirectUri"`
	Email       string `json:"email,omitempty"`
	AuthURL     string `json:"authUrl"`
	CreatedAt   string `json:"createdAt"`
}

// LoadPendingOAuth 读取待完成登录状态。
func (s *Store) LoadPendingOAuth() (PendingOAuth, error) {
	var pending PendingOAuth
	err := s.Load("oauth_pending.json", &pending)
	return pending, err
}

// SavePendingOAuth 保存待完成登录状态。
func (s *Store) SavePendingOAuth(pending PendingOAuth) error {
	return s.Save("oauth_pending.json", pending)
}

// ClearPendingOAuth 删除待完成登录状态。
func (s *Store) ClearPendingOAuth() error {
	err := os.Remove(s.Path("oauth_pending.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
