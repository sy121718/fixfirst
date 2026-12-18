package imbot

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

const qqMaxRunes = 3000

var cqAtPattern = regexp.MustCompile(`\[CQ:at,[^\]]*qq=([^,\]]+)[^\]]*\]`)
var cqGenericPattern = regexp.MustCompile(`\[CQ:[^\]]+\]`)

// QQAdapter 通过 OneBot v11 WebSocket（正向或反向）接入 QQ。
type QQAdapter struct {
	cfg    QQConfig
	dialer *websocket.Dialer

	mu      sync.RWMutex
	status  AdapterStatus
	selfID  string
	conn    *websocket.Conn
	writeMu sync.Mutex

	pendingMu sync.Mutex
	pending   map[string]chan onebotResp
	echoSeq   atomic.Uint64
}

type onebotReq struct {
	Action string         `json:"action"`
	Params map[string]any `json:"params,omitempty"`
	Echo   string         `json:"echo"`
}

type onebotResp struct {
	Status  string          `json:"status"`
	RetCode int             `json:"retcode"`
	Data    json.RawMessage `json:"data"`
	Echo    string          `json:"echo"`
	Wording string          `json:"wording"`
	Message string          `json:"message"`
}

type onebotEvent struct {
	PostType    string          `json:"post_type"`
	MessageType string          `json:"message_type"`
	MessageID   json.RawMessage `json:"message_id"`
	UserID      json.RawMessage `json:"user_id"`
	GroupID     json.RawMessage `json:"group_id"`
	SelfID      json.RawMessage `json:"self_id"`
	Message     json.RawMessage `json:"message"`
	RawMessage  string          `json:"raw_message"`
	Time        int64           `json:"time"`
	Sender      struct {
		UserID   json.RawMessage `json:"user_id"`
		Nickname string          `json:"nickname"`
		Card     string          `json:"card"`
	} `json:"sender"`
}

// NewQQAdapter 创建 QQ OneBot v11 适配器。
func NewQQAdapter(cfg QQConfig) *QQAdapter {
	mode := strings.ToLower(strings.TrimSpace(cfg.Mode))
	if mode != qqModeReverse {
		mode = defaultQQMode
	}
	cfg.Mode = mode
	cfg.WSURL = strings.TrimSpace(cfg.WSURL)
	if cfg.WSURL == "" {
		cfg.WSURL = defaultQQWSURL
	}
	cfg.ListenAddr = strings.TrimSpace(cfg.ListenAddr)
	if cfg.ListenAddr == "" {
		cfg.ListenAddr = defaultQQListenAddr
	}
	cfg.AccessToken = strings.TrimSpace(cfg.AccessToken)
	cfg.SelfID = strings.TrimSpace(cfg.SelfID)
	return &QQAdapter{
		cfg:    cfg,
		dialer: &websocket.Dialer{HandshakeTimeout: 10 * time.Second},
		status: AdapterStatus{
			Platform: PlatformQQ,
			Enabled:  cfg.Enabled,
		},
		selfID:  cfg.SelfID,
		pending: make(map[string]chan onebotResp),
	}
}

// Platform 返回平台标识。
func (a *QQAdapter) Platform() Platform { return PlatformQQ }

// Status 返回当前运行状态快照（不含 AccessToken）。
func (a *QQAdapter) Status() AdapterStatus {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.status
}

func (a *QQAdapter) updateStatus(fn func(*AdapterStatus)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	fn(&a.status)
}

