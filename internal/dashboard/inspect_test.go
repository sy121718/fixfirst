package dashboard

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/providers"
	"mygo-seo/internal/providers/google"
)

// newInspectionService 构造使用 httptest 替身的服务；不访问真实网络。
func newInspectionService(t *testing.T, handler http.HandlerFunc) *Service {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	gsc := google.NewGSC(google.GSCConfig{
		BaseURL: server.URL, InspectionURL: server.URL + "/v1/urlInspection/index:inspect",
		TokenStore: fakeToken{},
	})
	ga4 := google.NewGA4(google.GA4Config{
		BaseURL: server.URL, AdminURL: server.URL + "/v1beta/accountSummaries?pageSize=200",
		TokenStore: fakeToken{},
	})
	return NewService(Options{GSC: gsc, GA4: ga4})
}

// TestListPropertiesSuccess 验证 GA4 属性列表解析与排序。
func TestListPropertiesSuccess(t *testing.T) {
	service := newInspectionService(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "accountSummaries") {
			http.NotFound(w, r)
			return
		}
		writeJSON(w, map[string]any{"accountSummaries": []any{
			map[string]any{"account": "accounts/1", "displayName": "Demo", "propertySummaries": []any{
				map[string]any{"property": "properties/222", "displayName": "Zeta GA4"},
				map[string]any{"property": "properties/111", "displayName": "Alpha GA4"},
			}},
		}})
	})
	options, err := service.ListProperties(context.Background())
	if err != nil {
		t.Fatalf("属性列表失败: %v", err)
	}
	if len(options) != 2 || options[0].ID != "properties/111" || options[1].ID != "properties/222" {
		t.Fatalf("属性列表错误: %+v", options)
	}
	if options[0].Name != "Alpha GA4" {
		t.Fatalf("属性显示名错误: %+v", options[0])
	}
}

// TestListPropertiesFailure 验证上游失败时返回明确错误且不伪造空列表。
func TestListPropertiesFailure(t *testing.T) {
	service := newInspectionService(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	})
	options, err := service.ListProperties(context.Background())
	if err == nil {
		t.Fatalf("上游失败应返回错误，得到 %+v", options)
	}
	if !strings.Contains(err.Error(), "读取 GA4 属性列表失败") {
		t.Fatalf("错误缺少中文前缀: %v", err)
	}
	if options != nil {
		t.Fatalf("失败时不应返回伪造列表: %+v", options)
	}
}

// TestListPropertiesWithoutGA4 验证 GA4 未接入时返回明确错误。
func TestListPropertiesWithoutGA4(t *testing.T) {
	service := NewService(Options{})
	if _, err := service.ListProperties(context.Background()); err == nil {
		t.Fatal("GA4 未接入时应返回错误")
	}
}

