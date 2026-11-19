package integration_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/crawl"
	"mygo-seo/internal/performance"
)

// crawlTestSiteScope 返回抓取用例使用的站点作用域；抓取本身不访问数据库，
// 但仍走统一的 Scope 校验，防止零值作用域被当成“全部站点”。
func crawlTestSiteScope() contracts.Scope {
	return contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 1}
}

// crawlFindPage 在抓取结果中按请求 URL 后缀查找页面证据。
func crawlFindPage(t *testing.T, result crawl.CrawlResult, suffix string) crawl.PageEvidence {
	t.Helper()
	for _, page := range result.Pages {
		if strings.HasSuffix(page.RequestedURL, suffix) {
			return page
		}
	}
	t.Fatalf("抓取结果缺少 %s 的页面证据: %+v", suffix, result.Pages)
	return crawl.PageEvidence{}
}

// crawlContains 判断字符串切片是否包含指定元素。
func crawlContains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

// TestRobotsDelay 验证 robots.txt 的 Crawl-delay 被转换为同主机请求间隔，
// 且 Disallow 规则在发起请求前生效。
func TestRobotsDelay(t *testing.T) {
	var mu sync.Mutex
	hits := map[string]int{}
	arrivals := map[string]time.Time{}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits[r.URL.Path]++
		arrivals[r.URL.Path] = time.Now()
		mu.Unlock()
		switch r.URL.Path {
		case "/robots.txt":
			w.Header().Set("Content-Type", "text/plain")
			fmt.Fprintln(w, "User-agent: *")
			fmt.Fprintln(w, "Crawl-delay: 0.3")
			fmt.Fprintln(w, "Disallow: /private")
		case "/a":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprintf(w, `<html><head><title>A</title></head><body><a href="/b">b</a><a href="/private/secret">p</a></body></html>`)
		case "/b":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprintf(w, `<html><head><title>B</title></head><body>done</body></html>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	result, err := crawl.Crawl(context.Background(), crawlTestSiteScope(), crawl.CrawlOptions{
		Seeds:          []string{srv.URL + "/a"},
		MaxPages:       5,
		MaxDepth:       2,
		Concurrency:    2,
		RequestTimeout: 3 * time.Second,
	})
	if err != nil {
		t.Fatalf("抓取失败: %v", err)
	}

	mu.Lock()
	privateHits := hits["/private/secret"]
	aAt, bAt := arrivals["/a"], arrivals["/b"]
	mu.Unlock()

	if privateHits != 0 {
		t.Fatalf("robots Disallow 的 URL 被请求了 %d 次", privateHits)
	}
	skipFound := false
	for _, skip := range result.Skipped {
		if strings.HasSuffix(skip.URL, "/private/secret") && skip.Reason == "robots_disallowed" {
			skipFound = true
		}
	}
	if !skipFound {
		t.Fatalf("缺少 robots_disallowed 跳过记录: %+v", result.Skipped)
	}
	if aAt.IsZero() || bAt.IsZero() {
		t.Fatalf("/a 或 /b 未被抓取: hits=%v", hits)
	}
	if delta := bAt.Sub(aAt); delta < 250*time.Millisecond {
		t.Fatalf("Crawl-delay 0.3s 未生效，/a 到 /b 间隔仅 %v", delta)
	}
}

// TestRedirectLoop 验证重定向环被限制为带证据的页面级错误，
// 正常重定向链可完成，5xx 错误页被保留并触发规则。
func TestRedirectLoop(t *testing.T) {
	var mu sync.Mutex
	loopHits := 0

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			http.NotFound(w, r)
		case "/loop-a":
			mu.Lock()
			loopHits++
			mu.Unlock()
			http.Redirect(w, r, "/loop-b", http.StatusFound)
		case "/loop-b":
			http.Redirect(w, r, "/loop-a", http.StatusFound)
		case "/hop":
			http.Redirect(w, r, "/final", http.StatusMovedPermanently)
		case "/final":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, `<html><head><title>Final</title></head><body>ok</body></html>`)
		case "/boom":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusInternalServerError)
			fmt.Fprint(w, `<html><head><title>Boom</title></head><body>server error</body></html>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	result, err := crawl.Crawl(context.Background(), crawlTestSiteScope(), crawl.CrawlOptions{
		Seeds:          []string{srv.URL + "/loop-a", srv.URL + "/hop", srv.URL + "/boom"},
		MaxPages:       10,
		MaxDepth:       1,
		RequestTimeout: 3 * time.Second,
	})
	if err != nil {
		t.Fatalf("页面级重定向环不应让整次抓取失败: %v", err)
	}
	if result.Status != contracts.StatusPartial {
		t.Fatalf("抓取状态 = %s，期望 partial", result.Status)
	}

	loopPage := crawlFindPage(t, result, "/loop-a")
	if loopPage.ErrorCode != "redirect_loop" {
		t.Fatalf("循环跳转错误码 = %q，期望 redirect_loop（%s）", loopPage.ErrorCode, loopPage.ErrorMessage)
	}
	mu.Lock()
	hits := loopHits
	mu.Unlock()
	if hits > 5 {
		t.Fatalf("重定向环被请求 %d 次，未在跳数上限内终止", hits)
	}

	finalPage := crawlFindPage(t, result, "/hop")
	if finalPage.HTTPStatus != http.StatusOK || !strings.HasSuffix(finalPage.FinalURL, "/final") {
		t.Fatalf("重定向链终点证据错误: status=%d final=%s", finalPage.HTTPStatus, finalPage.FinalURL)
	}
	if len(finalPage.RedirectChain) != 1 {
		t.Fatalf("重定向链长度 = %d，期望 1", len(finalPage.RedirectChain))
	}

	errPage := crawlFindPage(t, result, "/boom")
	if errPage.HTTPStatus != http.StatusInternalServerError {
		t.Fatalf("错误页状态 = %d，期望 500", errPage.HTTPStatus)
	}
	ruleFound := false
	for _, rule := range errPage.Rules {
		if rule.ID == "server_error" {
			ruleFound = true
		}
	}
	if !ruleFound {
		t.Fatalf("500 错误页缺少 server_error 规则证据: %+v", errPage.Rules)
	}
}

// TestCanonical 验证 canonical 的缺失、相对地址解析、冲突与最终 URL 不一致证据。
func TestCanonical(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		switch r.URL.Path {
		case "/robots.txt":
			http.NotFound(w, r)
		case "/article":
			fmt.Fprint(w, `<html><head><title>Article</title><link rel="canonical" href="/article?clean=1"></head><body>text</body></html>`)
		case "/conflict":
			fmt.Fprint(w, `<html><head><title>Conflict</title><link rel="canonical" href="/one"><link rel="canonical" href="/two"></head><body>text</body></html>`)
		case "/none":
			fmt.Fprint(w, `<html><head><title>None</title></head><body>text</body></html>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	result, err := crawl.Crawl(context.Background(), crawlTestSiteScope(), crawl.CrawlOptions{
		Seeds:        []string{srv.URL + "/article", srv.URL + "/conflict", srv.URL + "/none"},
		MaxPages:     3,
		MaxDepth:     0,
		MaxRedirects: 5,
	})
	if err != nil {
		t.Fatalf("抓取失败: %v", err)
	}

	article := crawlFindPage(t, result, "/article")
	if article.Canonical.Status != "single" {
		t.Fatalf("相对 canonical 状态 = %s，期望 single", article.Canonical.Status)
	}
	wantCanonical := srv.URL + "/article?clean=1"
	if article.Canonical.URL != wantCanonical {
		t.Fatalf("canonical 解析结果 = %q，期望 %q", article.Canonical.URL, wantCanonical)
	}
	if !article.Canonical.Mismatch {
		t.Fatalf("canonical 与最终 URL 不一致时 Mismatch 应为 true")
	}

	conflict := crawlFindPage(t, result, "/conflict")
	if conflict.Canonical.Status != "conflicting" {
		t.Fatalf("冲突 canonical 状态 = %s，期望 conflicting", conflict.Canonical.Status)
	}

	none := crawlFindPage(t, result, "/none")
	if none.Canonical.Status != "missing" {
		t.Fatalf("缺失 canonical 状态 = %s，期望 missing", none.Canonical.Status)
	}
}

// crawlFakeRenderer 是渲染器测试替身，返回预设 HTML 并记录调用。
type crawlFakeRenderer struct {
	html   string
	called bool
}

// RenderPage 实现 crawl.Renderer。
func (f *crawlFakeRenderer) RenderPage(_ context.Context, req crawl.RenderRequest) (crawl.RenderOutput, error) {
	f.called = true
	return crawl.RenderOutput{HTML: f.html, FinalURL: req.URL}, nil
}

// TestRenderDiff 验证无浏览器时返回 dependency_missing，
// 注入渲染器后能对比原始 HTML 与渲染后 DOM 的差异。
func TestRenderDiff(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<html><head><title>Raw title</title></head><body><div id="app">Loading</div><a href="/raw-link">raw</a></body></html>`)
	}))
	defer srv.Close()

	crawl.SetBrowserRenderer(nil)
	_, err := crawl.Render(context.Background(), srv.URL+"/js-page")
	if err == nil {
		t.Fatalf("缺少浏览器渲染器时应返回 dependency_missing")
	}
	var crawlErr *crawl.Error
	if !errors.As(err, &crawlErr) || crawlErr.Code != "dependency_missing" {
		t.Fatalf("错误 = %v，期望 dependency_missing", err)
	}

	renderer := &crawlFakeRenderer{html: `<html><head><title>Rendered title</title></head><body><h1>Loaded</h1><p>JavaScript mounted the real article body with enough words to change the content fingerprint.</p><a href="/js-link">js</a></body></html>`}
	crawl.SetBrowserRenderer(renderer)
	t.Cleanup(func() { crawl.SetBrowserRenderer(nil) })

	evidence, err := crawl.Render(context.Background(), srv.URL+"/js-page")
	if err != nil {
		t.Fatalf("渲染失败: %v", err)
	}
	if !renderer.called {
		t.Fatalf("注入的渲染器未被调用")
	}
	if evidence.Render == nil {
		t.Fatalf("渲染证据缺失")
	}
	if evidence.Render.Raw.Title != "Raw title" || evidence.Render.Rendered.Title != "Rendered title" {
		t.Fatalf("标题对比错误: raw=%q rendered=%q", evidence.Render.Raw.Title, evidence.Render.Rendered.Title)
	}
	for _, field := range []string{"title", "content", "links"} {
		if !crawlContains(evidence.Render.Changed, field) {
			t.Fatalf("差异字段缺少 %s: %v", field, evidence.Render.Changed)
		}
	}
	if evidence.Render.Rendered.Content.WordCount <= evidence.Render.Raw.Content.WordCount {
		t.Fatalf("渲染后词数 %d 未超过原始词数 %d",
			evidence.Render.Rendered.Content.WordCount, evidence.Render.Raw.Content.WordCount)
	}
}

