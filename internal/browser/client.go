package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"time"
)

var (
	// ErrBrowserUnavailable 表示没有可用的浏览器连接。
	ErrBrowserUnavailable = errors.New("浏览器桥未连接")
	// ErrConnectionClosed 表示连接在请求完成前断开。
	ErrConnectionClosed = errors.New("浏览器桥连接已断开")
)

// Event 是扩展推送的事件；事件是尽力而为的，断连期间不缓存不重放。
type Event struct {
	Name      string
	TabID     int64
	SessionID string
	Method    string
	Params    json.RawMessage
	Payload   json.RawMessage
	Reason    string
}

// Connection 是一条到扩展的抽象连接；真实实现走 host socket，测试可用 net.Pipe。
type Connection struct {
	rwc  io.ReadWriteCloser
	info PeerInfo

	mu      sync.Mutex
	pending map[string]chan Response
	closed  bool
	err     error

	writeMu sync.Mutex
	nextID  atomic.Uint64
	events  chan Event
	done    chan struct{}
	hello   chan helloResult
}

type helloResult struct {
	info PeerInfo
	err  error
}

// NewConnection 包装一条已有的字节流；调用 Connect 完成 hello 握手后才可用。
func NewConnection(rwc io.ReadWriteCloser) *Connection {
	return &Connection{
		rwc:     rwc,
		pending: make(map[string]chan Response),
		events:  make(chan Event, 32),
		done:    make(chan struct{}),
		hello:   make(chan helloResult, 1),
	}
}

// Connect 启动收发循环并等待扩展的 hello 帧；超时或能力不足时关闭连接。
func (c *Connection) Connect(ctx context.Context) error {
	go c.readLoop()
	timer := time.NewTimer(DefaultTimeout)
	defer timer.Stop()
	select {
	case result := <-c.hello:
		if result.err != nil {
			c.closeWithError(result.err)
			return result.err
		}
		c.mu.Lock()
		c.info = result.info
		c.mu.Unlock()
		return nil
	case <-c.done:
		c.mu.Lock()
		err := c.err
		c.mu.Unlock()
		if err == nil {
			err = ErrConnectionClosed
		}
		return err
	case <-timer.C:
		err := errors.New("等待浏览器桥 hello 超时")
		c.closeWithError(err)
		return err
	case <-ctx.Done():
		c.closeWithError(ctx.Err())
		return ctx.Err()
	}
}

// Info 返回握手协商后的连接身份。
func (c *Connection) Info() PeerInfo {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.info
}

// Events 返回事件通道；连接关闭时通道随之关闭。
func (c *Connection) Events() <-chan Event { return c.events }

// Done 在连接断开时关闭，供管理器与重连循环等待。
func (c *Connection) Done() <-chan struct{} { return c.done }

// Err 返回导致断开的错误；正常关闭返回 nil。
func (c *Connection) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// Close 关闭连接；重复调用无副作用。
func (c *Connection) Close() error {
	c.closeWithError(nil)
	return c.rwc.Close()
}

func (c *Connection) closeWithError(err error) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	c.err = err
	for id, ch := range c.pending {
		close(ch)
		delete(c.pending, id)
	}
	c.mu.Unlock()
	close(c.done)
	close(c.events)
}

// Request 下发一次调用并等待响应；ctx 无更短截止时间时使用 30 秒默认超时。
func (c *Connection) Request(ctx context.Context, method string, params any, out any) error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return ErrConnectionClosed
	}
	id := fmt.Sprintf("r%d", c.nextID.Add(1))
	ch := make(chan Response, 1)
	c.pending[id] = ch
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
	}()

	frame := Request{ID: id, Method: method}
	if params != nil {
		raw, err := json.Marshal(params)
		if err != nil {
			return fmt.Errorf("编码浏览器桥请求参数失败: %w", err)
		}
		frame.Params = raw
	}
	c.writeMu.Lock()
	writeErr := WriteFrame(c.rwc, frame)
	c.writeMu.Unlock()
	if writeErr != nil {
		c.closeWithError(writeErr)
		return writeErr
	}

	if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > DefaultTimeout {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, DefaultTimeout)
		defer cancel()
	}
	select {
	case response, ok := <-ch:
		if !ok {
			return ErrConnectionClosed
		}
		if response.Error != nil {
			return response.Error
		}
		if out == nil || len(response.Result) == 0 {
			return nil
		}
		if err := json.Unmarshal(response.Result, out); err != nil {
			return fmt.Errorf("解析浏览器桥响应失败: %w", err)
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-c.done:
		return ErrConnectionClosed
	}
}

