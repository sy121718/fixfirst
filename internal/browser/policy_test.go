package browser

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestDomainBinding(t *testing.T) {
	policy := NewPolicy(map[int64]bool{1: true})
	if err := policy.CheckTab(1, "https://www.example.com/page", "example.com"); err != nil {
		t.Fatalf("同域名应通过: %v", err)
	}
	if err := policy.CheckTab(1, "https://other.com/page", "example.com"); !errors.Is(err, ErrDomainMismatch) {
		t.Fatalf("域名不匹配应失败，得到 %v", err)
	}
	if err := policy.CheckTab(2, "https://example.com/", "example.com"); !errors.Is(err, ErrTabNotShared) {
		t.Fatalf("非共享标签应失败，得到 %v", err)
	}
}

func TestExcludedSites(t *testing.T) {
	policy := NewPolicy(map[int64]bool{1: true})
	for _, raw := range []string{
		"https://bank.example.com/account",
		"https://mail.google.com/inbox",
		"https://example.com/login",
		"https://example.com/checkout",
		"chrome://settings",
		"file:///etc/passwd",
	} {
		if !policy.IsExcluded(raw) {
			t.Errorf("URL 应被排除: %s", raw)
		}
	}
	if policy.IsExcluded("https://example.com/blog/post") {
		t.Error("普通页面不应被排除")
	}
	policy.ExtraExcluded = []string{"internal.corp"}
	if !policy.IsExcluded("https://internal.corp/docs") {
		t.Error("用户增补的排除域名应生效")
	}
}

func TestNormalizeURL(t *testing.T) {
	normalized, err := NormalizeURL("https://example.com/path?token=abc&page=2#frag")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(normalized, "token") || strings.Contains(normalized, "frag") {
		t.Fatalf("URL 未去 token/fragment: %s", normalized)
	}
	if !strings.Contains(normalized, "page=2") {
		t.Fatalf("普通 query 应保留: %s", normalized)
	}
	if _, err := NormalizeURL("/relative"); err == nil {
		t.Fatal("相对 URL 必须拒绝")
	}
}

func TestRedact(t *testing.T) {
	input := `<form><input type="password" value="hunter2"><input autocomplete="one-time-code" value="123456"></form>{"password":"secret","theme":"dark"}`
	redacted := Redact(input)
	for _, secret := range []string{"hunter2", "123456", "secret"} {
		if strings.Contains(redacted, secret) {
			t.Fatalf("敏感值未脱敏: %s", secret)
		}
	}
	if !strings.Contains(redacted, "[REDACTED]") {
		t.Fatal("脱敏标记缺失")
	}
}

func TestClip(t *testing.T) {
	text := strings.Repeat("字", 100)
	clipped, truncated := Clip(text, 10)
	if !truncated || len([]rune(clipped)) != 10 {
		t.Fatalf("裁剪失败: 长度 %d，标记 %v", len([]rune(clipped)), truncated)
	}
	clipped, truncated = Clip("短", 10)
	if truncated || clipped != "短" {
		t.Fatal("短文本不应裁剪")
	}
	_, truncated = Clip(strings.Repeat("字", MaxMaxChars+1), MaxMaxChars+1)
	if !truncated {
		t.Fatal("超过硬上限应裁剪到上限")
	}
}

func TestCDPWhitelist(t *testing.T) {
	for _, method := range []string{
		"Runtime.evaluate", "DOM.getDocument", "DOM.getOuterHTML", "Page.getNavigationHistory",
	} {
		if !IsAllowedCDPMethod(method) {
			t.Errorf("只读方法应在白名单: %s", method)
		}
	}
	for _, method := range []string{
		"Input.dispatchMouseEvent", "Network.getCookies", "Storage.getCookies", "Page.navigate", "Runtime.evaluateBad",
	} {
		if IsAllowedCDPMethod(method) {
			t.Errorf("危险方法不得在白名单: %s", method)
		}
	}
	if _, err := EvalExpression("fetch('https://evil')"); !errors.Is(err, ErrExpressionNotAllowed) {
		t.Fatalf("任意 JS 必须拒绝，得到 %v", err)
	}
	params, err := EvalExpression("document.documentElement.outerHTML")
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(params, &decoded); err != nil || decoded["expression"] != "document.documentElement.outerHTML" {
		t.Fatalf("白名单表达式参数错误: %s", params)
	}
}

func TestHashParams(t *testing.T) {
	a, err := HashParams(json.RawMessage(`{"b":2,"a":1}`))
	if err != nil {
		t.Fatal(err)
	}
	b, err := HashParams(json.RawMessage(`{"a":1,"b":2}`))
	if err != nil {
		t.Fatal(err)
	}
	if a != b {
		t.Fatal("相同参数不同顺序应产生相同哈希")
	}
}
