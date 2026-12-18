// Package imbot 提供内置的飞书、Telegram 与 QQ 双向机器人接入、消息策略、
// 命令与 AI 工具路由、以及每日 SEO 数据汇总推送。
package imbot

import (
	"context"
	"time"
)

// Platform 标识支持的聊天平台。
type Platform string

const (
	PlatformFeishu   Platform = "feishu"
	PlatformTelegram Platform = "telegram"
	PlatformQQ       Platform = "qq"
)

// AllPlatforms 按界面展示顺序返回支持的平台列表。
func AllPlatforms() []Platform {
	return []Platform{PlatformFeishu, PlatformTelegram, PlatformQQ}
}

// PlatformLabel 返回平台的中文显示名称。
func PlatformLabel(p Platform) string {
	switch p {
	case PlatformFeishu:
		return "飞书"
	case PlatformTelegram:
		return "Telegram"
	case PlatformQQ:
		return "QQ"
	default:
		return string(p)
	}
}

// ChatType 区分私聊与群聊。
type ChatType string

const (
	ChatPrivate ChatType = "private"
	ChatGroup   ChatType = "group"
)

// IncomingMessage 是各个平台适配器归一化后的入站消息。
type IncomingMessage struct {
	Platform     Platform
	MessageID    string
	ChatID       string
	ChatType     ChatType
	SenderID     string
	SenderName   string
	Text         string
	MentionedBot bool
	ReceivedAt   time.Time
}

// OutgoingMessage 是路由或播报发出的标准出站消息。
type OutgoingMessage struct {
	ChatID    string
	ChatType  ChatType
	ReplyToID string
	Title     string
	Text      string
	Markdown  string
	UseCard   bool
}

// AdapterStatus 记录单个平台连接器的运行状态（不含任何密钥）。
type AdapterStatus struct {
	Platform    Platform  `json:"platform"`
	Enabled     bool      `json:"enabled"`
	Connected   bool      `json:"connected"`
	BotName     string    `json:"botName,omitempty"`
	LastEventAt time.Time `json:"lastEventAt,omitempty"`
	LastError   string    `json:"lastError,omitempty"`
}

// RuntimeStatus 记录当前宿主的机器人运行心跳，供桌面界面展示实时状态。
type RuntimeStatus struct {
	OwnerPID  int                        `json:"ownerPid"`
	OwnerRole string                     `json:"ownerRole,omitempty"` // "desktop" | "scheduler"
	UpdatedAt time.Time                  `json:"updatedAt"`
	Enabled   bool                       `json:"enabled"`
	Platforms map[Platform]AdapterStatus `json:"platforms,omitempty"`
}

// SiteOption 描述可选择的站点条目。
type SiteOption struct {
	Key         string
	Label       string
	GA4Property string
}

// Adapter 定义单个 IM 平台的双向适配器接口。
type Adapter interface {
	Platform() Platform
	Start(ctx context.Context, onMessage func(IncomingMessage)) error
	Send(ctx context.Context, msg OutgoingMessage) error
	Test(ctx context.Context) (string, error)
	Status() AdapterStatus
}
