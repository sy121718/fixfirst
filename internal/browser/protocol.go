// Package browser 把用户浏览器中的共享标签通过 nativeMessaging host 接入统一 Dispatcher。
// 本包只提供只读能力：不读 Cookie、不读历史、不绕过登录与验证码、不注册写操作。
package browser

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"
)

// 桥协议的固定约定：4 字节小端长度前缀 + UTF-8 JSON。
const (
	// ProtocolVersion 是 hello 中协商的桥协议版本。
	ProtocolVersion = 1
	// MaxFrameSize 是单帧 JSON 的上限（16 MiB）。
	MaxFrameSize = 16 << 20
	// DefaultTimeout 是单次请求的默认超时。
	DefaultTimeout = 30 * time.Second
)

var (
	// ErrFrameTooLarge 表示长度前缀超出上限，必须 fail closed。
	ErrFrameTooLarge = errors.New("浏览器桥帧超出长度上限")
	// ErrFrameEmpty 表示长度前缀为零。
	ErrFrameEmpty = errors.New("浏览器桥帧长度为零")
)

// WriteFrame 将任意值编码为一帧并写入 w。
func WriteFrame(w io.Writer, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("编码浏览器桥帧失败: %w", err)
	}
	if len(data) == 0 {
		return ErrFrameEmpty
	}
	if len(data) > MaxFrameSize {
		return ErrFrameTooLarge
	}
	var header [4]byte
	binary.LittleEndian.PutUint32(header[:], uint32(len(data)))
	if _, err := w.Write(header[:]); err != nil {
		return fmt.Errorf("写入浏览器桥帧头失败: %w", err)
	}
	if _, err := w.Write(data); err != nil {
		return fmt.Errorf("写入浏览器桥帧内容失败: %w", err)
	}
	return nil
}

// ReadFrame 读取一帧；截断的帧返回 io.ErrUnexpectedEOF，超长帧返回 ErrFrameTooLarge。
func ReadFrame(r io.Reader) ([]byte, error) {
	var header [4]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return nil, err
	}
	size := binary.LittleEndian.Uint32(header[:])
	if size == 0 {
		return nil, ErrFrameEmpty
	}
	if size > MaxFrameSize {
		return nil, ErrFrameTooLarge
	}
	payload := make([]byte, size)
	if _, err := io.ReadFull(r, payload); err != nil {
		return nil, err
	}
	return payload, nil
}

// Hello 是扩展连接建立后的首帧身份声明。
type Hello struct {
	Type         string   `json:"type"`
	Protocol     int      `json:"protocol"`
	Capabilities []string `json:"capabilities,omitempty"`
	Browser      string   `json:"browser,omitempty"`
	Engine       string   `json:"engine,omitempty"`
	Version      string   `json:"version,omitempty"`
	FileAccess   *bool    `json:"fileAccess,omitempty"`
	// Token 仅用于 Windows loopback 的 host 认证帧，扩展侧 hello 不带该字段。
	Token string `json:"token,omitempty"`
}

// Request 是对扩展下发的调用帧。
type Request struct {
	ID     string          `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

// ErrorPayload 兼容两种错误形态：{code,message} 对象与纯字符串。
type ErrorPayload struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// UnmarshalJSON 同时接受结构化错误与 BaoCode 式字符串错误。
func (e *ErrorPayload) UnmarshalJSON(data []byte) error {
	var text string
	if err := json.Unmarshal(data, &text); err == nil {
		e.Code = "extension_error"
		e.Message = text
		return nil
	}
	var obj struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(data, &obj); err != nil {
		return err
	}
	e.Code = obj.Code
	e.Message = obj.Message
	return nil
}

// Error 实现 error 接口。
func (e *ErrorPayload) Error() string {
	if e == nil {
		return ""
	}
	if e.Code == "" {
		return e.Message
	}
	return e.Code + ": " + e.Message
}

// Response 是扩展返回的响应帧。
type Response struct {
	ID     string          `json:"id"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *ErrorPayload   `json:"error,omitempty"`
}

// Message 是解码后的通用帧；按 type/id 区分 hello、事件与响应。
type Message struct {
	Type      string          `json:"type,omitempty"`
	ID        string          `json:"id,omitempty"`
	Method    string          `json:"method,omitempty"`
	Event     string          `json:"event,omitempty"`
	Params    json.RawMessage `json:"params,omitempty"`
	Result    json.RawMessage `json:"result,omitempty"`
	Error     *ErrorPayload   `json:"error,omitempty"`
	Payload   json.RawMessage `json:"payload,omitempty"`
	TabID     int64           `json:"tabId,omitempty"`
	SessionID string          `json:"sessionId,omitempty"`
	Name      string          `json:"name,omitempty"`
	Args      json.RawMessage `json:"args,omitempty"`
	Reason    string          `json:"reason,omitempty"`
	Tab       json.RawMessage `json:"tab,omitempty"`
	Hello
}

// DecodeMessage 解析一帧 JSON；非法 JSON 由调用方丢弃该帧，不终止连接。
func DecodeMessage(raw []byte) (*Message, error) {
	var message Message
	if err := json.Unmarshal(raw, &message); err != nil {
		return nil, fmt.Errorf("解析浏览器桥帧失败: %w", err)
	}
	return &message, nil
}

// PeerInfo 是一次扩展连接的身份与能力。
type PeerInfo struct {
	Browser      string
	Engine       string
	Version      string
	Protocol     int
	Capabilities map[string]bool
	FileAccess   bool
}

// Info 把 hello 帧转换为连接身份；协议版本不匹配时返回错误。
func (h Hello) Info() (PeerInfo, error) {
	if h.Protocol != ProtocolVersion {
		return PeerInfo{}, fmt.Errorf("浏览器桥协议版本不匹配: 需要 %d，收到 %d", ProtocolVersion, h.Protocol)
	}
	capabilities := make(map[string]bool, len(h.Capabilities))
	for _, name := range h.Capabilities {
		capabilities[name] = true
	}
	if !capabilities["cdp.session"] {
		return PeerInfo{}, errors.New("浏览器桥缺少 cdp.session 能力")
	}
	info := PeerInfo{
		Browser: h.Browser, Engine: h.Engine, Version: h.Version,
		Protocol: h.Protocol, Capabilities: capabilities,
	}
	if h.FileAccess != nil {
		info.FileAccess = *h.FileAccess
	}
	return info, nil
}
