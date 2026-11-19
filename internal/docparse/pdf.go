package docparse

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// pdfTimeout 是调用 pdftotext 的最长等待时间。
const pdfTimeout = 60 * time.Second

// parsePDF 通过系统 pdftotext 提取 PDF 文本。
// 缺少 pdftotext 时返回 dependency_missing，绝不伪造内容。
func parsePDF(path string) (ParseResult, error) {
	binary, err := exec.LookPath("pdftotext")
	if err != nil {
		return ParseResult{}, &Error{
			Code:    CodeDependencyMissing,
			Message: "缺少 pdftotext（poppler-utils），无法解析 PDF；请安装后重试",
		}
	}

	// 使用绝对路径，避免文件名以 "-" 开头时被 pdftotext 当作参数。
	absolute, err := filepath.Abs(path)
	if err != nil {
		return ParseResult{}, &Error{Code: CodeReadFailed, Message: fmt.Sprintf("解析文件路径失败: %v", err)}
	}

	ctx, cancel := context.WithTimeout(context.Background(), pdfTimeout)
	defer cancel()

	// 输出到 stdout（"-"），避免落地临时文件；-q 抑制警告噪音。
	command := exec.CommandContext(ctx, binary, "-q", absolute, "-")
	var stdout, stderr bytes.Buffer
	command.Stdout = &limitedWriter{buffer: &stdout, limit: maxTextSize}
	command.Stderr = &limitedWriter{buffer: &stderr, limit: 8 << 10}
	if err := command.Run(); err != nil {
		if ctx.Err() != nil {
			return ParseResult{}, &Error{Code: CodeReadFailed, Message: "调用 pdftotext 超时"}
		}
		return ParseResult{}, &Error{
			Code:    CodeReadFailed,
			Message: fmt.Sprintf("pdftotext 执行失败: %v %s", err, strings.TrimSpace(stderr.String())),
		}
	}

	text := normalizeBlockText(stdout.String())
	return finalize(ParseResult{
		Title: firstNonEmptyLine(text),
		Text:  text,
		Kind:  kindPDF,
	}), nil
}

// limitedWriter 写入字节数到达上限后静默丢弃，防止外部进程输出撑爆内存。
type limitedWriter struct {
	buffer *bytes.Buffer
	limit  int
}

// Write 实现 io.Writer。
func (w *limitedWriter) Write(p []byte) (int, error) {
	remaining := w.limit - w.buffer.Len()
	if remaining <= 0 {
		return len(p), nil
	}
	if len(p) > remaining {
		w.buffer.Write(p[:remaining])
		return len(p), nil
	}
	w.buffer.Write(p)
	return len(p), nil
}

// 确保 limitedWriter 满足 io.Writer 约定。
var _ io.Writer = (*limitedWriter)(nil)
