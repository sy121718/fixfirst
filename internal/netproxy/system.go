package netproxy

import (
	"net"
	"net/url"
	"strconv"
	"strings"
)

// SystemProxy 是一次系统代理检测结果。
type SystemProxy struct {
	HTTPProxy  string
	HTTPSProxy string
	NoProxy    string
	PAC        bool
	Name       string
}

func (p SystemProxy) hasProxy() bool {
	return p.HTTPProxy != "" || p.HTTPSProxy != ""
}

// proxyURL 组合系统代理的 scheme://host:port。
func proxyURL(scheme, host string, port int) string {
	host = strings.TrimSpace(host)
	if host == "" || port < 1 || port > 65535 {
		return ""
	}
	return scheme + "://" + net.JoinHostPort(host, strconv.Itoa(port))
}

func parseGSettingsString(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) >= 2 {
		first, last := s[0], s[len(s)-1]
		if (first == '\'' && last == '\'') || (first == '"' && last == '"') {
			s = s[1 : len(s)-1]
		}
	}
	return strings.ReplaceAll(s, `\'`, `'`)
}

func parseGSettingsInt(raw string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(raw))
	return n
}

func parseGSettingsList(raw string) []string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "@as ") {
		s = strings.TrimSpace(strings.TrimPrefix(s, "@as "))
	}
	if !strings.HasPrefix(s, "[") || !strings.HasSuffix(s, "]") {
		return nil
	}
	s = strings.TrimSpace(s[1 : len(s)-1])
	if s == "" {
		return nil
	}
	var items []string
	var item strings.Builder
	var quote byte
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch {
		case quote != 0:
			if ch == '\\' && i+1 < len(s) {
				i++
				item.WriteByte(s[i])
				continue
			}
			if ch == quote {
				quote = 0
				continue
			}
			item.WriteByte(ch)
		case ch == '\'' || ch == '"':
			quote = ch
		case ch == ',':
			if value := strings.TrimSpace(item.String()); value != "" {
				items = append(items, value)
			}
			item.Reset()
		default:
			item.WriteByte(ch)
		}
	}
	if value := strings.TrimSpace(item.String()); value != "" {
		items = append(items, value)
	}
	return items
}

// parseGNOMEProxy 解析 GNOME gsettings 的代理输出。
// mode=auto 表示使用 PAC/WPAD，当前版本无法执行脚本，只记录 PAC 状态。
func parseGNOMEProxy(mode, httpHost string, httpPort int, httpsHost string, httpsPort int,
	socksHost string, socksPort int, ignoreRaw string) SystemProxy {
	switch strings.ToLower(parseGSettingsString(mode)) {
	case "manual":
	case "auto":
		return SystemProxy{PAC: true, Name: "GNOME 系统设置"}
	default:
		return SystemProxy{}
	}
	proxy := SystemProxy{Name: "GNOME 系统设置"}
	proxy.HTTPProxy = proxyURL("http", parseGSettingsString(httpHost), httpPort)
	proxy.HTTPSProxy = proxyURL("http", parseGSettingsString(httpsHost), httpsPort)
	socks := proxyURL("socks5", parseGSettingsString(socksHost), socksPort)
	if proxy.HTTPProxy == "" && proxy.HTTPSProxy == "" && socks != "" {
		proxy.HTTPProxy, proxy.HTTPSProxy = socks, socks
	}
	proxy.NoProxy = strings.Join(parseGSettingsList(ignoreRaw), ",")
	if !proxy.hasProxy() {
		return SystemProxy{}
	}
	return proxy
}

