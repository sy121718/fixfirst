package imbot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const telegramMaxRunes = 4000

// TelegramAdapter 通过官方 Bot API 长轮询实现 Telegram 双向收发。
// 默认使用 http.DefaultTransport，自动继承 internal/netproxy 配置的本机代理。
type TelegramAdapter struct {
	cfg  TelegramConfig
	http *http.Client

	mu          sync.RWMutex
	status      AdapterStatus
	botUsername string
	offset      int64
}

// NewTelegramAdapter 创建 Telegram 适配器。
func NewTelegramAdapter(cfg TelegramConfig) *TelegramAdapter {
	base := strings.TrimRight(strings.TrimSpace(cfg.APIBase), "/")
	if base == "" {
		base = defaultTelegramBase
	}
	cfg.APIBase = base
	cfg.BotToken = strings.TrimSpace(cfg.BotToken)
	return &TelegramAdapter{
		cfg:  cfg,
		http: &http.Client{Timeout: 35 * time.Second},
		status: AdapterStatus{
			Platform: PlatformTelegram,
			Enabled:  cfg.Enabled,
		},
	}
}

// Platform 返回平台标识。
func (a *TelegramAdapter) Platform() Platform { return PlatformTelegram }

// Status 返回当前运行状态快照（不含 token）。
func (a *TelegramAdapter) Status() AdapterStatus {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.status
}

func (a *TelegramAdapter) updateStatus(fn func(*AdapterStatus)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	fn(&a.status)
}

func (a *TelegramAdapter) endpoint(method string) string {
	return a.cfg.APIBase + "/bot" + a.cfg.BotToken + "/" + method
}

type tgAPIResponse struct {
	OK          bool            `json:"ok"`
	Description string          `json:"description"`
	ErrorCode   int             `json:"error_code"`
	Result      json.RawMessage `json:"result"`
}

type tgUser struct {
	ID        int64  `json:"id"`
	IsBot     bool   `json:"is_bot"`
	FirstName string `json:"first_name"`
	Username  string `json:"username"`
}

type tgUpdate struct {
	UpdateID int64      `json:"update_id"`
	Message  *tgMessage `json:"message"`
}

type tgMessage struct {
	MessageID       int64             `json:"message_id"`
	From            *tgUser           `json:"from"`
	Chat            tgChat            `json:"chat"`
	Date            int64             `json:"date"`
	Text            string            `json:"text"`
	Caption         string            `json:"caption"`
	Entities        []tgMessageEntity `json:"entities"`
	CaptionEntities []tgMessageEntity `json:"caption_entities"`
	ReplyToMessage  *tgMessage        `json:"reply_to_message"`
}

type tgChat struct {
	ID        int64  `json:"id"`
	Type      string `json:"type"`
	Title     string `json:"title"`
	Username  string `json:"username"`
	FirstName string `json:"first_name"`
}

type tgMessageEntity struct {
	Type   string `json:"type"`
	Offset int    `json:"offset"`
	Length int    `json:"length"`
}

// Test 调用 getMe 验证 Bot Token 连通性，返回 Bot 名称；错误消息绝不包含 token。
func (a *TelegramAdapter) Test(ctx context.Context) (string, error) {
	if a.cfg.BotToken == "" {
		return "", errors.New("未填写 Telegram Bot Token")
	}
	raw, err := a.call(ctx, "getMe", nil)
	if err != nil {
		return "", err
	}
	var user tgUser
	if err := json.Unmarshal(raw, &user); err != nil {
		return "", fmt.Errorf("解析 Telegram getMe 响应失败")
	}
	name := user.FirstName
	if user.Username != "" {
		name = "@" + user.Username
		a.mu.Lock()
		a.botUsername = strings.ToLower(user.Username)
		a.mu.Unlock()
	}
	a.updateStatus(func(s *AdapterStatus) {
		s.BotName = name
		s.LastError = ""
	})
	return name, nil
}

