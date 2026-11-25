package netproxy

import (
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"

	"golang.org/x/net/http/httpproxy"
)

// Status 是当前生效的代理状态，供设置页展示。
type Status struct {
	Enabled bool
	Mode    string
	Source  string
	Proxy   string
	Bypass  string
	Note    string
}

type state struct {
	status    Status
	proxyFunc func(*url.URL) (*url.URL, error)
}

var current atomic.Pointer[state]

// detectSystemProxy 是平台系统代理检测入口；测试中可替换。
var detectSystemProxy = detectSystem

var installOnce sync.Once

// Bootstrap 读取本机配置、应用代理并安装到 http.DefaultTransport。
// 配置损坏时不让程序启动失败：临时直连并在状态中说明原因。
func Bootstrap() Status {
	cfg, loadErr := Load()
	if loadErr != nil {
		cfg = Default()
	}
	status, err := Configure(cfg)
	if err != nil {
		direct := cfg
		direct.Enabled = false
		status, _ = Configure(direct)
		status.Note = joinNote(status.Note, "代理配置无效，已暂时直连；请在设置中修正代理地址。")
	}
	if loadErr != nil {
		status.Note = joinNote(status.Note, "读取网络代理配置失败，已使用默认自动检测。")
	}
	InstallDefaultTransport()
	return status
}

// Configure 解析并立即应用代理配置。手动地址无效时返回错误且不改变当前状态。
func Configure(cfg Config) (Status, error) {
	cfg = cfg.Normalized()
	if err := cfg.Validate(); err != nil {
		return Status{Enabled: cfg.Enabled, Mode: cfg.Mode}, err
	}
	env := httpproxy.FromEnvironment()
	var system SystemProxy
	if cfg.Enabled && cfg.Mode == ModeAuto {
		system = detectSystemProxy()
	}
	proxyFunc, status, err := buildResolver(cfg, system, env)
	if err != nil {
		return status, err
	}
	current.Store(&state{status: status, proxyFunc: proxyFunc})
	return status, nil
}

// Current 返回当前生效状态；尚未初始化时说明只跟随环境变量。
func Current() Status {
	st := current.Load()
	if st == nil {
		return Status{
			Enabled: true, Mode: ModeAuto, Source: "environment",
			Note: "尚未加载代理配置；HTTP 请求仅跟随环境变量。",
		}
	}
	return st.status
}

// Proxy 是所有 HTTP 客户端共用的代理选择函数。
// localhost 与回环地址始终直连，避免本机 Ollama、回环服务被代理。
func Proxy(req *http.Request) (*url.URL, error) {
	if req == nil || req.URL == nil {
		return nil, nil
	}
	if isLoopbackHost(req.URL.Hostname()) {
		return nil, nil
	}
	st := current.Load()
	if st == nil || st.proxyFunc == nil {
		return http.ProxyFromEnvironment(req)
	}
	return st.proxyFunc(req.URL)
}

// InstallDefaultTransport 把代理选择函数装进标准 Transport。
// 空 Transport 的 http.Client 在请求时读取默认 Transport，因此改这一处即可覆盖绝大多数调用。
func InstallDefaultTransport() {
	installOnce.Do(func() {
		transport, ok := http.DefaultTransport.(*http.Transport)
		if !ok {
			return
		}
		clone := transport.Clone()
		clone.Proxy = Proxy
		http.DefaultTransport = clone
	})
}

func buildResolver(cfg Config, system SystemProxy, env *httpproxy.Config) (func(*url.URL) (*url.URL, error), Status, error) {
	status := Status{Enabled: cfg.Enabled, Mode: cfg.Mode, Bypass: cfg.Bypass}
	if !cfg.Enabled {
		status.Source = "disabled"
		status.Note = "代理已关闭，所有 HTTP 请求直连。"
		return func(*url.URL) (*url.URL, error) { return nil, nil }, status, nil
	}
	if env == nil {
		env = &httpproxy.Config{}
	}

	var proxyCfg httpproxy.Config
	switch {
	case cfg.Mode == ModeManual:
		u, err := parseProxyURL(cfg.URL)
		if err != nil {
			return nil, status, err
		}
		proxyCfg = httpproxy.Config{
			HTTPProxy:  u.String(),
			HTTPSProxy: u.String(),
			NoProxy:    joinBypass(cfg.Bypass, env.NoProxy),
		}
		status.Source = "manual"
		status.Proxy = redactProxyURL(u)
	case system.hasProxy():
		proxyCfg = httpproxy.Config{
			HTTPProxy:  system.HTTPProxy,
			HTTPSProxy: system.HTTPSProxy,
			NoProxy:    joinBypass(cfg.Bypass, system.NoProxy, env.NoProxy),
		}
		status.Source = "system"
		status.Proxy = redactProxy(firstNonEmpty(system.HTTPSProxy, system.HTTPProxy))
		if system.Name != "" {
			status.Note = "系统代理来自" + system.Name + "。"
		}
		if system.PAC {
			status.Note = joinNote(status.Note, "系统同时配置了 PAC 自动脚本，当前使用手动系统代理。")
		}
	default:
		proxyCfg = httpproxy.Config{
			HTTPProxy:  env.HTTPProxy,
			HTTPSProxy: env.HTTPSProxy,
			NoProxy:    joinBypass(cfg.Bypass, env.NoProxy),
			CGI:        env.CGI,
		}
		if env.HTTPProxy != "" || env.HTTPSProxy != "" {
			status.Source = "environment"
			status.Proxy = redactProxy(firstNonEmpty(env.HTTPSProxy, env.HTTPProxy))
		} else {
			status.Source = "none"
			status.Note = "未检测到系统代理或环境变量，使用直连。"
		}
		if system.PAC {
			status.Note = joinNote(status.Note, "系统使用 PAC 自动配置，当前版本不支持；已回退到环境变量或直连。")
		}
	}

	proxyForURL := proxyCfg.ProxyFunc()
	return func(u *url.URL) (*url.URL, error) {
		if u == nil {
			return nil, nil
		}
		return proxyForURL(u)
	}, status, nil
}

func isLoopbackHost(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

const defaultBypass = "localhost,127.0.0.1,::1"

func joinBypass(parts ...string) string {
	all := make([]string, 0, len(parts)+1)
	all = append(all, defaultBypass)
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			all = append(all, part)
		}
	}
	return strings.Join(all, ",")
}

func redactProxy(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return ""
	}
	return redactProxyURL(u)
}

func redactProxyURL(u *url.URL) string {
	if u == nil {
		return ""
	}
	clone := *u
	if clone.User != nil {
		clone.User = url.User("redacted")
	}
	return clone.String()
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func joinNote(parts ...string) string {
	var kept []string
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			kept = append(kept, part)
		}
	}
	return strings.Join(kept, " ")
}
