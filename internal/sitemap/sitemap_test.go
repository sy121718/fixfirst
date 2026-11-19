package sitemap

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

// urlset 生成标准 urlset 文档。
func urlset(locs ...string) string {
	var body strings.Builder
	body.WriteString(`<?xml version="1.0" encoding="UTF-8"?>`)
	body.WriteString(`<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">`)
	for _, loc := range locs {
		body.WriteString("<url><loc>" + loc + "</loc></url>")
	}
	body.WriteString(`</urlset>`)
	return body.String()
}

// sitemapIndex 生成标准 sitemapindex 文档。
func sitemapIndex(locs ...string) string {
	var body strings.Builder
	body.WriteString(`<?xml version="1.0" encoding="UTF-8"?>`)
	body.WriteString(`<sitemapindex xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">`)
	for _, loc := range locs {
		body.WriteString("<sitemap><loc>" + loc + "</loc></sitemap>")
	}
	body.WriteString(`</sitemapindex>`)
	return body.String()
}

func writeXML(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

func TestDiscoverSitemapIndexRecursive(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sitemap_index.xml":
			writeXML(w, http.StatusOK, sitemapIndex(
				server.URL+"/sitemap-a.xml",
				server.URL+"/sitemap-b.xml",
			))
		case "/sitemap-a.xml":
			writeXML(w, http.StatusOK, urlset(
				server.URL+"/a",
				server.URL+"/b",
			))
		case "/sitemap-b.xml":
			writeXML(w, http.StatusOK, urlset(
				server.URL+"/c",
			))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	res, err := Discover(context.Background(), server.Client(), server.URL, "", 100)
	if err != nil {
		t.Fatalf("Discover 失败: %v", err)
	}
	want := []string{server.URL + "/a", server.URL + "/b", server.URL + "/c"}
	if !reflect.DeepEqual(res.URLs, want) {
		t.Fatalf("URLs = %v，期望 %v", res.URLs, want)
	}
	if res.Truncated {
		t.Fatal("Truncated 应为 false")
	}
	if res.SitemapURL != server.URL+"/sitemap_index.xml" {
		t.Fatalf("SitemapURL = %q", res.SitemapURL)
	}
	wantSitemaps := []string{
		server.URL + "/sitemap-a.xml",
		server.URL + "/sitemap-b.xml",
		server.URL + "/sitemap_index.xml",
	}
	if !reflect.DeepEqual(res.Sitemaps, wantSitemaps) {
		t.Fatalf("Sitemaps = %v，期望 %v", res.Sitemaps, wantSitemaps)
	}
}

func TestDiscoverFromRobots(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("User-agent: *\nDisallow:\n\nSitemap: " + server.URL + "/custom/map.xml\n"))
		case "/custom/map.xml":
			writeXML(w, http.StatusOK, urlset(server.URL+"/from-robots"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	res, err := Discover(context.Background(), server.Client(), server.URL, "", 100)
	if err != nil {
		t.Fatalf("Discover 失败: %v", err)
	}
	if res.SitemapURL != server.URL+"/custom/map.xml" {
		t.Fatalf("SitemapURL = %q", res.SitemapURL)
	}
	want := []string{server.URL + "/from-robots"}
	if !reflect.DeepEqual(res.URLs, want) {
		t.Fatalf("URLs = %v，期望 %v", res.URLs, want)
	}
}

func TestDiscoverFallbackPaths(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sitemap.xml":
			writeXML(w, http.StatusOK, urlset(server.URL+"/fallback"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	res, err := Discover(context.Background(), server.Client(), server.URL, "", 100)
	if err != nil {
		t.Fatalf("Discover 失败: %v", err)
	}
	if res.SitemapURL != server.URL+"/sitemap.xml" {
		t.Fatalf("SitemapURL = %q", res.SitemapURL)
	}
	want := []string{server.URL + "/fallback"}
	if !reflect.DeepEqual(res.URLs, want) {
		t.Fatalf("URLs = %v，期望 %v", res.URLs, want)
	}
}

// rewriteTransport 把任意主机的请求转到测试服务器，用于模拟 www 与非 www 站点。
type rewriteTransport struct {
	target *url.URL
}

func (t rewriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	copied := req.Clone(req.Context())
	copied.URL.Scheme = t.target.Scheme
	copied.URL.Host = t.target.Host
	return http.DefaultTransport.RoundTrip(copied)
}

func TestDiscoverSameSiteAndWWW(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/sitemap.xml" {
			writeXML(w, http.StatusOK, urlset(
				"http://example.test/page",
				"http://www.example.test/page2",
				"https://external.test/outside",
				"http://another.test/outside",
			))
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()

	target, _ := url.Parse(server.URL)
	client := &http.Client{Transport: rewriteTransport{target: target}}
	res, err := Discover(context.Background(), client, "http://www.example.test/", "", 100)
	if err != nil {
		t.Fatalf("Discover 失败: %v", err)
	}
	want := []string{"http://example.test/page", "http://www.example.test/page2"}
	if !reflect.DeepEqual(res.URLs, want) {
		t.Fatalf("URLs = %v，期望 %v", res.URLs, want)
	}
}

func TestDiscoverFiltersStaticExtensionsAndDedupes(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sitemap_index.xml":
			writeXML(w, http.StatusOK, sitemapIndex(
				server.URL+"/sitemap-1.xml",
				server.URL+"/sitemap-2.xml",
			))
		case "/sitemap-1.xml":
			writeXML(w, http.StatusOK, urlset(
				server.URL+"/page",
				server.URL+"/style.css",
				server.URL+"/app.js",
				server.URL+"/img.png",
				server.URL+"/photo.JPEG",
				server.URL+"/doc.pdf",
				server.URL+"/feed.xml",
				server.URL+"/icon.ico",
				server.URL+"/page",
			))
		case "/sitemap-2.xml":
			writeXML(w, http.StatusOK, urlset(server.URL+"/page", server.URL+"/other"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	res, err := Discover(context.Background(), server.Client(), server.URL, "", 100)
	if err != nil {
		t.Fatalf("Discover 失败: %v", err)
	}
	want := []string{server.URL + "/other", server.URL + "/page"}
	if !reflect.DeepEqual(res.URLs, want) {
		t.Fatalf("URLs = %v，期望 %v", res.URLs, want)
	}
}

func TestDiscoverLimitAndTruncated(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sitemap.xml":
			writeXML(w, http.StatusOK, urlset(
				server.URL+"/1",
				server.URL+"/2",
				server.URL+"/3",
				server.URL+"/4",
			))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	res, err := Discover(context.Background(), server.Client(), server.URL, "", 2)
	if err != nil {
		t.Fatalf("Discover 失败: %v", err)
	}
	if len(res.URLs) != 2 {
		t.Fatalf("URLs 数量 = %d，期望 2：%v", len(res.URLs), res.URLs)
	}
	if !res.Truncated {
		t.Fatal("Truncated 应为 true")
	}
	if !reflect.DeepEqual(res.URLs, []string{server.URL + "/1", server.URL + "/2"}) {
		t.Fatalf("URLs = %v", res.URLs)
	}

	// limit<=0 时使用默认值，结果不受影响。
	res2, err := Discover(context.Background(), server.Client(), server.URL, "", 0)
	if err != nil {
		t.Fatalf("Discover 失败: %v", err)
	}
	if len(res2.URLs) != 4 || res2.Truncated {
		t.Fatalf("默认 limit 结果异常: URLs=%v Truncated=%v", res2.URLs, res2.Truncated)
	}
}

func TestDiscoverBrokenSitemapDoesNotFailOthers(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sitemap_index.xml":
			writeXML(w, http.StatusOK, sitemapIndex(
				server.URL+"/missing.xml",
				server.URL+"/ok.xml",
			))
		case "/missing.xml":
			http.Error(w, "boom", http.StatusInternalServerError)
		case "/ok.xml":
			writeXML(w, http.StatusOK, urlset(server.URL+"/ok"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	res, err := Discover(context.Background(), server.Client(), server.URL, "", 100)
	if err != nil {
		t.Fatalf("Discover 失败: %v", err)
	}
	if !reflect.DeepEqual(res.URLs, []string{server.URL + "/ok"}) {
		t.Fatalf("URLs = %v", res.URLs)
	}
	if len(res.Errors) == 0 {
		t.Fatal("期望记录失败的子 sitemap")
	}
	if !strings.Contains(strings.Join(res.Errors, "\n"), "missing.xml") {
		t.Fatalf("Errors 未包含失败地址: %v", res.Errors)
	}
}

func TestDiscoverSkipsCrossSiteSitemap(t *testing.T) {
	const external = "https://external.test/sitemap.xml"
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sitemap_index.xml":
			writeXML(w, http.StatusOK, sitemapIndex(external, server.URL+"/ok.xml"))
		case "/ok.xml":
			writeXML(w, http.StatusOK, urlset(server.URL+"/ok"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	res, err := Discover(context.Background(), server.Client(), server.URL, "", 100)
	if err != nil {
		t.Fatalf("Discover 失败: %v", err)
	}
	if !reflect.DeepEqual(res.URLs, []string{server.URL + "/ok"}) {
		t.Fatalf("URLs = %v", res.URLs)
	}
	if !strings.Contains(strings.Join(res.Errors, "\n"), "跨站 sitemap") {
		t.Fatalf("Errors 未记录跨站 sitemap: %v", res.Errors)
	}
}