// TestCancelCrawl 验证页面超时与整次取消的分离：单页超时只产生页面级证据，
// 整次取消则穿透 HTTP 请求与 worker，返回 context.Canceled 且不挂起。
func TestCancelCrawl(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(3 * time.Second):
			fmt.Fprint(w, "late")
		}
	}))
	defer srv.Close()

	// 页面超时：RequestTimeout 先于取消触发，抓取正常返回 partial。
	timeoutResult, err := crawl.Crawl(context.Background(), crawlTestSiteScope(), crawl.CrawlOptions{
		Seeds:          []string{srv.URL + "/slow"},
		MaxPages:       5,
		RequestTimeout: 150 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("页面超时不应让整次抓取失败: %v", err)
	}
	if timeoutResult.Status != contracts.StatusPartial {
		t.Fatalf("页面超时状态 = %s，期望 partial", timeoutResult.Status)
	}
	slow := crawlFindPage(t, timeoutResult, "/slow")
	if slow.ErrorCode != "timeout" {
		t.Fatalf("超时错误码 = %q，期望 timeout", slow.ErrorCode)
	}

	// 整次取消：取消信号必须穿透在途请求并快速返回。
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(100 * time.Millisecond)
		cancel()
	}()

	started := time.Now()
	_, err = crawl.Crawl(ctx, crawlTestSiteScope(), crawl.CrawlOptions{
		Seeds:          []string{srv.URL + "/slow"},
		MaxPages:       5,
		RequestTimeout: 10 * time.Second,
	})
	elapsed := time.Since(started)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("取消后错误 = %v，期望 context.Canceled", err)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("取消后耗时 %v，未及时终止", elapsed)
	}
}

