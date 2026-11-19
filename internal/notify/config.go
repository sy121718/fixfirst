// Package notify 发送 Webhook、Telegram 与 SMTP 邮件通知。
// 配置只保存在本机 0600 文件；日志与错误不包含 token 或密码。
package notify

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// EmailConfig 是 SMTP 通知配置。
type EmailConfig struct {
	Enabled  bool   `json:"enabled"`
	Host     string `json:"host,omitempty"`
	Port     int    `json:"port,omitempty"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
	From     string `json:"from,omitempty"`
	To       string `json:"to,omitempty"`
}

// Config 是全部通知渠道配置。
type Config struct {
	Enabled        bool        `json:"enabled"`
	WebhookURL     string      `json:"webhookUrl,omitempty"`
	WebhookSecret  string      `json:"webhookSecret,omitempty"`
	TelegramToken  string      `json:"telegramToken,omitempty"`
	TelegramChatID string      `json:"telegramChatId,omitempty"`
	Email          EmailConfig `json:"email"`
}

// ValidationError 表示配置不完整；错误文本不含 secret。
type ValidationError struct{ Reason string }

func (e *ValidationError) Error() string { return "通知配置：" + e.Reason }

// Validate 校验已启用的渠道。
func (c Config) Validate() error {
	if c.WebhookURL != "" {
		parsed, err := url.Parse(c.WebhookURL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return &ValidationError{Reason: "Webhook URL 必须是 http(s) 地址"}
		}
	}
	if (c.TelegramToken == "") != (c.TelegramChatID == "") {
		return &ValidationError{Reason: "Telegram token 与 chat ID 必须同时填写"}
	}
	if c.Email.Enabled {
		if c.Email.Host == "" || c.Email.Port <= 0 || c.Email.From == "" || c.Email.To == "" {
			return &ValidationError{Reason: "邮件需要 SMTP host、端口、发件人与收件人"}
		}
		if strings.Contains(c.Email.To, ",") {
			return &ValidationError{Reason: "邮件收件人暂时只支持一个地址"}
		}
	}
	return nil
}

// Load 读取通知配置；不存在时返回空配置。
func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return Config{}, nil
		}
		return Config{}, err
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("解析通知配置失败: %w", err)
	}
	if cfg.Email.Port == 0 {
		cfg.Email.Port = 587
	}
	return cfg, nil
}

// Save 原子写入 0600 配置。
func Save(path string, cfg Config) error {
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
	temp := path + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(temp, path)
}
