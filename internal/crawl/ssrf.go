package crawl

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ErrPrivateAddress 表示目标地址属于私网或保留网段，出站请求被拒绝。
var ErrPrivateAddress = errors.New("crawl: 目标地址不是公网地址")

// CheckPublicURL 在发起请求前校验 URL 的主机名。
// 字面量 IP 与已知本地名直接拒绝；域名由 pinnedDialer 在解析后再次校验。
func CheckPublicURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("URL 解析失败: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("不支持的协议 %q", u.Scheme)
	}
	host := u.Hostname()
	if host == "" || strings.EqualFold(host, "localhost") {
		return ErrPrivateAddress
	}
	if ip := net.ParseIP(host); ip != nil {
		if !isPublicIP(ip) {
			return ErrPrivateAddress
		}
	}
	return nil
}

// isPublicIP 判断 IP 是否为可出站的公网地址。
func isPublicIP(ip net.IP) bool {
	if ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsPrivate() || ip.IsMulticast() {
		return false
	}
	v4 := ip.To4()
	if v4 != nil {
		// 0.0.0.0/8、169.254/16、240/4 与 100.64/10（CGNAT）
		if v4[0] == 0 || v4[0] == 169 && v4[1] == 254 ||
			v4[0] >= 240 || v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127 {
			return false
		}
		return true
	}
	v6 := ip.To16()
	// IPv4 映射地址按 IPv4 规则判断。
	if v6 != nil && v6.To4() != nil {
		return isPublicIP(v6.To4())
	}
	// fc00::/7 与 fe80::/10 已被 IsPrivate/IsLinkLocalUnicast 覆盖。
	return true
}

// pinnedDialer 在拨号前校验解析出的 IP，防止 DNS 指向内网。
type pinnedDialer struct {
	net.Dialer
}

// DialContext 实现 net.Dialer 的上下文拨号，拒绝私网解析结果。
func (d *pinnedDialer) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	if ip := net.ParseIP(host); ip != nil && !isPublicIP(ip) {
		return nil, ErrPrivateAddress
	}
	resolved, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	for _, candidate := range resolved {
		if !isPublicIP(candidate.IP) {
			return nil, ErrPrivateAddress
		}
	}
	return d.Dialer.DialContext(ctx, network, net.JoinHostPort(host, port))
}

// PublicTransport 返回一个带 SSRF 防护的 HTTP Transport。
func PublicTransport() *http.Transport {
	return &http.Transport{
		DialContext:           (&pinnedDialer{}).DialContext,
		MaxIdleConns:          20,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 20 * time.Second,
	}
}

// EscapeCSVFormula 对可能被电子表格当成公式的字段加单引号前缀。
func EscapeCSVFormula(value string) string {
	if value == "" {
		return value
	}
	switch value[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + value
	default:
		return value
	}
}
