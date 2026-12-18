package imbot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	lark "github.com/larksuite/oapi-sdk-go/v3"
	larkcore "github.com/larksuite/oapi-sdk-go/v3/core"
	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
	larkws "github.com/larksuite/oapi-sdk-go/v3/ws"
)

const feishuMaxRunes = 6000

// FeishuAdapter 通过飞书开放平台官方 WebSocket 长连接与 IM v1 API 实现双向通信。
type FeishuAdapter struct {
	cfg        FeishuConfig
	httpClient *http.Client
	apiClient  *lark.Client

	mu     sync.RWMutex
	status AdapterStatus
	seen   map[string]time.Time
	wsCli  *larkws.Client
}

// NewFeishuAdapter 创建飞书/Lark 适配器。
func NewFeishuAdapter(cfg FeishuConfig) *FeishuAdapter {
	domain := strings.TrimRight(strings.TrimSpace(cfg.Domain), "/")
	if domain == "" {
		domain = defaultFeishuDomain
	}
	cfg.Domain = domain
	cfg.AppID = strings.TrimSpace(cfg.AppID)
	cfg.AppSecret = strings.TrimSpace(cfg.AppSecret)

	httpCli := &http.Client{Timeout: 20 * time.Second}
	apiCli := lark.NewClient(
		cfg.AppID,
		cfg.AppSecret,
		lark.WithOpenBaseUrl(domain),
		lark.WithHttpClient(httpCli),
		lark.WithLogLevel(larkcore.LogLevelWarn),
	)
	return &FeishuAdapter{
		cfg:        cfg,
		httpClient: httpCli,
		apiClient:  apiCli,
		status: AdapterStatus{
			Platform: PlatformFeishu,
			Enabled:  cfg.Enabled,
		},
		seen: make(map[string]time.Time),
	}
}

// Platform 返回平台标识。
func (a *FeishuAdapter) Platform() Platform { return PlatformFeishu }

// Status 返回当前运行状态快照（不含 AppSecret）。
func (a *FeishuAdapter) Status() AdapterStatus {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.status
}

func (a *FeishuAdapter) updateStatus(fn func(*AdapterStatus)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	fn(&a.status)
}

// Test 调用飞书 bot/v3/info 校验 AppID/AppSecret 并返回机器人名称。
func (a *FeishuAdapter) Test(ctx context.Context) (string, error) {
	if a.cfg.AppID == "" || a.cfg.AppSecret == "" {
		return "", errors.New("未填写飞书 App ID 或 App Secret")
	}
	resp, err := a.apiClient.Do(ctx, &larkcore.ApiReq{
		HttpMethod:                http.MethodGet,
		ApiPath:                   "/open-apis/bot/v3/info",
		SupportedAccessTokenTypes: []larkcore.AccessTokenType{larkcore.AccessTokenTypeTenant},
	})
	if err != nil {
		return "", errors.New("连接飞书开放平台失败，请检查网络与域名设置")
	}
	if resp == nil {
		return "", errors.New("飞书接口未返回有效响应")
	}
	var parsed struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Bot  struct {
			AppName string `json:"app_name"`
			OpenID  string `json:"open_id"`
		} `json:"bot"`
	}
	if err := json.Unmarshal(resp.RawBody, &parsed); err != nil {
		return "", fmt.Errorf("解析飞书机器人信息失败（HTTP %d）", resp.StatusCode)
	}
	if parsed.Code != 0 {
		return "", fmt.Errorf("飞书认证失败（code %d）：%s", parsed.Code, clipRunes(parsed.Msg, 120))
	}
	name := strings.TrimSpace(parsed.Bot.AppName)
	if name == "" {
		name = "飞书机器人"
	}
	a.updateStatus(func(s *AdapterStatus) {
		s.BotName = name
		s.LastError = ""
	})
	return name, nil
}

