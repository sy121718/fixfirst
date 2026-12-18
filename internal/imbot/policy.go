package imbot

import (
	"context"
	"strings"
	"sync"
	"time"
)

const (
	rateLimitMaxMsgs = 12
	rateLimitWindow  = time.Minute
)

// PolicyEngine 负责白名单准入、群聊 @ 触发规则、滑窗限流、消息防抖聚合以及会话级串行化。
type PolicyEngine struct {
	getConfig func() Config
	send      func(context.Context, Platform, OutgoingMessage) error
	dispatch  func(context.Context, IncomingMessage)

	rateMu  sync.Mutex
	history map[string][]time.Time

	aggMu   sync.Mutex
	pending map[string]*aggBatch

	sessMu   sync.Mutex
	sessions map[string]chan IncomingMessage
}

type aggBatch struct {
	first IncomingMessage
	texts []string
	timer *time.Timer
}

// NewPolicyEngine 创建消息策略引擎。
func NewPolicyEngine(
	getConfig func() Config,
	send func(context.Context, Platform, OutgoingMessage) error,
	dispatch func(context.Context, IncomingMessage),
) *PolicyEngine {
	return &PolicyEngine{
		getConfig: getConfig,
		send:      send,
		dispatch:  dispatch,
		history:   make(map[string][]time.Time),
		pending:   make(map[string]*aggBatch),
		sessions:  make(map[string]chan IncomingMessage),
	}
}

// Handle 接收入站消息并应用策略；返回是否被接纳进入处理链。
func (p *PolicyEngine) Handle(ctx context.Context, msg IncomingMessage) bool {
	if p == nil || p.getConfig == nil {
		return false
	}
	cfg := p.getConfig()
	if !cfg.Enabled {
		return false
	}
	text := strings.TrimSpace(msg.Text)
	if text == "" {
		return false
	}
	msg.Text = text

	// /bind 指令允许未绑定会话携带一次性绑定码完成授权。
	if isBindCommand(text) {
		p.enqueueSession(ctx, msg)
		return true
	}

	if _, bound := cfg.FindBinding(msg.Platform, msg.ChatID, msg.SenderID); !bound {
		if msg.ChatType == ChatPrivate && p.send != nil {
			_ = p.send(ctx, msg.Platform, OutgoingMessage{
				ChatID:    msg.ChatID,
				ChatType:  msg.ChatType,
				ReplyToID: msg.MessageID,
				Text:      "当前会话尚未绑定 FixFirst。请在 FixFirst 桌面端「设置 → 机器人接入」生成绑定码后发送：/bind <绑定码>",
			})
		}
		return false
	}

	isCommand := strings.HasPrefix(text, "/")
	if msg.ChatType == ChatGroup && cfg.GroupRequireAt && !msg.MentionedBot && !isCommand {
		return false
	}

	if !p.allowRate(SessionKey(msg.Platform, msg.ChatID), time.Now().UTC()) {
		if p.send != nil {
			_ = p.send(ctx, msg.Platform, OutgoingMessage{
				ChatID:    msg.ChatID,
				ChatType:  msg.ChatType,
				ReplyToID: msg.MessageID,
				Text:      "请求过于频繁，请稍等片刻再试。",
			})
		}
		return false
	}

	if isCommand || cfg.AggregateMs <= 0 {
		p.flushPending(ctx, msg.Platform, msg.ChatID, msg.SenderID)
		p.enqueueSession(ctx, msg)
		return true
	}

	p.aggregate(ctx, msg, time.Duration(cfg.AggregateMs)*time.Millisecond)
	return true
}

func isBindCommand(text string) bool {
	lower := strings.ToLower(strings.TrimSpace(text))
	return lower == "/bind" || strings.HasPrefix(lower, "/bind ")
}

func (p *PolicyEngine) allowRate(key string, now time.Time) bool {
	p.rateMu.Lock()
	defer p.rateMu.Unlock()
	cutoff := now.Add(-rateLimitWindow)
	entries := p.history[key]
	kept := entries[:0]
	for _, ts := range entries {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= rateLimitMaxMsgs {
		p.history[key] = kept
		return false
	}
	kept = append(kept, now)
	p.history[key] = kept
	return true
}

func (p *PolicyEngine) aggregate(ctx context.Context, msg IncomingMessage, window time.Duration) {
	aggKey := string(msg.Platform) + ":" + msg.ChatID + ":" + msg.SenderID
	p.aggMu.Lock()
	defer p.aggMu.Unlock()

	if batch, exists := p.pending[aggKey]; exists {
		batch.texts = append(batch.texts, msg.Text)
		if msg.MentionedBot {
			batch.first.MentionedBot = true
		}
		batch.timer.Reset(window)
		return
	}

	batch := &aggBatch{
		first: msg,
		texts: []string{msg.Text},
	}
	batch.timer = time.AfterFunc(window, func() {
		p.aggMu.Lock()
		current, ok := p.pending[aggKey]
		if ok && current == batch {
			delete(p.pending, aggKey)
		}
		p.aggMu.Unlock()
		if ok && current == batch {
			merged := current.first
			merged.Text = strings.Join(current.texts, "\n")
			p.enqueueSession(ctx, merged)
		}
	})
	p.pending[aggKey] = batch
}

func (p *PolicyEngine) flushPending(ctx context.Context, platform Platform, chatID, senderID string) {
	aggKey := string(platform) + ":" + chatID + ":" + senderID
	p.aggMu.Lock()
	batch, ok := p.pending[aggKey]
	if ok {
		batch.timer.Stop()
		delete(p.pending, aggKey)
	}
	p.aggMu.Unlock()
	if ok {
		merged := batch.first
		merged.Text = strings.Join(batch.texts, "\n")
		p.enqueueSession(ctx, merged)
	}
}

func (p *PolicyEngine) enqueueSession(ctx context.Context, msg IncomingMessage) {
	if p.dispatch == nil {
		return
	}
	key := SessionKey(msg.Platform, msg.ChatID)
	p.sessMu.Lock()
	ch, exists := p.sessions[key]
	if !exists {
		ch = make(chan IncomingMessage, 16)
		p.sessions[key] = ch
		go p.runSessionWorker(ctx, key, ch)
	}
	p.sessMu.Unlock()

	select {
	case ch <- msg:
	case <-ctx.Done():
	default:
		if p.send != nil {
			_ = p.send(ctx, msg.Platform, OutgoingMessage{
				ChatID:    msg.ChatID,
				ChatType:  msg.ChatType,
				ReplyToID: msg.MessageID,
				Text:      "当前会话排队任务较多，请稍后再试。",
			})
		}
	}
}

func (p *PolicyEngine) runSessionWorker(ctx context.Context, key string, ch chan IncomingMessage) {
	for {
		select {
		case <-ctx.Done():
			return
		case msg := <-ch:
			p.dispatch(ctx, msg)
		}
	}
}
