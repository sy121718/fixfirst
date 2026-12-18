package reports

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/localcfg"
	"mygo-seo/internal/providers"
)

func TestProductionSetupStatusAndSetupCheck(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MYGO_SEO_HOME", home)
	storeCfg, err := localcfg.Open()
	if err != nil {
		t.Fatal(err)
	}
	secretPath := filepath.Join(home, "google-client-secret")
	if err := os.WriteFile(secretPath, []byte("secret-value-not-logged"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := storeCfg.SaveSettings(localcfg.Settings{
		DefaultAccount: "seo@example.com",
		Auth: localcfg.AuthConfig{
			ClientID:      "client-123",
			CredentialRef: "file:" + secretPath,
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := storeCfg.SaveTokens(localcfg.Tokens{
		AccessToken:  "access-xyz",
		RefreshToken: "refresh-xyz",
		Scope:        "https://www.googleapis.com/auth/webmasters.readonly https://www.googleapis.com/auth/analytics.readonly",
	}); err != nil {
		t.Fatal(err)
	}
	if err := storeCfg.Save("ga4-bindings.json", map[string]string{
		"https://uaevape.store/": "properties/545055627",
	}); err != nil {
		t.Fatal(err)
	}

	svc := NewService(ProductionDepsFromEnv())
	res, err := svc.RunReport(
		context.Background(),
		contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 1},
		"setup-check",
		json.RawMessage(`{}`),
	)
	if err != nil {
		t.Fatalf("setup-check 失败: %v", err)
	}
	if res.Status != contracts.StatusComplete {
		t.Fatalf("期望 complete，得到 %s (%v)", res.Status, res.Warnings)
	}
	var report aiSetupReport
	if err := json.Unmarshal(res.Data, &report); err != nil {
		t.Fatal(err)
	}
	if !report.Findings.OK || !report.Findings.LoggedIn || !report.Findings.ConfigOK || !report.Findings.DefaultsOK {
		t.Fatalf("setup-check 结果不符合预期: %+v", report.Findings)
	}

	// 清空令牌后应返回 ok=false，而不是 dependency_missing。
	if err := storeCfg.ClearTokens(); err != nil {
		t.Fatal(err)
	}
	resMissing, err := svc.RunReport(
		context.Background(),
		contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 1},
		"setup-check",
		json.RawMessage(`{}`),
	)
	if err != nil {
		t.Fatalf("缺令牌时 setup-check 出错: %v", err)
	}
	if err := json.Unmarshal(resMissing.Data, &report); err != nil {
		t.Fatal(err)
	}
	if report.Findings.OK || report.Findings.LoggedIn {
		t.Fatalf("缺令牌时不应通过 setup-check: %+v", report.Findings)
	}
}

func TestProductionSitemapURLs(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			fmt.Fprintf(w, "User-agent: *\nSitemap: %s/sitemap_index.xml\n", srv.URL)
		case "/sitemap_index.xml":
			w.Header().Set("Content-Type", "application/xml")
			fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?>
<sitemapindex xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
  <sitemap><loc>%s/sitemap-posts.xml</loc></sitemap>
</sitemapindex>`, srv.URL)
		case "/sitemap-posts.xml":
			w.Header().Set("Content-Type", "application/xml")
			fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
  <url><loc>%s/</loc></url>
  <url><loc>%s/guide/</loc></url>
</urlset>`, srv.URL, srv.URL)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	fn := productionSitemapURLs()
	scope := contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 1}
	urls, err := fn(context.Background(), scope, srv.URL+"/")
	if err != nil {
		t.Fatalf("自动发现 sitemap 失败: %v", err)
	}
	if !slices.Contains(urls, srv.URL+"/") || !slices.Contains(urls, srv.URL+"/guide/") {
		t.Fatalf("sitemap URL 列表异常: %v", urls)
	}

	urlsExplicit, err := fn(context.Background(), scope, srv.URL+"/sitemap-posts.xml")
	if err != nil {
		t.Fatalf("显式 sitemap 读取失败: %v", err)
	}
	if len(urlsExplicit) != 2 {
		t.Fatalf("期望 2 条 URL，得到 %v", urlsExplicit)
	}
}

func TestIndexSnapshotStoreAndParseAndReport(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MYGO_SEO_HOME", home)
	storeCfg, err := localcfg.Open()
	if err != nil {
		t.Fatal(err)
	}

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/sitemap.xml" {
			fmt.Fprintf(w, `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9"><url><loc>%s/a</loc></url></urlset>`, srv.URL)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	siteURL := srv.URL + "/"
	scope := contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 1}
	svc := NewService(ProductionDepsFromEnv())

	// 1. 未导入快照时返回 empty（而非 dependency_missing），并保留 sitemapExposure。
	resEmpty, err := svc.RunReport(
		context.Background(),
		scope,
		"index-coverage",
		json.RawMessage(fmt.Sprintf(`{"site":%q}`, siteURL)),
	)
	if err != nil {
		t.Fatalf("未导入快照运行 index-coverage 出错: %v", err)
	}
	if resEmpty.Status != contracts.StatusEmpty {
		t.Fatalf("期望 empty，得到 %s (%v)", resEmpty.Status, resEmpty.Warnings)
	}
	var emptyReport aiIndexCoverageReport
	if err := json.Unmarshal(resEmpty.Data, &emptyReport); err != nil {
		t.Fatal(err)
	}
	if emptyReport.Findings.Exposure == nil || !emptyReport.Findings.Exposure.Available || emptyReport.Findings.Exposure.UniqueURLs != 1 {
		t.Fatalf("sitemapExposure 不符合预期: %+v", emptyReport.Findings.Exposure)
	}

	// 2. 构造 GSC 导出的 ZIP（带 UTF-8 BOM 与千分位逗号）。
	zipPath := filepath.Join(t.TempDir(), "gsc-page-indexing.zip")
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	fChart, _ := zw.Create("Chart.csv")
	_, _ = fChart.Write([]byte("\xEF\xBB\xBFDate,Not indexed,Indexed\n2026-12-08,15,\"1,020\"\n2026-12-09,\"1,200\",300\n"))
	fIssues, _ := zw.Create("Critical issues.csv")
	_, _ = fIssues.Write([]byte("Reason,Source,Validation,Trend,Pages\nExcluded by 'noindex' tag,Website,Not Started,,\"1,000\"\nNot found (404),Website,Not Started,,200\n"))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(zipPath, zipBuf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	parsedZip, err := ParseIndexSnapshotFile(zipPath)
	if err != nil {
		t.Fatalf("解析 ZIP 失败: %v", err)
	}
	if parsedZip.Indexed != 300 || parsedZip.NotIndexed != 1200 || parsedZip.Total != 1500 || parsedZip.ReportDate != "2026-12-09" {
		t.Fatalf("ZIP 汇总结果异常: %+v", parsedZip)
	}
	if parsedZip.Reasons["Not found (404)"] != 200 || parsedZip.Reasons["Excluded by 'noindex' tag"] != 1000 {
		t.Fatalf("ZIP 原因汇总异常: %+v", parsedZip.Reasons)
	}

	// 3. 测试独立 CSV 与 JSON 解析。
	csvPath := filepath.Join(t.TempDir(), "Chart.csv")
	if err := os.WriteFile(csvPath, []byte("日期,未编入索引,已编入索引\n2026-12-10,12,88\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	parsedCSV, err := ParseIndexSnapshotFile(csvPath)
	if err != nil || parsedCSV.Indexed != 88 || parsedCSV.NotIndexed != 12 || parsedCSV.ReportDate != "2026-12-10" {
		t.Fatalf("CSV 解析异常: snap=%+v err=%v", parsedCSV, err)
	}

	jsonPath := filepath.Join(t.TempDir(), "snap.json")
	if err := os.WriteFile(jsonPath, []byte(`{"indexed":45,"notIndexed":5,"reportDate":"2026-12-10","reasons":{"Soft 404":5}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	parsedJSON, err := ParseIndexSnapshotFile(jsonPath)
	if err != nil || parsedJSON.Total != 50 || parsedJSON.Reasons["Soft 404"] != 5 {
		t.Fatalf("JSON 解析异常: snap=%+v err=%v", parsedJSON, err)
	}

	// 4. 保存并验证 sc-domain 与 URL 前缀共享；运行报告验证守恒通过。
	if err := SaveIndexSnapshot(storeCfg, "https://uaevape.store/", parsedZip); err != nil {
		t.Fatal(err)
	}
	crossLoaded, err := LoadIndexSnapshot(storeCfg, "sc-domain:uaevape.store")
	if err != nil || !crossLoaded.Available || crossLoaded.Indexed != 300 {
		t.Fatalf("sc-domain 等价匹配失败: snap=%+v err=%v", crossLoaded, err)
	}

	if err := SaveIndexSnapshot(storeCfg, siteURL, parsedZip); err != nil {
		t.Fatal(err)
	}
	resOK, err := svc.RunReport(
		context.Background(),
		scope,
		"index-coverage",
		json.RawMessage(fmt.Sprintf(`{"site":%q}`, siteURL)),
	)
	if err != nil {
		t.Fatalf("导入后运行 index-coverage 出错: %v", err)
	}
	if resOK.Status != contracts.StatusComplete {
		t.Fatalf("期望 complete，得到 %s (warnings=%v)", resOK.Status, resOK.Warnings)
	}
	var okReport aiIndexCoverageReport
	if err := json.Unmarshal(resOK.Data, &okReport); err != nil {
		t.Fatal(err)
	}
	if okReport.Findings.Conservation == nil || !okReport.Findings.Conservation.Consistent {
		t.Fatalf("守恒校验未通过: %+v", okReport.Findings.Conservation)
	}
}

type mockGA4DatasetProvider struct {
	dataset providers.Dataset
}

func (m mockGA4DatasetProvider) Fetch(context.Context, contracts.Scope, json.RawMessage) (providers.Dataset, error) {
	return m.dataset, nil
}

func TestGA4AdapterMapsLandingPagePlusQueryString(t *testing.T) {
	adapter := ga4Adapter(mockGA4DatasetProvider{
		dataset: providers.Dataset{
			Status: contracts.StatusComplete,
			Rows: []providers.Row{{
				Keys:    []string{"2026-12-09", "chatgpt.com", "/blog/vape-guide/?utm_source=chatgpt.com"},
				Metrics: map[string]float64{"sessions": 12, "totalUsers": 10},
			}},
		},
	})
	out, err := adapter(context.Background(), contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 1}, GA4Query{
		Property:   "properties/545055627",
		StartDate:  "2026-12-01",
		EndDate:    "2026-12-09",
		Dimensions: []string{"date", "sessionSource", "landingPagePlusQueryString"},
	})
	if err != nil {
		t.Fatalf("ga4Adapter 出错: %v", err)
	}
	if len(out.Rows) != 1 || out.Rows[0].LandingPage != "/blog/vape-guide/?utm_source=chatgpt.com" {
		t.Fatalf("landingPagePlusQueryString 未映射到 LandingPage: %+v", out.Rows)
	}
}