// Start 启动飞书 WebSocket 长连接监听直到 ctx 取消。
func (a *FeishuAdapter) Start(ctx context.Context, onMessage func(IncomingMessage)) error {
	if a.cfg.AppID == "" || a.cfg.AppSecret == "" {
		err := errors.New("未填写飞书 App ID 或 App Secret")
		a.updateStatus(func(s *AdapterStatus) { s.Connected = false; s.LastError = err.Error() })
		return err
	}
	if _, err := a.Test(ctx); err != nil {
		a.updateStatus(func(s *AdapterStatus) { s.Connected = false; s.LastError = err.Error() })
		return err
	}

	handler := dispatcher.NewEventDispatcher("", "").
		OnP2MessageReceiveV1(func(_ context.Context, event *larkim.P2MessageReceiveV1) error {
			msg, eventID, ok := ParseFeishuMessageEvent(event)
			if !ok {
				return nil
			}
			if !a.markSeen(eventID, msg.MessageID) {
				return nil
			}
			a.updateStatus(func(s *AdapterStatus) { s.LastEventAt = time.Now().UTC() })
			if onMessage != nil {
				onMessage(msg)
			}
			return nil
		})

	wsCli := larkws.NewClient(
		a.cfg.AppID,
		a.cfg.AppSecret,
		larkws.WithDomain(a.cfg.Domain),
		larkws.WithHttpClient(a.httpClient),
		larkws.WithEventHandler(handler),
		larkws.WithAutoReconnect(true),
		larkws.WithLogLevel(larkcore.LogLevelWarn),
		larkws.WithOnReady(func() {
			a.updateStatus(func(s *AdapterStatus) { s.Connected = true; s.LastError = "" })
		}),
		larkws.WithOnReconnected(func() {
			a.updateStatus(func(s *AdapterStatus) { s.Connected = true; s.LastError = "" })
		}),
		larkws.WithOnDisconnected(func() {
			a.updateStatus(func(s *AdapterStatus) { s.Connected = false })
		}),
		larkws.WithOnError(func(err error) {
			if err != nil {
				a.updateStatus(func(s *AdapterStatus) { s.LastError = clipRunes(err.Error(), 160) })
			}
		}),
	)

	a.mu.Lock()
	a.wsCli = wsCli
	a.mu.Unlock()

	err := wsCli.Start(ctx)
	a.updateStatus(func(s *AdapterStatus) {
		s.Connected = false
		if err != nil && ctx.Err() == nil {
			s.LastError = clipRunes(err.Error(), 160)
		}
	})
	if ctx.Err() != nil {
		return nil
	}
	return err
}

func (a *FeishuAdapter) markSeen(eventID, msgID string) bool {
	key := msgID
	if eventID != "" {
		key = eventID + ":" + msgID
	}
	if key == "" {
		return true
	}
	now := time.Now().UTC()
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, exists := a.seen[key]; exists {
		return false
	}
	if len(a.seen) > 1000 {
		cutoff := now.Add(-15 * time.Minute)
		for k, ts := range a.seen {
			if ts.Before(cutoff) {
				delete(a.seen, k)
			}
		}
	}
	a.seen[key] = now
	return true
}

// Send 发送回复或主动推送消息到飞书会话；支持 Interactive Card 2.0。
func (a *FeishuAdapter) Send(ctx context.Context, msg OutgoingMessage) error {
	if a.cfg.AppID == "" || a.cfg.AppSecret == "" {
		return errors.New("未配置飞书应用凭据")
	}
	bodyText := strings.TrimSpace(msg.Markdown)
	if bodyText == "" {
		bodyText = strings.TrimSpace(msg.Text)
	}
	if bodyText == "" {
		return nil
	}
	useCard := a.cfg.UseCard || msg.UseCard
	chunks := SplitText(bodyText, feishuMaxRunes)
	for i, chunk := range chunks {
		msgType := "text"
		var contentJSON string
		if useCard {
			msgType = "interactive"
			title := msg.Title
			if len(chunks) > 1 && title != "" {
				title = fmt.Sprintf("%s (%d/%d)", title, i+1, len(chunks))
			}
			contentJSON = BuildFeishuCard(title, chunk)
		} else {
			if i == 0 && msg.Title != "" && !strings.HasPrefix(chunk, msg.Title) {
				chunk = msg.Title + "\n\n" + chunk
			}
			raw, _ := json.Marshal(map[string]string{"text": chunk})
			contentJSON = string(raw)
		}

		if i == 0 && msg.ReplyToID != "" {
			req := larkim.NewReplyMessageReqBuilder().
				MessageId(msg.ReplyToID).
				Body(larkim.NewReplyMessageReqBodyBuilder().
					MsgType(msgType).
					Content(contentJSON).
					Build()).
				Build()
			resp, err := a.apiClient.Im.V1.Message.Reply(ctx, req)
			if err != nil {
				return fmt.Errorf("飞书回复消息失败: %w", err)
			}
			if !resp.Success() {
				return fmt.Errorf("飞书回复失败（code %d）：%s", resp.Code, clipRunes(resp.Msg, 120))
			}
			continue
		}

		req := larkim.NewCreateMessageReqBuilder().
			ReceiveIdType("chat_id").
			Body(larkim.NewCreateMessageReqBodyBuilder().
				ReceiveId(msg.ChatID).
				MsgType(msgType).
				Content(contentJSON).
				Build()).
			Build()
		resp, err := a.apiClient.Im.V1.Message.Create(ctx, req)
		if err != nil {
			return fmt.Errorf("飞书发送消息失败: %w", err)
		}
		if !resp.Success() {
			return fmt.Errorf("飞书发送失败（code %d）：%s", resp.Code, clipRunes(resp.Msg, 120))
		}
	}
	return nil
}

