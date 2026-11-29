package crawl

import (
	"context"
	"net"
	"testing"
)

func TestBlockedHosts(t *testing.T) {
	cases := []string{
		"http://127.0.0.1/",
		"http://localhost/",
		"http://10.0.0.1/",
		"http://192.168.1.1/",
		"http://169.254.169.254/latest/meta-data/",
		"http://[::1]/",
		"http://[fe80::1]/",
		"file:///etc/passwd",
		"http://user:pass@127.0.0.1/",
	}
	for _, raw := range cases {
		if err := CheckPublicURL(raw); err == nil {
			t.Errorf("%q 应被拒绝", raw)
		}
	}
}

func TestAllowedHost(t *testing.T) {
	for _, raw := range []string{"https://example.com/a", "http://uaevape.store/"} {
		if err := CheckPublicURL(raw); err != nil {
			t.Errorf("%q 应被允许：%v", raw, err)
		}
	}
}

func TestPinnedDialerRejectsResolvedPrivateIP(t *testing.T) {
	d := &pinnedDialer{Dialer: net.Dialer{}}
	_, err := d.DialContext(context.Background(), "tcp", "localhost:80")
	if err == nil {
		t.Fatal("解析到私网 IP 的连接应被拒绝")
	}
}

func TestCSVFormulaInjection(t *testing.T) {
	cases := map[string]string{
		"=SUM(A1)":  "'=SUM(A1)",
		"+cmd|":     "'+cmd|",
		"-1+1":      "'-1+1",
		"@SUM(A1)":  "'@SUM(A1)",
		"normal":    "normal",
		"":          "",
		"\t=1+1":    "'\t=1+1",
	}
	for in, want := range cases {
		if got := EscapeCSVFormula(in); got != want {
			t.Errorf("EscapeCSVFormula(%q) = %q，期望 %q", in, got, want)
		}
	}
}