// crawlStubRunner 是 Lighthouse Runner 测试替身。
type crawlStubRunner struct {
	result performance.LabResult
	err    error
}

// Run 实现 performance.Runner。
func (s *crawlStubRunner) Run(_ context.Context, _ performance.LighthouseRequest) (performance.LabResult, error) {
	return s.result, s.err
}

// crawlIntPtr 返回整数指针。
func crawlIntPtr(value int) *int {
	return &value
}

// crawlFloatPtr 返回浮点指针。
func crawlFloatPtr(value float64) *float64 {
	return &value
}

// TestLabFieldFallback 验证 Lighthouse 运行时缺失时不生成分数并回退到 HTTP 证据，
// CrUX 未配置时 field 保持独立字段，lab 成功时分数来自替身。
func TestLabFieldFallback(t *testing.T) {
	t.Setenv("SEO_CRUX_API_KEY", "")
	t.Setenv("CRUX_API_KEY", "")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<html><head><title>Perf</title></head><body>ok</body></html>`)
	}))
	defer srv.Close()

	failing := &crawlStubRunner{err: performance.ErrDependencyMissing}
	performance.SetLighthouseRunner(failing)
	t.Cleanup(func() { performance.SetLighthouseRunner(nil) })

	result, err := performance.Performance(context.Background(), srv.URL+"/page")
	if err != nil {
		t.Fatalf("性能审计失败: %v", err)
	}
	if result.Lab.Status != contracts.StatusDependencyMissing {
		t.Fatalf("lab 状态 = %s，期望 dependency_missing", result.Lab.Status)
	}
	if result.Lab.Score != nil {
		t.Fatalf("运行时缺失时不应生成 Lighthouse 分数，得到 %d", *result.Lab.Score)
	}
	if result.Lab.FailureCode != "binary_missing" {
		t.Fatalf("lab 失败码 = %q，期望 binary_missing", result.Lab.FailureCode)
	}
	if result.Fallback == nil || result.Fallback.HTTPStatus != http.StatusOK {
		t.Fatalf("缺少 HTTP 回退证据: %+v", result.Fallback)
	}
	if result.Fallback.DurationMS < 0 {
		t.Fatalf("回退耗时非法: %d", result.Fallback.DurationMS)
	}
	if result.Field.Status != "not_configured" {
		t.Fatalf("field 状态 = %s，期望 not_configured", result.Field.Status)
	}
	if len(result.Field.Metrics) != 0 {
		t.Fatalf("未配置 CrUX 时不应产生 field 指标: %+v", result.Field.Metrics)
	}
	if result.Status != contracts.StatusPartial {
		t.Fatalf("整体状态 = %s，期望 partial", result.Status)
	}

	success := &crawlStubRunner{result: performance.LabResult{
		Version:  "12.0.0",
		FinalURL: srv.URL + "/page",
		Score:    crawlIntPtr(91),
		Metrics: map[string]performance.LabMetric{
			"largestContentfulPaint": {Value: crawlFloatPtr(1800), Rating: "good", Source: "lighthouse-lab"},
		},
	}}
	performance.SetLighthouseRunner(success)

	result, err = performance.Performance(context.Background(), srv.URL+"/page")
	if err != nil {
		t.Fatalf("性能审计失败: %v", err)
	}
	if result.Lab.Status != "available" || result.Lab.Score == nil || *result.Lab.Score != 91 {
		t.Fatalf("lab 成功结果错误: %+v", result.Lab)
	}
	if result.Fallback != nil {
		t.Fatalf("lab 成功时不应生成 HTTP 回退证据")
	}
	if result.Status != contracts.StatusComplete {
		t.Fatalf("整体状态 = %s，期望 complete", result.Status)
	}
	if result.Field.Status != "not_configured" {
		t.Fatalf("field 状态 = %s，期望 not_configured", result.Field.Status)
	}
}
