package netproxy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mygo-seo/internal/localcfg"
)

func TestLoadDefaultsToEnabledAuto(t *testing.T) {
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Enabled || cfg.Mode != ModeAuto {
		t.Fatalf("默认配置应启用自动检测，得到 %+v", cfg)
	}
}

func TestLoadKeepsExplicitDisabled(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MYGO_SEO_HOME", root)
	raw := `{"enabled":false,"mode":"manual","url":"http://127.0.0.1:7897"}`
	if err := os.WriteFile(filepath.Join(root, FileName), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Enabled || cfg.Mode != ModeManual || cfg.URL != "http://127.0.0.1:7897" {
		t.Fatalf("显式关闭应被保留，得到 %+v", cfg)
	}
}

func TestSaveRoundTripManualProxy(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MYGO_SEO_HOME", root)
	want := Config{Enabled: true, Mode: ModeManual, URL: "http://127.0.0.1:7897", Bypass: "*.example.com"}
	if err := Save(want); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(root, FileName))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("network.json 权限应为 0600，得到 %o", info.Mode().Perm())
	}
	got, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("读取结果不一致：%+v != %+v", got, want)
	}
}

func TestValidateManualProxyDoesNotEchoCredentials(t *testing.T) {
	valid := Config{Enabled: true, Mode: ModeManual, URL: "http://user:secret@127.0.0.1:7897"}
	if err := valid.Validate(); err != nil {
		t.Fatalf("有效代理被拒绝：%v", err)
	}
	for _, raw := range []string{"", "127.0.0.1:7897", "ftp://user:secret@host:21", "http://host:8080/path"} {
		cfg := Config{Enabled: true, Mode: ModeManual, URL: raw}
		err := cfg.Validate()
		if err == nil {
			t.Fatalf("应拒绝无效代理 %q", raw)
		}
		if strings.Contains(err.Error(), "secret") {
			t.Fatal("错误信息不应回显凭据")
		}
	}
}

func TestSaveDisabledAllowsEmptyURL(t *testing.T) {
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	if err := Save(Config{Enabled: false, Mode: ModeManual}); err != nil {
		t.Fatalf("关闭代理时不应要求地址：%v", err)
	}
	store, err := localcfg.Open()
	if err != nil {
		t.Fatal(err)
	}
	var cfg Config
	if err := store.Load(FileName, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Enabled {
		t.Fatal("关闭状态未写入")
	}
}
