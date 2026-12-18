package imbot

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"mygo-seo/internal/localcfg"
)

const (
	// ConfigFileName 是本机配置目录下的机器人配置文件名。
	ConfigFileName = "imbot.json"
	// LockFileName 是避免桌面与常驻调度器同时拉取同一批机器人的单宿主文件锁。
	LockFileName = "imbot.lock"
	// StatusFileName 保存运行宿主的实时状态快照。
	StatusFileName = "imbot-status.json"

	defaultFeishuDomain = "https://open.feishu.cn"
	larkDomain          = "https://open.larksuite.com"
	defaultTelegramBase = "https://api.telegram.org"
	defaultQQMode       = "forward_ws"
	qqModeReverse       = "reverse_ws"
	defaultQQWSURL      = "ws://127.0.0.1:3001"
	defaultQQListenAddr = "127.0.0.1:8082"
	defaultAggregateMs  = 1200
	pairingCodeTTL      = 10 * time.Minute
	pairingCodeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	pairingCodePrefix   = "FX-"
	pairingCodeBodyLen  = 6
)

// ValidationError 表示配置校验失败；错误文本不包含任何令牌或密钥。
type ValidationError struct{ Reason string }

func (e *ValidationError) Error() string { return "机器人配置：" + e.Reason }

// FeishuConfig 是飞书/Lark 开放平台长连接配置。
type FeishuConfig struct {
	Enabled   bool   `json:"enabled"`
	Domain    string `json:"domain,omitempty"`
	AppID     string `json:"appId,omitempty"`
	AppSecret string `json:"appSecret,omitempty"`
	UseCard   bool   `json:"useCard"`
}

// TelegramConfig 是 Telegram Bot 长轮询配置。
type TelegramConfig struct {
	Enabled  bool   `json:"enabled"`
	BotToken string `json:"botToken,omitempty"`
	APIBase  string `json:"apiBase,omitempty"`
}

// QQConfig 是 QQ OneBot v11 WebSocket 配置。
type QQConfig struct {
	Enabled     bool   `json:"enabled"`
	Mode        string `json:"mode,omitempty"` // forward_ws | reverse_ws
	WSURL       string `json:"wsUrl,omitempty"`
	ListenAddr  string `json:"listenAddr,omitempty"`
	AccessToken string `json:"accessToken,omitempty"`
	SelfID      string `json:"selfId,omitempty"`
}

// BoundChat 表示一个已授权控制 FixFirst 或接收每日汇报的聊天会话。
type BoundChat struct {
	Platform       Platform  `json:"platform"`
	ChatID         string    `json:"chatId"`
	ChatType       ChatType  `json:"chatType"`
	UserID         string    `json:"userId,omitempty"`
	Label          string    `json:"label,omitempty"`
	ReceiveReports bool      `json:"receiveReports"`
	BoundAt        time.Time `json:"boundAt"`
}

