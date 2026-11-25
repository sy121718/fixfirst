//go:build linux

package netproxy

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// detectSystem 优先读取 GNOME 手动代理，其次 KDE 手动代理，最后返回 PAC 状态。
func detectSystem() SystemProxy {
	gnome := gnomeSystemProxy()
	if gnome.hasProxy() {
		return gnome
	}
	kde := kdeSystemProxy()
	if kde.hasProxy() {
		return kde
	}
	if gnome.PAC {
		return gnome
	}
	if kde.PAC {
		return kde
	}
	return SystemProxy{}
}

func gnomeSystemProxy() SystemProxy {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	get := func(schema, key string) string {
		out, err := exec.CommandContext(ctx, "gsettings", "get", schema, key).Output()
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(out))
	}
	return parseGNOMEProxy(
		get("org.gnome.system.proxy", "mode"),
		get("org.gnome.system.proxy.http", "host"), parseGSettingsInt(get("org.gnome.system.proxy.http", "port")),
		get("org.gnome.system.proxy.https", "host"), parseGSettingsInt(get("org.gnome.system.proxy.https", "port")),
		get("org.gnome.system.proxy.socks", "host"), parseGSettingsInt(get("org.gnome.system.proxy.socks", "port")),
		get("org.gnome.system.proxy", "ignore-hosts"),
	)
}

func kdeSystemProxy() SystemProxy {
	dir, err := os.UserConfigDir()
	if err != nil {
		return SystemProxy{}
	}
	data, err := os.ReadFile(filepath.Join(dir, "kioslaverc"))
	if err != nil {
		return SystemProxy{}
	}
	return parseKDEProxy(parseKDEINI(data))
}

func parseKDEINI(data []byte) map[string]string {
	values := map[string]string{}
	section := ""
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.TrimSpace(line[1 : len(line)-1])
			continue
		}
		if section != "Proxy Settings" {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		values[strings.TrimSpace(key)] = strings.TrimSpace(value)
	}
	return values
}
