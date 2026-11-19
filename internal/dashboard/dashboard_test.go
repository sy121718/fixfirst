package dashboard

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/providers"
	"mygo-seo/internal/providers/google"
)

// fakeToken 是测试用的固定令牌。
type fakeToken struct{}

func (fakeToken) AccessToken(context.Context, int64) (string, error) { return "token", nil }
func (fakeToken) Refresh(context.Context, int64) error               { return nil }

func TestTotalsWeightedPosition(t *testing.T) {
	rows := []providers.Row{
		{Keys: []string{"a"}, Metrics: map[string]float64{"clicks": 10, "impressions": 100, "position": 4}},
		{Keys: []string{"b"}, Metrics: map[string]float64{"clicks": 5, "impressions": 300, "position": 8}},
	}
	got := totals(rows)
	if got.Clicks != 15 || got.Impressions != 400 {
		t.Fatalf("合计错误: %+v", got)
	}
	if got.CTR < 0.0374 || got.CTR > 0.0376 {
		t.Fatalf("CTR = %f，期望约 0.0375", got.CTR)
	}
	if got.Position != 7 {
		t.Fatalf("加权排名 = %f，期望 7", got.Position)
	}
}

func TestMergeDailyFillsEveryDay(t *testing.T) {
	rng := providers.DateRange{StartDate: "2026-11-01", EndDate: "2026-11-03"}
	gsc := []providers.Row{
		{Keys: []string{"2026-11-01"}, Metrics: map[string]float64{"clicks": 10, "impressions": 100}},
		{Keys: []string{"bad-date"}, Metrics: map[string]float64{"clicks": 99}},
	}
	ga4 := []DayPoint{
		{Date: "2026-11-02", Sessions: 7, Users: 5, KeyEvents: 1},
	}
	points := mergeDaily(rng, gsc, ga4)
	if len(points) != 3 {
		t.Fatalf("应补齐为 3 天，实际 %d", len(points))
	}
	if points[0].Clicks != 10 || points[1].Clicks != 0 || points[1].Sessions != 7 {
		t.Fatalf("合并结果错误: %+v", points)
	}
	if points[2].Date != "2026-11-03" {
		t.Fatalf("最后日期 = %s", points[2].Date)
	}
}

func TestMatchPropertyIsConservative(t *testing.T) {
	site := Site{Domain: "https://demo-site.example/"}
	properties := []google.PropertySummary{
		{Property: "properties/1", DisplayName: "Demo Site GA4"},
		{Property: "properties/2", DisplayName: "Other Site"},
	}
	if got := matchProperty(site, properties); got != "properties/1" {
		t.Fatalf("匹配 = %q，期望 properties/1", got)
	}
	ambiguous := append(properties, google.PropertySummary{Property: "properties/3", DisplayName: "Demo Site Backup"})
	if got := matchProperty(site, ambiguous); got != "" {
		t.Fatalf("多个候选时不得猜测，得到 %q", got)
	}
	if got := matchProperty(Site{Domain: "sc-domain:demo-site.example"}, properties); got != "properties/1" {
		t.Fatalf("sc-domain 匹配 = %q", got)
	}
}

func TestPreviousRange(t *testing.T) {
	current := providers.DateRange{StartDate: "2026-11-01", EndDate: "2026-11-28"}
	prev, err := previousRange(current, 28)
	if err != nil {
		t.Fatal(err)
	}
	if prev.StartDate != "2026-10-04" || prev.EndDate != "2026-10-31" {
		t.Fatalf("上一周期 = %+v", prev)
	}
}

func TestNormalizeDate(t *testing.T) {
	for input, want := range map[string]string{
		"20261119": "2026-11-19", "2026-11-19": "2026-11-19", "bad": "",
	} {
		if got := normalizeDate(input); got != want {
			t.Errorf("normalizeDate(%q) = %q，期望 %q", input, got, want)
		}
	}
}

