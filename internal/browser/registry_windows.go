//go:build windows

package browser

import (
	"fmt"

	"golang.org/x/sys/windows/registry"
)

// registryKeys 是 Windows 上需要写入的 Chrome/Edge HKCU 注册表键路径。
var registryKeys = []string{
	`Software\Google\Chrome\NativeMessagingHosts\` + HostName,
	`Software\Microsoft\Edge\NativeMessagingHosts\` + HostName,
}

// writeRegistry 把 manifest 路径写入 Chrome/Edge 的 HKCU 注册表键。
func writeRegistry(paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	for _, key := range registryKeys {
		k, _, err := registry.CreateKey(registry.CURRENT_USER, key, registry.ALL_ACCESS)
		if err != nil {
			return fmt.Errorf("写入浏览器 host 注册表失败: %w", err)
		}
		err = k.SetStringValue("", paths[0])
		k.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// removeRegistry 删除 Chrome/Edge 的 host 注册表键；不存在时视为成功。
func removeRegistry() error {
	for _, key := range registryKeys {
		if err := registry.DeleteKey(registry.CURRENT_USER, key); err != nil && err != registry.ErrNotExist {
			return err
		}
	}
	return nil
}
