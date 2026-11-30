package browser

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"testing"
)

// nopCloser 把 bytes.Buffer 包装成 ReadWriteCloser 供帧转发测试使用。
type frameBuffer struct {
	*bytes.Buffer
}

func (b *frameBuffer) Close() error { return nil }

func TestForwardFrames(t *testing.T) {
	left := &frameBuffer{Buffer: bytes.NewBuffer(nil)}
	right := &frameBuffer{Buffer: bytes.NewBuffer(nil)}
	if err := WriteFrame(left, map[string]any{"type": "hello", "protocol": ProtocolVersion}); err != nil {
		t.Fatal(err)
	}
	if err := Forward(left, right); err != nil {
		t.Fatal(err)
	}
	raw, err := ReadFrame(right)
	if err != nil {
		t.Fatal(err)
	}
	var got Message
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.Type != "hello" || got.Protocol != ProtocolVersion {
		t.Fatalf("转发帧内容错误: %+v", got)
	}
}

func TestHostLoopRejectsNilDesktop(t *testing.T) {
	err := HostLoop(context.Background(), nil, io.NopCloser(bytes.NewReader(nil)), &frameBuffer{Buffer: bytes.NewBuffer(nil)})
	if err == nil {
		t.Fatal("桌面连接为空必须报错")
	}
}