// PairingCode 是用于快速绑定聊天窗口的一次性配对码。
type PairingCode struct {
	Code      string    `json:"code"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// Config 是内置机器人的完整本地配置，只以 0600 权限保存在本机。
type Config struct {
	Enabled           bool           `json:"enabled"`
	AIProfileID       string         `json:"aiProfileId,omitempty"`
	DefaultSite       string         `json:"defaultSite,omitempty"`
	GroupRequireAt    bool           `json:"groupRequireAt"`
	AggregateMs       int            `json:"aggregateMs"`
	AllowWriteConfirm bool           `json:"allowWriteConfirm"`
	AIDigest          bool           `json:"aiDigest"`
	Feishu            FeishuConfig   `json:"feishu"`
	Telegram          TelegramConfig `json:"telegram"`
	QQ                QQConfig       `json:"qq"`
	Bindings          []BoundChat    `json:"bindings,omitempty"`
	PendingBind       *PairingCode   `json:"pendingBind,omitempty"`
}

// DefaultConfig 返回推荐默认配置。
func DefaultConfig() Config {
	return Config{
		GroupRequireAt:    true,
		AggregateMs:       defaultAggregateMs,
		AllowWriteConfirm: true,
		AIDigest:          true,
		Feishu: FeishuConfig{
			Domain:  defaultFeishuDomain,
			UseCard: true,
		},
		Telegram: TelegramConfig{
			APIBase: defaultTelegramBase,
		},
		QQ: QQConfig{
			Mode:       defaultQQMode,
			WSURL:      defaultQQWSURL,
			ListenAddr: defaultQQListenAddr,
		},
	}
}

// Normalized 规范化空白字符与默认值；不修改密钥正文。
func (c Config) Normalized() Config {
	c.AIProfileID = strings.TrimSpace(c.AIProfileID)
	c.DefaultSite = strings.TrimSpace(c.DefaultSite)
	if c.AggregateMs <= 0 {
		c.AggregateMs = defaultAggregateMs
	}

	c.Feishu.Domain = strings.TrimRight(strings.TrimSpace(c.Feishu.Domain), "/")
	if c.Feishu.Domain == "" {
		c.Feishu.Domain = defaultFeishuDomain
	}
	c.Feishu.AppID = strings.TrimSpace(c.Feishu.AppID)
	c.Feishu.AppSecret = strings.TrimSpace(c.Feishu.AppSecret)

	c.Telegram.BotToken = strings.TrimSpace(c.Telegram.BotToken)
	c.Telegram.APIBase = strings.TrimRight(strings.TrimSpace(c.Telegram.APIBase), "/")
	if c.Telegram.APIBase == "" {
		c.Telegram.APIBase = defaultTelegramBase
	}

	c.QQ.Mode = strings.ToLower(strings.TrimSpace(c.QQ.Mode))
	if c.QQ.Mode != qqModeReverse {
		c.QQ.Mode = defaultQQMode
	}
	c.QQ.WSURL = strings.TrimSpace(c.QQ.WSURL)
	if c.QQ.WSURL == "" {
		c.QQ.WSURL = defaultQQWSURL
	}
	c.QQ.ListenAddr = strings.TrimSpace(c.QQ.ListenAddr)
	if c.QQ.ListenAddr == "" {
		c.QQ.ListenAddr = defaultQQListenAddr
	}
	c.QQ.AccessToken = strings.TrimSpace(c.QQ.AccessToken)
	c.QQ.SelfID = strings.TrimSpace(c.QQ.SelfID)

	if len(c.Bindings) > 0 {
		cleaned := make([]BoundChat, 0, len(c.Bindings))
		for _, b := range c.Bindings {
			b.ChatID = strings.TrimSpace(b.ChatID)
			b.UserID = strings.TrimSpace(b.UserID)
			b.Label = strings.TrimSpace(b.Label)
			if b.ChatType != ChatGroup {
				b.ChatType = ChatPrivate
			}
			if b.Platform == "" || b.ChatID == "" {
				continue
			}
			cleaned = append(cleaned, b)
		}
		c.Bindings = cleaned
	}
	if c.PendingBind != nil {
		code := strings.ToUpper(strings.TrimSpace(c.PendingBind.Code))
		if code == "" {
			c.PendingBind = nil
		} else {
			copyCode := *c.PendingBind
			copyCode.Code = code
			c.PendingBind = &copyCode
		}
	}
	return c
}

// Validate 校验已启用的平台配置；错误信息只提及字段名，绝不含凭据原文。
func (c Config) Validate() error {
	c = c.Normalized()
	if c.Feishu.Enabled {
		if c.Feishu.AppID == "" || c.Feishu.AppSecret == "" {
			return &ValidationError{Reason: "启用飞书需要填写 App ID 和 App Secret"}
		}
		if err := validateHTTPURL(c.Feishu.Domain, "飞书平台域名"); err != nil {
			return err
		}
	}
	if c.Telegram.Enabled {
		if c.Telegram.BotToken == "" {
			return &ValidationError{Reason: "启用 Telegram 需要填写 Bot Token"}
		}
		if err := validateHTTPURL(c.Telegram.APIBase, "Telegram API 地址"); err != nil {
			return err
		}
	}
	if c.QQ.Enabled {
		switch c.QQ.Mode {
		case defaultQQMode:
			parsed, err := url.Parse(c.QQ.WSURL)
			if err != nil || (parsed.Scheme != "ws" && parsed.Scheme != "wss") || parsed.Host == "" {
				return &ValidationError{Reason: "QQ 正向 WebSocket 地址必须是 ws:// 或 wss://"}
			}
		case qqModeReverse:
			if _, _, err := net.SplitHostPort(c.QQ.ListenAddr); err != nil {
				return &ValidationError{Reason: "QQ 反向 WebSocket 监听地址须为 host:port 格式"}
			}
		default:
			return &ValidationError{Reason: "QQ 连接模式不支持"}
		}
	}
	return nil
}

func validateHTTPURL(raw, field string) error {
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return &ValidationError{Reason: field + "必须是 http(s) 地址"}
	}
	return nil
}

// Equal 比较两份配置是否等价，供桌面表单乐观锁和脏检查使用。
func (c Config) Equal(other Config) bool {
	a, _ := json.Marshal(c)
	b, _ := json.Marshal(other)
	return string(a) == string(b)
}

// HasEnabledPlatform 报告是否启用了至少一个平台。
func (c Config) HasEnabledPlatform() bool {
	return c.Feishu.Enabled || c.Telegram.Enabled || c.QQ.Enabled
}

// HasReportTargets 报告是否有开启日报接收的绑定会话。
func (c Config) HasReportTargets() bool {
	for _, b := range c.Bindings {
		if b.ReceiveReports {
			return true
		}
	}
	return false
}

// Clone 深拷贝配置，避免共享切片或指针导致并发修改。
func (c Config) Clone() Config {
	out := c
	if len(c.Bindings) > 0 {
		out.Bindings = append([]BoundChat(nil), c.Bindings...)
	}
	if c.PendingBind != nil {
		p := *c.PendingBind
		out.PendingBind = &p
	}
	return out
}

// FindBinding 按平台与会话 ID（或私聊用户 ID）查找绑定。
func (c Config) FindBinding(platform Platform, chatID, senderID string) (BoundChat, bool) {
	for _, b := range c.Bindings {
		if b.Platform != platform {
			continue
		}
		if b.ChatID == chatID {
			return b, true
		}
		if b.ChatType == ChatPrivate && senderID != "" && b.UserID == senderID {
			return b, true
		}
	}
	return BoundChat{}, false
}

// UpsertBinding 添加或更新一个绑定会话。
func (c *Config) UpsertBinding(chat BoundChat) {
	chat.ChatID = strings.TrimSpace(chat.ChatID)
	chat.UserID = strings.TrimSpace(chat.UserID)
	chat.Label = strings.TrimSpace(chat.Label)
	if chat.ChatType != ChatGroup {
		chat.ChatType = ChatPrivate
	}
	if chat.Platform == "" || chat.ChatID == "" {
		return
	}
	if chat.BoundAt.IsZero() {
		chat.BoundAt = time.Now().UTC()
	}
	for i := range c.Bindings {
		if c.Bindings[i].Platform == chat.Platform && c.Bindings[i].ChatID == chat.ChatID {
			c.Bindings[i] = chat
			return
		}
	}
	c.Bindings = append(c.Bindings, chat)
}

// RemoveBinding 移除指定平台与会话的绑定。
func (c *Config) RemoveBinding(platform Platform, chatID string) bool {
	for i := range c.Bindings {
		if c.Bindings[i].Platform == platform && c.Bindings[i].ChatID == chatID {
			c.Bindings = append(c.Bindings[:i], c.Bindings[i+1:]...)
			return true
		}
	}
	return false
}

// GeneratePairingCode 生成 10 分钟有效的随机绑定码。
func GeneratePairingCode(now time.Time) (PairingCode, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	raw := make([]byte, pairingCodeBodyLen)
	if _, err := rand.Read(raw); err != nil {
		return PairingCode{}, fmt.Errorf("生成绑定码失败: %w", err)
	}
	var b strings.Builder
	b.Grow(len(pairingCodePrefix) + pairingCodeBodyLen)
	b.WriteString(pairingCodePrefix)
	for _, v := range raw {
		b.WriteByte(pairingCodeAlphabet[int(v)%len(pairingCodeAlphabet)])
	}
	return PairingCode{
		Code:      b.String(),
		ExpiresAt: now.UTC().Add(pairingCodeTTL),
	}, nil
}

// ConsumePairingCode 常量时间校验并消耗当前一次性绑定码。
func (c *Config) ConsumePairingCode(code string, now time.Time) bool {
	if c == nil || c.PendingBind == nil {
		return false
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if !now.Before(c.PendingBind.ExpiresAt) {
		c.PendingBind = nil
		return false
	}
	got := strings.ToUpper(strings.TrimSpace(code))
	want := strings.ToUpper(strings.TrimSpace(c.PendingBind.Code))
	if len(got) == 0 || len(got) != len(want) {
		return false
	}
	if subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
		return false
	}
	c.PendingBind = nil
	return true
}

// Load 读取指定路径的机器人配置；文件不存在时返回默认配置。
func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return DefaultConfig(), nil
		}
		return Config{}, err
	}
	cfg := DefaultConfig()
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("解析机器人配置失败: %w", err)
	}
	return cfg.Normalized(), nil
}

// Save 校验并原子写入 0600 机器人配置文件。
func Save(path string, cfg Config) error {
	cfg = cfg.Normalized()
	if err := cfg.Validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".imbot-*")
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
	return os.Rename(tmpName, path)
}

// LoadDefault 从本机配置目录读取 imbot.json。
func LoadDefault() (Config, error) {
	storeCfg, err := localcfg.Open()
	if err != nil {
		return Config{}, err
	}
	return Load(storeCfg.Path(ConfigFileName))
}

// SaveDefault 原子写入本机配置目录下的 imbot.json。
func SaveDefault(cfg Config) error {
	storeCfg, err := localcfg.Open()
	if err != nil {
		return err
	}
	return Save(storeCfg.Path(ConfigFileName), cfg)
}