// TestInspectURLPass 验证 PASS 结果与 canonical 字段解析。
func TestInspectURLPass(t *testing.T) {
	service := newInspectionService(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "urlInspection") {
			http.NotFound(w, r)
			return
		}
		var body struct {
			SiteURL       string `json:"siteUrl"`
			InspectionURL string `json:"inspectionUrl"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("请求体解析失败: %v", err)
		}
		if body.SiteURL != "sc-domain:demo-site.example" {
			t.Errorf("siteUrl = %q", body.SiteURL)
		}
		if body.InspectionURL != "https://demo-site.example/page" {
			t.Errorf("inspectionUrl = %q", body.InspectionURL)
		}
		writeJSON(w, map[string]any{"inspectionResult": map[string]any{
			"indexStatusResult": map[string]any{
				"verdict": "PASS", "coverageState": "Submitted and indexed",
				"robotsTxtState": "ALLOWED", "indexingState": "INDEXING_ALLOWED",
				"pageFetchState": "SUCCESSFUL", "lastCrawlTime": "2026-11-18T08:00:00Z",
				"googleCanonical": "https://demo-site.example/page",
				"userCanonical":   "https://demo-site.example/page",
			},
		}})
	})
	site := Site{Key: "sc-domain:demo-site.example", Domain: "sc-domain:demo-site.example"}
	got, err := service.InspectURL(context.Background(), site, "https://demo-site.example/page")
	if err != nil {
		t.Fatalf("URL Inspection 失败: %v", err)
	}
	if got.Verdict != "PASS" || got.CoverageState != "Submitted and indexed" {
		t.Fatalf("verdict/coverage 解析错误: %+v", got)
	}
	if got.GoogleCanonical != "https://demo-site.example/page" ||
		got.UserCanonical != "https://demo-site.example/page" {
		t.Fatalf("canonical 解析错误: %+v", got)
	}
	if got.LastCrawlTime != "2026-11-18T08:00:00Z" || got.PageFetchState != "SUCCESSFUL" {
		t.Fatalf("抓取字段解析错误: %+v", got)
	}
	if len(got.Raw) == 0 {
		t.Fatal("应保留原始响应")
	}
}

// TestInspectURLFail 验证 FAIL 结果与 canonical 不一致时原样保留字段。
func TestInspectURLFail(t *testing.T) {
	service := newInspectionService(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"inspectionResult": map[string]any{
			"indexStatusResult": map[string]any{
				"verdict": "FAIL", "coverageState": "Duplicate, Google chose different canonical",
				"robotsTxtState": "ALLOWED", "indexingState": "INDEXING_ALLOWED",
				"pageFetchState": "SUCCESSFUL", "lastCrawlTime": "2026-11-17T03:20:00Z",
				"googleCanonical": "https://demo-site.example/canonical",
				"userCanonical":   "https://demo-site.example/page",
			},
		}})
	})
	site := Site{Domain: "sc-domain:demo-site.example"}
	got, err := service.InspectURL(context.Background(), site, "https://demo-site.example/page")
	if err != nil {
		t.Fatalf("URL Inspection 失败: %v", err)
	}
	if got.Verdict != "FAIL" {
		t.Fatalf("verdict = %q，期望 FAIL", got.Verdict)
	}
	if got.GoogleCanonical != "https://demo-site.example/canonical" ||
		got.UserCanonical != "https://demo-site.example/page" {
		t.Fatalf("canonical 不一致时应原样返回: %+v", got)
	}
}

// TestParseURLInspectionPartialKeepsWarnings 验证非 complete 状态保留 warnings 且不解析字段。
func TestParseURLInspectionPartialKeepsWarnings(t *testing.T) {
	dataset := providers.Dataset{
		Status:   contracts.StatusPartial,
		Warnings: []string{"结果不完整"},
		Raw:      json.RawMessage(`{"inspectionResult":{"indexStatusResult":{"verdict":"PASS"}}}`),
	}
	got, err := parseURLInspection(dataset)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if len(got.Warnings) != 1 || got.Warnings[0] != "结果不完整" {
		t.Fatalf("warnings 未保留: %+v", got.Warnings)
	}
	if got.Verdict != "" {
		t.Fatalf("非 complete 状态不应解析字段，得到 %q", got.Verdict)
	}
	if len(got.Raw) == 0 {
		t.Fatal("应保留原始响应")
	}
}

// TestParseURLInspectionKeepsMissingFieldsEmpty 验证缺失字段保持空字符串。
func TestParseURLInspectionKeepsMissingFieldsEmpty(t *testing.T) {
	dataset := providers.Dataset{
		Status: contracts.StatusComplete,
		Raw:    json.RawMessage(`{"inspectionResult":{"indexStatusResult":{"verdict":"NEUTRAL"}}}`),
	}
	got, err := parseURLInspection(dataset)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if got.Verdict != "NEUTRAL" {
		t.Fatalf("verdict = %q", got.Verdict)
	}
	if got.CoverageState != "" || got.GoogleCanonical != "" || got.LastCrawlTime != "" {
		t.Fatalf("缺失字段应保持空字符串: %+v", got)
	}
}

// TestInspectURLHTTPError 验证上游非 2xx 原样返回错误。
func TestInspectURLHTTPError(t *testing.T) {
	service := newInspectionService(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusForbidden)
	})
	site := Site{Domain: "sc-domain:demo-site.example"}
	_, err := service.InspectURL(context.Background(), site, "https://demo-site.example/page")
	if err == nil {
		t.Fatal("403 应返回错误")
	}
	if !providers.HasCode(err, providers.CodeAccessDenied) {
		t.Fatalf("错误码应保留为 access_denied: %v", err)
	}
}

// TestInspectURLWrongProperty 验证 URL 不属于属性时返回错误。
func TestInspectURLWrongProperty(t *testing.T) {
	service := newInspectionService(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("URL 不属于属性时不应发出上游请求")
		http.NotFound(w, r)
	})
	site := Site{Domain: "sc-domain:demo-site.example"}
	_, err := service.InspectURL(context.Background(), site, "https://other.example/page")
	if err == nil {
		t.Fatal("URL 不属于属性时应返回错误")
	}
	if !providers.HasCode(err, providers.CodeWrongProperty) {
		t.Fatalf("错误码应为 wrong_property: %v", err)
	}
}

// TestInspectURLWithoutGSC 验证 GSC 未接入时返回明确错误。
func TestInspectURLWithoutGSC(t *testing.T) {
	service := NewService(Options{})
	if _, err := service.InspectURL(context.Background(), Site{Domain: "sc-domain:demo-site.example"},
		"https://demo-site.example/page"); err == nil {
		t.Fatal("GSC 未接入时应返回错误")
	}
}

func TestExplicitUnbindDoesNotAutoMatch(t *testing.T) {
	service := NewService(Options{Bindings: map[string]string{"https://a.example/": BindingNone}})
	property, options, err := service.resolveGA4(context.Background(), Site{Key: "https://a.example/"})
	if err != nil {
		t.Fatal(err)
	}
	if property != "" || options != nil {
		t.Fatalf("明确解绑后不应自动匹配: %q %+v", property, options)
	}
}
