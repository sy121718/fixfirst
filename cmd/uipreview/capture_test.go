package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-seo/cmd/uipreview/previewenv"
	"mygo-seo/internal/localdb"
	appui "mygo-seo/internal/ui"
)

func TestMain(m *testing.M) {
	code := m.Run()
	os.RemoveAll(previewenv.Home)
	os.Exit(code)
}

// 点击失败不能把上一个页面当成这一步的结果，已有图片也不能被覆盖。
func TestCaptureRefusesFalseSuccess(t *testing.T) {
	view := func(c *ui.Context) { ui.Text(c, "列表") }
	dir := t.TempDir()
	p := newPreview(dir, view)
	p.click("不存在的按钮")
	p.shot("missing", "列表")
	if p.err == nil {
		t.Fatal("缺少按钮时必须报错")
	}
	if _, err := os.Stat(filepath.Join(dir, "preview-missing.png")); !os.IsNotExist(err) {
		t.Fatalf("失败后不应存在截图：%v", err)
	}
	path := filepath.Join(dir, "preview-existing.png")
	if err := os.WriteFile(path, []byte("保留"), 0600); err != nil {
		t.Fatal(err)
	}
	p = newPreview(dir, view)
	p.shot("existing", "列表")
	got, err := os.ReadFile(path)
	if p.err == nil || err != nil || string(got) != "保留" {
		t.Fatalf("已有图片未受保护：%v，%q，%v", p.err, got, err)
	}
}

// 即使调用方传来已有应用目录，早期失败和清理也只应涉及预览自己的配置。
func TestPreviewProtectsCallerHome(t *testing.T) {
	home, out := t.TempDir(), t.TempDir()
	t.Setenv("MYGO_SEO_HOME", home)
	t.Setenv("MYGO_SEO_PREVIEW_DIR", out)
	sentinel := filepath.Join(home, "ai-config.json")
	if err := os.WriteFile(sentinel, []byte("调用方文件"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "preview-knowledge.png"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := runPreview(); !errors.Is(err, os.ErrExist) {
		t.Fatalf("应在首次同名出图时报错：%v", err)
	}
	entries, err := os.ReadDir(home)
	if err != nil || len(entries) != 1 || entries[0].Name() != "ai-config.json" {
		t.Fatalf("调用方目录被修改：%v，%v", entries, err)
	}
	if data, err := os.ReadFile(sentinel); err != nil || string(data) != "调用方文件" {
		t.Fatalf("调用方配置被修改：%q，%v", data, err)
	}
}

func TestPreviewRejectsUnrelatedImportDirectory(t *testing.T) {
	d := &previewDocuments{dir: t.TempDir()}
	if _, err := d.ImportDirectory(context.Background(), "demo", "kb", t.TempDir(), "reference"); err == nil {
		t.Fatal("预览不得读取示例目录以外的文件")
	}
}

// 同一演示库提供明细与团队历史；换范围不能借用快照，回看也不需要给窗口模型。
func TestWorkspacePreviewReplay(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MYGO_SEO_HOME", home)
	db, err := localdb.Open(filepath.Join(home, "preview.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	runID, err := seedWorkspace(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	deps := previewDeps(db, nil)
	if deps.OpenWorkspaceDB == nil || deps.TeamModel != nil || deps.TeamProfiles != nil {
		t.Fatal("窗口必须能回看历史，不接入模型配置或客户端")
	}
	if opened, err := deps.OpenWorkspaceDB(); err != nil || opened != db {
		t.Fatal("窗口必须复用本次演示数据库")
	}
	for _, other := range []appui.Site{{WorkspaceID: 2, Key: previewSiteKey}, {WorkspaceID: 1, Key: "https://demo-b.example/"}} {
		if _, found, err := deps.DetailSearch.Cached(t.Context(), other, 28, "page", "", ""); err != nil || found {
			t.Fatalf("不应跨工作区或站点读取页面：%+v，found=%t，%v", other, found, err)
		}
	}
	p := newPreview(t.TempDir(), appui.NewShell(deps).Render)
	p.wait("点击次数")
	singleSitePreviews(p)
	teamPreviews(p, runID)
	if p.err != nil {
		t.Fatal(p.err)
	}
}

// 不指定目录时，每次运行必须有自己的空目录。
func TestPreviewDirectoryIsUnique(t *testing.T) {
	var prev string
	for range 2 {
		dir, err := previewDirectory("")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.RemoveAll(dir) })
		if dir == prev || dir == os.TempDir() {
			t.Fatalf("复用了输出目录 %s", dir)
		}
		prev = dir
	}
}
