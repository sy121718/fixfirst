package browser

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Windows 认证帧的等待上限；5 秒内未完成 hello 即断开。
const authTimeout = 5 * time.Second

// SocketPath 返回 Unix socket 的路径；优先 XDG_RUNTIME_DIR，回退到临时目录。
func SocketPath() (string, error) {
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		return filepath.Join(dir, "go_seo-browser.sock"), nil
	}
	dir := os.Getenv("TMPDIR")
	if dir == "" {
		dir = os.TempDir()
	}
	return filepath.Join(dir, "go_seo-browser.sock"), nil
}

// Listen 在 Unix socket 上监听；回退临时目录时校验目录 owner 与 0700 权限。
func Listen() (net.Listener, string, error) {
	path, err := SocketPath()
	if err != nil {
		return nil, "", err
	}
	if runtime.GOOS != "windows" && os.Getenv("XDG_RUNTIME_DIR") == "" {
		if err := checkPrivateDir(filepath.Dir(path)); err != nil {
			return nil, "", err
		}
	}
	_ = os.Remove(path) // 清理上次异常退出遗留的 socket 文件
	listener, err := net.Listen("unix", path)
	if err != nil {
		return nil, "", err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		listener.Close()
		return nil, "", err
	}
	return listener, path, nil
}

func checkPrivateDir(dir string) error {
	info, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("浏览器桥 socket 目录不是目录: %s", dir)
	}
	if info.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("浏览器桥 socket 目录权限过宽: %s", dir)
	}
	return nil
}

// DesktopToken 生成桌面侧的随机回连令牌；每次启动唯一，host 必须首帧携带。
// 读取随机源失败时返回空串，调用方应拒绝启动 Windows 监听。
func DesktopToken() string {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return ""
	}
	return hex.EncodeToString(raw[:])
}

// ReadPortToken 读取 Windows loopback 的端口与令牌文件。
func ReadPortToken() (int, string, error) {
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = os.TempDir()
	}
	path := filepath.Join(dir, "go_seo-browser.port")
	info, err := os.Stat(path)
	if err != nil {
		return 0, "", err
	}
	if runtime.GOOS == "windows" && info.Mode().Perm()&0o077 != 0 {
		return 0, "", errors.New("浏览器桥端口文件权限过宽")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, "", err
	}
	fields := strings.Fields(string(data))
	if len(fields) != 2 {
		return 0, "", errors.New("浏览器桥端口文件格式错误")
	}
	port, err := strconv.Atoi(fields[0])
	if err != nil || port <= 0 || port > 65535 {
		return 0, "", errors.New("浏览器桥端口值非法")
	}
	return port, fields[1], nil
}

// DialDesktop 按平台连接到桌面应用；Unix 走 socket，Windows 走带令牌的 loopback TCP。
func DialDesktop(ctx context.Context) (io.ReadWriteCloser, error) {
	if runtime.GOOS == "windows" {
		port, token, err := ReadPortToken()
		if err != nil {
			return nil, err
		}
		var dialer net.Dialer
		conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err != nil {
			return nil, err
		}
		if err := WriteFrame(conn, Hello{Type: "hello", Token: token}); err != nil {
			conn.Close()
			return nil, err
		}
		return conn, nil
	}
	path, err := SocketPath()
	if err != nil {
		return nil, err
	}
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "unix", path)
	if err != nil {
		return nil, fmt.Errorf("连接桌面浏览器桥失败: %w", err)
	}
	return conn, nil
}

// Serve 监听桌面回连：Unix 走 socket，Windows 走带令牌的 loopback TCP。
// 收到连接后先校验令牌（Windows），再完成扩展 hello 握手并替换当前连接。
// ctx 取消时停止监听；每次 Accept 的错误只记录，不终止监听。
func (m *Manager) Serve(ctx context.Context, token string) error {
	listener, err := m.listen(token)
	if err != nil {
		return err
	}
	go func() {
		<-ctx.Done()
		listener.Close()
	}()
	for {
		conn, err := listener.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			continue
		}
		go m.serveConnection(ctx, conn, token)
	}
}

func (m *Manager) listen(token string) (net.Listener, error) {
	if runtime.GOOS != "windows" {
		listener, _, err := Listen()
		return listener, err
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = os.TempDir()
	}
	path := filepath.Join(dir, "go_seo-browser.port")
	info := fmt.Sprintf("%d %s", listener.Addr().(*net.TCPAddr).Port, token)
	if err := writePrivateFile(path, []byte(info)); err != nil {
		listener.Close()
		return nil, err
	}
	return listener, nil
}

func (m *Manager) serveConnection(ctx context.Context, rwc io.ReadWriteCloser, token string) {
	if token != "" {
		authCtx, cancel := context.WithTimeout(ctx, authTimeout)
		defer cancel()
		raw, err := readFrameWithContext(authCtx, rwc)
		if err != nil {
			rwc.Close()
			return
		}
		var hello Hello
		if json.Unmarshal(raw, &hello) != nil || hello.Type != "hello" || hello.Token != token {
			rwc.Close()
			return
		}
	}
	conn := NewConnection(rwc)
	if err := conn.Connect(ctx); err != nil {
		rwc.Close()
		return
	}
	m.Attach(conn)
}

func readFrameWithContext(ctx context.Context, r io.Reader) ([]byte, error) {
	type result struct {
		raw []byte
		err error
	}
	ch := make(chan result, 1)
	go func() {
		raw, err := ReadFrame(r)
		ch <- result{raw: raw, err: err}
	}()
	select {
	case got := <-ch:
		return got.raw, got.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Forward 在两条字节流之间双向转发帧；任一端结束即关闭两端。
// 帧边界始终按 4 字节长度前缀保留，host 不解析 JSON 内容。
func Forward(left, right io.ReadWriteCloser) error {
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for _, pair := range [][2]io.ReadWriteCloser{{left, right}, {right, left}} {
		wg.Add(1)
		go func(from, to io.ReadWriteCloser) {
			defer wg.Done()
			results <- copyFrames(from, to)
		}(pair[0], pair[1])
	}
	wg.Wait()
	left.Close()
	right.Close()
	for i := 0; i < 2; i++ {
		if err := <-results; err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, net.ErrClosed) {
			return err
		}
	}
	return nil
}

func copyFrames(from io.Reader, to io.Writer) error {
	for {
		raw, err := ReadFrame(from)
		if err != nil {
			return err
		}
		var header [4]byte
		header[0] = byte(len(raw))
		header[1] = byte(len(raw) >> 8)
		header[2] = byte(len(raw) >> 16)
		header[3] = byte(len(raw) >> 24)
		if _, err := to.Write(header[:]); err != nil {
			return err
		}
		if _, err := to.Write(raw); err != nil {
			return err
		}
	}
}

// HostLoop 运行一次 host 转发：stdin ↔ 桌面连接。hello Token 由桌面侧校验。
func HostLoop(ctx context.Context, desktop io.ReadWriteCloser, stdin io.ReadCloser, stdout io.WriteCloser) error {
	if desktop == nil {
		return errors.New("桌面浏览器桥连接为空")
	}
	// 用适配器把 stdin/stdout 合并为一条 ReadWriteCloser，保留帧通道。
	stdio := &stdioConn{Reader: stdin, Writer: stdout}
	defer stdio.Close()
	return Forward(stdio, desktop)
}

type stdioConn struct {
	io.Reader
	io.Writer
}

func (s *stdioConn) Close() error { return nil }
