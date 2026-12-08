package ui

import (
	"path/filepath"
	"testing"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/dashboard"
	"mygo-seo/internal/datacache"
	"mygo-seo/internal/localcfg"
	"mygo-seo/internal/providers"
)

// TestLocalDataCacheReadRespectsInjectedStore 验证读路径不越过显式注入的 store：
// 注入库中存在概览、默认库目录根本不存在时，读取仍必须命中注入库。
func TestLocalDataCacheReadRespectsInjectedStore(t *testing.T) {
	// 默认库指向一个从未创建的目录：任何走 OpenReadOnlyDefault 的读取都会落到空库。
	t.Setenv("MYGO_SEO_HOME", filepath.Join(t.TempDir(), "absent-home"))

	db := detailTestDB(t)
	local := &LocalDataCache{store: datacache.New(db)}

	cfg, err := localcfg.Open()
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.SaveTokens(localcfg.Tokens{RefreshToken: "injected-store", Email: "injected@example.test"}); err != nil {
		t.Fatal(err)
	}
	grant := currentOverviewGrant()
	if grant == "" {
		t.Fatal("注入授权未生效")
	}

	key := "sc-domain:injected.test"
	overview := dashboard.Overview{
		Site:    dashboard.Site{WorkspaceID: 1, Key: key},
		GrantID: grant,
		Days:    7,
		Range:   providers.DateRange{StartDate: "2026-10-01", EndDate: "2026-10-07"},
		Search:  dashboard.SearchTotals{Clicks: 3, Impressions: 30, Position: 2, CTR: 0.1},
		Status:  contracts.StatusComplete,
	}
	if err := local.SaveOverview(key, overview.Days, overview); err != nil {
		t.Fatalf("写入注入库失败: %v", err)
	}

	got, _, ok, err := local.LoadOverview(key, overview.Days)
	if err != nil {
		t.Fatalf("读注入库失败: %v", err)
	}
	if !ok {
		t.Fatal("注入库里的概览未被读到：读路径越过了注入的 store")
	}
	if got.Site.Key != key {
		t.Fatalf("读到其它站点: %q", got.Site.Key)
	}
}
