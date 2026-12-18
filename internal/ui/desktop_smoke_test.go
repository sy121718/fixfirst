package ui

import (
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/articlelib"
	"mygo-seo/internal/localcfg"
	"mygo-seo/internal/localdb"
)

func copyFile(t *testing.T, src, dst string) {
	t.Helper()
	in, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
}

// TestDesktopAllPanelsWalkthroughSmoke 模拟真实桌面端逐个进入全部 16 个页面及关键子标签，
// 验证旧库/新库在只读池与写池下均不出现缺表、缺列、SQL 错误或未初始化报错。
func TestDesktopAllPanelsWalkthroughSmoke(t *testing.T) {
	home := t.TempDir()
	dbPath := filepath.Join(home, "mygo-seo.db")
	if realDB := os.Getenv("SMOKE_REAL_DB"); realDB != "" {
		copyFile(t, realDB, dbPath)
	}
	t.Setenv("MYGO_SEO_HOME", home)

	// 严格按桌面端真实顺序：先开只读池（模拟旧库首次启动），再开写池。
	readDB, err := localdb.OpenReadOnly(dbPath)
	if err != nil {
		t.Fatalf("旧库首次只读打开失败: %v", err)
	}
	defer readDB.Close()
	writeDB, err := localdb.Open(dbPath)
	if err != nil {
		t.Fatalf("打开写库失败: %v", err)
	}
	defer writeDB.Close()

	cfg := &localcfg.Store{Root: home}
	previewDir := filepath.Join(home, "cache")
	var lastPreview string

	s := NewDesktopShell(DesktopOptions{
		Deps: Deps{
			Articles:          articlelib.NewStore(writeDB),
			ArticleSecrets:    articlelib.NewFileSecretStore(cfg),
			ArticlePreviewDir: previewDir,
			OpenPreview: func(path string) error {
				lastPreview = path
				return nil
			},
			OpenWorkspaceDB:     func() (*sql.DB, error) { return writeDB, nil },
			OpenWorkspaceReadDB: func() (*sql.DB, error) { return readDB, nil },
		},
	})
	s.sites = []Site{{ID: 1, WorkspaceID: 1, Key: "https://uaevape.store/", Label: "uaevape.store"}}
	s.currentSite = &s.sites[0]

	tt := ui.NewTester(func(c *ui.Context) {
		s.Render(c)
	}, 1280, 860)

	badTokens := []string{
		"SQL logic error",
		"no such table",
		"no such column",
		"尚未初始化",
		"表结构未初始化",
		"加载失败",
	}

	checkNoFatal := func(stage string) {
		t.Helper()
		for i := 0; i < 6; i++ {
			tt.Frame()
			time.Sleep(15 * time.Millisecond)
		}
		for _, tok := range badTokens {
			if tt.HasText(tok) {
				t.Errorf("页面 [%s] 出现异常文本 %q", stage, tok)
			}
		}
	}

	panels := []string{
		PanelOverview,
		PanelSites,
		PanelSiteDetail,
		PanelAI,
		PanelAutomation,
		PanelAlerts,
		PanelRankings,
		PanelTasks,
		PanelReports,
		PanelContent,
		PanelSkills,
		PanelKnowledge,
		PanelTools,
		PanelCapabilities,
		PanelApprovals,
		PanelSettings,
	}

	for _, panel := range panels {
		s.NavTo(panel)
		checkNoFatal(panel)
	}

	// 1. 深度操作「知识库」全部 4 个子标签
	s.NavTo(PanelKnowledge)
	checkNoFatal("knowledge/default")
	for _, tab := range []string{"文档资料", "知识问答", "知识 Wiki", "记忆笔记"} {
		_ = tt.Click(tab)
		checkNoFatal("knowledge/" + tab)
	}

	// 2. 深度操作「内容 / GEO」本地文章库：新建 -> 保存 -> 沙盒预览 -> 切换 GEO 标签
	s.NavTo(PanelContent)
	checkNoFatal("content/library")
	if err := tt.Click("新建文章"); err != nil {
		t.Fatalf("未找到新建文章按钮: %v", err)
	}
	checkNoFatal("content/library/created")
	if err := tt.Click("保存文章"); err != nil {
		t.Fatalf("未找到保存文章按钮: %v", err)
	}
	checkNoFatal("content/library/saved")
	if err := tt.Click("沙盒 HTML 预览"); err != nil {
		t.Fatalf("未找到沙盒 HTML 预览按钮: %v", err)
	}
	checkNoFatal("content/library/preview")
	if lastPreview == "" || !strings.HasSuffix(lastPreview, ".html") {
		t.Fatalf("沙盒预览未生成有效 HTML 文件: %q", lastPreview)
	}
	_ = tt.Click("站点内容 / GEO")
	checkNoFatal("content/geo")
}