// Test 测试 OneBot 连接：正向 WS 拨号后拉取 get_login_info；反向 WS 检查监听地址可用性。
func (a *QQAdapter) Test(ctx context.Context) (string, error) {
	if a.cfg.Mode == qqModeReverse {
		st := a.Status()
		if st.Connected && st.BotName != "" {
			return st.BotName, nil
		}
		ln, err := net.Listen("tcp", a.cfg.ListenAddr)
		if err != nil {
			return "", fmt.Errorf("反向 WebSocket 监听地址不可用：%s", a.cfg.ListenAddr)
		}
		_ = ln.Close()
		return "反向 WS 已就绪（等待 OneBot 客户端连接）", nil
	}

	headers := a.authHeaders()
	conn, _, err := a.dialer.DialContext(ctx, a.cfg.WSURL, headers)
	if err != nil {
		return "", errors.New("无法连接 OneBot WebSocket，请检查协议端地址与令牌")
	}
	defer conn.Close()

	echo := fmt.Sprintf("test-%d", a.echoSeq.Add(1))
	req := onebotReq{Action: "get_login_info", Echo: echo}
	if err := conn.WriteJSON(req); err != nil {
		return "", errors.New("发送 OneBot 握手指令失败")
	}
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(8 * time.Second)
	}
	_ = conn.SetReadDeadline(deadline)
	for {
		var frame onebotResp
		if err := conn.ReadJSON(&frame); err != nil {
			return "", errors.New("等待 OneBot 登录信息超时")
		}
		if frame.Echo != echo {
			continue
		}
		if frame.Status != "ok" && frame.RetCode != 0 {
			return "", fmt.Errorf("OneBot 返回错误（retcode %d）", frame.RetCode)
		}
		var info struct {
			UserID   json.RawMessage `json:"user_id"`
			Nickname string          `json:"nickname"`
		}
		_ = json.Unmarshal(frame.Data, &info)
		uid := jsonIDString(info.UserID)
		name := strings.TrimSpace(info.Nickname)
		if name == "" {
			name = "QQ " + uid
		} else if uid != "" {
			name = fmt.Sprintf("%s (%s)", name, uid)
		}
		return name, nil
	}
}

// Start 运行 QQ OneBot WebSocket 接收循环直到 ctx 取消。
func (a *QQAdapter) Start(ctx context.Context, onMessage func(IncomingMessage)) error {
	if a.cfg.Mode == qqModeReverse {
		return a.runReverseWS(ctx, onMessage)
	}
	return a.runForwardWS(ctx, onMessage)
}

func (a *QQAdapter) runForwardWS(ctx context.Context, onMessage func(IncomingMessage)) error {
	backoff := time.Second
	for {
		if ctx.Err() != nil {
			a.closeConn()
			a.updateStatus(func(s *AdapterStatus) { s.Connected = false })
			return nil
		}
		conn, _, err := a.dialer.DialContext(ctx, a.cfg.WSURL, a.authHeaders())
		if err != nil {
			a.updateStatus(func(s *AdapterStatus) {
				s.Connected = false
				s.LastError = "OneBot WebSocket 连接失败，正在重试"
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
		a.serveConn(ctx, conn, onMessage)
	}
}

func (a *QQAdapter) runReverseWS(ctx context.Context, onMessage func(IncomingMessage)) error {
	upgrader := websocket.Upgrader{
		CheckOrigin: func(*http.Request) bool { return true },
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if !a.checkAuthHeader(r.Header.Get("Authorization")) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		a.serveConn(ctx, conn, onMessage)
	})
	srv := &http.Server{
		Addr:              a.cfg.ListenAddr,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	ln, err := net.Listen("tcp", a.cfg.ListenAddr)
	if err != nil {
		a.updateStatus(func(s *AdapterStatus) {
			s.Connected = false
			s.LastError = "反向 WebSocket 监听失败：" + a.cfg.ListenAddr
		})
		return err
	}
	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
		a.closeConn()
	}()
	err = srv.Serve(ln)
	a.updateStatus(func(s *AdapterStatus) { s.Connected = false })
	if errors.Is(err, http.ErrServerClosed) || ctx.Err() != nil {
		return nil
	}
	return err
}

func (a *QQAdapter) serveConn(ctx context.Context, conn *websocket.Conn, onMessage func(IncomingMessage)) {
	a.setConn(conn)
	a.updateStatus(func(s *AdapterStatus) {
		s.Connected = true
		s.LastError = ""
	})

	// 异步探测机器人登录信息以获得 self_id 和显示昵称。
	go func() {
		probeCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		if resp, err := a.callAction(probeCtx, "get_login_info", nil); err == nil {
			var info struct {
				UserID   json.RawMessage `json:"user_id"`
				Nickname string          `json:"nickname"`
			}
			if json.Unmarshal(resp.Data, &info) == nil {
				uid := jsonIDString(info.UserID)
				name := strings.TrimSpace(info.Nickname)
				if name == "" && uid != "" {
					name = "QQ " + uid
				} else if uid != "" {
					name = fmt.Sprintf("%s (%s)", name, uid)
				}
				a.mu.Lock()
				if uid != "" {
					a.selfID = uid
				}
				a.status.BotName = name
				a.mu.Unlock()
			}
		}
	}()

	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-done:
		}
	}()

	for {
		_, raw, err := conn.ReadMessage()
		if err != nil {
			break
		}
		var probe struct {
			Echo     string `json:"echo"`
			PostType string `json:"post_type"`
		}
		if json.Unmarshal(raw, &probe) != nil {
			continue
		}
		if probe.Echo != "" && probe.PostType == "" {
			var resp onebotResp
			if json.Unmarshal(raw, &resp) == nil {
				a.resolveEcho(resp)
			}
			continue
		}
		if probe.PostType != "message" {
			continue
		}
		var evt onebotEvent
		if json.Unmarshal(raw, &evt) != nil {
			continue
		}
		a.mu.RLock()
		selfID := a.selfID
		a.mu.RUnlock()
		if selfID == "" {
			selfID = jsonIDString(evt.SelfID)
		}
		if msg, ok := ParseOneBotEvent(evt, selfID); ok {
			a.updateStatus(func(s *AdapterStatus) { s.LastEventAt = time.Now().UTC() })
			if onMessage != nil {
				onMessage(msg)
			}
		}
	}

	close(done)
	a.clearConn(conn)
	a.updateStatus(func(s *AdapterStatus) { s.Connected = false })
}

