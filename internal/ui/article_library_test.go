package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/articlelib"
	"mygo-seo/internal/localcfg"
	"mygo-seo/internal/localdb"
)

func TestArticleLibraryPanelOfflinePreviewSlotsAndChannels(t *testing.T) {
	tmp := t.TempDir()
	db, err := localdb.Open(filepath.Join(tmp, "ui.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := articlelib.NewStore(db)
	secrets := articlelib.NewFileSecretStore(&localcfg.Store{Root: tmp})
	previewDir := filepath.Join(tmp, "cache")

	var openedPreview string
	s := NewShell(Deps{
		Articles:          store,
		ArticleSecrets:    secrets,
		ArticlePreviewDir: previewDir,
		OpenPreview: func(path string) error {
			openedPreview = path
			return nil
		},
	})
	// 1. 无站点 / 无 Google 授权时，文章库仍可独立工作
	a, err := store.CreateArticle(t.Context(), articlelib.Article{
		WorkspaceID: 1,
		Title:       "离线文章测试",
		Slug:        "offline-test",
		Format:      "technical_explainer",
		BodyHTML:    `<p>正文</p><!-- IMAGE_SLOT: id="slot-1" subject="USB-C port" caption="USB-C" -->`,
	})
	if err != nil {
		t.Fatal(err)
	}
	s.articles.selectedID = a.ID

	tt := ui.NewTester(func(c *ui.Context) {
		renderContentCenter(c, s)
	}, 900, 900)
	tt.Frame()

	if !tt.HasText("工作区文章库") || !tt.HasText("离线文章测试") {
		t.Fatal("未渲染工作区文章库与文章列表")
	}
	if !tt.HasText("待补图槽位（IMAGE_SLOT）") {
		t.Fatal("未渲染 IMAGE_SLOT 待补图面板")
	}

	// 2. 点击“沙盒 HTML 预览”验证 0700 目录与 CSP 禁 JS
	if err := tt.Click("沙盒 HTML 预览"); err != nil {
		t.Fatalf("未找到沙盒 HTML 预览按钮: %v", err)
	}
	tt.Frame()
	if openedPreview == "" {
		t.Fatal("未生成沙盒预览文件")
	}
	raw, err := os.ReadFile(openedPreview)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "default-src 'none'") {
		t.Fatalf("预览文件缺少严格 CSP: %s", string(raw))
	}
	info, err := os.Stat(filepath.Dir(openedPreview))
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("预览目录权限非 0700: %v", info.Mode().Perm())
	}

	// 3. 选择站点后，验证固定选项（WordPress）+ 自定义兜底（custom_http）且凭据只写不回显
	s.sites = []Site{{ID: 1, WorkspaceID: 1, Key: "https://site-a.example/"}}
	s.currentSite = &s.sites[0]
	if err := secrets.Put("ch-secret-wordpress-https://site-a.example/", "never-echo-this-secret"); err != nil {
		t.Fatal(err)
	}
	_, err = store.SaveChannel(t.Context(), articlelib.Channel{
		SiteKey:       "https://site-a.example/",
		Kind:          "wordpress",
		Name:          "主站 WP",
		ConfigJSON:    `{"base_url":"https://site-a.example/"}`,
		CredentialRef: "ch-secret-wordpress-https://site-a.example/",
		Enabled:       true,
	})
	if err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("WordPress（内置固定渠道）") || !tt.HasText("自定义 HTTP 渠道（兜底）") {
		t.Fatal("未按注册表渲染固定选项与自定义渠道")
	}
	if !tt.HasText("已配置凭据") || tt.HasText("never-echo-this-secret") {
		t.Fatal("凭据状态显示异常或回显了明文凭据")
	}
}
