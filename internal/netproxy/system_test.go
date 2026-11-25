package netproxy

import (
	"strings"
	"testing"
)

func TestParseGNOMEProxyManual(t *testing.T) {
	proxy := parseGNOMEProxy("'manual'", "'127.0.0.1'", 7897, "'127.0.0.1'", 7897,
		"'127.0.0.1'", 7897, `['localhost', '127.0.0.1', '10.0.0.0/8', '::1']`)
	if proxy.HTTPProxy != "http://127.0.0.1:7897" || proxy.HTTPSProxy != "http://127.0.0.1:7897" {
		t.Fatalf("GNOME 手动代理解析错误：%+v", proxy)
	}
	if proxy.NoProxy != "localhost,127.0.0.1,10.0.0.0/8,::1" {
		t.Fatalf("绕过列表解析错误：%q", proxy.NoProxy)
	}
	if proxy.PAC {
		t.Fatal("手动模式不应标记 PAC")
	}
}

func TestParseGNOMEProxyAutoIsPAC(t *testing.T) {
	proxy := parseGNOMEProxy("'auto'", "", 0, "", 0, "", 0, "")
	if !proxy.PAC || proxy.hasProxy() {
		t.Fatalf("自动模式应只记录 PAC：%+v", proxy)
	}
}

func TestParseGNOMEProxySocksOnly(t *testing.T) {
	proxy := parseGNOMEProxy("'manual'", "", 0, "", 0, "'127.0.0.1'", 1080, "@as []")
	if proxy.HTTPProxy != "socks5://127.0.0.1:1080" || proxy.HTTPSProxy != "socks5://127.0.0.1:1080" {
		t.Fatalf("仅 SOCKS 时应同时用于 HTTP/HTTPS：%+v", proxy)
	}
}

func TestParseKDEProxyManual(t *testing.T) {
	proxy := parseKDEProxy(map[string]string{
		"ProxyType":  "1",
		"httpProxy":  "http://127.0.0.1 7897",
		"httpsProxy": "http://127.0.0.1:7897",
		"socksProxy": "socks://127.0.0.1:7897",
		"NoProxyFor": "localhost,10.0.0.0/8",
	})
	if proxy.HTTPProxy != "http://127.0.0.1:7897" || proxy.HTTPSProxy != "http://127.0.0.1:7897" {
		t.Fatalf("KDE 手动代理解析错误：%+v", proxy)
	}
	if proxy.NoProxy != "localhost,10.0.0.0/8" {
		t.Fatalf("KDE 绕过列表解析错误：%q", proxy.NoProxy)
	}
}

func TestParseKDEProxyPAC(t *testing.T) {
	proxy := parseKDEProxy(map[string]string{"ProxyType": "2"})
	if !proxy.PAC {
		t.Fatal("KDE ProxyType=2 应标记 PAC")
	}
}

func TestParseWindowsProxyServer(t *testing.T) {
	httpProxy, httpsProxy := parseWindowsProxyServer("127.0.0.1:7897")
	if httpProxy != "http://127.0.0.1:7897" || httpsProxy != "http://127.0.0.1:7897" {
		t.Fatalf("单地址应同时用于 HTTP/HTTPS：%q %q", httpProxy, httpsProxy)
	}
	httpProxy, httpsProxy = parseWindowsProxyServer("http=127.0.0.1:7897;https=127.0.0.1:7898;socks=127.0.0.1:1080")
	if httpProxy != "http://127.0.0.1:7897" || httpsProxy != "http://127.0.0.1:7898" {
		t.Fatalf("分协议地址解析错误：%q %q", httpProxy, httpsProxy)
	}
}

func TestParseWindowsProxyBypassAndPAC(t *testing.T) {
	proxy := parseWindowsProxy(true, "127.0.0.1:7897", "<local>;*.example.com;10.0.0.0/8", "")
	if proxy.NoProxy != ".example.com,10.0.0.0/8" {
		t.Fatalf("Windows 绕过列表转换错误：%q", proxy.NoProxy)
	}
	proxy = parseWindowsProxy(false, "127.0.0.1:7897", "", "http://wpad/wpad.dat")
	if !proxy.PAC || proxy.hasProxy() {
		t.Fatalf("ProxyEnable=0 时只应保留 PAC：%+v", proxy)
	}
}

func TestParseGSettingsList(t *testing.T) {
	items := parseGSettingsList(`['localhost', '127.0.0.1', '::1']`)
	if strings.Join(items, "|") != "localhost|127.0.0.1|::1" {
		t.Fatalf("列表解析错误：%v", items)
	}
	if got := parseGSettingsList("@as []"); got != nil {
		t.Fatalf("空列表应返回 nil：%v", got)
	}
}
