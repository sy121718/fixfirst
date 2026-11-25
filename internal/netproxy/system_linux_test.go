//go:build linux

package netproxy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGNOMEDetectionInvokesGSettingsWithSchemaAndKey(t *testing.T) {
	dir := t.TempDir()
	script := `#!/bin/sh
if [ "$1" != "get" ]; then
  exit 2
fi
case "$2 $3" in
  "org.gnome.system.proxy mode") echo "'manual'" ;;
  "org.gnome.system.proxy.http host") echo "'127.0.0.1'" ;;
  "org.gnome.system.proxy.http port") echo "7897" ;;
  "org.gnome.system.proxy.https host") echo "'127.0.0.1'" ;;
  "org.gnome.system.proxy.https port") echo "7897" ;;
  "org.gnome.system.proxy.socks host") echo "''" ;;
  "org.gnome.system.proxy.socks port") echo "0" ;;
  "org.gnome.system.proxy ignore-hosts") echo "['localhost', '::1']" ;;
  *) exit 3 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "gsettings"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	proxy := gnomeSystemProxy()
	if proxy.HTTPProxy != "http://127.0.0.1:7897" || proxy.HTTPSProxy != "http://127.0.0.1:7897" {
		t.Fatalf("GNOME 检测调用参数不正确：%+v", proxy)
	}
	if proxy.NoProxy != "localhost,::1" {
		t.Fatalf("GNOME 绕过列表错误：%q", proxy.NoProxy)
	}
}

func TestKDEDetectionReadsKioslaverc(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	content := `[Proxy Settings]
ProxyType=1
httpProxy=http://127.0.0.1 7897
httpsProxy=http://127.0.0.1:7897
socksProxy=
NoProxyFor=localhost,10.0.0.0/8
`
	if err := os.WriteFile(filepath.Join(dir, "kioslaverc"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	proxy := kdeSystemProxy()
	if proxy.HTTPProxy != "http://127.0.0.1:7897" || proxy.HTTPSProxy != "http://127.0.0.1:7897" {
		t.Fatalf("KDE 检测错误：%+v", proxy)
	}
	if !strings.Contains(proxy.NoProxy, "10.0.0.0/8") {
		t.Fatalf("KDE 绕过列表错误：%q", proxy.NoProxy)
	}
}
