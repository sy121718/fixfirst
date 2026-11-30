package browser

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

func TestFrameRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	want := map[string]any{"id": "r1", "method": "tabs.list", "params": map[string]any{"refresh": true}}
	if err := WriteFrame(&buf, want); err != nil {
		t.Fatal(err)
	}
	raw, err := ReadFrame(&buf)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got["id"] != "r1" || got["method"] != "tabs.list" {
		t.Fatalf("帧往返内容不符: %v", got)
	}
	var wire bytes.Buffer
	if err := WriteFrame(&wire, map[string]string{"x": "y"}); err != nil {
		t.Fatal(err)
	}
	encoded := wire.Bytes()
	size := int(binary.LittleEndian.Uint32(encoded[:4]))
	if size != len(encoded)-4 {
		t.Fatalf("长度前缀 = %d，实际内容长度 = %d", size, len(encoded)-4)
	}
}

func TestFrameTruncated(t *testing.T) {
	frame := []byte(`{"id":"r1","method":"x"}`)
	var buf bytes.Buffer
	var header [4]byte
	binary.LittleEndian.PutUint32(header[:], uint32(len(frame)+10))
	buf.Write(header[:])
	buf.Write(frame)
	if _, err := ReadFrame(&buf); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("截断帧应返回 ErrUnexpectedEOF，得到 %v", err)
	}
}

func TestFrameTooLarge(t *testing.T) {
	var buf bytes.Buffer
	var header [4]byte
	binary.LittleEndian.PutUint32(header[:], MaxFrameSize+1)
	buf.Write(header[:])
	if _, err := ReadFrame(&buf); !errors.Is(err, ErrFrameTooLarge) {
		t.Fatalf("超长帧应返回 ErrFrameTooLarge，得到 %v", err)
	}
	// 编码侧也必须拒绝超长内容。
	if err := WriteFrame(io.Discard, strings.Repeat("x", MaxFrameSize+1)); !errors.Is(err, ErrFrameTooLarge) {
		t.Fatalf("编码超长内容应失败，得到 %v", err)
	}
}

func TestInvalidJSONDiscard(t *testing.T) {
	if _, err := DecodeMessage([]byte(`{not json}`)); err == nil {
		t.Fatal("非法 JSON 必须报错")
	}
}

func TestHelloVersionMismatch(t *testing.T) {
	hello := Hello{Type: "hello", Protocol: 2, Capabilities: []string{"cdp.session"}}
	if _, err := hello.Info(); err == nil || !strings.Contains(err.Error(), "协议版本") {
		t.Fatalf("版本不匹配必须失败，得到 %v", err)
	}
	hello.Protocol = ProtocolVersion
	if _, err := hello.Info(); err != nil {
		t.Fatalf("合法 hello 应成功: %v", err)
	}
	hello.Capabilities = nil
	if _, err := hello.Info(); err == nil || !strings.Contains(err.Error(), "cdp.session") {
		t.Fatalf("缺少 cdp.session 能力必须失败，得到 %v", err)
	}
}

func TestStringErrorCompatibility(t *testing.T) {
	var payload ErrorPayload
	if err := json.Unmarshal([]byte(`"boom"`), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Message != "boom" || payload.Code != "extension_error" {
		t.Fatalf("字符串错误兼容失败: %+v", payload)
	}
	if err := json.Unmarshal([]byte(`{"code":"x","message":"y"}`), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Code != "x" || payload.Message != "y" {
		t.Fatalf("结构化错误解析失败: %+v", payload)
	}
}

func TestDefaultTimeoutIs30s(t *testing.T) {
	if DefaultTimeout != 30*time.Second {
		t.Fatalf("默认超时 = %v", DefaultTimeout)
	}
}