// TestServiceLoadsGSCAndGA4 用假上游验证首页聚合与 GA4 属性自动匹配。
func TestServiceLoadsGSCAndGA4(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "searchAnalytics/query"):
			var body struct {
				Dimensions []string `json:"dimensions"`
				StartDate  string   `json:"startDate"`
			}
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &body)
			switch {
			case len(body.Dimensions) > 0 && body.Dimensions[0] == "date":
				writeJSON(w, map[string]any{"rows": []any{
					map[string]any{"keys": []string{body.StartDate}, "clicks": 10,
						"impressions": 100, "ctr": 0.1, "position": 5},
				}})
			case len(body.Dimensions) > 0 && body.Dimensions[0] == "query":
				writeJSON(w, map[string]any{"rows": []any{
					map[string]any{"keys": []string{"演示查询"}, "clicks": 9,
						"impressions": 90, "ctr": 0.1, "position": 4},
					map[string]any{"keys": []string{"另一查询"}, "clicks": 4,
						"impressions": 60, "ctr": 0.07, "position": 8},
				}})
			default:
				writeJSON(w, map[string]any{"rows": []any{
					map[string]any{"keys": []string{"https://demo-site.example/a"},
						"clicks": 8, "impressions": 80, "ctr": 0.1, "position": 5},
				}})
			}
		case strings.Contains(r.URL.Path, "accountSummaries"):
			writeJSON(w, map[string]any{"accountSummaries": []any{
				map[string]any{"account": "accounts/1", "displayName": "Demo", "propertySummaries": []any{
					map[string]any{"property": "properties/123", "displayName": "Demo GA4",
						"propertyType": "PROPERTY_TYPE_ORDINARY"},
				}},
			}})
		case strings.Contains(r.URL.Path, "runReport"):
			var body struct {
				Dimensions []map[string]string `json:"dimensions"`
			}
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &body)
			dimension := ""
			if len(body.Dimensions) > 0 {
				dimension = body.Dimensions[0]["name"]
			}
			if dimension == "date" {
				writeJSON(w, map[string]any{
					"dimensionHeaders": []any{map[string]string{"name": "date"}},
					"metricHeaders": []any{
						map[string]string{"name": "sessions"}, map[string]string{"name": "totalUsers"},
						map[string]string{"name": "engagedSessions"}, map[string]string{"name": "keyEvents"},
					},
					"rows": []any{
						map[string]any{"dimensionValues": []any{map[string]string{"value": "20261101"}},
							"metricValues": []any{map[string]string{"value": "100"}, map[string]string{"value": "80"},
								map[string]string{"value": "70"}, map[string]string{"value": "5"}}},
						map[string]any{"dimensionValues": []any{map[string]string{"value": "20261102"}},
							"metricValues": []any{map[string]string{"value": "50"}, map[string]string{"value": "40"},
								map[string]string{"value": "30"}, map[string]string{"value": "2"}}},
					},
				})
				return
			}
			writeJSON(w, map[string]any{
				"dimensionHeaders": []any{map[string]string{"name": "landingPage"}},
				"metricHeaders": []any{
					map[string]string{"name": "sessions"}, map[string]string{"name": "totalUsers"},
					map[string]string{"name": "engagedSessions"}, map[string]string{"name": "keyEvents"},
				},
				"rows": []any{map[string]any{
					"dimensionValues": []any{map[string]string{"value": "/"}},
					"metricValues": []any{map[string]string{"value": "150"}, map[string]string{"value": "120"},
						map[string]string{"value": "100"}, map[string]string{"value": "7"}},
				}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	now := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	gsc := google.NewGSC(google.GSCConfig{BaseURL: server.URL, TokenStore: fakeToken{}})
	ga4 := google.NewGA4(google.GA4Config{
		BaseURL: server.URL, AdminURL: server.URL + "/v1beta/accountSummaries?pageSize=200",
		TokenStore: fakeToken{},
	})
	service := NewService(Options{GSC: gsc, GA4: ga4, Now: func() time.Time { return now }})
	overview, err := service.Load(context.Background(), Site{
		Key: "https://demo-site.example/", Domain: "https://demo-site.example/", Label: "Demo",
	}, 28)
	if err != nil {
		t.Fatalf("加载失败: %v", err)
	}
	if overview.Search.Clicks != 10 || overview.Search.Impressions != 100 {
		t.Fatalf("GSC 合计错误: %+v", overview.Search)
	}
	if len(overview.Queries) != 2 || overview.Queries[0].Query != "演示查询" {
		t.Fatalf("热门查询错误: %+v", overview.Queries)
	}
	if len(overview.Pages) != 1 {
		t.Fatalf("热门页面错误: %+v", overview.Pages)
	}
	if !overview.GA4.Connected || overview.GA4.PropertyID != "properties/123" {
		t.Fatalf("GA4 未自动绑定: %+v", overview.GA4)
	}
	if overview.GA4.Sessions != 150 || overview.GA4.Users != 120 || overview.GA4.KeyEvents != 7 {
		t.Fatalf("GA4 合计错误: %+v", overview.GA4)
	}
	if len(overview.GA4.Landings) != 1 || overview.GA4.Landings[0].Sessions != 150 {
		t.Fatalf("GA4 落地页错误: %+v", overview.GA4.Landings)
	}
	if len(overview.Daily) != 28 {
		t.Fatalf("趋势点应补齐 28 天，实际 %d", len(overview.Daily))
	}
	if overview.Status != contracts.StatusComplete {
		t.Fatalf("状态 = %s，期望 complete", overview.Status)
	}
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("content-type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

// TestHealthScore 验证健康分按环比下降扣分，空数据保持未知。
func TestHealthScore(t *testing.T) {
	empty := computeHealth(Overview{})
	if empty.Known {
		t.Fatalf("空数据不应给出健康分: %+v", empty)
	}
	overview := Overview{
		Search:   SearchTotals{Clicks: 50, Impressions: 500, CTR: 0.05, Position: 12},
		Previous: SearchTotals{Clicks: 100, Impressions: 1000, CTR: 0.1, Position: 8},
		GA4:      GA4Overview{Sessions: 50, PrevSessions: 100},
		Warnings: []string{"GA4 部分数据缺失"},
	}
	health := computeHealth(overview)
	if !health.Known || health.Score >= 100 || health.Grade == "" {
		t.Fatalf("健康分计算错误: %+v", health)
	}
	if len(health.Factors) == 0 {
		t.Fatalf("健康分需要给出因子")
	}
}
