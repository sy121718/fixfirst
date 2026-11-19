package sitefile

import (
	"net/url"
	"regexp"
	"strings"
)

// Scope 以本机工作区和原始 GSC 属性键隔离记录，不使用站点列表序号。
type Scope struct {
	WorkspaceID int64
	SiteKey     string
}

func (s Scope) valid() bool {
	return s.WorkspaceID > 0 && s.SiteKey != "" && s.SiteKey == strings.TrimSpace(s.SiteKey)
}

// PageURL 校验请求 URL 确属该属性，仅去掉片段，不重排 query 或合并尾斜杠。
func (s Scope) PageURL(value string) (string, bool) {
	u, text := historyURL(value)
	if u == nil || !s.valid() {
		return "", false
	}
	if domain, ok := strings.CutPrefix(s.SiteKey, "sc-domain:"); ok {
		host, domain := strings.ToLower(u.Hostname()), strings.ToLower(domain)
		if domain != "" && (host == domain || strings.HasSuffix(host, "."+domain)) {
			return text, true
		}
		return "", false
	}
	prefix, _ := historyURL(s.SiteKey)
	if prefix == nil || prefix.Scheme != u.Scheme || !strings.EqualFold(prefix.Hostname(), u.Hostname()) || historyPort(prefix) != historyPort(u) {
		return "", false
	}
	p, candidate := prefix.EscapedPath(), u.EscapedPath()
	if prefix.RawQuery != "" || prefix.ForceQuery {
		sameQuery := prefix.RawQuery == u.RawQuery || (prefix.ForceQuery && prefix.RawQuery == "" && u.RawQuery != "") || strings.HasPrefix(u.RawQuery, prefix.RawQuery+"&")
		if candidate != p || !sameQuery || (prefix.ForceQuery && u.RawQuery == "" && !u.ForceQuery) {
			return "", false
		}
	}
	if p == "" || p == "/" || p == candidate || strings.HasPrefix(candidate, strings.TrimSuffix(p, "/")+"/") {
		return text, true
	}
	return "", false
}

func historyPort(u *url.URL) string {
	if u.Port() == "" && u.Scheme == "https" {
		return "443"
	}
	if u.Port() == "" && u.Scheme == "http" {
		return "80"
	}
	return u.Port()
}

var evidenceLink = regexp.MustCompile(`(?i)https?://[^\s<>"'，；）]+`)

// safeEvidenceText 同样清理规则说明里嵌入的重定向/canonical URL；不归档片段或签名。
func safeEvidenceText(s string) string {
	return evidenceLink.ReplaceAllStringFunc(s, func(raw string) string {
		if _, u := historyURL(raw); u != "" {
			return u
		}
		return "[未保存的 URL]"
	})
}

// historyURL 不收藏携带登录信息或临时签名的链接；普通查询参数保持原样。
func historyURL(raw string) (*url.URL, string) {
	text, _, _ := strings.Cut(strings.TrimSpace(raw), "#")
	u, err := url.Parse(text)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || strings.Contains(u.Path, `\`) {
		return nil, ""
	}
	for _, segment := range strings.Split(u.Path, "/") {
		if segment == "." || segment == ".." {
			return nil, ""
		}
	}
	// 只解码字段名用于凭据筛选，不让 ParseQuery 改写重复参数、加号或分号。
	for _, pair := range strings.FieldsFunc(u.RawQuery, func(r rune) bool { return r == '&' || r == ';' }) {
		name, _, _ := strings.Cut(pair, "=")
		name, err = url.QueryUnescape(name)
		if err != nil {
			return nil, ""
		}
		switch strings.ToLower(strings.ReplaceAll(name, "-", "_")) {
		case "access_token", "refresh_token", "id_token", "oauth_token", "api_key", "apikey", "token", "client_secret", "password", "authorization", "signature", "x_amz_signature", "x_amz_credential", "x_amz_security_token", "x_goog_signature", "x_goog_credential", "awsaccesskeyid", "googleaccessid":
			return nil, ""
		}
	}
	return u, text
}