// parseKDEProxy 解析 KDE kioslaverc 的 [Proxy Settings] 配置。
func parseKDEProxy(values map[string]string) SystemProxy {
	switch strings.TrimSpace(values["ProxyType"]) {
	case "1":
	case "2", "3":
		return SystemProxy{PAC: true, Name: "KDE 系统设置"}
	default:
		return SystemProxy{}
	}
	proxy := SystemProxy{Name: "KDE 系统设置"}
	proxy.HTTPProxy = kdeProxyURL(values["httpProxy"])
	proxy.HTTPSProxy = kdeProxyURL(values["httpsProxy"])
	socks := kdeProxyURL(values["socksProxy"])
	if proxy.HTTPProxy == "" && proxy.HTTPSProxy == "" && socks != "" {
		proxy.HTTPProxy, proxy.HTTPSProxy = socks, socks
	}
	proxy.NoProxy = strings.TrimSpace(values["NoProxyFor"])
	if !proxy.hasProxy() {
		return SystemProxy{}
	}
	return proxy
}

// kdeProxyURL 兼容 KDE 的 "http://127.0.0.1 7897" 写法与 socks scheme。
func kdeProxyURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if i := strings.LastIndex(raw, " "); i > 0 {
		tail := strings.TrimSpace(raw[i+1:])
		if _, err := strconv.Atoi(tail); err == nil {
			raw = strings.TrimSpace(raw[:i]) + ":" + tail
		}
	}
	if strings.HasPrefix(strings.ToLower(raw), "socks://") {
		raw = "socks5://" + raw[len("socks://"):]
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	u.Scheme = strings.ToLower(u.Scheme)
	switch u.Scheme {
	case "http", "https", "socks5":
		return u.String()
	default:
		return ""
	}
}

// parseWindowsProxy 解析 Windows Internet 设置。
// ProxyEnable=0 时不使用 ProxyServer，只保留 PAC 状态。
func parseWindowsProxy(enable bool, server, override, autoConfig string) SystemProxy {
	proxy := SystemProxy{Name: "Windows 系统设置"}
	if enable && strings.TrimSpace(server) != "" {
		proxy.HTTPProxy, proxy.HTTPSProxy = parseWindowsProxyServer(server)
		proxy.NoProxy = windowsBypass(override)
		if proxy.hasProxy() {
			return proxy
		}
	}
	if strings.TrimSpace(autoConfig) != "" {
		proxy.PAC = true
		return proxy
	}
	return SystemProxy{}
}

// parseWindowsProxyServer 解析 "host:port" 或
// "http=host:port;https=host:port;socks=host:port"。
func parseWindowsProxyServer(raw string) (string, string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", ""
	}
	if !strings.Contains(raw, "=") {
		proxy := windowsProxyURL("http", raw)
		return proxy, proxy
	}
	values := map[string]string{}
	for _, part := range strings.Split(raw, ";") {
		key, value, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		values[strings.ToLower(strings.TrimSpace(key))] = strings.TrimSpace(value)
	}
	httpProxy := windowsProxyURL("http", values["http"])
	httpsProxy := windowsProxyURL("http", values["https"])
	socksProxy := windowsProxyURL("socks5", values["socks"])
	if httpProxy == "" && httpsProxy == "" && socksProxy != "" {
		httpProxy, httpsProxy = socksProxy, socksProxy
	}
	return httpProxy, httpsProxy
}

func windowsProxyURL(scheme, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" {
			return ""
		}
		if strings.EqualFold(u.Scheme, "socks") {
			u.Scheme = "socks5"
		} else {
			u.Scheme = strings.ToLower(u.Scheme)
		}
		switch u.Scheme {
		case "http", "https", "socks5":
			return u.String()
		default:
			return ""
		}
	}
	if _, _, err := net.SplitHostPort(raw); err != nil {
		return ""
	}
	return scheme + "://" + raw
}

// windowsBypass 把 Windows 的 ";" 分隔绕过列表转成 NO_PROXY 格式。
func windowsBypass(raw string) string {
	var parts []string
	for _, item := range strings.Split(raw, ";") {
		item = strings.TrimSpace(item)
		if item == "" || strings.HasPrefix(item, "<") {
			continue
		}
		// httpproxy 用前导点表示子域名，Windows 常用 *.example.com。
		if strings.HasPrefix(item, "*.") {
			item = item[1:]
		}
		parts = append(parts, item)
	}
	return strings.Join(parts, ",")
}