// BuildFeishuCard 构造飞书 Interactive Card 2.0 JSON 字符串。
func BuildFeishuCard(title, markdown string) string {
	if strings.TrimSpace(title) == "" {
		title = "FixFirst SEO"
	}
	card := map[string]any{
		"schema": "2.0",
		"config": map[string]any{
			"wide_screen_mode": true,
		},
		"header": map[string]any{
			"template": "blue",
			"title": map[string]any{
				"tag":     "plain_text",
				"content": title,
			},
		},
		"body": map[string]any{
			"elements": []map[string]any{
				{
					"tag":     "markdown",
					"content": markdown,
				},
			},
		},
	}
	raw, _ := json.Marshal(card)
	return string(raw)
}

// ParseFeishuMessageEvent 把飞书 im.message.receive_v1 事件归一化为 IncomingMessage。
func ParseFeishuMessageEvent(event *larkim.P2MessageReceiveV1) (IncomingMessage, string, bool) {
	if event == nil || event.Event == nil || event.Event.Message == nil {
		return IncomingMessage{}, "", false
	}
	if event.Event.Sender != nil && derefStr(event.Event.Sender.SenderType) == "bot" {
		return IncomingMessage{}, "", false
	}
	msg := event.Event.Message
	msgType := derefStr(msg.MessageType)
	content := derefStr(msg.Content)
	text := extractFeishuText(msgType, content)
	if text == "" {
		return IncomingMessage{}, "", false
	}

	chatType := ChatGroup
	if derefStr(msg.ChatType) == "p2p" {
		chatType = ChatPrivate
	}
	mentioned := chatType == ChatPrivate
	for _, m := range msg.Mentions {
		if m == nil {
			continue
		}
		if m.Key != nil && *m.Key != "" {
			text = strings.ReplaceAll(text, *m.Key, "")
		}
		if m.MentionedType == nil || *m.MentionedType == "bot" || *m.MentionedType == "" {
			mentioned = true
		}
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return IncomingMessage{}, "", false
	}

	var senderID string
	if event.Event.Sender != nil && event.Event.Sender.SenderId != nil {
		if openID := derefStr(event.Event.Sender.SenderId.OpenId); openID != "" {
			senderID = openID
		} else if userID := derefStr(event.Event.Sender.SenderId.UserId); userID != "" {
			senderID = userID
		}
	}
	eventID := ""
	if event.EventV2Base != nil && event.EventV2Base.Header != nil {
		eventID = event.EventV2Base.Header.EventID
	}
	return IncomingMessage{
		Platform:     PlatformFeishu,
		MessageID:    derefStr(msg.MessageId),
		ChatID:       derefStr(msg.ChatId),
		ChatType:     chatType,
		SenderID:     senderID,
		Text:         text,
		MentionedBot: mentioned,
		ReceivedAt:   time.Now().UTC(),
	}, eventID, true
}

func extractFeishuText(msgType, rawContent string) string {
	switch msgType {
	case "text":
		var payload struct {
			Text string `json:"text"`
		}
		if json.Unmarshal([]byte(rawContent), &payload) == nil {
			return strings.TrimSpace(payload.Text)
		}
	case "post":
		var payload struct {
			Title   string `json:"title"`
			Content [][]struct {
				Tag  string `json:"tag"`
				Text string `json:"text"`
			} `json:"content"`
		}
		if json.Unmarshal([]byte(rawContent), &payload) == nil {
			var parts []string
			if strings.TrimSpace(payload.Title) != "" {
				parts = append(parts, strings.TrimSpace(payload.Title))
			}
			for _, line := range payload.Content {
				var lineText strings.Builder
				for _, node := range line {
					if node.Tag == "text" || node.Tag == "a" {
						lineText.WriteString(node.Text)
					}
				}
				if s := strings.TrimSpace(lineText.String()); s != "" {
					parts = append(parts, s)
				}
			}
			return strings.TrimSpace(strings.Join(parts, "\n"))
		}
	}
	return ""
}

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return strings.TrimSpace(*p)
}