func (c *Connection) readLoop() {
	defer c.Close()
	handshaken := false
	for {
		raw, err := ReadFrame(c.rwc)
		if err != nil {
			if !handshaken {
				c.hello <- helloResult{err: err}
			}
			return
		}
		message, err := DecodeMessage(raw)
		if err != nil {
			// 非法 JSON 帧直接丢弃；hello 阶段必须 fail closed。
			if !handshaken {
				c.hello <- helloResult{err: err}
				return
			}
			continue
		}
		if !handshaken {
			if message.Type != "hello" {
				c.hello <- helloResult{err: errors.New("浏览器桥首帧不是 hello")}
				return
			}
			var hello Hello
			if err := json.Unmarshal(raw, &hello); err != nil {
				c.hello <- helloResult{err: err}
				return
			}
			info, err := hello.Info()
			c.hello <- helloResult{info: info, err: err}
			if err != nil {
				return
			}
			handshaken = true
			continue
		}
		c.dispatch(message)
	}
}

func (c *Connection) dispatch(message *Message) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	if message.ID != "" {
		ch, ok := c.pending[message.ID]
		if !ok {
			return
		}
		ch <- Response{ID: message.ID, Result: message.Result, Error: message.Error}
		return
	}
	if message.Type != "event" || message.Event == "" {
		return
	}
	select {
	case c.events <- Event{
		Name: message.Event, TabID: message.TabID, SessionID: message.SessionID,
		Method: message.Method, Params: message.Params, Payload: message.Payload,
		Reason: message.Reason,
	}:
	default:
		// 事件为尽力而为，通道满时丢弃，不阻塞收发循环。
	}
}

// Dialer 创建一条到扩展的底层字节流；由 socket 实现或测试注入。
type Dialer func(context.Context) (io.ReadWriteCloser, error)

// Manager 管理浏览器连接；无连接或已禁用时 Current 返回明确错误。
type Manager struct {
	mu      sync.RWMutex
	current *Connection
	dial    Dialer
	enabled bool
}

// NewManager 创建连接管理器；dial 为 nil 时仅接受 Attach 注入的连接。
func NewManager(dial Dialer) *Manager {
	return &Manager{dial: dial}
}

// SetEnabled 设置桥开关；默认关闭，未启用时 Current 视为无连接。
func (m *Manager) SetEnabled(enabled bool) {
	m.mu.Lock()
	m.enabled = enabled
	m.mu.Unlock()
}

// Enabled 返回桥开关状态。
func (m *Manager) Enabled() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.enabled
}

// Attach 接管一条已握手的连接；旧连接会被关闭。
func (m *Manager) Attach(conn *Connection) {
	m.mu.Lock()
	old := m.current
	m.current = conn
	m.mu.Unlock()
	if old != nil && old != conn {
		old.Close()
	}
}

// Connect 通过 dialer 建立并握手一条新连接，成功则替换当前连接。
func (m *Manager) Connect(ctx context.Context) (*Connection, error) {
	m.mu.RLock()
	dial := m.dial
	m.mu.RUnlock()
	if dial == nil {
		return nil, ErrBrowserUnavailable
	}
	rwc, err := dial(ctx)
	if err != nil {
		return nil, err
	}
	conn := NewConnection(rwc)
	if err := conn.Connect(ctx); err != nil {
		conn.Close()
		return nil, err
	}
	m.Attach(conn)
	return conn, nil
}

// Current 返回仍存活的当前连接；断开时清态并返回 ErrBrowserUnavailable。
func (m *Manager) Current() (*Connection, error) {
	m.mu.RLock()
	enabled, conn := m.enabled, m.current
	m.mu.RUnlock()
	if !enabled || conn == nil {
		return nil, ErrBrowserUnavailable
	}
	select {
	case <-conn.Done():
		m.mu.Lock()
		if m.current == conn {
			m.current = nil
		}
		m.mu.Unlock()
		return nil, ErrBrowserUnavailable
	default:
		return conn, nil
	}
}

// Status 返回连接状态快照，供 browser.status 使用。
func (m *Manager) Status() (connected bool, info PeerInfo, tabCount int) {
	conn, err := m.Current()
	if err != nil {
		return false, PeerInfo{}, 0
	}
	return true, conn.Info(), 0
}
