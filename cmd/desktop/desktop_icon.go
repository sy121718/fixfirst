package main

import (
	"bytes"
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// 由侧栏同款品牌标记导出，供桌面窗口和启动器共用。
//
//go:embed fixfirst-icon.png
var desktopIcon []byte

const desktopEntryOwner = "X-FixFirst-Managed=true"

// registerDesktopIcon 让 Wayland 合成器按窗口应用标识找到品牌图标。
func registerDesktopIcon() error {
	if runtime.GOOS != "linux" || (os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "") {
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	dataHome := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(dataHome) {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		dataHome = filepath.Join(home, ".local", "share")
	}
	return registerDesktopEntry(dataHome, exe)
}

func registerDesktopEntry(dataHome, exe string) error {
	// GTK 使用可执行文件名作为应用标识；开发时的临时二进制不注册。
	appID := filepath.Base(exe)
	if appID != "fixfirst-desktop" && appID != "mygo-seo-desktop" {
		return nil
	}
	entry := filepath.Join(dataHome, "applications", appID+".desktop")
	old, err := os.ReadFile(entry)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err == nil && !bytes.Contains(old, []byte("\n"+desktopEntryOwner+"\n")) {
		return nil
	}
	icon := filepath.Join(dataHome, "fixfirst", "desktop-icon.png")
	// Exec 先按参数语法转义，再按桌面条目的字符串语法转义。
	value := strings.NewReplacer(`\`, `\\`, "\n", `\n`, "\r", `\r`, "\t", `\t`)
	arg := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "`", "\\`", "$", `\$`, "%", "%%")
	content := fmt.Sprintf("[Desktop Entry]\nType=Application\nName=FixFirst\nExec=\"%s\"\nIcon=%s\nStartupWMClass=%s\nTerminal=false\nCategories=Utility;\n%s\n",
		value.Replace(arg.Replace(exe)), value.Replace(icon), appID, desktopEntryOwner)
	if err := writeDesktopAsset(icon, desktopIcon); err != nil {
		return err
	}
	if string(old) == content {
		return nil
	}
	return writeDesktopAsset(entry, []byte(content))
}

// writeDesktopAsset 原子更新应用自己的资源，避免桌面环境读到半写入的文件。
func writeDesktopAsset(path string, data []byte) error {
	if current, err := os.ReadFile(path); err == nil && bytes.Equal(current, data) {
		return nil
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".fixfirst-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, writeErr := tmp.Write(data)
	closeErr := tmp.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), path)
}
