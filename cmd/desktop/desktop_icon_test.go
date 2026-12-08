package main

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRegisterDesktopEntryMatchesWindowID(t *testing.T) {
	home := t.TempDir()
	for _, id := range []string{"fixfirst-desktop", "mygo-seo-desktop"} {
		exe := filepath.Join(home, "带空格的目录 FixFirst", id)
		if err := registerDesktopEntry(home, exe); err != nil {
			t.Fatal(err)
		}
		entry, err := os.ReadFile(filepath.Join(home, "applications", id+".desktop"))
		if err != nil {
			t.Fatal(err)
		}
		for _, expected := range []string{"Name=FixFirst", `Exec="` + exe + `"`, "StartupWMClass=" + id, "Icon=" + filepath.Join(home, "fixfirst", "desktop-icon.png")} {
			if !strings.Contains(string(entry), expected+"\n") {
				t.Errorf("桌面条目缺少 %q", expected)
			}
		}
	}
	icon, err := os.ReadFile(filepath.Join(home, "fixfirst", "desktop-icon.png"))
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.DecodeConfig(bytes.NewReader(icon))
	if err != nil || img.Width != 128 || img.Height != 128 || !bytes.Equal(icon, desktopIcon) {
		t.Fatalf("桌面图标不匹配：%+v, %v", img, err)
	}
}

func TestRegisterDesktopEntryRespectsExistingLauncher(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, "applications", "fixfirst-desktop.desktop")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	const custom = "[Desktop Entry]\nName=我的工作台\nIcon=custom-fixfirst\n"
	if err := os.WriteFile(path, []byte(custom), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := registerDesktopEntry(home, filepath.Join(home, "fixfirst-desktop")); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != custom {
		t.Fatalf("用户的桌面条目被改动：%q, %v", got, err)
	}
}

func TestRegisterDesktopEntryUpdatesMovedExecutable(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, "applications", "fixfirst-desktop.desktop")
	for _, folder := range []string{"old", "new"} {
		exe := filepath.Join(home, folder, "fixfirst-desktop")
		if err := registerDesktopEntry(home, exe); err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(path); err != nil || !strings.Contains(string(got), `Exec="`+exe+`"`) {
			t.Fatalf("桌面条目路径未更新到 %q：%q, %v", exe, got, err)
		}
	}
}