// Start 运行 getUpdates 长轮询直到 ctx 取消。
func (a *TelegramAdapter) Start(ctx context.Context, onMessage func(IncomingMessage)) error {
	if a.cfg.BotToken == "" {
		err := errors.New("未填写 Telegram Bot Token")
		a.updateStatus(func(s *AdapterStatus) { s.Connected = false; s.LastError = err.Error() })
		return err
	}
	if _, err := a.Test(ctx); err != nil {
		a.updateStatus(func(s *AdapterStatus) { s.Connected = false; s.LastError = err.Error() })
		return err
	}
	a.updateStatus(func(s *AdapterStatus) { s.Connected = true; s.LastError = "" })

	backoff := time.Second
	for {
		if ctx.Err() != nil {
			a.updateStatus(func(s *AdapterStatus) { s.Connected = false })
			return nil
		}
		updates, err := a.pollUpdates(ctx)
		if err != nil {
			if ctx.Err() != nil {
				a.updateStatus(func(s *AdapterStatus) { s.Connected = false })
				return nil
			}
			a.updateStatus(func(s *AdapterStatus) {
				s.Connected = false
				s.LastError = err.Error()
			})
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(backoff):
			}
			if backoff < 30*time.Second {
				backoff *= 2
			}
			continue
		}
		backoff = time.Second
		a.updateStatus(func(s *AdapterStatus) {
			s.Connected = true
			s.LastError = ""
		})
		for _, upd := range updates {
			a.mu.Lock()
			if upd.UpdateID >= a.offset {
				a.offset = upd.UpdateID + 1
			}
			botUser := a.botUsername
			a.mu.Unlock()
			if upd.Message == nil {
				continue
			}
			if msg, ok := convertTelegramMessage(upd.Message, botUser); ok {
				a.updateStatus(func(s *AdapterStatus) { s.LastEventAt = time.Now().UTC() })
				if onMessage != nil {
					onMessage(msg)
				}
			}
		}
	}
}

