package browser

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestManifestPathsLinux(t *testing.T) {
	home := t.TempDir()
	config := filepath.Join(home, ".config")
	paths, err := manifestPaths(InstallOptions{
		GOOS: "linux", HomeDir: home, ConfigDir: config, Browsers: []string{"google-chrome", "chromium"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 2 {
		t.Fatalf("路径数 = %d", len(paths))
	}
	want := filepath.Join(config, "google-chrome", "NativeMessagingHosts", HostName+".json")
	if paths[0] != want {
		t.Fatalf("Linux 路径 = %s，期望 %s", paths[0], want)
	}
}

func TestManifestPathsMac(t *testing.T) {
	home := t.TempDir()
	paths, err := manifestPaths(InstallOptions{
		GOOS: "darwin", HomeDir: home, Browsers: []string{"Google Chrome"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(home, "Library", "Application Support", "Google Chrome", "NativeMessagingHosts", HostName+".json")
	if paths[0] != want {
		t.Fatalf("macOS 路径 = %s，期望 %s", paths[0], want)
	}
}

func TestManifestPathsWindows(t *testing.T) {
	home := t.TempDir()
	exe := filepath.Join(home, "bin", HostExecutable+".exe")
	paths, err := manifestPaths(InstallOptions{GOOS: "windows", HomeDir: home, HostPath: exe})
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(home, "bin", HostName+".json")
	if paths[0] != want {
		t.Fatalf("Windows 路径 = %s，期望 %s", paths[0], want)
	}
}

func TestManifestContent(t *testing.T) {
	manifest := newManifest("/opt/go_seo/" + HostExecutable)
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	var got Manifest
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.Name != HostName || got.Type != "stdio" || got.Path == "" {
		t.Fatalf("manifest 字段错误: %+v", got)
	}
	if len(got.AllowedOrigins) != 1 ||
		!strings.HasPrefix(got.AllowedOrigins[0], "chrome-extension://") ||
		!strings.HasSuffix(got.AllowedOrigins[0], "/") {
		t.Fatalf("allowed_origins 必须唯一且格式正确: %v", got.AllowedOrigins)
	}
}

func TestInstallFilePermissionsAndUninstallIdempotent(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 注册表测试需管理员权限，跳过")
	}
	home := t.TempDir()
	opts := InstallOptions{
		GOOS: runtime.GOOS, HomeDir: home, ConfigDir: filepath.Join(home, ".config"),
		HostPath: filepath.Join(home, HostExecutable), Browsers: []string{"google-chrome"},
	}
	paths, err := Install(opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 1 {
		t.Fatalf("安装路径数 = %d", len(paths))
	}
	info, err := os.Stat(paths[0])
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("manifest 权限 = %o，期望 600", info.Mode().Perm())
	}
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if err := Uninstall(opts); err != nil {
		t.Fatalf("重复卸载应幂等，得到 %v", err)
	}
	if _, err := os.Stat(paths[0]); !os.IsNotExist(err) {
		t.Fatal("卸载后文件仍存在")
	}
}

func TestInstallUnknownPlatform(t *testing.T) {
	if _, err := manifestPaths(InstallOptions{GOOS: "plan9", HomeDir: t.TempDir()}); err == nil {
		t.Fatal("未知平台必须报错")
	}
}

func TestSandboxWarning(t *testing.T) {
	if SandboxWarning("google-chrome") != "" {
		t.Fatal("普通浏览器不应有沙箱提示")
	}
	if SandboxWarning("chromium-snap") == "" {
		t.Fatal("Snap 浏览器必须提示")
	}
}
