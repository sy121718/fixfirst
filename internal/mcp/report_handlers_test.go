package mcp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mygo-seo/internal/app"
	"mygo-seo/internal/contracts"
	"mygo-seo/internal/crawl"
	"mygo-seo/internal/reports"
)

// testDeps 返回有 GSC 数据的报告依赖，供接线测试复用。
func testDeps() reports.DataDeps {
	return reports.DataDeps{
		FetchPage: func(context.Context, string, crawl.CrawlOptions) (crawl.PageEvidence, error) {
			return crawl.PageEvidence{FinalURL: "https://example.com/a", HTTPStatus: 200}, nil
		},
		GSC: func(_ context.Context, _ contracts.Scope, q reports.GSCQuery) (reports.GSCData, error) {
			// 按请求窗口生成逐日数据，满足更新对比报告的 14+3 天要求。
			rows := make([]reports.GSCRow, 0, 90)
			start, err := time.Parse("2006-01-02", q.StartDate)
			if err == nil {
				end, parseErr := time.Parse("2006-01-02", q.EndDate)
				if parseErr == nil {
					for day := start; !day.After(end); day = day.AddDate(0, 0, 1) {
						date := day.Format("2006-01-02")
						rows = append(rows, reports.GSCRow{
							Query: "alpha", Page: "https://example.com/a", Date: date,
							Clicks: 3, Impressions: 300, CTR: 0.01, Position: 4,
							HasClicks: true, HasImpr: true, HasCTR: true, HasPosition: true,
						})
					}
				}
			}
			if len(rows) == 0 {
				rows = append(rows, reports.GSCRow{
					Query: "alpha", Page: "https://example.com/a", Date: q.StartDate,
					Clicks: 3, Impressions: 300, CTR: 0.01, Position: 4,
					HasClicks: true, HasImpr: true, HasCTR: true, HasPosition: true,
				})
			}
			return reports.GSCData{
				Status:    contracts.StatusComplete,
				StartDate: q.StartDate, EndDate: q.EndDate,
				Source: "test-gsc", Rows: rows,
			}, nil
		},
	}
}

func mustParams(value any) json.RawMessage {
	raw, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return raw
}

func TestReportHandlersReportTools(t *testing.T) {
	dispatcher := app.New(contracts.NewRegistry())
	RegisterReportHandlers(dispatcher, reports.NewService(testDeps()))
	scope := contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 2}
	cases := []struct {
		tool   string
		params string
	}{
		{"seo_next", `{"site":"example.com"}`},
		{"seo_compare", `{"site":"example.com"}`},
		{"seo_index", `{"site":"example.com"}`},
	}
	for _, tc := range cases {
		t.Run(tc.tool, func(t *testing.T) {
			result, err := dispatcher.Execute(context.Background(), contracts.Request{
				Scope: scope, Operation: "mcp." + tc.tool, Params: json.RawMessage(tc.params),
			})
			if err != nil || result.Status == contracts.StatusFailed {
				t.Fatalf("%s 执行失败: status=%s err=%v", tc.tool, result.Status, err)
			}
		})
	}
}

func TestSeoLintWiring(t *testing.T) {
	dispatcher := app.New(contracts.NewRegistry())
	RegisterReportHandlers(dispatcher, reports.NewService(testDeps()))
	scope := contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 2}
	result, err := dispatcher.Execute(context.Background(), contracts.Request{
		Scope: scope, Operation: "mcp.seo_lint",
		Params: json.RawMessage(`{"text":"delve into the landscape of search"}`),
	})
	if err != nil || result.Status == contracts.StatusDependencyMissing || result.Status == contracts.StatusFailed {
		t.Fatalf("seo_lint 未返回真实检查结果: status=%s err=%v", result.Status, err)
	}
	if !strings.Contains(string(result.Data), "hits") {
		t.Errorf("seo_lint 数据缺少 hits: %s", result.Data)
	}
}

func TestSeoLintLocalFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(path, []byte("in conclusion, delve into this"), 0o600); err != nil {
		t.Fatal(err)
	}
	dispatcher := app.New(contracts.NewRegistry())
	RegisterReportHandlers(dispatcher, reports.NewService(testDeps()))
	scope := contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 2}
	result, err := dispatcher.Execute(context.Background(), contracts.Request{
		Scope: scope, Operation: "mcp.seo_lint",
		Params: mustParams(map[string]any{"file": path}),
	})
	if err != nil || result.Status == contracts.StatusFailed {
		t.Fatalf("seo_lint 本地文件检查失败: status=%s err=%v", result.Status, err)
	}
}