func (a *TelegramAdapter) pollUpdates(ctx context.Context) ([]tgUpdate, error) {
	a.mu.RLock()
	offset := a.offset
	a.mu.RUnlock()

	params := url.Values{}
	if offset > 0 {
		params.Set("offset", strconv.FormatInt(offset, 10))
	}
	params.Set("timeout", "25")
	params.Set("allowed_updates", `["message"]`)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.endpoint("getUpdates")+"?"+params.Encode(), nil)
	if err != nil {
		return nil, errors.New("Telegram 请求地址无效")
	}
	resp, err := a.http.Do(req)
	if err != nil {
		return nil, errors.New("Telegram 网络请求失败，请检查网络或代理设置")
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, errors.New("读取 Telegram 响应失败")
	}
	var apiResp tgAPIResponse
	if err := json.Unmarshal(body, &apiResp); err != nil {
		return nil, fmt.Errorf("Telegram 返回非 JSON（HTTP %d）", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || !apiResp.OK {
		return nil, fmt.Errorf("Telegram getUpdates 失败（HTTP %d）：%s", resp.StatusCode, sanitizeTGError(apiResp.Description))
	}
	var updates []tgUpdate
	if err := json.Unmarshal(apiResp.Result, &updates); err != nil {
		return nil, errors.New("解析 Telegram 更新列表失败")
	}
	return updates, nil
}

// Send 发送消息到 Telegram 会话；自动分段并优先使用 Markdown，格式被拒时降级纯文本。
func (a *TelegramAdapter) Send(ctx context.Context, msg OutgoingMessage) error {
	if a.cfg.BotToken == "" {
		return errors.New("未配置 Telegram Bot Token")
	}
	content := strings.TrimSpace(msg.Markdown)
	useMarkdown := content != ""
	if content == "" {
		content = strings.TrimSpace(msg.Text)
	}
	if msg.Title != "" && !strings.HasPrefix(content, msg.Title) {
		if useMarkdown {
			content = "*" + escapeTGTitle(msg.Title) + "*\n\n" + content
		} else {
			content = msg.Title + "\n\n" + content
		}
	}
	chunks := SplitText(content, telegramMaxRunes)
	if len(chunks) == 0 {
		return nil
	}
	for i, chunk := range chunks {
		payload := map[string]any{
			"chat_id":                  msg.ChatID,
			"text":                     chunk,
			"disable_web_page_preview": true,
		}
		if i == 0 && msg.ReplyToID != "" {
			if replyID, err := strconv.ParseInt(msg.ReplyToID, 10, 64); err == nil && replyID > 0 {
				payload["reply_to_message_id"] = replyID
			}
		}
		if useMarkdown {
			payload["parse_mode"] = "Markdown"
		}
		if _, err := a.call(ctx, "sendMessage", payload); err != nil {
			if useMarkdown {
				delete(payload, "parse_mode")
				if _, retryErr := a.call(ctx, "sendMessage", payload); retryErr == nil {
					continue
				}
			}
			return err
		}
	}
	return nil
}

func (a *TelegramAdapter) call(ctx context.Context, method string, payload any) (json.RawMessage, error) {
	var bodyReader io.Reader
	httpMethod := http.MethodGet
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("序列化 Telegram 请求失败")
		}
		bodyReader = bytes.NewReader(data)
		httpMethod = http.MethodPost
	}
	req, err := http.NewRequestWithContext(ctx, httpMethod, a.endpoint(method), bodyReader)
	if err != nil {
		return nil, errors.New("Telegram 请求配置无效")
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := a.http.Do(req)
	if err != nil {
		return nil, errors.New("Telegram 网络请求失败，请检查代理或网络")
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, errors.New("读取 Telegram 响应失败")
	}
	var apiResp tgAPIResponse
	if err := json.Unmarshal(raw, &apiResp); err != nil {
		return nil, fmt.Errorf("Telegram 返回异常（HTTP %d）", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || !apiResp.OK {
		return nil, fmt.Errorf("Telegram %s 失败（HTTP %d）：%s", method, resp.StatusCode, sanitizeTGError(apiResp.Description))
	}
	return apiResp.Result, nil
}

func convertTelegramMessage(msg *tgMessage, botUsername string) (IncomingMessage, bool) {
	if msg == nil || (msg.From != nil && msg.From.IsBot) {
		return IncomingMessage{}, false
	}
	text := strings.TrimSpace(msg.Text)
	entities := msg.Entities
	if text == "" {
		text = strings.TrimSpace(msg.Caption)
		entities = msg.CaptionEntities
	}
	if text == "" {
		return IncomingMessage{}, false
	}
	chatType := ChatGroup
	if msg.Chat.Type == "private" {
		chatType = ChatPrivate
	}
	mentioned := chatType == ChatPrivate
	if botUsername != "" {
		lower := strings.ToLower(text)
		tag := "@" + strings.ToLower(botUsername)
		if strings.Contains(lower, tag) {
			mentioned = true
			text = stripCaseInsensitiveTag(text, tag)
		}
	}
	for _, ent := range entities {
		if ent.Type == "bot_command" && ent.Offset == 0 {
			mentioned = true
		}
	}
	if msg.ReplyToMessage != nil && msg.ReplyToMessage.From != nil && msg.ReplyToMessage.From.IsBot {
		if botUsername == "" || strings.EqualFold(msg.ReplyToMessage.From.Username, botUsername) {
			mentioned = true
		}
	}
	senderID := strconv.FormatInt(msg.Chat.ID, 10)
	senderName := msg.Chat.FirstName
	if msg.From != nil {
		senderID = strconv.FormatInt(msg.From.ID, 10)
		senderName = strings.TrimSpace(msg.From.FirstName)
		if senderName == "" {
			senderName = msg.From.Username
		}
	}
	received := time.Now().UTC()
	if msg.Date > 0 {
		received = time.Unix(msg.Date, 0).UTC()
	}
	return IncomingMessage{
		Platform:     PlatformTelegram,
		MessageID:    strconv.FormatInt(msg.MessageID, 10),
		ChatID:       strconv.FormatInt(msg.Chat.ID, 10),
		ChatType:     chatType,
		SenderID:     senderID,
		SenderName:   senderName,
		Text:         strings.TrimSpace(text),
		MentionedBot: mentioned,
		ReceivedAt:   received,
	}, true
}

func stripCaseInsensitiveTag(text, lowerTag string) string {
	for {
		idx := strings.Index(strings.ToLower(text), lowerTag)
		if idx < 0 {
			break
		}
		text = text[:idx] + text[idx+len(lowerTag):]
	}
	return strings.TrimSpace(text)
}

func escapeTGTitle(s string) string {
	return strings.NewReplacer("*", "", "_", "", "`", "").Replace(s)
}

func sanitizeTGError(desc string) string {
	desc = strings.TrimSpace(desc)
	if desc == "" {
		return "未知错误"
	}
	return clipRunes(desc, 160)
}
