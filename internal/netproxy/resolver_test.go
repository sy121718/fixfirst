package netproxy

import (
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
)

func clearProxyEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy",
		"NO_PROXY", "no_proxy", "REQUEST_METHOD",
	} {
		t.Setenv(key, "")
	}
}

func stubSystem(t *testing.T, system SystemProxy) {
	t.Helper()
	previous := detectSystemProxy
	detectSystemProxy = func() SystemProxy { return system }
	t.Cleanup(func() {
		detectSystemProxy = previous
		current.Store(nil)
	})
}

func testURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func proxyFor(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := Proxy(&http.Request{URL: testURL(t, raw)})
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestConfigureManualProxyAndLoopbackBypass(t *testing.T) {
	clearProxyEnv(t)
	stubSystem(t, SystemProxy{})
	status, err := Configure(Config{Enabled: true, Mode: ModeManual, URL: "http://127.0.0.1:7897"})
	if err != nil {
		t.Fatal(err)
	}
	if status.Source != "manual" || status.Proxy != "http://127.0.0.1:7897" {
		t.Fatalf("手动代理状态错误：%+v", status)
	}
	got := proxyFor(t, "https://example.com/path")
	if got == nil || got.Host != "127.0.0.1:7897" {
		t.Fatalf("未使用手动代理：%v", got)
	}
	for _, raw := range []string{
		"http://localhost:11434/v1",
		"http://127.0.0.1:8080/",
		"http://[::1]:8080/",
		"http://api.localhost/",
	} {
		if got := proxyFor(t, raw); got != nil {
			t.Fatalf("%s 应始终直连，得到 %v", raw, got)
		}
	}
}

func TestConfigureAutoPrefersSystemProxy(t *testing.T) {
	clearProxyEnv(t)
	t.Setenv("HTTPS_PROXY", "http://env.proxy:8080")
	stubSystem(t, SystemProxy{
		HTTPProxy:  "http://system.proxy:7890",
		HTTPSProxy: "http://system.proxy:7890",
		NoProxy:    "corp.example",
		Name:       "GNOME 系统设置",
	})
	status, err := Configure(Config{Enabled: true, Mode: ModeAuto})
	if err != nil {
		t.Fatal(err)
	}
	if status.Source != "system" || status.Proxy != "http://system.proxy:7890" {
		t.Fatalf("应优先使用系统代理：%+v", status)
	}
	if got := proxyFor(t, "https://example.com/"); got == nil || got.Host != "system.proxy:7890" {
		t.Fatalf("未使用系统代理：%v", got)
	}
	if got := proxyFor(t, "https://a.corp.example/"); got != nil {
		t.Fatalf("系统绕过列表未生效：%v", got)
	}
}

func TestConfigureAutoFallsBackToEnvironment(t *testing.T) {
	clearProxyEnv(t)
	t.Setenv("HTTPS_PROXY", "http://env.proxy:8080")
	t.Setenv("NO_PROXY", "internal.example")
	stubSystem(t, SystemProxy{})
	status, err := Configure(Config{Enabled: true, Mode: ModeAuto})
	if err != nil {
		t.Fatal(err)
	}
	if status.Source != "environment" || status.Proxy != "http://env.proxy:8080" {
		t.Fatalf("应回退环境变量：%+v", status)
	}
	if got := proxyFor(t, "https://example.com/"); got == nil || got.Host != "env.proxy:8080" {
		t.Fatalf("未使用环境变量代理：%v", got)
	}
	if got := proxyFor(t, "https://api.internal.example/"); got != nil {
		t.Fatalf("NO_PROXY 未生效：%v", got)
	}
}

func TestConfigureDisabledIgnoresEnvironment(t *testing.T) {
	clearProxyEnv(t)
	t.Setenv("HTTPS_PROXY", "http://env.proxy:8080")
	stubSystem(t, SystemProxy{})
	status, err := Configure(Config{Enabled: false, Mode: ModeAuto})
	if err != nil {
		t.Fatal(err)
	}
	if status.Source != "disabled" {
		t.Fatalf("关闭状态错误：%+v", status)
	}
	if got := proxyFor(t, "https://example.com/"); got != nil {
		t.Fatalf("关闭代理后不应再使用环境变量：%v", got)
	}
}

func TestConfigureAutoPACNote(t *testing.T) {
	clearProxyEnv(t)
	t.Setenv("HTTPS_PROXY", "http://env.proxy:8080")
	stubSystem(t, SystemProxy{PAC: true, Name: "Windows 系统设置"})
	status, err := Configure(Config{Enabled: true, Mode: ModeAuto})
	if err != nil {
		t.Fatal(err)
	}
	if status.Source != "environment" || !strings.Contains(status.Note, "PAC") {
		t.Fatalf("PAC 应回退环境变量并提示：%+v", status)
	}
}

func TestConfigureManualBypassAndRedaction(t *testing.T) {
	clearProxyEnv(t)
	stubSystem(t, SystemProxy{})
	status, err := Configure(Config{
		Enabled: true, Mode: ModeManual,
		URL: "http://user:secret-password@proxy.example:8080", Bypass: "corp.example",
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(status.Proxy, "secret-password") || !strings.Contains(status.Proxy, "redacted@") {
		t.Fatalf("状态必须隐藏代理凭据：%q", status.Proxy)
	}
	if got := proxyFor(t, "https://a.corp.example/"); got != nil {
		t.Fatalf("自定义绕过未生效：%v", got)
	}
}

func TestConfigureInvalidManualKeepsPreviousState(t *testing.T) {
	clearProxyEnv(t)
	stubSystem(t, SystemProxy{})
	if _, err := Configure(Config{Enabled: true, Mode: ModeManual, URL: "http://127.0.0.1:7897"}); err != nil {
		t.Fatal(err)
	}
	before := Current()
	if _, err := Configure(Config{Enabled: true, Mode: ModeManual, URL: "ftp://host:21"}); err == nil {
		t.Fatal("无效代理应返回错误")
	}
	if after := Current(); after != before {
		t.Fatalf("无效配置不应改变当前状态：%+v != %+v", after, before)
	}
}

func TestBootstrapInstallsProxyInDefaultTransport(t *testing.T) {
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	previousTransport := http.DefaultTransport
	previousDetect := detectSystemProxy
	installOnce = sync.Once{}
	detectSystemProxy = func() SystemProxy {
		return SystemProxy{
			HTTPProxy: "http://127.0.0.1:7897", HTTPSProxy: "http://127.0.0.1:7897",
			Name: "测试系统设置",
		}
	}
	t.Cleanup(func() {
		http.DefaultTransport = previousTransport
		detectSystemProxy = previousDetect
		installOnce = sync.Once{}
		current.Store(nil)
	})
	status := Bootstrap()
	if status.Source != "system" {
		t.Fatalf("Bootstrap 未使用系统代理：%+v", status)
	}
	transport, ok := http.DefaultTransport.(*http.Transport)
	if !ok || transport.Proxy == nil {
		t.Fatal("默认 Transport 未安装代理选择函数")
	}
	req, err := http.NewRequest(http.MethodGet, "https://example.com/", nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := transport.Proxy(req)
	if err != nil || got == nil || got.Host != "127.0.0.1:7897" {
		t.Fatalf("默认 Transport 未使用系统代理：%v %v", got, err)
	}
}

func TestIsLoopbackHost(t *testing.T) {
	for _, host := range []string{"localhost", "LOCALHOST.", "api.localhost", "127.0.0.1", "127.1.2.3", "::1"} {
		if !isLoopbackHost(host) {
			t.Fatalf("%s 应识别为回环地址", host)
		}
	}
	for _, host := range []string{"example.com", "192.168.1.1", "10.0.0.1"} {
		if isLoopbackHost(host) {
			t.Fatalf("%s 不应识别为回环地址", host)
		}
	}
}
