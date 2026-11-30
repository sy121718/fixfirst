//go:build !windows

package browser

// writeRegistry 在非 Windows 平台为空操作；manifest 直接写在浏览器配置目录。
func writeRegistry(paths []string) error { return nil }

// removeRegistry 在非 Windows 平台为空操作。
func removeRegistry() error { return nil }
