package browser

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

const (
	// DefaultMaxChars 是 DOM 输出的默认字符上限。
	DefaultMaxChars = 512 << 10
	// MaxMaxChars 是 DOM 输出的硬上限，超过则按此裁剪。
	MaxMaxChars = 4 << 20
)

var (
	// ErrSiteExcluded 表示目标站点命中排除清单，包括只读操作。
	ErrSiteExcluded = errors.New("站点在浏览器桥排除清单中")
	// ErrDomainMismatch 表示共享标签域名与站点域名不匹配。
	ErrDomainMismatch = errors.New("共享标签域名与站点域名不匹配")
	// ErrTabNotShared 表示标签未纳入用户的共享集合。
	ErrTabNotShared = errors.New("标签未与 go_seo 共享")
)

// 内置排除项：银行/支付、邮箱、密码管理、OAuth/验证码/结算等敏感路径。
// 用户可增不可删；本包只保留内置不可删清单，用户增补由上层配置合并。
var excludedSuffixes = []string{
	"bank.com", "bank.cn", "paypal.com", "alipay.com", "wechatpay.com",
	"stripe.com", "pay.com", "visa.com", "mastercard.com",
	"gmail.com", "outlook.com", "hotmail.com", "qq.com", "163.com",
	"mail.google.com", "mail.yahoo.com", "protonmail.com",
	"1password.com", "lastpass.com", "bitwarden.com",
	"accounts.google.com", "login.microsoftonline.com", "auth0.com",
}

var sensitivePath = regexp.MustCompile(`(?i)/(login|signin|sign-in|auth|sso|captcha|checkout|password|reset-password)(/|\?|$)`)

var tokenQuery = regexp.MustCompile(`(?i)(token|key|secret|signature|sig|code|session|auth)=`)

// Policy 约束浏览器读取的边界。
type Policy struct {
	// ExtraExcluded 是用户增补的排除域名；内置项不可删除。
	ExtraExcluded []string
	// SharedTabs 是当前用户显式共享的标签 ID。
	SharedTabs map[int64]bool
}

// NewPolicy 创建默认策略；sharedTabs 为 nil 时没有任何共享标签。
func NewPolicy(sharedTabs map[int64]bool) *Policy {
	tabs := make(map[int64]bool, len(sharedTabs))
	for id, shared := range sharedTabs {
		if shared {
			tabs[id] = true
		}
	}
	return &Policy{SharedTabs: tabs}
}

// NormalizeURL 规范化 URL 用于审批绑定与审计：去 fragment、去疑似 token query。
func NormalizeURL(raw string) (string, error) {
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("URL 解析失败: %w", err)
	}
	if parsed.Scheme == "" || parsed.Host == "" {
		return "", errors.New("URL 必须是绝对地址")
	}
	query := parsed.Query()
	for key := range query {
		if tokenQuery.MatchString(key + "=") {
			query.Del(key)
		}
	}
	parsed.RawQuery = query.Encode()
	parsed.Fragment = ""
	return parsed.String(), nil
}

// Domain 返回 URL 的规范化主机名。
func Domain(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(strings.TrimPrefix(parsed.Hostname(), "www."))
}

// IsExcluded 判断 URL 是否命中排除清单；不支持的协议（chrome://、file:// 等）一律拒绝。
func (p *Policy) IsExcluded(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return true
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return true
	}
	host := strings.ToLower(strings.TrimPrefix(parsed.Hostname(), "www."))
	for _, suffix := range append([]string(nil), excludedSuffixes...) {
		if host == suffix || strings.HasSuffix(host, "."+suffix) {
			return true
		}
	}
	// 通用敏感子域前缀（银行/邮箱/登录）：如 bank.example.com、mail.example.org。
	for _, prefix := range []string{"bank.", "pay.", "mail.", "login.", "auth.", "account.", "password."} {
		if strings.HasPrefix(host, prefix) {
			return true
		}
	}
	for _, extra := range p.ExtraExcluded {
		extra = strings.ToLower(strings.TrimPrefix(extra, "www."))
		if extra != "" && (host == extra || strings.HasSuffix(host, "."+extra)) {
			return true
		}
	}
	if sensitivePath.MatchString(parsed.Path) {
		return true
	}
	return false
}

// CheckTab 校验标签是否共享、URL 是否被排除、域名是否与站点绑定。
func (p *Policy) CheckTab(tabID int64, tabURL, siteDomain string) error {
	if !p.SharedTabs[tabID] {
		return ErrTabNotShared
	}
	if p.IsExcluded(tabURL) {
		return ErrSiteExcluded
	}
	if siteDomain == "" {
		return errors.New("站点域名为空，无法绑定共享标签")
	}
	if Domain(tabURL) != strings.ToLower(strings.TrimPrefix(siteDomain, "www.")) {
		return ErrDomainMismatch
	}
	return nil
}

// Clip 按字符数裁剪输出，并标记是否被裁剪。
func Clip(text string, maxChars int) (string, bool) {
	if maxChars <= 0 {
		maxChars = DefaultMaxChars
	} else if maxChars > MaxMaxChars {
		maxChars = MaxMaxChars
	}
	runes := []rune(text)
	if len(runes) <= maxChars {
		return text, false
	}
	return string(runes[:maxChars]), true
}

var (
	passwordInput = regexp.MustCompile(`(?is)<input[^>]*type\s*=\s*["']?password["']?[^>]*>`)
	secretElement = regexp.MustCompile(`(?is)<(input|textarea)[^>]*(data-secret|autocomplete\s*=\s*["']?one-time-code["']?)[^>]*>`)
	secretJSONKey = regexp.MustCompile(`(?i)"(password|passwd|secret|token|api_?key|authorization|cookie|otp|one_?time_?code)"\s*:\s*"[^"]*"`)
)

// Redact 对 DOM/文本做最小化脱敏：密码输入框整体替换，敏感 JSON 字段值置空。
func Redact(text string) string {
	text = passwordInput.ReplaceAllString(text, `<input type="password" value="[REDACTED]">`)
	text = secretElement.ReplaceAllString(text, `[REDACTED]`)
	return secretJSONKey.ReplaceAllString(text, `"$1": "[REDACTED]"`)
}

// Fingerprint 返回内容的 SHA-256 指纹，日志只记指纹不记正文。
func Fingerprint(text string) string {
	return fingerprintBytes([]byte(text))
}

func fingerprintBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// HashParams 复用项目审批哈希，供操作层绑定审批参数。
func HashParams(raw json.RawMessage) (string, error) {
	normalized := []byte(`{}`)
	if len(raw) > 0 {
		var value any
		if err := json.Unmarshal(raw, &value); err != nil {
			return "", fmt.Errorf("参数不是合法 JSON: %w", err)
		}
		encoded, err := json.Marshal(value)
		if err != nil {
			return "", fmt.Errorf("参数规范化失败: %w", err)
		}
		normalized = encoded
	}
	sum := sha256.Sum256(normalized)
	return hex.EncodeToString(sum[:]), nil
}