func (a *QQAdapter) setConn(conn *websocket.Conn) {
	a.mu.Lock()
	old := a.conn
	a.conn = conn
	a.mu.Unlock()
	if old != nil && old != conn {
		_ = old.Close()
	}
}

func (a *QQAdapter) clearConn(conn *websocket.Conn) {
	a.mu.Lock()
	if a.conn == conn {
		a.conn = nil
	}
	a.mu.Unlock()
	_ = conn.Close()
}

func (a *QQAdapter) closeConn() {
	a.mu.Lock()
	conn := a.conn
	a.conn = nil
	a.mu.Unlock()
	if conn != nil {
		_ = conn.Close()
	}
}

// Send 通过 OneBot v11 WebSocket 发送私聊或群聊消息。
func (a *QQAdapter) Send(ctx context.Context, msg OutgoingMessage) error {
	text := strings.TrimSpace(msg.Text)
	if text == "" {
		text = strings.TrimSpace(msg.Markdown)
	}
	if text == "" {
		return nil
	}
	if msg.Title != "" && !strings.HasPrefix(text, msg.Title) {
		text = msg.Title + "\n\n" + text
	}
	chunks := SplitText(text, qqMaxRunes)
	for _, chunk := range chunks {
		action := "send_private_msg"
		params := map[string]any{"message": chunk}
		idVal := parseIDAny(msg.ChatID)
		if msg.ChatType == ChatGroup {
			action = "send_group_msg"
			params["group_id"] = idVal
		} else {
			params["user_id"] = idVal
		}
		if _, err := a.callAction(ctx, action, params); err != nil {
			return err
		}
	}
	return nil
}

func (a *QQAdapter) callAction(ctx context.Context, action string, params map[string]any) (onebotResp, error) {
	a.mu.RLock()
	conn := a.conn
	a.mu.RUnlock()
	if conn == nil {
		return onebotResp{}, errors.New("QQ OneBot 未连接")
	}

	echo := fmt.Sprintf("lb-%d", a.echoSeq.Add(1))
	ch := make(chan onebotResp, 1)
	a.pendingMu.Lock()
	a.pending[echo] = ch
	a.pendingMu.Unlock()
	defer func() {
		a.pendingMu.Lock()
		delete(a.pending, echo)
		a.pendingMu.Unlock()
	}()

	req := onebotReq{Action: action, Params: params, Echo: echo}
	a.writeMu.Lock()
	err := conn.WriteJSON(req)
	a.writeMu.Unlock()
	if err != nil {
		return onebotResp{}, errors.New("QQ OneBot 发送数据失败")
	}

	waitCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	select {
	case resp := <-ch:
		if resp.Status != "ok" && resp.RetCode != 0 {
			detail := strings.TrimSpace(resp.Wording)
			if detail == "" {
				detail = strings.TrimSpace(resp.Message)
			}
			return resp, fmt.Errorf("QQ 发送失败（retcode %d）：%s", resp.RetCode, clipRunes(detail, 120))
		}
		return resp, nil
	case <-waitCtx.Done():
		return onebotResp{}, errors.New("等待 QQ OneBot 响应超时")
	}
}

