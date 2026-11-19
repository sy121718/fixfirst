package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"mime"
	"net"
	"net/http"
	"net/smtp"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Message 是一条通知。
type Message struct {
	Title  string    `json:"title"`
	Body   string    `json:"body"`
	Site   string    `json:"site,omitempty"`
	Status string    `json:"status,omitempty"`
	At     time.Time `json:"at"`
}

// Client 按配置发送通知。
type Client struct {
	Config Config
	HTTP   *http.Client
	// TelegramAPIBase 允许测试覆盖 API 基址。
	TelegramAPIBase string
}

// NewClient 创建通知客户端。
func NewClient(cfg Config) *Client {
	return &Client{Config: cfg, HTTP: &http.Client{Timeout: 10 * time.Second}}
}

// Send 发送到所有已启用渠道；一个渠道失败不阻断其余渠道。
func (c *Client) Send(ctx context.Context, msg Message) error {
	if !c.Config.Enabled {
		return nil
	}
	var failures []string
	if c.Config.WebhookURL != "" {
		if err := c.sendWebhook(ctx, msg); err != nil {
			failures = append(failures, err.Error())
		}
	}
	if c.Config.TelegramToken != "" && c.Config.TelegramChatID != "" {
		if err := c.sendTelegram(ctx, msg); err != nil {
			failures = append(failures, err.Error())
		}
	}
	if c.Config.Email.Enabled {
		if err := c.sendEmail(ctx, msg); err != nil {
			failures = append(failures, err.Error())
		}
	}
	if len(failures) > 0 {
		return fmt.Errorf("%s", strings.Join(failures, "；"))
	}
	return nil
}

// sendWebhook 发送带可选 HMAC 签名的 JSON。
func (c *Client) sendWebhook(ctx context.Context, msg Message) error {
	data, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("Webhook 序列化失败")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Config.WebhookURL, bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("Webhook 地址无效")
	}
	req.Header.Set("content-type", "application/json")
	if c.Config.WebhookSecret != "" {
		mac := hmac.New(sha256.New, []byte(c.Config.WebhookSecret))
		mac.Write(data)
		req.Header.Set("X-MyGo-SEO-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return fmt.Errorf("Webhook 发送失败：网络不可用")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("Webhook 发送失败：HTTP %d", resp.StatusCode)
	}
	return nil
}

// sendTelegram 发送 Telegram 消息；错误文本不包含 token。
func (c *Client) sendTelegram(ctx context.Context, msg Message) error {
	base := c.TelegramAPIBase
	if base == "" {
		base = "https://api.telegram.org"
	}
	endpoint := strings.TrimSuffix(base, "/") + "/bot" + c.Config.TelegramToken + "/sendMessage"
	form := url.Values{}
	form.Set("chat_id", c.Config.TelegramChatID)
	form.Set("text", msg.Title+"\n\n"+msg.Body)
	form.Set("disable_web_page_preview", "true")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("Telegram 配置无效")
	}
	req.Header.Set("content-type", "application/x-www-form-urlencoded")
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return fmt.Errorf("Telegram 发送失败：网络不可用")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("Telegram 发送失败：HTTP %d", resp.StatusCode)
	}
	return nil
}

// sendEmail 通过 SMTP 发送纯文本邮件。
func (c *Client) sendEmail(ctx context.Context, msg Message) error {
	cfg := c.Config.Email
	address := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return fmt.Errorf("邮件发送失败：无法连接 SMTP")
	}
	_ = conn.SetDeadline(time.Now().Add(20 * time.Second))
	client, err := smtp.NewClient(conn, cfg.Host)
	if err != nil {
		conn.Close()
		return fmt.Errorf("邮件发送失败：SMTP 握手失败")
	}
	defer client.Close()
	if ok, _ := client.Extension("STARTTLS"); ok {
		if err := client.StartTLS(nil); err != nil {
			return fmt.Errorf("邮件发送失败：STARTTLS 失败")
		}
	}
	if cfg.Username != "" {
		auth := smtp.PlainAuth("", cfg.Username, cfg.Password, cfg.Host)
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("邮件发送失败：认证被拒绝")
		}
	}
	if err := client.Mail(cfg.From); err != nil {
		return fmt.Errorf("邮件发送失败：发件人被拒绝")
	}
	if err := client.Rcpt(cfg.To); err != nil {
		return fmt.Errorf("邮件发送失败：收件人被拒绝")
	}
	writer, err := client.Data()
	if err != nil {
		return fmt.Errorf("邮件发送失败：无法写入正文")
	}
	subject := mime.QEncoding.Encode("utf-8", msg.Title)
	body := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\n"+
		"Content-Type: text/plain; charset=UTF-8\r\nDate: %s\r\n\r\n%s\r\n",
		cfg.From, cfg.To, subject, msg.At.Format(time.RFC1123Z), msg.Body)
	if _, err := writer.Write([]byte(body)); err != nil {
		writer.Close()
		return fmt.Errorf("邮件发送失败：无法写入正文")
	}
	if err := writer.Close(); err != nil {
		return fmt.Errorf("邮件发送失败：连接中断")
	}
	return nil
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 10 * time.Second}
}
