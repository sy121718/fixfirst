package ui

import (
	"os"
	"path/filepath"
	"testing"

	"mygo-seo/internal/dashboard"
	"mygo-seo/internal/localcfg"
)

func TestBindingPersistsWithoutGoogleAndRejectsStaleMatches(t *testing.T) {
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	runner := &LiveOverviewRunner{}
	const key = "sc-domain:a.example"
	if err := runner.BindGA4(key, "properties/2"); err != nil {
		t.Fatal(err)
	}
	if err := saveGA4Binding(key, "properties/1", false); err != nil {
		t.Fatal(err)
	}
	cfg, err := localcfg.Open()
	if err != nil {
		t.Fatal(err)
	}
	read := func() string {
		t.Helper()
		var bindings map[string]string
		if err := cfg.Load("ga4-bindings.json", &bindings); err != nil {
			t.Fatal(err)
		}
		return bindings[key]
	}
	if read() != "properties/2" {
		t.Fatal("旧概览的自动匹配覆盖了手动绑定")
	}
	if err := runner.BindGA4(key, ""); err != nil {
		t.Fatal(err)
	}
	if err := saveGA4Binding(key, "properties/2", false); err != nil || read() != dashboard.BindingNone {
		t.Fatal("解绑后被旧回包重新绑定", err)
	}
}

func TestBindingDoesNotOverwriteUnreadableSettings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MYGO_SEO_HOME", home)
	path := filepath.Join(home, "ga4-bindings.json")
	for _, invalid := range []string{"{broken", "null"} {
		if err := os.WriteFile(path, []byte(invalid), 0600); err != nil {
			t.Fatal(err)
		}
		if err := (&LiveOverviewRunner{}).BindGA4("a", "properties/3"); err == nil {
			t.Fatal("原配置无法读取时，不能报告保存成功")
		}
		bytes, err := os.ReadFile(path)
		if err != nil || string(bytes) != invalid {
			t.Fatal("失败后原配置未保留", err)
		}
	}
}