func (a *QQAdapter) resolveEcho(resp onebotResp) {
	a.pendingMu.Lock()
	ch := a.pending[resp.Echo]
	a.pendingMu.Unlock()
	if ch != nil {
		select {
		case ch <- resp:
		default:
		}
	}
}

func (a *QQAdapter) authHeaders() http.Header {
	headers := http.Header{}
	if a.cfg.AccessToken != "" {
		headers.Set("Authorization", "Bearer "+a.cfg.AccessToken)
	}
	return headers
}

func (a *QQAdapter) checkAuthHeader(got string) bool {
	if a.cfg.AccessToken == "" {
		return true
	}
	want := "Bearer " + a.cfg.AccessToken
	if len(got) != len(want) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

// ParseOneBotEvent 把 OneBot v11 消息事件转换为 IncomingMessage。
func ParseOneBotEvent(evt onebotEvent, selfID string) (IncomingMessage, bool) {
	if evt.PostType != "message" {
		return IncomingMessage{}, false
	}
	senderID := jsonIDString(evt.UserID)
	if senderID == "" {
		senderID = jsonIDString(evt.Sender.UserID)
	}
	if selfID != "" && senderID == selfID {
		return IncomingMessage{}, false
	}
	chatType := ChatPrivate
	chatID := senderID
	if evt.MessageType == "group" {
		chatType = ChatGroup
		chatID = jsonIDString(evt.GroupID)
	}
	if chatID == "" {
		return IncomingMessage{}, false
	}

	text, mentioned := extractOneBotText(evt.Message, evt.RawMessage, selfID)
	if chatType == ChatPrivate {
		mentioned = true
	}
	if text == "" {
		return IncomingMessage{}, false
	}
	senderName := strings.TrimSpace(evt.Sender.Card)
	if senderName == "" {
		senderName = strings.TrimSpace(evt.Sender.Nickname)
	}
	received := time.Now().UTC()
	if evt.Time > 0 {
		received = time.Unix(evt.Time, 0).UTC()
	}
	return IncomingMessage{
		Platform:     PlatformQQ,
		MessageID:    jsonIDString(evt.MessageID),
		ChatID:       chatID,
		ChatType:     chatType,
		SenderID:     senderID,
		SenderName:   senderName,
		Text:         text,
		MentionedBot: mentioned,
		ReceivedAt:   received,
	}, true
}

func extractOneBotText(msgRaw json.RawMessage, rawFallback, selfID string) (string, bool) {
	var segments []struct {
		Type string            `json:"type"`
		Data map[string]string `json:"data"`
	}
	mentioned := false
	if len(msgRaw) > 0 && msgRaw[0] == '[' && json.Unmarshal(msgRaw, &segments) == nil {
		var b strings.Builder
		for _, seg := range segments {
			switch seg.Type {
			case "text":
				b.WriteString(seg.Data["text"])
			case "at":
				qq := strings.TrimSpace(seg.Data["qq"])
				if qq == "all" || (selfID != "" && qq == selfID) || (selfID == "" && qq != "") {
					mentioned = true
				}
			}
		}
		return strings.TrimSpace(b.String()), mentioned
	}

	var plain string
	if len(msgRaw) > 0 && msgRaw[0] == '"' {
		_ = json.Unmarshal(msgRaw, &plain)
	}
	if plain == "" {
		plain = rawFallback
	}
	matches := cqAtPattern.FindAllStringSubmatch(plain, -1)
	for _, m := range matches {
		if len(m) > 1 {
			qq := strings.TrimSpace(m[1])
			if qq == "all" || (selfID != "" && qq == selfID) || (selfID == "" && qq != "") {
				mentioned = true
			}
		}
	}
	cleaned := cqGenericPattern.ReplaceAllString(plain, "")
	return strings.TrimSpace(cleaned), mentioned
}

func jsonIDString(raw json.RawMessage) string {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return ""
	}
	if strings.HasPrefix(s, "\"") {
		var str string
		if json.Unmarshal(raw, &str) == nil {
			return strings.TrimSpace(str)
		}
	}
	return s
}

func parseIDAny(s string) any {
	if n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil {
		return n
	}
	return s
}
