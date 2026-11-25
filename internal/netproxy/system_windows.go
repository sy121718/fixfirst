//go:build windows

package netproxy

import "golang.org/x/sys/windows/registry"

// detectSystem 读取当前用户的 Internet 代理设置。
func detectSystem() SystemProxy {
	key, err := registry.OpenKey(registry.CURRENT_USER,
		`Software\Microsoft\Windows\CurrentVersion\Internet Settings`, registry.QUERY_VALUE)
	if err != nil {
		return SystemProxy{}
	}
	defer key.Close()
	enable, _, _ := key.GetIntegerValue("ProxyEnable")
	server, _, _ := key.GetStringValue("ProxyServer")
	override, _, _ := key.GetStringValue("ProxyOverride")
	autoConfig, _, _ := key.GetStringValue("AutoConfigURL")
	return parseWindowsProxy(enable != 0, server, override, autoConfig)
}
