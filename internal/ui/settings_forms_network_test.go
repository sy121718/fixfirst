package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mygo-seo/internal/netproxy"
)

func TestNetworkSettingsDefaultsEnabledAndSavesManualProxy(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MYGO_SEO_HOME", root)
	t.Cleanup(func() {
		_, _ = netproxy.Configure(netproxy.Config{Enabled: false})
	})
	s := NewShell(Deps{})
	tt := settingsTester(s, renderSettingsNetwork)
	texts := strings.Join(tt.Texts(), "\n")
	if !strings.Contains(texts, "网络代理") || !strings.Contains(texts, "已开启") || !strings.Contains(texts, "自动检测系统代理") {
		t.Fatalf("默认应启用自动检测，文本 %q", tt.Texts())
	}

	clickSettingsControl(t, tt, "配置网络代理")
	clickSettingsControl(t, tt, "手动代理")
	replaceSettingsField(t, tt, "代理地址", "http://127.0.0.1:7897")
	clickSettingsControl(t, tt, "保存代理设置")

	cfg, err := netproxy.Load()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Enabled || cfg.Mode != netproxy.ModeManual || cfg.URL != "http://127.0.0.1:7897" {
		t.Fatalf("保存结果错误：%+v", cfg)
	}
	if status := netproxy.Current(); status.Source != "manual" || status.Proxy != "http://127.0.0.1:7897" {
		t.Fatalf("保存后应立即生效：%+v", status)
	}
	info, err := os.Stat(filepath.Join(root, netproxy.FileName))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("network.json 权限应为 0600，得到 %o", info.Mode().Perm())
	}
}
