package contract_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCLICrawlQueue(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<!doctype html><html><head><title>Example page</title>
<meta name="description" content="A page used to verify the native crawl queue report.">
<link rel="canonical" href="`+serverURL(r)+`"></head><body><h1>Example</h1><p>Content.</p></body></html>`)
	}))
	defer server.Close()
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	t.Setenv("MYGO_SEO_DSN", "")

	code, stdout, stderr := runCLI("crawl-queue", "--url", server.URL,
		"--workspace-id", "1", "--site-id", "2", "--limit", "10", "--json")
	if code != 0 {
		t.Fatalf("crawl-queue 失败: code=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stdout, `"status"`) || strings.Contains(stdout, `"dependency_missing"`) {
		t.Fatalf("crawl-queue 未返回原生抓取结果: %s", stdout)
	}
	if !strings.Contains(stdout, `"crawl"`) && !strings.Contains(stdout, `"items"`) && !strings.Contains(stdout, `"findings"`) {
		t.Fatalf("crawl-queue 输出缺少抓取证据: %s", stdout)
	}
}

func serverURL(r *http.Request) string {
	return "http://" + r.Host + r.URL.Path
}
