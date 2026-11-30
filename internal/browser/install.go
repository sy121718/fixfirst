package browser

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// HostName 是 nativeMessaging host 的固定名称，与扩展 connectNative 参数一致。
const HostName = "com.mygo_seo.browser"

// ExtensionID 是开发期固定的扩展 ID；上架时由发布清单替换。
//
//	manifest 只信任这一个 origin，其他扩展无法连接 host。
var ExtensionID = "goseobrowserbridge0000000000000"

// HostExecutable 是 host 可执行文件名。
const HostExecutable = "go_seo-browser-host"

// InstallOptions 描述 host manifest 的安装参数；HostPath 为空时使用当前可执行文件同目录。
type InstallOptions struct {
	GOOS      string // 为空时使用 runtime.GOOS，测试可显式指定目标平台
	HomeDir   string // 为空时使用 os.UserHomeDir
	ConfigDir string // 为空时使用 os.UserConfigDir
	HostPath  string
	Browsers  []string // 为空时安装到全部已知浏览器
}

// Manifest 是 Chrome nativeMessaging host 清单。
type Manifest struct {
	Name           string   `json:"name"`
	Description    string   `json:"description"`
	Path           string   `json:"path"`
	Type           string   `json:"type"`
	AllowedOrigins []string `json:"allowed_origins"`
}

var linuxBrowsers = []string{
	"google-chrome", "chromium", "microsoft-edge", "brave-browser", "vivaldi",
	"google-chrome-beta", "google-chrome-dev", "chromium-browser",
}

var macBrowsers = []string{
	"Google Chrome", "Microsoft Edge", "Brave Browser", "Vivaldi", "Arc",
}

var windowsBrowsers = []string{"Google\\Chrome", "Microsoft\\Edge"}

// KnownBrowsers 返回指定平台支持的浏览器目录名副本。
func KnownBrowsers(goos string) []string {
	var names []string
	switch goos {
	case "linux":
		names = linuxBrowsers
	case "darwin":
		names = macBrowsers
	case "windows":
		names = windowsBrowsers
	}
	return append([]string(nil), names...)
}

// manifestPaths 计算各平台 host manifest 的目标路径；不访问文件系统，便于测试。
func manifestPaths(opts InstallOptions) ([]string, error) {
	goos := opts.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	home := opts.HomeDir
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil {
			return nil, err
		}
	}
	config := opts.ConfigDir
	if config == "" {
		config = filepath.Join(home, ".config")
	}
	browsers := opts.Browsers
	if len(browsers) == 0 {
		browsers = KnownBrowsers(goos)
	}
	paths := make([]string, 0, len(browsers))
	switch goos {
	case "linux":
		for _, name := range browsers {
			paths = append(paths, filepath.Join(config, name, "NativeMessagingHosts", HostName+".json"))
		}
	case "darwin":
		base := filepath.Join(home, "Library", "Application Support")
		for _, name := range browsers {
			paths = append(paths, filepath.Join(base, name, "NativeMessagingHosts", HostName+".json"))
		}
	case "windows":
		// Windows 用注册表指向唯一 manifest 文件，与 exe 同目录。
		if opts.HostPath != "" {
			paths = append(paths, filepath.Join(filepath.Dir(opts.HostPath), HostName+".json"))
		} else {
			paths = append(paths, filepath.Join(home, HostName+".json"))
		}
	default:
		return nil, fmt.Errorf("不支持的浏览器桥平台: %s", goos)
	}
	return paths, nil
}

// newManifest 生成 manifest 内容；allowed_origins 固定唯一扩展 origin 且去重。
func newManifest(hostPath string) Manifest {
	origins := []string{"chrome-extension://" + ExtensionID + "/"}
	sort.Strings(origins)
	return Manifest{
		Name:           HostName,
		Description:    "go_seo 浏览器桥（仅转发，不解析页面内容）",
		Path:           hostPath,
		Type:           "stdio",
		AllowedOrigins: origins,
	}
}

// Install 写 host manifest；重复安装覆盖同一内容，Windows 同时写注册表键。
// 所有 manifest 文件权限 0600，父目录 0700。
func Install(opts InstallOptions) ([]string, error) {
	hostPath := opts.HostPath
	if hostPath == "" {
		exe, err := os.Executable()
		if err != nil {
			return nil, err
		}
		hostPath = filepath.Join(filepath.Dir(exe), HostExecutable)
	}
	paths, err := manifestPaths(opts)
	if err != nil {
		return nil, err
	}
	data, err := json.MarshalIndent(newManifest(hostPath), "", "  ")
	if err != nil {
		return nil, err
	}
	written := make([]string, 0, len(paths))
	for _, path := range paths {
		if err := writePrivateFile(path, data); err != nil {
			return written, err
		}
		written = append(written, path)
	}
	if opts.GOOS == "windows" || (opts.GOOS == "" && runtime.GOOS == "windows") {
		if err := writeRegistry(written); err != nil {
			return written, err
		}
	}
	return written, nil
}

// Uninstall 删除 host manifest 与 Windows 注册表键；文件不存在时视为成功。
func Uninstall(opts InstallOptions) error {
	paths, err := manifestPaths(opts)
	if err != nil {
		return err
	}
	for _, path := range paths {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if opts.GOOS == "windows" || (opts.GOOS == "" && runtime.GOOS == "windows") {
		return removeRegistry()
	}
	return nil
}

func writePrivateFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".host-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// SandboxWarning 检测 Snap/Flatpak 浏览器；沙箱浏览器无法启动沙箱外的 host。
func SandboxWarning(browser string) string {
	name := strings.ToLower(browser)
	if strings.Contains(name, "snap") || strings.Contains(name, "flatpak") {
		return "沙箱浏览器无法启动 go_seo host，请改用 deb/rpm 版 Chrome/Chromium"
	}
	return ""
}
